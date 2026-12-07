package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWebSocketDurablyAcknowledgesApplyBeforeReply(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "ws-apply-request", "mixed-port: 7890\n", "", "{}")
	if err != nil { t.Fatal(err) }

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial authenticated WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil { t.Fatalf("read welcome: %v", err) }

	message := map[string]any{
		"type":"config.ack", "id":snapshot.RequestID,
		"config_generation":snapshot.Generation, "apply_state":"applied",
		"applied_sha256":snapshot.SHA256, "smartdns_applied_sha256":"",
		"rollback_state":"none", "message":"runtime transaction applied",
	}
	if err := conn.WriteJSON(message); err != nil { t.Fatalf("send Apply ACK: %v", err) }
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil { t.Fatalf("read durable ACK response: %v", err) }
	if ack["type"]!="config.acknowledged" || ack["id"]!=snapshot.RequestID || ack["ok"]!=true ||
		ack["config_generation"]!=float64(snapshot.Generation) {
		t.Fatalf("unexpected Apply ACK response: %#v",ack)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if terminal==nil || terminal.State!="acknowledged" || terminal.Generation!=snapshot.Generation || terminal.SHA256!=snapshot.SHA256 {
		t.Fatalf("Master replied before durable Apply ACK was visible: %+v",terminal)
	}
}


func TestAgentWebSocketRedeliversPendingSnapshotAndSupportsUnchangedReceipt(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil { t.Fatal(err) }
	prepareWebSocketTestApply(t, app, machineCode, "stable-pending-request")
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil { t.Fatalf("dial authenticated WebSocket: %v", err) }
		_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"]!="welcome" {
			conn.Close(); t.Fatalf("read welcome: %#v err=%v",welcome,err)
		}
		return conn
	}
	request := func(conn *websocket.Conn, id, hash string) map[string]any {
		t.Helper()
		if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":id,"config_sha256":hash,"smartdns_config_sha256":""});err!=nil{t.Fatalf("request config: %v",err)}
		var response map[string]any
		if err:=conn.ReadJSON(&response);err!=nil{t.Fatalf("read config response: %v",err)}
		return response
	}
	conn:=dial()
	first:=request(conn,"stable-pending-request","")
	if first["type"]!="config.sync" || first["config_generation"]!=float64(1) {
		conn.Close();t.Fatalf("first request did not create generation 1 immutable snapshot: %#v",first)
	}
	firstYAML,_:=first["yaml"].(string)
	firstHash,_:=first["sha256"].(string)
	if firstHash!=digestAgentApplyPayload(firstYAML){conn.Close();t.Fatalf("first snapshot digest mismatch: %#v",first)}
	conn.Close() // Simulate a disconnect after delivery but before ACK.

	conn=dial()
	second:=request(conn,"stable-pending-request","")
	secondYAML,_:=second["yaml"].(string)
	if second["type"]!="config.sync" || second["config_generation"]!=float64(1) ||
		second["id"]!="stable-pending-request" || secondYAML!=firstYAML || second["sha256"]!=firstHash {
		conn.Close();t.Fatalf("reconnect did not redeliver exact pending snapshot: first=%#v second=%#v",first,second)
	}
	if err:=conn.WriteJSON(map[string]any{
		"type":"config.ack","id":"stable-pending-request","config_generation":uint64(1),
		"apply_state":"applied","applied_sha256":firstHash,"smartdns_applied_sha256":"",
		"rollback_state":"none","message":"applied",
	});err!=nil{conn.Close();t.Fatal(err)}
	conn.Close() // Simulate loss of the ACK response after Master committed it.

	conn=dial()
	recovered:=request(conn,"stable-pending-request",firstHash)
	if recovered["type"]!="config.acknowledged" || recovered["config_generation"]!=float64(1) ||
		recovered["ok"]!=true || recovered["applied_sha256"]!=firstHash {
		conn.Close();t.Fatalf("terminal durable ACK was not replayed after reconnect: %#v",recovered)
	}
	if err := conn.WriteJSON(map[string]any{
		"type":"config.activated","id":"stable-pending-request","config_generation":uint64(1),
		"applied_sha256":firstHash,"smartdns_applied_sha256":"",
	}); err != nil { conn.Close(); t.Fatalf("send Activated receipt after recovered ACK: %v",err) }
	var activatedAck map[string]any
	if err := conn.ReadJSON(&activatedAck); err != nil || activatedAck["type"]!="config.activated.acknowledged" || activatedAck["id"]!="stable-pending-request" {
		conn.Close(); t.Fatalf("invalid Activated receipt confirmation: %#v err=%v",activatedAck,err)
	}
	unchanged:=request(conn,"fresh-unchanged-request",firstHash)
	if unchanged["type"]!="config.unchanged" || unchanged["config_generation"]!=float64(1) {
		conn.Close();t.Fatalf("active identical snapshot should return generation-aware unchanged: %#v",unchanged)
	}
	if err:=conn.WriteJSON(map[string]any{
		"type":"config.ack","id":"fresh-unchanged-request","config_generation":uint64(1),
		"apply_state":"unchanged","applied_sha256":firstHash,"smartdns_applied_sha256":"",
		"rollback_state":"none","message":"unchanged",
	});err!=nil{conn.Close();t.Fatal(err)}
	var unchangedAck map[string]any
	if err:=conn.ReadJSON(&unchangedAck);err!=nil{conn.Close();t.Fatal(err)}
	conn.Close()
	if unchangedAck["type"]!="config.acknowledged" || unchangedAck["ok"]!=true {
		t.Fatalf("active unchanged receipt was not durably acknowledged: %#v",unchangedAck)
	}

	if err:=app.store.SaveNodeConfig(machineCode,"mixed-port: 7891\n");err!=nil{t.Fatal(err)}
	prepareWebSocketTestApply(t, app, machineCode, "failed-apply-request")
	conn=dial()
	failed:=request(conn,"failed-apply-request","")
	if failed["type"]!="config.sync" || failed["config_generation"]!=float64(2) {
		conn.Close();t.Fatalf("changed policy did not create next generation: %#v",failed)
	}
	if err:=conn.WriteJSON(map[string]any{
		"type":"config.ack","id":"failed-apply-request","config_generation":uint64(2),
		"apply_state":"failed","applied_sha256":"","smartdns_applied_sha256":"",
		"rollback_state":"succeeded","message":"candidate rejected and rollback verified",
	});err!=nil{conn.Close();t.Fatal(err)}
	conn.Close() // Simulate the failed ACK response being lost after durable commit.
	conn=dial()
	failedRecovery:=request(conn,"failed-apply-request","")
	conn.Close()
	if failedRecovery["type"]!="config.failed" || failedRecovery["config_generation"]!=float64(2) ||
		failedRecovery["apply_state"]!="failed" || failedRecovery["rollback_state"]!="succeeded" {
		t.Fatalf("terminal failed receipt was not replayed after reconnect: %#v",failedRecovery)
	}
}


