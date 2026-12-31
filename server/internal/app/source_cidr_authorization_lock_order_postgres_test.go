package app

import (
	"context"
	"testing"
	"time"
)

// Source allocation and proxy authorization replacement must acquire shared
// rows in proxy -> Agent identity order. This test queues revocation behind an
// externally held identity row, then starts allocation while revocation owns
// the proxy row. Allocation must wait on the proxy row (not take the identity
// row first), allowing revocation to commit and allocation to fail closed.
func TestPostgresSourceCIDRAllocationAndProxyRevocationUseSameLockOrder(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machine = "source-routing-lock-order-agent"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machine: "source-routing-lock-order-token",
	}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatalf("create Agent identity: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=$1::uuid", agentID); err != nil {
		t.Fatalf("complete Agent registration: %v", err)
	}

	proxy := &Proxy{
		Name: "source-routing-lock-order-proxy", Type: "socks5",
		Server: "127.0.0.1", Port: 25319, SourceCIDR: "0.0.0.0/0",
		Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machine}); err != nil {
		t.Fatalf("grant proxy to Agent: %v", err)
	}
	pool, err := store.CreateAgentSourceCIDRPoolContext(ctx, machine, "LAN", "10.22.0.0/24")
	if err != nil {
		t.Fatalf("create source CIDR pool: %v", err)
	}
	view, err := store.GetAgentSourceRoutingContext(ctx, machine)
	if err != nil {
		t.Fatalf("read source routing revision: %v", err)
	}

	identityLockTx, err := store.db.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatalf("begin identity lock transaction: %v", err)
	}
	var lockedAgentID string
	if err := identityLockTx.QueryRowContext(ctx,
		"SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE", machine,
	).Scan(&lockedAgentID); err != nil {
		_ = identityLockTx.Rollback()
		t.Fatalf("lock Agent identity: %v", err)
	}
	if lockedAgentID != agentID {
		_ = identityLockTx.Rollback()
		t.Fatalf("locked Agent identity = %q, want %q", lockedAgentID, agentID)
	}

	waitForLockWait := func(pattern, operation string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var waiting int
			err := store.db.QueryRowContext(ctx, `
				SELECT COUNT(*)
				FROM pg_stat_activity
				WHERE datname=current_database()
				  AND wait_event_type='Lock'
				  AND query LIKE $1
			`, pattern).Scan(&waiting)
			if err != nil {
				t.Fatalf("inspect PostgreSQL lock wait for %s: %v", operation, err)
			}
			if waiting > 0 {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("context ended waiting for %s to queue: %v", operation, ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		}
		t.Fatalf("%s did not enter the expected PostgreSQL lock wait", operation)
	}

	revokeDone := make(chan error, 1)
	go func() {
		revokeDone <- store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{})
	}()
	waitForLockWait("%SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities%", "proxy revocation")

	allocationDone := make(chan error, 1)
	go func() {
		_, allocationErr := store.ReplaceAgentSourceRoutingContext(ctx, machine, view.Revision, []SourceCIDRAssignmentRequest{
			{ProxyID: proxy.ID, PoolID: pool.ID, Mode: "single"},
		})
		allocationDone <- allocationErr
	}()
	// The allocation must block on the proxy row already held by revocation.
	// If it waits on the Agent identity instead, it has regressed to the
	// identity -> proxy lock order and can deadlock with the revocation path.
	waitForLockWait("%SELECT id FROM proxies WHERE id=$1 FOR UPDATE%", "source allocation proxy lock")

	if err := identityLockTx.Commit(); err != nil {
		t.Fatalf("release Agent identity lock: %v", err)
	}
	if err := <-revokeDone; err != nil {
		t.Fatalf("proxy revocation failed after identity lock release: %v", err)
	}
	if err := <-allocationDone; err == nil {
		t.Fatal("source allocation succeeded after its proxy authorization was revoked")
	}

	var activeGrants, activeAllocations, pendingRevocations int
	if err := store.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=$1 AND agent_id=$2::uuid AND state='active'",
		proxy.ID, agentID,
	).Scan(&activeGrants); err != nil {
		t.Fatalf("count active proxy grants: %v", err)
	}
	if err := store.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM agent_proxy_source_allocations WHERE proxy_id=$1 AND agent_id=$2::uuid AND state='active'",
		proxy.ID, agentID,
	).Scan(&activeAllocations); err != nil {
		t.Fatalf("count active source allocations: %v", err)
	}
	if err := store.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE agent_id=$1::uuid AND delivery_state='pending'",
		agentID,
	).Scan(&pendingRevocations); err != nil {
		t.Fatalf("count pending authorization revocations: %v", err)
	}
	if activeGrants != 0 || activeAllocations != 0 || pendingRevocations != 1 {
		t.Fatalf("final state is not fail-closed: active_grants=%d active_allocations=%d pending_revocations=%d",
			activeGrants, activeAllocations, pendingRevocations)
	}
}
