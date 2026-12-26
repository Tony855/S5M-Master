package app

import (
	"context"
	"testing"
	"time"
)

// This test controls PostgreSQL's identity-row lock queue so both possible
// serialization orders between an Apply ACK and proxy-grant revocation are
// exercised deterministically. Concurrent-start tests alone do not establish
// which transaction acquired the identity lock first.
func TestPostgresAgentApplyACKAndProxyRevocationDeterministicLockOrder(t *testing.T) {
	for _, revokeFirst := range []bool{true, false} {
		name := "ack-lock-first"
		if revokeFirst {
			name = "revocation-lock-first"
		}
		t.Run(name, func(t *testing.T) {
			store := openIsolatedRevocationTestStore(t)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			machine := "apply-ack-revoke-lock-" + name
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
				Name: "apply-ack-revoke-lock-" + name, Type: "socks5",
				Server: "127.0.0.1", Port: 25310, SourceCIDR: "0.0.0.0/0",
				Extra: map[string]any{}, Enabled: true,
			}
			if err := store.CreateProxy(proxy); err != nil {
				t.Fatalf("create proxy: %v", err)
			}
			if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machine}); err != nil {
				t.Fatalf("grant proxy to Agent: %v", err)
			}

			snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "apply-ack-revoke-"+name, "mixed-port: 7890\n")
			if err != nil {
				t.Fatalf("prepare Apply: %v", err)
			}

			// Hold the stable identity row. Each worker is then queued behind
			// this lock in a known order before it is released.
			lockTx, err := store.db.BeginTxx(ctx, nil)
			if err != nil {
				t.Fatalf("begin identity lock transaction: %v", err)
			}
			defer lockTx.Rollback()
			var lockedID string
			if err := lockTx.QueryRowContext(ctx,
				"SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE", machine).Scan(&lockedID); err != nil {
				t.Fatalf("lock stable Agent identity: %v", err)
			}
			if lockedID != agentID {
				t.Fatalf("locked identity = %q, want %q", lockedID, agentID)
			}

			ackPattern := "%SELECT agent_id::text, registered_at FROM agent_identities%"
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

			ackDone := make(chan error, 1)
			revocationDone := make(chan error, 1)
			startACK := func() {
				go func() {
					ackDone <- store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation,
						"applied", snapshot.SHA256, "none", "runtime applied")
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
				startACK()
				waitUntilBlocked(ackPattern, "Apply ACK")
			} else {
				startACK()
				waitUntilBlocked(ackPattern, "Apply ACK")
				startRevocation()
				waitUntilBlocked(revocationPattern, "proxy revocation")
			}

			if err := lockTx.Commit(); err != nil {
				t.Fatalf("release identity lock after both workers queued: %v", err)
			}
			ackErr := <-ackDone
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
			if applyState != "failed" || activationState == "activated" {
				t.Fatalf("revocation did not leave Apply fail-closed: state=%q activation=%q", applyState, activationState)
			}

			if revokeFirst {
				if ackErr == nil {
					t.Fatal("Apply ACK succeeded even though revocation was queued first")
				}
			} else if ackErr != nil {
				t.Fatalf("Apply ACK should commit before the queued revocation: %v", ackErr)
			}
			t.Logf("verified %s: ACK error=%v, Apply=%s/%s, authorization_revision=%d",
				name, ackErr, applyState, activationState, revision)
		})
	}
}