func TestAgentWebSocketBlocksApplyUntilPolicyReviewIsCleared(t *testing.T) {
	app,machineCode,token:=websocketTestApp(t)
	if err:=app.store.SetAgentPolicyReview(machineCode,"proxy authorization changed");err!=nil{t.Fatal(err)}
	server:=httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket));defer server.Close()
	header:=http.Header{};header.Set("Authorization","Bearer "+token)
	conn,_,err:=websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):],header);if err!=nil{t.Fatal(err)}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any;if err:=conn.ReadJSON(&welcome);err!=nil{t.Fatal(err)}
	if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":"blocked-policy-review","config_sha256":"","smartdns_config_sha256":""});err!=nil{t.Fatal(err)}
	var response map[string]any;if err:=conn.ReadJSON(&response);err!=nil{t.Fatal(err)}
	message,_:=response["message"].(string)
	if response["type"]!="error"||!strings.Contains(message,"必须先由管理员复核"){t.Fatalf("stale policy must be blocked before Apply: %#v",response)}
	if err:=app.store.SetAgentPolicyReview(machineCode,"");err!=nil{t.Fatal(err)}
}


func TestAgentWebSocketKeepsBootstrapUntilInitialPolicyIsSaved(t *testing.T) {
	app,machineCode,token:=websocketTestApp(t)
	server:=httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket));defer server.Close()
	header:=http.Header{};header.Set("Authorization","Bearer "+token)
	conn,_,err:=websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):],header);if err!=nil{t.Fatal(err)}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any;if err:=conn.ReadJSON(&welcome);err!=nil{t.Fatal(err)}
	if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":"bootstrap-no-policy","config_sha256":"","smartdns_config_sha256":""});err!=nil{t.Fatal(err)}
	var response map[string]any;if err:=conn.ReadJSON(&response);err!=nil{t.Fatal(err)}
	message,_:=response["message"].(string)
	if response["type"]!="config.not_approved"||!strings.Contains(message,"显式 Apply"){t.Fatalf("Agent without approved policy must remain in Bootstrap Direct until explicit Apply: %#v",response)}
	stored,err:=app.store.GetNodeConfig(machineCode);if err!=nil{t.Fatal(err)}
	if stored!=nil{t.Fatalf("WebSocket config request must not auto-create managed YAML: %+v",stored)}
}


func TestAgentWebSocketConfigRequestCannotCreateApplyTransaction(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil { t.Fatal(err) }
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil { t.Fatal(err) }
	if err := conn.WriteJSON(map[string]string{"type":"config.request","id":"unapproved-request","config_sha256":"","smartdns_config_sha256":""}); err != nil { t.Fatal(err) }
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil { t.Fatal(err) }
	message, _ := response["message"].(string)
	if response["type"] != "config.not_approved" || !strings.Contains(message, "管理员显式批准") {
		t.Fatalf("config.request without pending approval must return typed not-approved state: %#v", response)
	}
	pending, err := app.store.PendingAgentApplySnapshot(context.Background(), machineCode)
	if err != nil { t.Fatal(err) }
	if pending != nil { t.Fatalf("config.request unexpectedly created a pending Apply transaction: %+v", pending) }
}


