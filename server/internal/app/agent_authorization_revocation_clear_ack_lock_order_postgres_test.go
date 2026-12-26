package app

import (
	"context"
	"testing"
	"time"
)

// Both clear-ACK and proxy-revocation transactions serialize on the stable
// Agent identity row. Establish each PostgreSQL lock-queue order explicitly;
// a sequential stale-ACK test cannot prove the concurrent ordering behavior.
func TestPostgresRevocationClearACKAndProxyRevocationDeterministicLockOrder(t *testing.T) {
	for _, revokeFirst := range []bool{true, false} {
		name := "clear-ack-lock-first"
		if revokeFirst {
			name = "revocation-lock-first"
		}
		t.Run(name, func(t *testing.T) {
			store := openIsolatedRevocationTestStore(t)
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()

			machine := "clear-ack-revoke-lock-" + name
			if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "clear-ack-revoke-token"}); err != nil {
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

			var proxyID int64
			if err := store.db.QueryRowContext(ctx, `
				INSERT INTO proxies(name,type,server,port)
				VALUES(?, 'socks5', '127.0.0.1', 25320)
				RETURNING id
			`, "clear-ack-revoke-lock-"+name).Scan(&proxyID); err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.ExecContext(ctx, `
				INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
				VALUES(?,?::uuid,'active')
			`, proxyID, agentID); err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.ExecContext(ctx, `
				INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
				VALUES(?::uuid,1)
			`, agentID); err != nil {
				t.Fatal(err)
			}
			var oldEventID string
			if err := store.db.QueryRowContext(ctx, `
				INSERT INTO agent_authorization_revocation_outbox(
					agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
					revoked_proxy_ids,delivery_state,acknowledged_at
				) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
				RETURNING event_id::text
			`, agentID, machine).Scan(&oldEventID); err != nil {
				t.Fatal(err)
			}

			snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-ack-revoke-apply-"+name, "mixed-port: 7890\n")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation,
				"applied", snapshot.SHA256, "none", "runtime applied"); err != nil {
				t.Fatal(err)
			}
			if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
				t.Fatal(err)
			}
			clearAuth, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine)
			if err != nil || clearAuth == nil {
				t.Fatalf("expected pending clear authorization, authorization=%+v err=%v", clearAuth, err)
			}
			if clearAuth.SupersedesEventID != oldEventID {
				t.Fatalf("clear authorization supersedes %q, want %q", clearAuth.SupersedesEventID, oldEventID)
			}
			ack := AgentAuthorizationRevocationClearAck{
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

			lockTx, err := store.db.BeginTxx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer lockTx.Rollback()
			var lockedID string
			if err := lockTx.QueryRowContext(ctx,
				"SELECT agent_id::text FROM agent_identities WHERE agent_id=?::uuid FOR UPDATE", agentID,
			).Scan(&lockedID); err != nil {
				t.Fatal(err)
			}
			if lockedID != agentID {
				t.Fatalf("locked identity = %q, want %q", lockedID, agentID)
			}

			clearAckPattern := "%SELECT authorization_revision%FROM agent_identities%"
			revocationPattern := "%SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities%"
			waitUntilBlocked := func(pattern, operation string) {
				t.Helper()
				deadline := time.Now().Add(10 * time.Second)
				for time.Now().Before(deadline) {
					var waiting int
					if err := store.db.QueryRowContext(ctx, `
						SELECT COUNT(*)
						FROM pg_stat_activity
						WHERE datname=current_database()
						  AND wait_event_type='Lock'
						  AND query LIKE $1
					`, pattern).Scan(&waiting); err != nil {
						t.Fatalf("inspect PostgreSQL lock wait for %s: %v", operation, err)
					}
					if waiting > 0 {
						return
					}
					select {
					case <-ctx.Done():
						t.Fatalf("context ended waiting for %s: %v", operation, ctx.Err())
					case <-time.After(10 * time.Millisecond):
					}
				}
				t.Fatalf("%s did not enter a PostgreSQL lock wait; lock order was not established", operation)
			}

			clearAckDone := make(chan error, 1)
			revocationDone := make(chan error, 1)
			startClearACK := func() {
				go func() {
					clearAckDone <- store.AcknowledgeAgentAuthorizationRevocationClear(ctx, ack)
				}()
			}
			startRevocation := func() {
				go func() {
					revocationDone <- store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxyID}, []string{})
				}()
			}

			if revokeFirst {
				startRevocation()
				waitUntilBlocked(revocationPattern, "proxy revocation")
				startClearACK()
				waitUntilBlocked(clearAckPattern, "revocation clear ACK")
			} else {
				startClearACK()
				waitUntilBlocked(clearAckPattern, "revocation clear ACK")
				startRevocation()
				waitUntilBlocked(revocationPattern, "proxy revocation")
			}

			if err := lockTx.Commit(); err != nil {
				t.Fatalf("release identity lock after both transactions queued: %v", err)
			}
			clearAckErr := <-clearAckDone
			revocationErr := <-revocationDone
			if revocationErr != nil {
				t.Fatalf("proxy revocation transaction failed: %v", revocationErr)
			}

			var revision int64
			if err := store.db.QueryRowContext(ctx,
				"SELECT authorization_revision FROM agent_identities WHERE agent_id=$1::uuid", agentID,
			).Scan(&revision); err != nil {
				t.Fatal(err)
			}
			var activeGrants, pendingRevocations int
			if err := store.db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=$1 AND agent_id=$2::uuid AND state='active'", proxyID, agentID,
			).Scan(&activeGrants); err != nil {
				t.Fatal(err)
			}
			if err := store.db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM agent_authorization_revocation_outbox
				WHERE agent_id=$1::uuid AND delivery_state<>'acknowledged'
			`, agentID).Scan(&pendingRevocations); err != nil {
				t.Fatal(err)
			}
			var latestEventID, latestState string
			if err := store.db.QueryRowContext(ctx, `
				SELECT event_id::text,delivery_state
				FROM agent_authorization_revocation_outbox
				WHERE agent_id=$1::uuid
				ORDER BY revoke_epoch DESC LIMIT 1
			`, agentID).Scan(&latestEventID, &latestState); err != nil {
				t.Fatal(err)
			}
			var clearState string
			if err := store.db.QueryRowContext(ctx, `
				SELECT delivery_state FROM agent_authorization_revocation_clear_outbox
				WHERE clear_authorization_id=$1::uuid
			`, clearAuth.ClearAuthorizationID).Scan(&clearState); err != nil {
				t.Fatal(err)
			}
			if revision != clearAuth.CurrentAuthorizationRevision+1 || activeGrants != 0 ||
				pendingRevocations != 1 || latestState != "pending" || latestEventID == oldEventID {
				t.Fatalf("new revoke was not durably fenced: revision=%d active_grants=%d pending_events=%d latest=%s/%s",
					revision, activeGrants, pendingRevocations, latestEventID, latestState)
			}

			if revokeFirst {
				if clearAckErr == nil {
					t.Fatal("stale clear ACK succeeded even though proxy revocation acquired the identity lock first")
				}
				if clearState != "pending" {
					t.Fatalf("stale clear ticket state = %q, want pending", clearState)
				}
			} else {
				if clearAckErr != nil {
					t.Fatalf("clear ACK should commit before the queued proxy revocation: %v", clearAckErr)
				}
				if clearState != "acknowledged" {
					t.Fatalf("clear ticket state = %q, want acknowledged", clearState)
				}
			}
			t.Logf("verified %s: clear ACK error=%v, clear ticket=%s, authorization_revision=%d",
				name, clearAckErr, clearState, revision)
		})
	}
}
