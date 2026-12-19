package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The wire-level clear response must not produce a clear ACK unless the
// Agent has a durable, activated Apply matching the authorization tuple.
func TestProcessAgentAuthorizationRevocationV2ClearRejectsMissingActivatedApply(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	machineCode, err := getMachineID()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token", MachineCode: machineCode}
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(108)
	defer agentBindingGeneration.Store(previous)

	serverSawACK := make(chan bool, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade WebSocket: %v", err)
			return
		}
		defer conn.Close()
		var poll struct {
			Type string `json:"type"`
			ProtocolVersion int `json:"protocol_version"`
			ID string `json:"id"`
		}
		if err := conn.ReadJSON(&poll); err != nil {
			t.Errorf("read revocation poll: %v", err)
			return
		}
		if poll.Type != "authorization_revocation.poll" || poll.ProtocolVersion != 2 || poll.ID == "" {
			t.Errorf("unexpected poll: %+v", poll)
			return
		}
		response := map[string]any{
			"type": "authorization_revocation.clear",
			"protocol_version": 2,
			"id": poll.ID,
			"agent_id": "123e4567-e89b-42d3-a456-426614174100",
			"machine_code": machineCode,
			"clear_authorization_id": "123e4567-e89b-42d3-a456-426614174010",
			"supersedes_event_id": "123e4567-e89b-42d3-a456-426614174001",
			"supersedes_revoke_epoch": 2,
			"supersedes_authorization_revision": 7,
			"current_authorization_revision": 8,
			"grant_set_sha256": strings.Repeat("a", 64),
			"apply_transaction_id": "123e4567-e89b-42d3-a456-426614174011",
			"apply_request_id": "apply-request-3",
			"apply_generation": 3,
			"issued_at": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano),
			"expires_at": time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano),
		}
		if err := conn.WriteJSON(response); err != nil {
			t.Errorf("write clear response: %v", err)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var message map[string]any
		if err := conn.ReadJSON(&message); err == nil {
			serverSawACK <- message["type"] == "authorization_revocation.clear.ack"
			return
		}
		serverSawACK <- false
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	err = processAgentAuthorizationRevocationV2(conn, &cfg, 108)
	_ = conn.Close()
	if err == nil {
		t.Fatal("clear response without an activated Apply was accepted")
	}
	select {
	case ack := <-serverSawACK:
		if ack {
			t.Fatal("Agent sent clear ACK without a durable activated Apply")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("WebSocket server did not finish checking clear ACK")
	}
}
