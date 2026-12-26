package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The Master may commit Activated before its WebSocket response reaches the
// Agent. Replaying the exact receipt on a new authenticated session must be
// idempotently acknowledged, without creating or changing another generation.
func TestAgentWebSocketReplaysActivatedReceiptAfterLostResponse(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "activated-lost-response", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"applied", snapshot.SHA256, "none", "runtime applied"); err != nil {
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
			t.Fatalf("dial authenticated WebSocket: %v", err)
		}
		if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
			conn.Close()
			t.Fatalf("read welcome: %#v err=%v", welcome, err)
		}
		return conn
	}
	receipt := map[string]any{
		"type": "config.activated",
		"id": snapshot.RequestID,
		"config_generation": snapshot.Generation,
		"applied_sha256": snapshot.SHA256,
	}
	waitForActivation := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			var state string
			err := app.store.db.QueryRowContext(ctx,
				"SELECT activation_state FROM agent_apply_transactions WHERE request_id=$1",
				snapshot.RequestID).Scan(&state)
			if err == nil && state == "activated" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("Master did not durably commit Activated before simulated response loss")
	}

	first := dial()
	if err := first.WriteJSON(receipt); err != nil {
		first.Close()
		t.Fatal(err)
	}
	// Wait until the database commit has happened, then drop the connection
	// without reading config.activated.acknowledged.
	waitForActivation()
	first.Close()

	reconnected := dial()
	defer reconnected.Close()
	if err := reconnected.WriteJSON(receipt); err != nil {
		t.Fatal(err)
	}
	var ack map[string]any
	if err := reconnected.ReadJSON(&ack); err != nil {
		t.Fatalf("read replayed Activated acknowledgement: %v", err)
	}
	if ack["type"] != "config.activated.acknowledged" ||
		ack["id"] != snapshot.RequestID ||
		ack["config_generation"] != float64(snapshot.Generation) ||
		ack["ok"] != true {
		t.Fatalf("exact duplicate Activated receipt was not acknowledged: %#v", ack)
	}

	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if terminal == nil || terminal.State != "acknowledged" || terminal.ActivationState != "activated" {
		t.Fatalf("replayed Activated receipt changed the durable terminal transaction: %+v", terminal)
	}
}