func TestAgentWebSocketPolicyReviewCancelsPendingApplySnapshot(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	stale, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "stale-before-review", "mixed-port: 7890\n", "", "{}")
	if err != nil {
		t.Fatalf("prepare pending snapshot before policy review: %v", err)
	}

	if err := app.store.SetAgentPolicyReviews(map[string]string{machineCode: "proxy authorization changed"}); err != nil {
		t.Fatalf("mark policy review: %v", err)
	}
	if _, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "must-not-apply-during-review", "mixed-port: 7892\n", "", "{}"); err == nil {
		t.Fatal("Apply snapshot creation must recheck the policy review gate inside its transaction")
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil || pending != nil {
		t.Fatalf("stale pending snapshot remained eligible after policy review: pending=%+v err=%v", pending, err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, stale.RequestID)
	if err != nil || terminal == nil || terminal.State != "failed" || terminal.RollbackState != "cancelled" {
		t.Fatalf("stale Apply was not durably cancelled: terminal=%+v err=%v", terminal, err)
	}

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if err := conn.WriteJSON(map[string]string{
		"type": "config.request", "id": stale.RequestID,
		"config_sha256": "", "smartdns_config_sha256": "",
	}); err != nil {
		t.Fatalf("request cancelled Apply recovery: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read cancelled Apply response: %v", err)
	}
	if response["type"] != "config.failed" || response["apply_state"] != "failed" || response["rollback_state"] != "cancelled" {
		t.Fatalf("Master must report the old pending Apply as cancelled, not redeliver its snapshot: %#v", response)
	}

	if err := app.store.SetAgentPolicyReview(machineCode, ""); err != nil {
		t.Fatalf("clear policy review after explicit approval: %v", err)
	}
	fresh, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "fresh-after-review", "mixed-port: 7891\n", "", "{}")
	if err != nil {
		t.Fatalf("prepare fresh Apply after review: %v", err)
	}
	if fresh.Generation != stale.Generation+1 || fresh.RequestID == stale.RequestID {
		t.Fatalf("fresh Apply must advance beyond cancelled generation: stale=%+v fresh=%+v", stale, fresh)
	}
}


func TestAgentPolicyReviewCancelsAcknowledgedApplyAwaitingActivation(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "acked-before-review", "mixed-port: 7890\n", "", "{}")
	if err != nil {
		t.Fatalf("prepare Apply snapshot: %v", err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, snapshot.SmartDNSSHA256, "none", "runtime applied"); err != nil {
		t.Fatalf("persist Apply ACK before activation: %v", err)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, "proxy authorization changed"); err != nil {
		t.Fatalf("mark policy review: %v", err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil || terminal == nil || terminal.State != "failed" || terminal.RollbackState != "cancelled" {
		t.Fatalf("unactivated ACK must be invalidated by policy review: terminal=%+v err=%v", terminal, err)
	}
	if err := app.store.ActivateAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation, snapshot.SHA256, snapshot.SmartDNSSHA256); err == nil {
		t.Fatal("cancelled Apply must not be accepted as Activated")
	}
}


func TestAgentWebSocketDoesNotReplayLegacyPendingSnapshotDuringPolicyReview(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "legacy-pending-review", "mixed-port: 7890\n", "", "{}")
	if err != nil {
		t.Fatalf("prepare legacy pending snapshot: %v", err)
	}
	// Simulate a review marker written by the previous UpdateSettings-only path:
	// the old pending transaction still exists and must not be replayed.
	if err := app.store.UpdateSettings(map[string]string{agentPolicyReviewSettingPrefix + machineCode: "legacy stale policy review"}); err != nil {
		t.Fatalf("seed legacy review marker: %v", err)
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil || pending == nil || pending.RequestID != snapshot.RequestID {
		t.Fatalf("legacy fixture must retain the pre-existing pending snapshot: pending=%+v err=%v", pending, err)
	}

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if err := conn.WriteJSON(map[string]string{"type": "config.request", "id": "fresh-transport-request"}); err != nil {
		t.Fatalf("request config during legacy review: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read review-gate response: %v", err)
	}
	message, _ := response["message"].(string)
	if response["type"] != "error" || !strings.Contains(message, "必须先由管理员复核") {
		t.Fatalf("legacy pending snapshot must be blocked while review is active: %#v", response)
	}

	// Clearing an old review marker must also invalidate the legacy pending row.
	if err := app.store.SetAgentPolicyReview(machineCode, ""); err != nil {
		t.Fatalf("clear legacy review marker: %v", err)
	}
	pending, err = app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil || pending != nil {
		t.Fatalf("legacy pending snapshot survived review clearing: pending=%+v err=%v", pending, err)
	}
}
