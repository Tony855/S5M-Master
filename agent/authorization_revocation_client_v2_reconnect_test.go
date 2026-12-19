package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// A lost ACK followed by a reconnect may carry a replacement lease token,
// but the event tuple and durable Fence must remain idempotent.
func TestProcessAgentAuthorizationRevocationV2LostAckReconnectReplaysFence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	machineCode, err := getMachineID()
	if err != nil { t.Fatal(err) }
	cfg := Config{CentralURL:"https://master.invalid", Token:"signed-token", MachineCode:machineCode}
	data, err := json.Marshal(cfg)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(home,"agent.json"),data,0600); err != nil { t.Fatal(err) }
	if err := os.WriteFile(mihomoConfigPath(), []byte("tun:\n  enable: false\n"), 0600); err != nil { t.Fatal(err) }
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }

	previousGeneration := agentBindingGeneration.Load()
	agentBindingGeneration.Store(109)
	defer agentBindingGeneration.Store(previousGeneration)
	previousStop := stopAuthorizationRevocationV2Service
	previousList := listAuthorizationRevocationV2Processes
	stopAuthorizationRevocationV2Service = func(string) error { return nil }
	listAuthorizationRevocationV2Processes = func() ([]string,error) { return nil,nil }
	defer func(){ stopAuthorizationRevocationV2Service=previousStop; listAuthorizationRevocationV2Processes=previousList }()

	const agentID = "123e4567-e89b-42d3-a456-426614174100"
	const eventID = "123e4567-e89b-42d3-a456-426614174101"
	const firstLease = "123e4567-e89b-42d3-a456-426614174102"
	const nextLease = "123e4567-e89b-42d3-a456-426614174103"
	makeServer := func(lease string, acknowledge bool) *httptest.Server {
		upgrader := websocket.Upgrader{CheckOrigin:func(*http.Request)bool{return true}}
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			conn,err:=upgrader.Upgrade(w,r,nil); if err!=nil { t.Errorf("upgrade: %v",err); return }; defer conn.Close()
			var poll struct{Type string `json:"type"`; ProtocolVersion int `json:"protocol_version"`; ID string `json:"id"`}
			if err:=conn.ReadJSON(&poll);err!=nil{t.Errorf("read poll: %v",err);return}
			if poll.Type!="authorization_revocation.poll"||poll.ProtocolVersion!=2||poll.ID==""{t.Errorf("unexpected poll: %+v",poll);return}
			response:=map[string]any{
				"type":"authorization_revoked","protocol_version":2,"id":poll.ID,
				"event_id":eventID,"agent_id":agentID,"machine_code":machineCode,
				"event_type":"authorization_revoked","revoke_epoch":3,"authorization_revision":8,
				"revoked_proxy_ids":[]int64{11,22},"lease_token":lease,
				"lease_expires_at":time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano),
			}
			if err:=conn.WriteJSON(response);err!=nil{t.Errorf("write revoke event: %v",err);return}
			if !acknowledge { return }
			_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
			var ack map[string]any
			if err:=conn.ReadJSON(&ack);err!=nil{t.Errorf("read replay ACK: %v",err);return}
			if ack["type"]!="authorization_revocation.ack"||ack["lease_token"]!=lease||ack["revocation_event_id"]!=eventID {
				t.Errorf("unexpected replay ACK: %#v",ack);return
			}
			evidence,ok:=ack["isolation_evidence"].(map[string]any)
			if !ok||evidence["protocol_version"]!=float64(2) {
				t.Errorf("revoke ACK omitted versioned isolation evidence: %#v",ack);return
			}
			network,ok:=evidence["network"].(map[string]any)
			if !ok||network["scope"]!="agent-container-network-namespace"||network["tun_interface_absent"]!=true {
				t.Errorf("revoke ACK network evidence is incomplete: %#v",evidence);return
			}
			if err:=conn.WriteJSON(map[string]any{
				"type":"authorization_revocation.acknowledged","protocol_version":2,
				"id":"revoke-ack-"+eventID,"event_id":eventID,"revoke_epoch":float64(3),"ok":true,
			});err!=nil{t.Errorf("write ACK confirmation: %v",err)}
		}))
	}

	firstServer:=makeServer(firstLease,false)
	firstConn,_,err:=websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(firstServer.URL,"http"),nil)
	if err!=nil{t.Fatal(err)}
	firstErr:=processAgentAuthorizationRevocationV2(firstConn,&cfg,109)
	_ = firstConn.Close(); firstServer.Close()
	if firstErr==nil { t.Fatal("first connection unexpectedly received an ACK confirmation") }

	firstReceipt,err:=readAuthorizationRevocationV2Receipt()
	if err!=nil{t.Fatalf("lost-ACK connection must persist its isolation receipt: %v",err)}
	if firstReceipt.LeaseToken!=firstLease||firstReceipt.EventID!=eventID||!firstReceipt.Isolated { t.Fatalf("unexpected first receipt: %+v",firstReceipt) }
	if firstReceipt.Evidence.Version!=2||firstReceipt.Evidence.EventID!=eventID||firstReceipt.Evidence.Network.Scope!="agent-container-network-namespace" {
		t.Fatalf("lost-ACK receipt omitted canonical isolation evidence: %+v",firstReceipt.Evidence)
	}
	firstFence,err:=readAuthorizationRevocationFenceV2State()
	if err!=nil||firstFence.ActiveFence==nil||firstFence.ActiveFence.EventID!=eventID { t.Fatalf("lost-ACK connection did not retain Fence: %+v %v",firstFence,err) }

	secondServer:=makeServer(nextLease,true)
	defer secondServer.Close()
	secondConn,_,err:=websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(secondServer.URL,"http"),nil)
	if err!=nil{t.Fatal(err)}
	defer secondConn.Close()
	if err:=processAgentAuthorizationRevocationV2(secondConn,&cfg,109);err!=nil{t.Fatalf("reconnected Agent did not replay exact event safely: %v",err)}

	secondReceipt,err:=readAuthorizationRevocationV2Receipt()
	if err!=nil{t.Fatal(err)}
	if secondReceipt.LeaseToken!=nextLease||secondReceipt.EventID!=eventID||secondReceipt.RevokeEpoch!=3||secondReceipt.AuthorizationRevision!=8 {
		t.Fatalf("reconnect receipt is not bound to the replacement lease and original event tuple: %+v",secondReceipt)
	}
	secondFence,err:=readAuthorizationRevocationFenceV2State()
	if err!=nil||secondFence.ActiveFence==nil||secondFence.ActiveFence.EventID!=eventID||secondFence.ActiveFence.RevokeEpoch!=3 {
		t.Fatalf("reconnect changed the durable Fence tuple: %+v %v",secondFence,err)
	}
}
