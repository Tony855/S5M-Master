package app

import (
	"context"
	"testing"
	"time"
)

func TestPostgresStaleRevocationClearAckRejectedAfterNewerRevoke(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machine = "stale-clear-after-revoke-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "stale-clear-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_identities
		SET registered_at=CURRENT_TIMESTAMP, authorization_revision=3
		WHERE agent_id=?::uuid
	`, agentID); err != nil {
		t.Fatal(err)
	}

	proxy := &Proxy{
		Name: "stale-clear-after-revoke-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 25081, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machine}); err != nil {
		t.Fatal(err)
	}

	var firstRevokeEventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
			revoked_proxy_ids,delivery_state,acknowledged_at
		) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
		RETURNING event_id::text
	`, agentID, machine).Scan(&firstRevokeEventID); err != nil {
		t.Fatal(err)
	}

	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "stale-clear-apply", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
		t.Fatal(err)
	}
	clearAuth, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine)
	if err != nil || clearAuth == nil {
		t.Fatalf("expected pending clear authorization, auth=%+v err=%v", clearAuth, err)
	}
	if clearAuth.SupersedesEventID != firstRevokeEventID {
		t.Fatalf("clear authorization supersedes unexpected event: %+v", clearAuth)
	}
	// Keep the epoch allocator in sync with the manually seeded durable event.
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
		VALUES(?::uuid,1)
	`, agentID); err != nil {
		t.Fatal(err)
	}

	// A second proxy revocation commits after the old clear ticket was issued.
	// The old ticket must no longer be able to clear the newer durable Fence.
	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{}); err != nil {
		t.Fatalf("commit newer proxy revocation: %v", err)
	}

	oldAck := AgentAuthorizationRevocationClearAck{
		ProtocolVersion: 2,
		ClearAuthorizationID: clearAuth.ClearAuthorizationID,
		AgentID: agentID,
		MachineCode: machine,
		SupersedesEventID: clearAuth.SupersedesEventID,
		SupersedesRevokeEpoch: clearAuth.SupersedesRevokeEpoch,
		SupersedesAuthorizationRevision: clearAuth.SupersedesAuthorizationRevision,
		CurrentAuthorizationRevision: clearAuth.CurrentAuthorizationRevision,
		ApplyTransactionID: clearAuth.ApplyTransactionID,
		ApplyRequestID: clearAuth.ApplyRequestID,
		ApplyGeneration: clearAuth.ApplyGeneration,
	}
	if err := store.AcknowledgeAgentAuthorizationRevocationClear(ctx, oldAck); err == nil {
		t.Fatal("stale clear ACK was accepted after a newer proxy revocation committed")
	}

	var clearState string
	if err := store.db.QueryRowContext(ctx, `
		SELECT delivery_state FROM agent_authorization_revocation_clear_outbox
		WHERE clear_authorization_id=?::uuid
	`, clearAuth.ClearAuthorizationID).Scan(&clearState); err != nil {
		t.Fatal(err)
	}
	if clearState != "pending" {
		t.Fatalf("stale clear ACK changed ticket state to %q, want pending", clearState)
	}
	var pendingRevocations int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM agent_authorization_revocation_outbox
		WHERE agent_id=?::uuid AND delivery_state<>'acknowledged'
	`, agentID).Scan(&pendingRevocations); err != nil {
		t.Fatal(err)
	}
	if pendingRevocations != 1 {
		t.Fatalf("newer durable revocation count = %d, want 1", pendingRevocations)
	}
}
