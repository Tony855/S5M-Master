package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWebSocketDurablyAcknowledgesApplyBeforeReply(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "ws-apply-request", "mixed-port: 7890\n")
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
		"applied_sha256":snapshot.SHA256, 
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
	if terminal == nil || terminal.State != "acknowledged" || terminal.ActivationState != "pending" {
		t.Fatalf("Master did not durably separate ACK from pending activation: %+v", terminal)
	}
	active, err := app.store.LatestAcknowledgedAgentApplySnapshot(ctx,machineCode)
	if err != nil { t.Fatal(err) }
	if active != nil {
		t.Fatalf("ACK alone must not advertise the policy as active before Activated: %+v",active)
	}
	if err := app.store.ActivateAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
		t.Fatalf("persist post-readiness activation: %v", err)
	}
	active, err = app.store.LatestAcknowledgedAgentApplySnapshot(ctx,machineCode)
	if err != nil || active == nil || active.Generation != snapshot.Generation {
		t.Fatalf("Activated policy not visible as active: active=%+v err=%v", active, err)
	}
}


func TestAgentWebSocketRedeliversPendingSnapshotAndSupportsUnchangedReceipt(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil { t.Fatal(err) }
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
		if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":id,"config_sha256":hash});err!=nil{t.Fatalf("request config: %v",err)}
		var response map[string]any
		if err:=conn.ReadJSON(&response);err!=nil{t.Fatalf("read config response: %v",err)}
		return response
	}
	waitForDurableApply := func(requestID, wantState string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		var last *AgentApplySnapshot
		for time.Now().Before(deadline) {
			terminal, err := app.store.AgentApplyTransactionByRequestID(context.Background(), machineCode, requestID)
			if err != nil {
				t.Fatalf("read Apply receipt before simulating lost ACK response: %v", err)
			}
			last = terminal
			if terminal != nil && terminal.State == wantState {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("Master did not durably commit Apply ACK before simulated disconnect: request_id=%q want_state=%q last=%+v", requestID, wantState, last)
	}
	conn:=dial()
	unapproved:=request(conn,"bootstrap-config-request","")
	if unapproved["type"]!="config.not_approved" || unapproved["code"]!="apply_required" {
		conn.Close();t.Fatalf("ordinary config.request must not create an Apply generation: %#v",unapproved)
	}
	pending,err:=app.store.PendingAgentApplySnapshot(context.Background(),machineCode)
	if err!=nil||pending!=nil {
		conn.Close();t.Fatalf("unapproved config.request created a pending transaction: pending=%+v err=%v",pending,err)
	}
	var generationCount int
	if err:=app.store.db.QueryRow("SELECT COUNT(*) FROM agent_apply_transactions WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=$1)",machineCode).Scan(&generationCount);err!=nil {
		conn.Close();t.Fatal(err)
	}
	if generationCount!=0 {
		conn.Close();t.Fatalf("ordinary config.request created %d Apply generations",generationCount)
	}
	snapshot,err:=app.createAgentApplySnapshot(context.Background(),machineCode,"stable-pending-request")
	if err!=nil { conn.Close();t.Fatalf("explicit Apply did not create a snapshot: %v",err) }
	first:=request(conn,"bootstrap-config-request","")
	if first["type"]!="config.sync" || first["id"]!=snapshot.RequestID || first["config_generation"]!=float64(snapshot.Generation) {
		conn.Close();t.Fatalf("explicitly approved generation was not delivered: %#v",first)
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
		"apply_state":"applied","applied_sha256":firstHash,
		"rollback_state":"none","message":"applied",
	});err!=nil{conn.Close();t.Fatal(err)}
	waitForDurableApply("stable-pending-request", "acknowledged")
	conn.Close() // Simulate loss of the ACK response only after the durable commit.

	conn=dial()
	recovered:=request(conn,"stable-pending-request",firstHash)
	if recovered["type"]!="config.acknowledged" || recovered["config_generation"]!=float64(1) ||
		recovered["ok"]!=true || recovered["applied_sha256"]!=firstHash {
		conn.Close();t.Fatalf("terminal durable ACK was not replayed after reconnect: %#v",recovered)
	}
	// The lost-ACK recovery path is not complete until the separate
	// post-readiness Activated receipt is durably acknowledged.
	if err:=conn.WriteJSON(map[string]any{"type":"config.activated","id":"stable-pending-request","config_generation":uint64(1),"applied_sha256":firstHash});err!=nil{conn.Close();t.Fatal(err)}
	var activated map[string]any
	if err:=conn.ReadJSON(&activated);err!=nil{conn.Close();t.Fatal(err)}
	if activated["type"]!="config.activated.acknowledged"||activated["id"]!="stable-pending-request"||activated["ok"]!=true{conn.Close();t.Fatalf("exact Activated receipt was not acknowledged: %#v",activated)}
	unchanged:=request(conn,"fresh-unchanged-request",firstHash)
	if unchanged["type"]!="config.unchanged" || unchanged["config_generation"]!=float64(1) {
		conn.Close();t.Fatalf("active identical snapshot should return generation-aware unchanged: %#v",unchanged)
	}
	if err:=conn.WriteJSON(map[string]any{
		"type":"config.ack","id":"fresh-unchanged-request","config_generation":uint64(1),
		"apply_state":"unchanged","applied_sha256":firstHash,
		"rollback_state":"none","message":"unchanged",
	});err!=nil{conn.Close();t.Fatal(err)}
	var unchangedAck map[string]any
	if err:=conn.ReadJSON(&unchangedAck);err!=nil{conn.Close();t.Fatal(err)}
	conn.Close()
	if unchangedAck["type"]!="config.acknowledged" || unchangedAck["ok"]!=true {
		t.Fatalf("active unchanged receipt was not durably acknowledged: %#v",unchangedAck)
	}

	if err:=app.store.SaveNodeConfig(machineCode,"mixed-port: 7891\n");err!=nil{t.Fatal(err)}
	conn=dial()
	unappliedDraft:=request(conn,"draft-change-without-apply","")
	if unappliedDraft["type"]!="config.not_approved" || unappliedDraft["code"]!="apply_required" {
		conn.Close();t.Fatalf("changed saved draft was implicitly applied: %#v",unappliedDraft)
	}
	var generationCountAfterDraft int
	if err:=app.store.db.QueryRow("SELECT COUNT(*) FROM agent_apply_transactions WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=$1)",machineCode).Scan(&generationCountAfterDraft);err!=nil {
		conn.Close();t.Fatal(err)
	}
	if generationCountAfterDraft!=1 {
		conn.Close();t.Fatalf("ordinary request after draft save created %d generations, want one",generationCountAfterDraft)
	}
	conn.Close()
	if _,err:=app.createAgentApplySnapshot(context.Background(),machineCode,"failed-apply-request");err!=nil{t.Fatalf("create second explicit Apply snapshot: %v",err)}
	conn=dial()
	failed:=request(conn,"failed-apply-request","")
	if failed["type"]!="config.sync" || failed["config_generation"]!=float64(2) {
		conn.Close();t.Fatalf("changed policy did not create next generation: %#v",failed)
	}
	if err:=conn.WriteJSON(map[string]any{
		"type":"config.ack","id":"failed-apply-request","config_generation":uint64(2),
		"apply_state":"failed","applied_sha256":"",
		"rollback_state":"succeeded","message":"candidate rejected and rollback verified",
	});err!=nil{conn.Close();t.Fatal(err)}
	waitForDurableApply("failed-apply-request", "failed")
	conn.Close() // Simulate the failed ACK response being lost only after durable commit.
	conn=dial()
	failedRecovery:=request(conn,"failed-apply-request","")
	conn.Close()
	if failedRecovery["type"]!="config.failed" || failedRecovery["config_generation"]!=float64(2) ||
		failedRecovery["apply_state"]!="failed" || failedRecovery["rollback_state"]!="succeeded" {
		t.Fatalf("terminal failed receipt was not replayed after reconnect: %#v",failedRecovery)
	}
	var failedActivationState string
	if err := app.store.db.QueryRowContext(context.Background(),
		"SELECT activation_state FROM agent_apply_transactions WHERE request_id=$1", "failed-apply-request").Scan(&failedActivationState); err != nil {
		t.Fatal(err)
	}
	if failedActivationState != "failed" {
		t.Fatalf("failed Apply retained a pending activation state: %q", failedActivationState)
	}
}


