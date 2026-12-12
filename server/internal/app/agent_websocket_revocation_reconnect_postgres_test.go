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

// Reconnect after a lost revocation ACK must redeliver the same durable event
// tuple with a replacement lease; the old lease must no longer be usable.
func TestPostgresAgentWebSocketRevocationReconnectReplaysSameEvent(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "websocket-reconnect-revocation-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "runtime-test-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil { t.Fatal(err) }
	var eventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox
			(agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
		VALUES(?::uuid,?,'authorization_revoked',5,12,'[31,47]'::jsonb)
		RETURNING event_id::text
	`, agentID, machine).Scan(&eventID); err != nil { t.Fatal(err) }

	app := &App{store: store}
	deliver := func(pollID string) map[string]any {
		t.Helper()
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil { t.Errorf("upgrade WebSocket: %v", err); return }
			defer conn.Close()
			if err := app.sendAgentWSAuthorizationRevocation(conn, machine, pollID); err != nil {
				t.Errorf("send revocation on %s: %v", pollID, err)
			}
		}))
		defer server.Close()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
		if err != nil { t.Fatal(err) }
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(5*time.Second))
		var response map[string]any
		if err := conn.ReadJSON(&response); err != nil { t.Fatal(err) }
		return response
	}

	first := deliver("poll-before-disconnect")
	if first["type"] != "authorization_revoked" || first["event_id"] != eventID ||
		first["agent_id"] != agentID || first["machine_code"] != machine || first["revoke_epoch"] != float64(5) ||
		first["authorization_revision"] != float64(12) || first["lease_token"] == "" {
		t.Fatalf("unexpected first delivery: %#v", first)
	}
	firstLease := first["lease_token"].(string)

	// Simulate lease expiry after the Agent disconnected before sending ACK.
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_outbox
		SET lease_expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second',
		    next_attempt_at=CURRENT_TIMESTAMP-INTERVAL '1 second'
		WHERE event_id=?::uuid AND lease_token=?::uuid
	`, eventID, firstLease); err != nil { t.Fatal(err) }

	second := deliver("poll-after-reconnect")
	if second["type"] != "authorization_revoked" || second["event_id"] != eventID ||
		second["agent_id"] != agentID || second["machine_code"] != machine ||
		second["revoke_epoch"] != float64(5) || second["authorization_revision"] != float64(12) {
		t.Fatalf("reconnect changed the durable event tuple: %#v", second)
	}
	secondLease, ok := second["lease_token"].(string)
	if !ok || secondLease == "" || secondLease == firstLease {
		t.Fatalf("reconnect did not receive a replacement lease token: first=%v second=%v", firstLease, second["lease_token"])
	}
}
