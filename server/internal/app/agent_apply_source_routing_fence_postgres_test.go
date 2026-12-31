package app

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"
)

func seedSourceRoutingApplyFixture(t *testing.T, store *Store, suffix string) (string, string, *Proxy, *SourceCIDRPool, int64, string) {
	t.Helper()
	ctx := context.Background()
	machineCode := "apply-source-fence-" + suffix
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machineCode: "source-fence-token-" + suffix,
	}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil { t.Fatalf("create Agent identity: %v", err) }
	if _, err := store.db.ExecContext(ctx,
		"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid", agentID,
	); err != nil { t.Fatalf("complete Agent registration: %v", err) }

	proxy := &Proxy{
		Name: "apply-source-fence-proxy-" + suffix, Type: "socks5",
		Server: "127.0.0.1", Port: 26500, SourceCIDR: "0.0.0.0/0",
		Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil { t.Fatalf("create proxy: %v", err) }
	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxy.ID}, []string{machineCode}); err != nil {
		t.Fatalf("grant proxy: %v", err)
	}
	pool, err := store.CreateAgentSourceCIDRPoolContext(ctx, machineCode, "LAN", "10.66.0.0/24")
	if err != nil { t.Fatalf("create source pool: %v", err) }
	view, err := store.GetAgentSourceRoutingContext(ctx, machineCode)
	if err != nil { t.Fatalf("read source routing state: %v", err) }
	return machineCode, agentID, proxy, pool, view.Revision, "secret: approved-secret\nmode: rule\n"
}

func TestPostgresApplyGenerationFencesSourceRoutingRevision(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	machine, agentID, proxy, pool, sourceRevision, draft := seedSourceRoutingApplyFixture(t, store, "revision")

	if err := store.SaveNodeConfig(machine, draft); err != nil { t.Fatalf("save approved draft: %v", err) }
	lifecycle := `{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false}`
	if err := store.UpdateSettings(map[string]string{
		"agent_lastseen_" + machine: fmt.Sprintf("%d", time.Now().Unix()),
		"agent_status_" + machine: lifecycle,
	}); err != nil { t.Fatalf("seed lifecycle report: %v", err) }
	authorizationRevision, err := store.AgentAuthorizationRevision(ctx, machine)
	if err != nil { t.Fatalf("read authorization revision: %v", err) }

	// Model a candidate builder paused after it captured the old source-routing
	// revision. A concurrent allocation commits before Apply opens its final Tx.
	if _, err := store.ReplaceAgentSourceRoutingContext(ctx, machine, sourceRevision, []SourceCIDRAssignmentRequest{
		{ProxyID: proxy.ID, PoolID: pool.ID, Mode: "single"},
	}); err != nil { t.Fatalf("concurrent source allocation: %v", err) }
	_, err = store.PrepareAgentApplySnapshotWithRoutingFence(
		ctx, machine, "stale-source-revision", "secret: approved-secret\nmixed-port: 7890\nmode: rule\n",
		authorizationRevision, sourceRevision, digestAgentApplyPayload(draft),
	)
	if err == nil { t.Fatal("Apply accepted a candidate built against a stale source-routing revision") }

	var count int
	if err := store.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM agent_apply_transactions t JOIN agent_identities i ON i.agent_id=t.agent_id WHERE i.machine_code=?",
		machine,
	).Scan(&count); err != nil { t.Fatalf("count stale generations: %v", err) }
	if count != 0 { t.Fatalf("stale source-routing fence created %d generations", count) }

	currentSourceRevision, err := store.AgentSourceRoutingRevision(ctx, machine)
	if err != nil { t.Fatalf("read current source-routing revision: %v", err) }
	snapshot, err := store.PrepareAgentApplySnapshotWithRoutingFence(
		ctx, machine, "fresh-source-revision", "secret: approved-secret\nmixed-port: 7890\nmode: rule\n",
		authorizationRevision, currentSourceRevision, digestAgentApplyPayload(draft),
	)
	if err != nil { t.Fatalf("Apply with current source-routing revision: %v", err) }

	// Reverse commit order: once Apply has committed, a later source-routing
	// mutation must invalidate that pending immutable generation atomically.
	if _, err := store.ReplaceAgentSourceRoutingContext(ctx, machine, currentSourceRevision, nil); err != nil {
		t.Fatalf("source routing mutation after Apply: %v", err)
	}
	terminal, err := store.AgentApplyTransactionByRequestID(ctx, machine, snapshot.RequestID)
	if err != nil { t.Fatalf("read terminal Apply: %v", err) }
	if terminal == nil || terminal.State != "failed" {
		t.Fatalf("source-routing change did not invalidate pending generation: %+v", terminal)
	}
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err == nil {
		t.Fatal("stale source-routing generation was allowed to activate")
	}
	_ = agentID
}