func TestAgentWebSocketReplaysDurableReceiptBeforePolicyReviewGate(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatalf("save node config: %v", err)
	}
	snapshot, err := app.createAgentApplySnapshot(ctx, machineCode, "policy-gated-durable-receipt")
	if err != nil { t.Fatalf("create Apply snapshot: %v", err) }
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, "none", "applied before policy review"); err != nil {
		t.Fatalf("persist Apply ACK: %v", err)
	}
	if err := app.store.SetAgentPolicyReviews(map[string]string{machineCode: "test policy review gate"}); err != nil {
		t.Fatalf("set policy review gate: %v", err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil || terminal == nil || terminal.State != "failed" {
		t.Fatalf("policy review did not durably invalidate pending activation: terminal=%+v err=%v", terminal, err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v err=%v", welcome, err)
	}
	if err := conn.WriteJSON(map[string]any{"type":"config.request","id":snapshot.RequestID,"config_sha256":""}); err != nil {
		t.Fatalf("send reconnect config request: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil { t.Fatalf("read durable receipt replay: %v", err) }
	if response["type"] != "config.failed" || response["id"] != snapshot.RequestID ||
		response["apply_state"] != "failed" || response["rollback_state"] != "not_attempted" {
		t.Fatalf("durable terminal receipt was hidden by policy review gate: %#v", response)
	}
}

func TestAgentWebSocketReconcilesRestartAfterDurableApplyACKBeforeActivation(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "restart-after-ack-request", "mixed-port: 7890\n")
	if err != nil { t.Fatal(err) }
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, "none", "applied before restart"); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v err=%v", welcome, err)
	}
	failureMessage := "Agent restarted before Managed activation; runtime remains Locked"
	if err := conn.WriteJSON(map[string]any{
		"type": "config.request", "id": snapshot.RequestID, "config_sha256": "",
		"failed_apply_receipt_pending": true,
		"failed_apply_generation": snapshot.Generation,
		"failed_apply_request_id": snapshot.RequestID,
		"failed_apply_policy_sha256": snapshot.SHA256,
		"failed_apply_applied_sha256": snapshot.SHA256,
		"failed_apply_rollback_state": "not_attempted",
		"failed_apply_message": failureMessage,
	}); err != nil { t.Fatal(err) }
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil { t.Fatal(err) }
	if ack["type"] != "config.activation_failed.acknowledged" ||
		ack["id"] != snapshot.RequestID || ack["config_generation"] != float64(snapshot.Generation) ||
		ack["sha256"] != snapshot.SHA256 || ack["ok"] != true {
		t.Fatalf("interrupted activation receipt was not durably acknowledged: %#v", ack)
	}

	var activationState, storedMessage string
	if err := app.store.db.QueryRowContext(ctx, `
		SELECT activation_state, activation_failure_message
		FROM agent_apply_transactions WHERE request_id=$1
	`, snapshot.RequestID).Scan(&activationState, &storedMessage); err != nil {
		t.Fatal(err)
	}
	if activationState != "failed" || storedMessage != failureMessage {
		t.Fatalf("Master did not persist the exact activation failure: state=%q message=%q", activationState, storedMessage)
	}
	active, err := app.store.LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if active != nil {
		t.Fatalf("unactivated failed generation must not be advertised as active: %+v", active)
	}
	// Exact receipt replay after a lost response is idempotent, and the terminal
	// generation no longer blocks an explicitly created higher-generation Apply.
	if err := conn.WriteJSON(map[string]any{
		"type": "config.request", "id": snapshot.RequestID, "config_sha256": "",
		"failed_apply_receipt_pending": true,
		"failed_apply_generation": snapshot.Generation,
		"failed_apply_request_id": snapshot.RequestID,
		"failed_apply_policy_sha256": snapshot.SHA256,
		"failed_apply_applied_sha256": snapshot.SHA256,
		"failed_apply_rollback_state": "not_attempted",
		"failed_apply_message": failureMessage,
	}); err != nil { t.Fatal(err) }
	var replay map[string]any
	if err := conn.ReadJSON(&replay); err != nil { t.Fatal(err) }
	if replay["type"] != "config.activation_failed.acknowledged" || replay["ok"] != true {
		t.Fatalf("interrupted activation receipt replay was not idempotent: %#v", replay)
	}
	next, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "higher-generation-after-locked-receipt", "mixed-port: 7891\n")
	if err != nil { t.Fatalf("terminal activation failure blocked a higher generation: %v", err) }
	if next.Generation <= snapshot.Generation {
		t.Fatalf("new Apply generation %d did not advance beyond failed generation %d", next.Generation, snapshot.Generation)
	}

	// A delayed replay of the old generation's failure receipt must remain
	// idempotent without terminalizing or otherwise changing the newer Apply.
	if err := conn.WriteJSON(map[string]any{
		"type": "config.request", "id": snapshot.RequestID, "config_sha256": "",
		"failed_apply_receipt_pending": true,
		"failed_apply_generation": snapshot.Generation,
		"failed_apply_request_id": snapshot.RequestID,
		"failed_apply_policy_sha256": snapshot.SHA256,
		"failed_apply_applied_sha256": snapshot.SHA256,
		"failed_apply_rollback_state": "not_attempted",
		"failed_apply_message": failureMessage,
	}); err != nil { t.Fatalf("replay stale generation failure receipt: %v", err) }
	var staleReplay map[string]any
	if err := conn.ReadJSON(&staleReplay); err != nil { t.Fatal(err) }
	if staleReplay["type"] != "config.activation_failed.acknowledged" ||
		staleReplay["id"] != snapshot.RequestID ||
		staleReplay["config_generation"] != float64(snapshot.Generation) ||
		staleReplay["ok"] != true {
		t.Fatalf("stale generation failure receipt was not acknowledged against its original identity: %#v", staleReplay)
	}
	newer, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, next.RequestID)
	if err != nil { t.Fatal(err) }
	if newer == nil || newer.Generation != next.Generation || newer.State != "pending" ||
		newer.ActivationState == "failed" {
		t.Fatalf("stale generation failure receipt changed newer Apply transaction: %+v", newer)
	}
	oldTerminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if oldTerminal == nil || oldTerminal.Generation != snapshot.Generation ||
		oldTerminal.ActivationState != "failed" || oldTerminal.ActivationFailureMessage != failureMessage {
		t.Fatalf("old generation failure terminal changed after stale replay: %+v", oldTerminal)
	}
}

