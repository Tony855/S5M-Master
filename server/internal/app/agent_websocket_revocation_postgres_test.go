package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
)

func TestPostgresAgentWebSocketRevocationPollAndAck(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machineCode = "ws-revoke-agent"
	const secret = "ws-revoke-agent-secret"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: secret}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil {
		t.Fatalf("ensure Agent identity: %v", err)
	}
	proxy := &Proxy{Name: "ws-revoke-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 19081, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil {
		t.Fatalf("grant proxy: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, nil); err != nil {
		t.Fatalf("revoke proxy grant: %v", err)
	}

	app := &App{store: store, jwtKey: []byte("test-revocation-ws-key")}
	sum := sha256.Sum256([]byte(secret))
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": machineCode, "role": "agent", "ver": hex.EncodeToString(sum[:]),
	}).SignedString(app.jwtKey)
	if err != nil {
		t.Fatalf("sign Agent token: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial Agent WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: payload=%v err=%v", welcome, err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "authorization_revocation.poll", "id": "poll-1"}); err != nil {
		t.Fatalf("send revocation poll: %v", err)
	}
	var event map[string]any
	if err := conn.ReadJSON(&event); err != nil {
		t.Fatalf("read revocation event: %v", err)
	}
	if event["type"] != "authorization_revoked" || event["id"] != "poll-1" ||
		event["machine_code"] != machineCode {
		t.Fatalf("unexpected revocation event: %#v", event)
	}
	eventID, _ := event["event_id"].(string)
	agentID, _ := event["agent_id"].(string)
	leaseToken, _ := event["revocation_lease_token"].(string)
	epoch, _ := event["revoke_epoch"].(float64)
	revision, _ := event["authorization_revision"].(float64)
	proof := sha256.Sum256([]byte("integration-test-isolation-proof"))
	if eventID == "" || agentID == "" || leaseToken == "" || epoch < 1 || revision < 1 {
		t.Fatalf("revocation event omitted required identity/lease fields: %#v", event)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "authorization_revocation.ack", "id": "ack-1",
		"revocation_lease_token": leaseToken, "revocation_event_id": eventID,
		"revocation_agent_id": agentID, "revoke_epoch": int64(epoch),
		"authorization_revision": int64(revision), "isolated": true,
		"isolation_sha256": hex.EncodeToString(proof[:]),
	}); err != nil {
		t.Fatalf("send revocation ACK: %v", err)
	}
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read revocation ACK confirmation: %v", err)
	}
	if ack["type"] != "authorization_revocation.acknowledged" || ack["id"] != "ack-1" ||
		ack["event_id"] != eventID || ack["ok"] != true {
		t.Fatalf("unexpected revocation ACK confirmation: %#v", ack)
	}
	var state string
	var ackPayload string
	if err := store.db.QueryRowContext(ctx,
		"SELECT delivery_state, ack_payload::text FROM agent_authorization_revocation_outbox WHERE event_id=?::uuid",
		eventID).Scan(&state, &ackPayload); err != nil {
		t.Fatalf("read persisted ACK: %v", err)
	}
	if state != "acknowledged" || ackPayload == "" {
		t.Fatalf("outbox state=%q ack_payload=%q; expected durable acknowledgement", state, ackPayload)
	}
	if err := conn.WriteJSON(map[string]any{"type": "authorization_revocation.poll", "id": "poll-2"}); err != nil {
		t.Fatalf("send second revocation poll: %v", err)
	}
	var empty map[string]any
	if err := conn.ReadJSON(&empty); err != nil {
		t.Fatalf("read empty revocation poll response: %v", err)
	}
	if empty["type"] != "authorization_revocation.none" || empty["id"] != "poll-2" {
		t.Fatalf("acknowledged event was redelivered or empty poll was malformed: %#v", empty)
	}
}

func TestPostgresProxyGrantReductionCreatesRevocationOutbox(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machineCode = "update-revoke-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "update-revoke-secret"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil {
		t.Fatalf("ensure Agent identity: %v", err)
	}
	proxy := &Proxy{Name: "update-revoke-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 19082, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxyWithAgentBindings(proxy, []string{machineCode}); err != nil {
		t.Fatalf("create proxy with initial grant: %v", err)
	}
	emptyGrants := []string{}
	if err := store.UpdateProxyWithOptionalAgentBindings(proxy, &emptyGrants); err != nil {
		t.Fatalf("remove proxy grant: %v", err)
	}

	var eventID, eventType, revokedIDs string
	var epoch, revision int64
	if err := store.db.QueryRowContext(ctx, `
		SELECT event_id::text,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids::text
		  FROM agent_authorization_revocation_outbox
		 WHERE machine_code=? AND event_type='authorization_revoked'
		 ORDER BY created_at DESC LIMIT 1
	`, machineCode).Scan(&eventID, &eventType, &epoch, &revision, &revokedIDs); err != nil {
		t.Fatalf("read grant-reduction outbox event: %v", err)
	}
	if eventID == "" || eventType != "authorization_revoked" || epoch < 1 || revision < 1 {
		t.Fatalf("invalid grant-reduction event: id=%q type=%q epoch=%d revision=%d", eventID, eventType, epoch, revision)
	}
	if revokedIDs != fmt.Sprintf("[%d]", proxy.ID) {
		t.Fatalf("revoked proxy snapshot = %s, want [%d]", revokedIDs, proxy.ID)
	}
}
