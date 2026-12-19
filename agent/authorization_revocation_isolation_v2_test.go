package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func isolationV2TestIdentity() authorizationRevocationV2Identity {
	return authorizationRevocationV2Identity{AgentID:"123e4567-e89b-42d3-a456-426614174100",MachineCode:"router-001"}
}

func isolationV2TestEvent(now time.Time) authorizationRevocationV2Event {
	return authorizationRevocationV2Event{
		ProtocolVersion: 2,
		EventID:"123e4567-e89b-42d3-a456-426614174101",
		AgentID:"123e4567-e89b-42d3-a456-426614174100",
		MachineCode:"router-001",
		EventType:"authorization_revoked",
		RevokeEpoch:3,
		AuthorizationRevision:8,
		RevokedProxyIDs:[]int64{11,22},
		LeaseToken:"123e4567-e89b-42d3-a456-426614174102",
		LeaseExpiresAt:now.Add(2*time.Minute).Format(time.RFC3339Nano),
	}
}

func TestApplyAuthorizationRevocationV2StopsServicesAndPersistsProof(t *testing.T) {
	t.Setenv("MIHOMO_HOME",t.TempDir())
	now:=time.Date(2026,12,11,12,0,0,0,time.UTC)
	event:=isolationV2TestEvent(now)
	identity:=isolationV2TestIdentity()
	if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(mihomoConfigPath(),[]byte("tun:\n  enable: false\n"),0600);err!=nil{t.Fatal(err)}
	var stopped []string
	stop:=func(service string)error{stopped=append(stopped,service);return nil}
	list:=func()([]string,error){return nil,nil}
	receipt,err:=applyAuthorizationRevocationV2(event,identity,now,stop,list,2*time.Second)
	if err!=nil{t.Fatal(err)}
	want:=[]string{"mihomo"}
	if smartDNSFeatureSupported(){want=append(want,"smartdns")}
	if !reflect.DeepEqual(stopped,want){t.Fatalf("stopped services=%v, want %v",stopped,want)}
	if !reflect.DeepEqual(receipt.StoppedServices,want){t.Fatalf("receipt services=%v, want %v",receipt.StoppedServices,want)}
	if !receipt.Isolated||receipt.EventID!=event.EventID||receipt.AgentID!=identity.AgentID||receipt.RevokeEpoch!=event.RevokeEpoch||receipt.AuthorizationRevision!=event.AuthorizationRevision{
		t.Fatalf("receipt identity mismatch: %+v",receipt)
	}
	if err:=checkAuthorizationRevocationFenceV2(identity);!errors.Is(err,errAuthorizationRevocationFenceV2Active){t.Fatalf("active Fence guard=%v",err)}
	persisted,err:=readAuthorizationRevocationV2Receipt()
	if err!=nil{t.Fatal(err)}
	if persisted.IsolationSHA256!=receipt.IsolationSHA256||persisted.LeaseToken!=event.LeaseToken{t.Fatalf("persisted receipt mismatch: %+v",persisted)}
	info,err:=os.Stat(authorizationRevocationV2ReceiptPath())
	if err!=nil{t.Fatal(err)}
	if info.Mode().Perm()!=0600{t.Fatalf("receipt permissions=%o, want 0600",info.Mode().Perm())}
}

func TestAuthorizationRevocationV2UnverifiableTUNDoesNotPersistReceipt(t *testing.T) {
	t.Setenv("MIHOMO_HOME",t.TempDir())
	now:=time.Now().UTC()
	event:=isolationV2TestEvent(now)
	identity:=isolationV2TestIdentity()
	if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(mihomoConfigPath(),[]byte("tun:\n  enable: true\n  auto-redirect: true\n"),0600);err!=nil{t.Fatal(err)}
	_,err:=applyAuthorizationRevocationV2(event,identity,now,func(string)error{return nil},func()([]string,error){return nil,nil},time.Second)
	if err==nil{t.Fatal("unverifiable auto-redirect firewall state was acknowledged")}
	if fenceErr:=checkAuthorizationRevocationFenceV2(identity);!errors.Is(fenceErr,errAuthorizationRevocationFenceV2Active){t.Fatalf("failed network proof must retain Fence: %v",fenceErr)}
	if _,receiptErr:=readAuthorizationRevocationV2Receipt();!errors.Is(receiptErr,os.ErrNotExist){t.Fatalf("unverifiable network state must not produce receipt: %v",receiptErr)}
}

