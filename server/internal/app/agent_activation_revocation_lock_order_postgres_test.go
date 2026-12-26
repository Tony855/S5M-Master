package app

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// This test controls PostgreSQL's identity-row lock queue so both possible
// serialization orders are exercised deterministically. The existing
// simultaneous-start tests remain useful stress coverage, but do not guarantee
// which transaction acquires the identity lock first.
func TestPostgresAgentActivationAndProxyRevocationDeterministicLockOrder(t *testing.T) {
	for _, revokeFirst := range []bool{true, false} {
		name := "activation-lock-first"
		if revokeFirst {
			name = "revocation-lock-first"
		}
		t.Run(name, func(t *testing.T) {
			store := openIsolatedRevocationTestStore(t)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			machine := "activation-revoke-lock-" + name
			if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "lock-order-token"}); err != nil {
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
				Name: "activation-revoke-lock-" + name, Type: "socks5",
				Server: "127.0.0.1", Port: 25210, SourceCIDR: "0.0.0.0/0",
				Extra: map[string]any{}, Enabled: true,
			}
			if err := store.CreateProxy(proxy); err != nil {
				t.Fatalf("create proxy: %v", err)
			}
			if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machine}); err != nil {
				t.Fatalf("grant proxy to Agent: %v", err)
			}

			snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "activation-revoke-"+name, "mixed-port: 7890\n")
			if err != nil {
				t.Fatalf("prepare Apply: %v", err)
			}
			if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation,
				"applied", snapshot.SHA256, "none", "runtime applied"); err != nil {
				t.Fatalf("persist Apply ACK: %v", err)
			}

			// Hold the stable identity row. Each worker is then queued behind
			// this lock in a known order before it is released.
			lockTx, err := store.db.BeginTxx(ctx, nil)
			if err != nil {
				t.Fatalf("begin identity lock transaction: %v", err)
			}
			defer lockTx.Rollback()
			var lockedID string
			if err := lockTx.QueryRowxContext(ctx,
				"SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE", machine).Scan(&lockedID); err != nil {
				t.Fatalf("lock stable Agent identity: %v", err)
			}
			if lockedID != agentID {
				t.Fatalf("locked identity = %q, want %q", lockedID, agentID)
			}

			activationPattern := "%SELECT i.agent_id::text,t.transaction_id::text%"
			revocationPattern := "%SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities%"
			waitUntilBlocked := func(pattern, operation string) {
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
				t.Fatalf("%s did not enter a PostgreSQL lock wait; lock order was not established", operation)
			}

			activationDone := make(chan error, 1)
			revocationDone := make(chan error, 1)
			startActivation := func() {
				go func() {
					activationDone <- store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256)
				}()
			}
			startRevocation := func() {
				go func() {
					revocationDone <- store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{})
				}()
			}

			if revokeFirst {
				startRevocation()
				waitUntilBlocked(revocationPattern, "proxy revocation")
				startActivation()
				waitUntilBlocked(activationPattern, "Activated receipt")
			} else {
				startActivation()
				waitUntilBlocked(activationPattern, "Activated receipt")
				startRevocation()
				waitUntilBlocked(revocationPattern, "proxy revocation")
			}

			if err := lockTx.Commit(); err != nil {
				t.Fatalf("release identity lock after both workers queued: %v", err)
			}
			activationErr := <-activationDone
			revocationErr := <-revocationDone
			if revocationErr != nil {
				t.Fatalf("proxy revocation transaction failed: %v", revocationErr)
			}

			var applyState, activationState string
			if err := store.db.QueryRowContext(ctx, `
				SELECT apply_state, activation_state
				FROM agent_apply_transactions
				WHERE agent_id=$1::uuid AND generation=$2
			`, agentID, snapshot.Generation).Scan(&applyState, &activationState); err != nil {
				t.Fatalf("read final Apply state: %v", err)
			}
			var revision int64
			if err := store.db.QueryRowContext(ctx,
				"SELECT authorization_revision FROM agent_identities WHERE agent_id=$1::uuid", agentID).Scan(&revision); err != nil {
				t.Fatalf("read final authorization revision: %v", err)
			}
			var activeGrants, pendingRevocations int
			if err := store.db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=$1 AND agent_id=$2::uuid AND state='active'", proxy.ID, agentID).Scan(&activeGrants); err != nil {
				t.Fatalf("count active proxy grants: %v", err)
			}
			if err := store.db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE agent_id=$1::uuid AND delivery_state='pending'", agentID).Scan(&pendingRevocations); err != nil {
				t.Fatalf("count pending revocation events: %v", err)
			}
			if revision < 2 || activeGrants != 0 || pendingRevocations != 1 {
				t.Fatalf("revocation was not durably committed: revision=%d active_grants=%d pending_events=%d", revision, activeGrants, pendingRevocations)
			}

			if revokeFirst {
				if activationErr == nil {
					t.Fatal("Activated receipt succeeded even though revocation was queued first")
				}
				if applyState != "failed" || activationState == "activated" {
					t.Fatalf("revocation-first order did not fence Apply: state=%q activation=%q activation_error=%v", applyState, activationState, activationErr)
				}
			} else {
				if activationErr != nil {
					t.Fatalf("Activated receipt should commit before the queued revocation: %v", activationErr)
				}
				if applyState != "acknowledged" || activationState != "activated" {
					t.Fatalf("activation-first order was incorrectly rolled back by later revoke: state=%q activation=%q", applyState, activationState)
				}
			}
			t.Logf("verified %s: Apply=%s/%s, authorization_revision=%d", name, applyState, activationState, revision)
			_ = fmt.Sprintf("%s", name) // keep the subtest label explicit in diagnostics
		})
	}
}
