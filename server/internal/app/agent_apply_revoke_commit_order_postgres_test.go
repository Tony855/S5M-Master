package app

import (
	"context"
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
}