func TestPostgresAgentApplyDeliveryFenceBlocksCrossInstanceInvalidation(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	machine, _, proxy, pool, revision, _ := seedSourceRoutingApplyFixture(t, store, "delivery")
	if _, err := store.ReplaceAgentSourceRoutingContext(ctx, machine, revision, []SourceCIDRAssignmentRequest{
		{ProxyID: proxy.ID, PoolID: pool.ID, Mode: "single"},
	}); err != nil { t.Fatalf("seed active source allocation: %v", err) }
	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "delivery-fence-pending", "mixed-port: 7890\n")
	if err != nil { t.Fatalf("create pending snapshot: %v", err) }

	appReplicaA := &App{store: store}
	entered := make(chan error, 1)
	allowWrite := make(chan struct{})
	fenceDone := make(chan error, 1)
	go func() {
		fenceDone <- appReplicaA.withAgentApplyDeliveryFence(ctx, machine, func(tx *sql.Tx) error {
			var requestID string
			if err := tx.QueryRowContext(ctx, `
				SELECT t.request_id FROM agent_identities i
				JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
				WHERE i.machine_code=$1 AND t.apply_state='pending'
				LIMIT 1
			`, machine).Scan(&requestID); err != nil { return err }
			if requestID != snapshot.RequestID { return fmt.Errorf("locked pending request=%q, want %q", requestID, snapshot.RequestID) }
			entered <- nil
			select {
			case <-allowWrite:
				return nil // models completion of the bounded config.sync socket write
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	if err := <-entered; err != nil { t.Fatalf("delivery fence did not read pending snapshot: %v", err) }

	// This second operation models another Master replica: it has no access to
	// replica A's in-memory policyMutationMu, and must wait on PostgreSQL only.
	mutationDone := make(chan error, 1)
	go func() {
		_, mutationErr := store.ReplaceAgentSourceRoutingContext(ctx, machine, revision+1, nil)
		mutationDone <- mutationErr
	}()
	deadline := time.Now().Add(10*time.Second)
	waitObserved := false
	for time.Now().Before(deadline) {
		var waiting int
		err := store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname=current_database() AND wait_event_type='Lock'
			  AND query LIKE $1
		`, "%SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=$1 FOR UPDATE%").Scan(&waiting)
		if err != nil { t.Fatalf("inspect identity row lock wait: %v", err) }
		if waiting > 0 { waitObserved = true; break }
		select {
		case <-ctx.Done(): t.Fatalf("context ended waiting for second replica: %v", ctx.Err())
		case <-time.After(10*time.Millisecond):
		}
	}
	if !waitObserved { t.Fatal("second replica never entered the expected PostgreSQL identity-row lock wait") }
	select {
	case err := <-mutationDone:
		t.Fatalf("cross-instance mutation completed before config.sync write released identity fence: %v", err)
	default:
	}
	close(allowWrite)
	if err := <-fenceDone; err != nil { t.Fatalf("complete delivery fence: %v", err) }
	if err := <-mutationDone; err != nil { t.Fatalf("commit second-replica source mutation: %v", err) }

	terminal, err := store.AgentApplyTransactionByRequestID(ctx, machine, snapshot.RequestID)
	if err != nil { t.Fatalf("read invalidated Apply: %v", err) }
	if terminal == nil || terminal.State != "failed" {
		t.Fatalf("source mutation did not invalidate delivered pending generation after fence release: %+v", terminal)
	}
}


func TestPostgresSourceCIDRPoolRevisionChangeInvalidatesPendingApply(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	machine, _, _, pool, _, _ := seedSourceRoutingApplyFixture(t, store, "pool-mutation")
	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "pool-revision-pending", "mixed-port: 7890\\n")
	if err != nil { t.Fatalf("create pending Apply: %v", err) }
	if _, err := store.UpdateAgentSourceCIDRPoolContext(
		ctx, machine, pool.ID, pool.Revision, "LAN-renamed", "10.66.0.0/24", true,
	); err != nil { t.Fatalf("update source CIDR pool: %v", err) }
	terminal, err := store.AgentApplyTransactionByRequestID(ctx, machine, snapshot.RequestID)
	if err != nil { t.Fatalf("read invalidated pending Apply: %v", err) }
	if terminal == nil || terminal.State != "failed" || terminal.RollbackState != "policy_changed" {
		t.Fatalf("source pool revision change did not invalidate pending Apply: %+v", terminal)
	}
}