func TestAuthorizationRevocationV2StopFailureLeavesFenceAndNoReceipt(t *testing.T) {
	t.Setenv("MIHOMO_HOME",t.TempDir())
	now:=time.Now().UTC()
	event:=isolationV2TestEvent(now)
	identity:=isolationV2TestIdentity()
	if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
	_,err:=applyAuthorizationRevocationV2(event,identity,now,func(string)error{return errors.New("s6-svc failed")},func()([]string,error){return nil,nil},time.Second)
	if err==nil{t.Fatal("service stop failure accepted")}
	if err:=checkAuthorizationRevocationFenceV2(identity);!errors.Is(err,errAuthorizationRevocationFenceV2Active){t.Fatalf("failed stop must retain active Fence: %v",err)}
	if _,err:=readAuthorizationRevocationV2Receipt();!errors.Is(err,os.ErrNotExist){t.Fatalf("failed stop must not persist an isolation receipt: %v",err)}
}

func TestAuthorizationRevocationV2DoesNotAcknowledgeRunningProcesses(t *testing.T) {
	t.Setenv("MIHOMO_HOME",t.TempDir())
	now:=time.Now().UTC()
	event:=isolationV2TestEvent(now)
	identity:=isolationV2TestIdentity()
	if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
	_,err:=applyAuthorizationRevocationV2(event,identity,now,func(string)error{return nil},func()([]string,error){return []string{"mihomo"},nil},time.Second)
	if err==nil{t.Fatal("running Mihomo process was incorrectly acknowledged as isolated")}
	if _,err:=readAuthorizationRevocationV2Receipt();!errors.Is(err,os.ErrNotExist){t.Fatalf("running process must not produce receipt: %v",err)}
}

func TestAuthorizationRevocationV2RejectsExpiredOrMismatchedEventBeforeFence(t *testing.T) {
	for _,name:=range []string{"expired","wrong-protocol-version","wrong-agent","unsorted-proxy-ids"}{
		t.Run(name,func(t *testing.T){
			t.Setenv("MIHOMO_HOME",t.TempDir())
			now:=time.Now().UTC()
			event:=isolationV2TestEvent(now)
			identity:=isolationV2TestIdentity()
			switch name{
			case "wrong-protocol-version": event.ProtocolVersion=1
			case "expired": event.LeaseExpiresAt=now.Add(-time.Second).Format(time.RFC3339Nano)
			case "wrong-agent": event.AgentID="123e4567-e89b-42d3-a456-426614174199"
			case "unsorted-proxy-ids": event.RevokedProxyIDs=[]int64{22,11}
			}
			called:=false
			if _,err:=applyAuthorizationRevocationV2(event,identity,now,func(string)error{called=true;return nil},func()([]string,error){return nil,nil},time.Second);err==nil{
				t.Fatal("invalid revocation event accepted")
			}
			if called{t.Fatal("invalid event reached service stop")}
			if _,err:=readAuthorizationRevocationFenceV2State();!errors.Is(err,os.ErrNotExist){t.Fatalf("invalid event wrote a Fence: %v",err)}
		})
	}
}

func TestReadAuthorizationRevocationV2ReceiptRejectsSymlink(t *testing.T) {
	home:=t.TempDir()
	t.Setenv("MIHOMO_HOME",home)
	path:=authorizationRevocationV2ReceiptPath()
	target:=home+"/receipt-target"
	if err:=os.WriteFile(target,[]byte("{}"),0600);err!=nil{t.Fatal(err)}
	if err:=os.Symlink(target,path);err!=nil{t.Fatal(err)}
	if _,err:=readAuthorizationRevocationV2Receipt();err==nil{t.Fatal("symlink receipt accepted")}
}

func TestActiveAuthorizationRevocationFenceBlocksEveryDataPlaneStartupGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	identity := isolationV2TestIdentity()
	binding, err := json.Marshal(Config{AgentID: identity.AgentID, MachineCode: identity.MachineCode})
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(home, "agent.json"), binding, 0600); err != nil { t.Fatal(err) }
	fence := authorizationRevocationV2Fence{EventID: "123e4567-e89b-42d3-a456-426614174101", AuthorizationRevision: 8, RevokeEpoch: 3, RevokedProxyIDs: []int64{11, 22}}
	if err := persistAuthorizationRevocationFenceV2(identity, fence); err != nil { t.Fatal(err) }
	if err := validateAuthorizationRevocationFenceV2BeforeDataPlaneStart(); !errors.Is(err, errAuthorizationRevocationFenceV2Active) { t.Fatalf("active Fence startup guard=%v", err) }
}