func TestPrepareAgentApplySnapshotRejectsChangedSavedDraft(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatal(err)
	}
	revision, err := app.store.AgentAuthorizationRevision(ctx, machineCode)
	if err != nil {
		t.Fatal(err)
	}
	oldDraftSHA := digestAgentApplyPayload("mixed-port: 7890\n")
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7891\n"); err != nil {
		t.Fatal(err)
	}
	_, err = app.store.PrepareAgentApplySnapshotWithFence(
		ctx, machineCode, "stale-draft-apply", "mixed-port: 7890\n", revision, oldDraftSHA,
	)
	if err == nil || !strings.Contains(err.Error(), "草稿") {
		t.Fatalf("changed saved draft was accepted: %v", err)
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil || pending != nil {
		t.Fatalf("changed draft created a transaction: pending=%+v err=%v", pending, err)
	}
}

func TestPolicyReviewInvalidatesPendingApplyAndAwaitingActivation(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	pending, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "review-pending-apply", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, "routing input changed"); err != nil {
		t.Fatal(err)
	}
	var state, rollback string
	if err := app.store.db.QueryRow(`
		SELECT apply_state, rollback_state FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2
	`, pending.AgentID, pending.Generation).Scan(&state, &rollback); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || rollback != "not_attempted" {
		t.Fatalf("pending Apply not invalidated by policy review: state=%q rollback=%q", state, rollback)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, ""); err != nil {
		t.Fatal(err)
	}
	acknowledged, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "review-activation-apply", "mixed-port: 7891\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, acknowledged.RequestID, acknowledged.Generation,
		"applied", acknowledged.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, "routing input changed again"); err != nil {
		t.Fatal(err)
	}
	if err := app.store.db.QueryRow(`
		SELECT apply_state FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2
	`, acknowledged.AgentID, acknowledged.Generation).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "failed" {
		t.Fatalf("acknowledged but not activated Apply survived policy review: state=%q", state)
	}
	if err := app.store.ActivateAgentApply(ctx, machineCode, acknowledged.RequestID,
		acknowledged.Generation, acknowledged.SHA256); err == nil {
		t.Fatal("invalidated Apply accepted an Activated receipt")
	}
}

