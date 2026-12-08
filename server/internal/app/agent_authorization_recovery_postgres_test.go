package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPostgresRecoveryHTTPDeliversRevocationAfterOperationalCredentialDeletion(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machineCode = "pg-recovery-http-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "recovery-http-operational-secret"}); err != nil {
		t.Fatalf("seed operational credential: %v", err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil { t.Fatalf("ensure Agent identity: %v", err) }
	ticket, err := store.IssueAgentAuthorizationRecoveryTicket(ctx, machineCode)
	if err != nil { t.Fatalf("issue recovery ticket: %v", err) }
	proxy := &Proxy{Name: "pg-recovery-http-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 19083, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(proxy); err != nil { t.Fatalf("create proxy: %v", err) }
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil {
		t.Fatalf("grant proxy: %v", err)
	}
	if err := store.DeleteAgentBinding(machineCode); err != nil { t.Fatalf("delete operational binding: %v", err) }

	app := &App{store: store}
	poll := httptest.NewRequest(http.MethodPost, "/api/v1/agent/recovery/poll", nil)
	poll.Header.Set("Authorization", "Bearer "+ticket)
	pollResponse := httptest.NewRecorder()
	app.handleAgentRecoveryPoll(pollResponse, poll)
	if pollResponse.Code != http.StatusOK {
		t.Fatalf("recovery poll returned HTTP %d: %s", pollResponse.Code, pollResponse.Body.String())
	}
	var envelope struct {
		Event *struct {
			EventID string `json:"event_id"`
			AgentID string `json:"agent_id"`
			MachineCode string `json:"machine_code"`
			RevokeEpoch int64 `json:"revoke_epoch"`
			AuthorizationRevision int64 `json:"authorization_revision"`
			RevokedProxyIDs []int64 `json:"revoked_proxy_ids"`
			LeaseToken string `json:"revocation_lease_token"`
		} `json:"event"`
	}
	if err := json.Unmarshal(pollResponse.Body.Bytes(), &envelope); err != nil { t.Fatalf("decode recovery event: %v", err) }
	if envelope.Event == nil || envelope.Event.AgentID != agentID || envelope.Event.MachineCode != machineCode ||
		envelope.Event.RevokeEpoch < 1 || envelope.Event.AuthorizationRevision < 1 ||
		len(envelope.Event.RevokedProxyIDs) != 1 || envelope.Event.RevokedProxyIDs[0] != proxy.ID ||
		envelope.Event.LeaseToken == "" {
		t.Fatalf("recovery event identity/payload invalid: %+v", envelope.Event)
	}

	proof := sha256.Sum256([]byte("durable fence written; data plane stopped"))
	receipt := AgentAuthorizationRevocationReceipt{
		EventID: envelope.Event.EventID, AgentID: agentID, MachineCode: machineCode,
		RevokeEpoch: envelope.Event.RevokeEpoch, AuthorizationRevision: envelope.Event.AuthorizationRevision,
		Isolated: true, IsolationSHA256: hex.EncodeToString(proof[:]),
	}
	ackBody, err := json.Marshal(map[string]any{"lease_token": envelope.Event.LeaseToken, "receipt": receipt})
	if err != nil { t.Fatal(err) }
	ack := httptest.NewRequest(http.MethodPost, "/api/v1/agent/recovery/ack", strings.NewReader(string(ackBody)))
	ack.Header.Set("Authorization", "Bearer "+ticket)
	ack.Header.Set("Content-Type", "application/json")
	ackResponse := httptest.NewRecorder()
	app.handleAgentRecoveryAck(ackResponse, ack)
	if ackResponse.Code != http.StatusOK || !strings.Contains(ackResponse.Body.String(), `"ok":true`) {
		t.Fatalf("recovery ACK returned HTTP %d: %s", ackResponse.Code, ackResponse.Body.String())
	}
	var state string
	if err := store.db.QueryRow("SELECT delivery_state FROM agent_authorization_revocation_outbox WHERE event_id=?::uuid", receipt.EventID).Scan(&state); err != nil {
		t.Fatalf("read outbox ACK state: %v", err)
	}
	if state != "acknowledged" { t.Fatalf("outbox state=%q, want acknowledged", state) }

	// A recovery bearer cannot ACK a different Agent's identity, even if the
	// caller supplies a structurally valid receipt and a real event identifier.
	wrong := receipt
	wrong.MachineCode = "some-other-agent"
	wrongBody, _ := json.Marshal(map[string]any{"lease_token": envelope.Event.LeaseToken, "receipt": wrong})
	wrongReq := httptest.NewRequest(http.MethodPost, "/api/v1/agent/recovery/ack", strings.NewReader(string(wrongBody)))
	wrongReq.Header.Set("Authorization", "Bearer "+ticket)
	wrongResponse := httptest.NewRecorder()
	app.handleAgentRecoveryAck(wrongResponse, wrongReq)
	if wrongResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-Agent recovery ACK returned HTTP %d, want 403: %s", wrongResponse.Code, wrongResponse.Body.String())
	}
}


func TestPostgresRecoveryTicketRotationWaitsForAuthenticatedRecoveryOperation(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const machineCode = "pg-recovery-ticket-rotation-race"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "rotation-race-operational-secret"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("ensure Agent identity: %v", err) }
	first, err := store.IssueAgentAuthorizationRecoveryTicket(ctx, machineCode)
	if err != nil { t.Fatalf("issue first ticket: %v", err) }

	tx, err := store.db.BeginTxx(ctx, nil)
	if err != nil { t.Fatalf("begin ticket validation transaction: %v", err) }
	if _, gotCode, err := lookupAgentRecoveryTicketTx(ctx, tx, first); err != nil || gotCode != machineCode {
		_ = tx.Rollback()
		t.Fatalf("lock active recovery ticket = %q, %v", gotCode, err)
	}
	rotated := make(chan error, 1)
	go func() {
		_, issueErr := store.IssueAgentAuthorizationRecoveryTicket(ctx, machineCode)
		rotated <- issueErr
	}()
	select {
	case err := <-rotated:
		_ = tx.Rollback()
		t.Fatalf("ticket rotation bypassed the active recovery transaction lock: %v", err)
	case <-time.After(150 * time.Millisecond):
		// Expected: rotation waits while the recovery operation holds FOR SHARE.
	}
	if err := tx.Commit(); err != nil { t.Fatalf("commit ticket validation transaction: %v", err) }
	select {
	case err := <-rotated:
		if err != nil { t.Fatalf("rotate ticket after recovery transaction commits: %v", err) }
	case <-time.After(5 * time.Second):
		t.Fatal("ticket rotation did not resume after recovery transaction released its lock")
	}
	if _, _, err := store.lookupAgentRecoveryTicket(ctx, first); !errors.Is(err, errAgentRecoveryTicketInvalid) {
		t.Fatalf("superseded ticket lookup error = %v, want invalid ticket", err)
	}
}
