package app

import (
	"context"
	"fmt"
	"testing"
)

// Apply and revocation serialize through the durable Agent identity and
// authorization revision. A previously acknowledged Apply must not create a
// Fence-clear authorization after a later committed revoke; an Apply started
// after revoke must be rejected before a snapshot is persisted.
func TestPostgresAgentApplyAndRevokeCommitOrdersFailClosed(t *testing.T) {
	t.Run("apply-acknowledged-before-revoke", func(t *testing.T) {
		store := openIsolatedRevocationTestStore(t)
		ctx := context.Background()
		const machine = "apply-before-revoke-agent"
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "dedicated-token"}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, machine); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machine); err != nil {
			t.Fatal(err)
		}
		proxy := &Proxy{Name: "apply-before-revoke-proxy", Type: "socks5", Server: "127.0.0.1", Port: 21080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatal(err)
		}
		if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machine}); err != nil {
			t.Fatal(err)
		}

		const requestID = "apply-before-revoke-request"
		const policy = "mixed-port: 7890\n"
		snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, requestID, policy)
		if err != nil {
			t.Fatalf("prepare Apply before revoke: %v", err)
		}
		if err := store.AckAgentApply(ctx, machine, requestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
			t.Fatalf("persist Apply ACK before revoke: %v", err)
		}
		if err := store.DeleteAgentBinding(machine); err != nil {
			t.Fatalf("commit revoke after Apply ACK: %v", err)
		}

		if err := store.ActivateAgentApply(ctx, machine, requestID, snapshot.Generation, snapshot.SHA256); err == nil {
			t.Fatal("stale acknowledged Apply activated after committed revoke")
		}
		var clearCount int
		if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_clear_outbox").Scan(&clearCount); err != nil {
			t.Fatal(err)
		}
		if clearCount != 0 {
			t.Fatalf("stale Apply created %d Fence-clear authorizations after revoke, want 0", clearCount)
		}
		var revokeCount int
		if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox").Scan(&revokeCount); err != nil {
			t.Fatal(err)
		}
		if revokeCount != 1 {
			t.Fatalf("durable revoke outbox count = %d, want 1", revokeCount)
		}
	})

	t.Run("revoke-committed-before-apply", func(t *testing.T) {
		store := openIsolatedRevocationTestStore(t)
		ctx := context.Background()
		const machine = "revoke-before-apply-agent"
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "dedicated-token"}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, machine); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machine); err != nil {
			t.Fatal(err)
		}
		if err := store.DeleteAgentBinding(machine); err != nil {
			t.Fatalf("commit revoke before Apply: %v", err)
		}

		if _, err := store.PrepareAgentApplySnapshot(ctx, machine, "apply-after-revoke-request", "mixed-port: 7890\n"); err == nil {
			t.Fatal("Apply snapshot was created after committed credential revocation")
		}
		var applyCount int
		if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_apply_transactions").Scan(&applyCount); err != nil {
			t.Fatal(err)
		}
		if applyCount != 0 {
			t.Fatalf("post-revoke Apply persisted %d transactions, want 0", applyCount)
		}
		var revokeCount int
		if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox").Scan(&revokeCount); err != nil {
			t.Fatal(err)
		}
		if revokeCount != 1 {
			t.Fatalf("durable revoke outbox count = %d, want 1", revokeCount)
		}
	})

	t.Run("simultaneous-activation-and-proxy-revocation", func(t *testing.T) {
		store := openIsolatedRevocationTestStore(t)
		ctx := context.Background()
		const machine = "simultaneous-apply-revoke-agent"
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "dedicated-token"}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, machine); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.ExecContext(ctx, "UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machine); err != nil {
			t.Fatal(err)
		}
		proxy := &Proxy{Name: "simultaneous-apply-revoke-proxy", Type: "socks5", Server: "127.0.0.1", Port: 21082, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatal(err)
		}
		if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machine}); err != nil {
			t.Fatal(err)
		}
		// Seed a prior acknowledged revoke that this Apply is allowed to clear.
		// The concurrent proxy revocation below creates a newer pending event.
		var agentID string
		if err := store.db.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=?", machine).Scan(&agentID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.ExecContext(ctx, "UPDATE agent_identities SET authorization_revision=3 WHERE agent_id=?::uuid", agentID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.ExecContext(ctx, "INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch) VALUES(?::uuid,1)", agentID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.db.ExecContext(ctx, `
			INSERT INTO agent_authorization_revocation_outbox(
				agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
				revoked_proxy_ids,delivery_state,acknowledged_at
			) VALUES(?::uuid,?,'authorization_revoked',1,2,?::jsonb,'acknowledged',CURRENT_TIMESTAMP)
		`, agentID, machine, fmt.Sprintf("[%d]", proxy.ID)); err != nil {
			t.Fatal(err)
		}
		snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "simultaneous-apply-revoke-request", "mixed-port: 7890\n")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		activateDone := make(chan error, 1)
		revokeDone := make(chan error, 1)
		go func() {
			<-start
			activateDone <- store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256)
		}()
		go func() {
			<-start
			revokeDone <- store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{})
		}()
		close(start)
		activateErr := <-activateDone
		if err := <-revokeDone; err != nil {
			t.Fatalf("concurrent proxy revocation failed: %v", err)
		}

		var applyState, activationState string
		if err := store.db.QueryRowContext(ctx, `
			SELECT apply_state,activation_state FROM agent_apply_transactions
			WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=?)
			  AND generation=?
		`, machine, snapshot.Generation).Scan(&applyState, &activationState); err != nil {
			t.Fatal(err)
		}
		var revokeCount, pendingRevokeCount, clearCount, pendingClearCount int
		if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE machine_code=?", machine).Scan(&revokeCount); err != nil {
			t.Fatal(err)
		}
		if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE machine_code=? AND delivery_state<>'acknowledged'", machine).Scan(&pendingRevokeCount); err != nil {
			t.Fatal(err)
		}
		if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_authorization_revocation_clear_outbox WHERE machine_code=?", machine).Scan(&clearCount); err != nil {
			t.Fatal(err)
		}
		if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_authorization_revocation_clear_outbox WHERE machine_code=? AND delivery_state='pending'", machine).Scan(&pendingClearCount); err != nil {
			t.Fatal(err)
		}
		if revokeCount != 2 || pendingRevokeCount != 1 {
			t.Fatalf("durable revocation state: total=%d pending=%d, want 2 events (one prior acknowledged, one new pending)", revokeCount, pendingRevokeCount)
		}
		if activateErr == nil {
			if applyState != "acknowledged" || activationState != "activated" {
				t.Fatalf("activation won but durable Apply state is %q/%q", applyState, activationState)
			}
			if clearCount != 1 || pendingClearCount != 1 {
				t.Fatalf("activation won but its superseded clear ticket was not preserved pending: total=%d pending=%d", clearCount, pendingClearCount)
			}
		} else {
			if applyState != "failed" || activationState == "activated" {
				t.Fatalf("revocation won but Apply was not fenced: state=%q activation=%q (activation error: %v)", applyState, activationState, activateErr)
			}
			if clearCount != 0 {
				t.Fatalf("revocation won but stale activation created %d clear tickets", clearCount)
			}
		}
	})
}