func TestInvalidatedPendingApplyIsReportedBeforeNewGeneration(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatal(err)
	}
	oldSnapshot, err := app.createAgentApplySnapshot(context.Background(), machineCode, "admin-apply-old")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
			conn.Close()
			t.Fatalf("read welcome: %#v err=%v", welcome, err)
		}
		return conn
	}
	request := func(conn *websocket.Conn, requestID string) map[string]any {
		t.Helper()
		if err := conn.WriteJSON(map[string]string{
			"type": "config.request", "id": requestID, "config_sha256": "",
		}); err != nil {
			t.Fatal(err)
		}
		var response map[string]any
		if err := conn.ReadJSON(&response); err != nil {
			t.Fatal(err)
		}
		return response
	}
	first := dial()
	initial := request(first, "bootstrap-request-before-review")
	first.Close()
	if initial["type"] != "config.sync" || initial["id"] != oldSnapshot.RequestID {
		t.Fatalf("first explicit snapshot was not delivered: %#v", initial)
	}

	if err := app.store.SetAgentPolicyReview(machineCode, "routing input changed"); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7891\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, ""); err != nil {
		t.Fatal(err)
	}
	newSnapshot, err := app.createAgentApplySnapshot(context.Background(), machineCode, "admin-apply-new")
	if err != nil {
		t.Fatal(err)
	}
	second := dial()
	oldResult := request(second, oldSnapshot.RequestID)
	second.Close()
	if oldResult["type"] != "config.failed" || oldResult["id"] != oldSnapshot.RequestID ||
		oldResult["config_generation"] != float64(oldSnapshot.Generation) {
		t.Fatalf("invalidated prior generation was not reported before the new Apply: %#v", oldResult)
	}
	third := dial()
	defer third.Close()
	newResult := request(third, "fresh-locked-request")
	if newResult["type"] != "config.sync" || newResult["id"] != newSnapshot.RequestID ||
		newResult["config_generation"] != float64(newSnapshot.Generation) {
		t.Fatalf("new Apply was not delivered after prior generation was terminalized: %#v", newResult)
	}
}

func TestInvalidatedActivationReceiptReturnsTypedTerminalRejection(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "invalidated-activation-receipt", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := app.store.SetAgentPolicyReview(machineCode, "routing policy changed before activation"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v err=%v", welcome, err)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "config.activated", "id": snapshot.RequestID,
		"config_generation": snapshot.Generation, "applied_sha256": snapshot.SHA256,
	}); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatal(err)
	}
	if response["type"] != "config.activated.rejected" || response["id"] != snapshot.RequestID ||
		response["config_generation"] != float64(snapshot.Generation) ||
		response["code"] != "apply_invalidated" || response["ok"] != false {
		t.Fatalf("invalidated activation receipt did not receive a typed terminal response: %#v", response)
	}
}

func TestPrepareAgentApplySnapshotRejectsStaleAuthorizationRevision(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	revision, err := app.store.AgentAuthorizationRevision(ctx, machineCode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.db.Exec("UPDATE agent_identities SET authorization_revision=authorization_revision+1 WHERE machine_code=$1", machineCode); err != nil {
		t.Fatal(err)
	}
	_, err = app.store.PrepareAgentApplySnapshotAtRevision(ctx, machineCode, "stale-revision-apply", "mixed-port: 7890\n", revision)
	if err == nil || !strings.Contains(err.Error(), "授权版本") {
		t.Fatalf("stale authorization revision was accepted: %v", err)
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil || pending != nil {
		t.Fatalf("stale candidate created a transaction: pending=%+v err=%v", pending, err)
	}
}

func TestConcurrentExplicitApplyCreatesOnlyOneGeneration(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatal(err)
	}
	const attempts = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			requestID := fmt.Sprintf("parallel-apply-%d", i)
			_, results[i] = app.createAgentApplySnapshot(context.Background(), machineCode, requestID)
		}(i)
	}
	close(start)
	wg.Wait()
	successes := 0
	for _, err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent Apply created %d successful snapshots, want exactly one; errors=%v", successes, results)
	}
	pending, err := app.store.PendingAgentApplySnapshot(context.Background(), machineCode)
	if err != nil || pending == nil || pending.Generation != 1 {
		t.Fatalf("concurrent Apply must leave exactly one pending generation: pending=%+v err=%v", pending, err)
	}
	var count int
	if err := app.store.db.QueryRow("SELECT COUNT(*) FROM agent_apply_transactions WHERE agent_id=$1::uuid", pending.AgentID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("concurrent Apply created %d transactions, want exactly one", count)
	}
}

func TestActivatedReceiptCanBeRetriedAfterLostResponse(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "activation-retry-request", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
			conn.Close()
			t.Fatalf("read welcome: %#v err=%v", welcome, err)
		}
		return conn
	}
	receipt := map[string]any{
		"type": "config.activated", "id": snapshot.RequestID,
		"config_generation": snapshot.Generation, "applied_sha256": snapshot.SHA256,
	}
	first := dial()
	if err := first.WriteJSON(receipt); err != nil {
		first.Close()
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	committed := false
	for time.Now().Before(deadline) {
		var state string
		if err := app.store.db.QueryRow(`
			SELECT activation_state FROM agent_apply_transactions
			WHERE agent_id=$1::uuid AND generation=$2
		`, snapshot.AgentID, snapshot.Generation).Scan(&state); err == nil && state == "activated" {
			committed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !committed {
		first.Close()
		t.Fatal("Master did not durably commit the first Activated receipt")
	}
	first.Close() // Drop the already-committed response to simulate a disconnect.
	second := dial()
	defer second.Close()
	if err := second.WriteJSON(receipt); err != nil {
		t.Fatal(err)
	}
	var ack map[string]any
	if err := second.ReadJSON(&ack); err != nil {
		t.Fatal(err)
	}
	if ack["type"] != "config.activated.acknowledged" || ack["id"] != snapshot.RequestID ||
		ack["config_generation"] != float64(snapshot.Generation) || ack["ok"] != true {
		t.Fatalf("exact activation retry was not idempotently acknowledged: %#v", ack)
	}
	var state, digest string
	if err := app.store.db.QueryRow(`
		SELECT activation_state, activation_sha256
		FROM agent_apply_transactions WHERE agent_id=$1::uuid AND generation=$2
	`, snapshot.AgentID, snapshot.Generation).Scan(&state, &digest); err != nil {
		t.Fatal(err)
	}
	if state != "activated" || digest != snapshot.SHA256 {
		t.Fatalf("activation receipt was not durably committed: state=%q digest=%q", state, digest)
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
	if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":"blocked-policy-review","config_sha256":""});err!=nil{t.Fatal(err)}
	var response map[string]any;if err:=conn.ReadJSON(&response);err!=nil{t.Fatal(err)}
	message,_:=response["message"].(string)
	if response["type"]!="config.not_approved"||response["code"]!="policy_review_required"||!strings.Contains(message,"待管理员复核"){t.Fatalf("stale policy must be blocked before Apply: %#v",response)}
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
	if err:=conn.WriteJSON(map[string]string{"type":"config.request","id":"bootstrap-no-policy","config_sha256":""});err!=nil{t.Fatal(err)}
	var response map[string]any;if err:=conn.ReadJSON(&response);err!=nil{t.Fatal(err)}
	message,_:=response["message"].(string)
	if response["type"]!="config.not_approved"||response["code"]!="apply_required"||!strings.Contains(message,"Bootstrap Direct"){t.Fatalf("Agent without approved policy must remain Bootstrap Direct: %#v",response)}
	stored,err:=app.store.GetNodeConfig(machineCode);if err!=nil{t.Fatal(err)}
	if stored!=nil{t.Fatalf("WebSocket config request must not auto-create managed YAML: %+v",stored)}
}


// TestPolicyMutationFenceSerializesSharedWritesAndApplySnapshots verifies that
// shared policy writes and explicit Apply cannot cross the review-gate boundary.
func TestPolicyMutationFenceSerializesSharedWritesAndApplySnapshots(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	app.policyMutationMu.Lock()
	unlocked := false
	defer func() {
		if !unlocked {
			app.policyMutationMu.Unlock()
		}
	}()

	writeDone := make(chan struct{})
	go func() {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", strings.NewReader(`{"policy_fence_test_value":"written"}`))
		rec := httptest.NewRecorder()
		app.handleUpdateSettings(rec, req)
		close(writeDone)
	}()
	select {
	case <-writeDone:
		t.Fatal("shared settings mutation passed while the policy fence was held")
	case <-time.After(50 * time.Millisecond):
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := settings["policy_fence_test_value"]; exists {
		t.Fatal("shared settings were persisted before the policy fence was released")
	}

	app.policyMutationMu.Unlock()
	unlocked = true
	select {
	case <-writeDone:
	case <-time.After(5 * time.Second):
		t.Fatal("shared settings mutation did not resume after the policy fence was released")
	}

	snapshotDone := make(chan error, 1)
	unlocked = false
	app.policyMutationMu.Lock()
	go func() {
		_, err := app.createAgentApplySnapshot(context.Background(), machineCode, "policy-fence-apply")
		snapshotDone <- err
	}()
	select {
	case err := <-snapshotDone:
		t.Fatalf("Apply snapshot crossed the policy fence while it was held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	app.policyMutationMu.Unlock()
	unlocked = true
	select {
	case <-snapshotDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Apply snapshot did not resume after the policy fence was released")
	}
}


// TestAgentConfigDeliveryWaitsForPolicyFence prevents a pending snapshot that
// was read before a node-config mutation from being sent after that mutation
// invalidated the snapshot.
func TestAgentConfigDeliveryWaitsForPolicyFence(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := app.createAgentApplySnapshot(context.Background(), machineCode, "fenced-pending-apply")
	if err != nil {
		t.Fatal(err)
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
	_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v err=%v", welcome, err)
	}

	app.policyMutationMu.Lock()
	if err := conn.WriteJSON(map[string]string{"type":"config.request","id":"fenced-config-pull","config_sha256":""}); err != nil {
		app.policyMutationMu.Unlock()
		t.Fatal(err)
	}
	responseCh := make(chan map[string]any, 1)
	errCh := make(chan error, 1)
	go func() {
		var response map[string]any
		if err := conn.ReadJSON(&response); err != nil { errCh <- err; return }
		responseCh <- response
	}()
	select {
	case response := <-responseCh:
		app.policyMutationMu.Unlock()
		t.Fatalf("Agent config delivery crossed the policy mutation fence: %#v", response)
	case err := <-errCh:
		app.policyMutationMu.Unlock()
		t.Fatalf("read config response while policy fence held: %v", err)
	case <-time.After(100*time.Millisecond):
	}

	// Model the node-config replacement while the fence is held. It must
	// terminalize the old snapshot before the blocked delivery can proceed.
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7891\n"); err != nil {
		app.policyMutationMu.Unlock()
		t.Fatal(err)
	}
	app.policyMutationMu.Unlock()
	select {
	case response := <-responseCh:
		if response["type"] != "config.not_approved" || response["code"] != "apply_required" {
			t.Fatalf("invalidated snapshot was delivered after the mutation: %#v", response)
		}
	case err := <-errCh:
		t.Fatalf("read post-mutation config response: %v", err)
	case <-time.After(3*time.Second):
		t.Fatal("Agent config request did not resume after the policy fence was released")
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(context.Background(), machineCode, snapshot.RequestID)
	if err != nil || terminal == nil || terminal.State != "failed" {
		t.Fatalf("old Apply snapshot was not terminalized: snapshot=%+v err=%v", terminal, err)
	}
}


func TestAgentWebSocketReconcilesRestartBeforeDurableApplyACK(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "restart-before-ack-request", "mixed-port: 7890\\n")
	if err != nil { t.Fatal(err) }

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v err=%v", welcome, err)
	}

	failureMessage := "Agent restarted before Apply ACK; runtime remains Locked"
	sendInterruptedReceipt := func() map[string]any {
		t.Helper()
		if err := conn.WriteJSON(map[string]any{
			"type": "config.request", "id": snapshot.RequestID, "config_sha256": "",
			"failed_apply_receipt_pending": true,
			"failed_apply_generation": snapshot.Generation,
			"failed_apply_request_id": snapshot.RequestID,
			"failed_apply_policy_sha256": snapshot.SHA256,
			"failed_apply_applied_sha256": "",
			"failed_apply_rollback_state": "not_attempted",
			"failed_apply_message": failureMessage,
		}); err != nil { t.Fatal(err) }
		var response map[string]any
		if err := conn.ReadJSON(&response); err != nil { t.Fatal(err) }
		return response
	}

	first := sendInterruptedReceipt()
	if first["type"] != "config.failed" || first["id"] != snapshot.RequestID ||
		first["config_generation"] != float64(snapshot.Generation) ||
		first["apply_state"] != "failed" || first["rollback_state"] != "not_attempted" ||
		first["message"] != failureMessage {
		t.Fatalf("pre-ACK interrupted Apply receipt was not durably reconciled: %#v", first)
	}

	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if terminal == nil || terminal.State != "failed" || terminal.ActivationState != "failed" ||
		terminal.RollbackState != "not_attempted" || terminal.Message != failureMessage ||
		terminal.AppliedSHA256 != "" {
		t.Fatalf("Master did not persist the exact pre-ACK failure terminal state: %+v", terminal)
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if pending != nil { t.Fatalf("failed pre-ACK generation remains pending: %+v", pending) }

	replayed := sendInterruptedReceipt()
	if replayed["type"] != "config.failed" || replayed["id"] != snapshot.RequestID ||
		replayed["config_generation"] != float64(snapshot.Generation) ||
		replayed["apply_state"] != "failed" || replayed["rollback_state"] != "not_attempted" ||
		replayed["message"] != failureMessage {
		t.Fatalf("lost-response replay changed the durable pre-ACK failure receipt: %#v", replayed)
	}
}


func TestPendingAgentApplyGenerationMustNotRegressLifecycle(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	pending := &AgentApplySnapshot{Generation: 7}

	status := func(mode string, generation uint64, applied uint64, acknowledged uint64, activated uint64) string {
		return fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":%q,"agent_lifecycle_generation":%d,"agent_lifecycle_applied_generation":%d,"agent_lifecycle_acknowledged_generation":%d,"agent_lifecycle_activated_generation":%d,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false,"runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`,
			mode, generation, applied, acknowledged, activated, time.Now().Unix())
	}
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + machineCode: status("managed", 7, 7, 7, 7),
	}); err != nil {
		t.Fatalf("persist Agent lifecycle status: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err == nil {
		t.Fatal("Master pending generation equal to Agent activated generation was allowed")
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + machineCode: status("managed", 6, 6, 6, 6),
	}); err != nil {
		t.Fatalf("persist older Agent lifecycle status: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err != nil {
		t.Fatalf("newer pending generation should be deliverable: %v", err)
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + machineCode: status("managed", 6, 6, 5, 5),
	}); err != nil {
		t.Fatalf("persist inconsistent Managed lifecycle status: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err == nil {
		t.Fatal("Master pending generation was allowed despite an incompletely activated Managed lifecycle")
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + machineCode: status("managed_pending", 7, 6, 6, 6),
	}); err != nil {
		t.Fatalf("persist pending Agent lifecycle status: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err != nil {
		t.Fatalf("exact pending generation should be resumable: %v", err)
	}

	// A matching lifecycle payload is not sufficient when its authenticated
	// heartbeat is stale: pending redelivery must use the same freshness fence
	// as creation of a new explicit Apply snapshot.
	if err := app.store.UpdateSettings(map[string]string{
		"agent_lastseen_" + machineCode: strconv.FormatInt(time.Now().Add(-91*time.Second).Unix(), 10),
	}); err != nil {
		t.Fatalf("persist stale Agent heartbeat: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err == nil {
		t.Fatal("pending Apply was allowed with an expired Agent heartbeat")
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_lastseen_" + machineCode: strconv.FormatInt(time.Now().Add(31*time.Second).Unix(), 10),
	}); err != nil {
		t.Fatalf("persist future Agent heartbeat: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err == nil {
		t.Fatal("pending Apply was allowed with an implausibly future Agent heartbeat")
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_lastseen_" + machineCode: "",
	}); err != nil {
		t.Fatalf("clear Agent heartbeat timestamp: %v", err)
	}
	if err := app.validatePendingAgentApplyGeneration(context.Background(), machineCode, pending); err == nil {
		t.Fatal("pending Apply was allowed without an authenticated heartbeat timestamp")
	}
}
