package app

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestPostgresAgentApplyAndProxyRevocationCommitOrderRaces(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	type fixture struct {
		machineCode string
		agentID     string
		proxyID     int64
		snapshot    *AgentApplySnapshot
	}
	nextProxyPort := 24000
	makeFixture := func(suffix string) fixture {
		t.Helper()
		machineCode := "apply-revoke-race-" + suffix
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "race-token-" + suffix}); err != nil {
			t.Fatalf("seed credential %s: %v", suffix, err)
		}
		agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
		if err != nil {
			t.Fatalf("create Agent identity %s: %v", suffix, err)
		}
		if _, err := store.db.ExecContext(ctx, "UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid", agentID); err != nil {
			t.Fatalf("complete Agent registration %s: %v", suffix, err)
		}
		proxy := &Proxy{
			Name: "apply-revoke-race-" + suffix, Type: "socks5", Server: "127.0.0.1",
			Port: nextProxyPort, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
		}
		nextProxyPort++
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatalf("create proxy %s: %v", suffix, err)
		}
		if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{machineCode}); err != nil {
			t.Fatalf("grant proxy %s: %v", suffix, err)
		}
		snapshot, err := store.PrepareAgentApplySnapshot(ctx, machineCode, "apply-revoke-"+suffix, "mixed-port: 7890\n")
		if err != nil {
			t.Fatalf("prepare Apply %s: %v", suffix, err)
		}
		return fixture{machineCode: machineCode, agentID: agentID, proxyID: proxy.ID, snapshot: snapshot}
	}
	revoke := func(f fixture) error {
		return store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{f.proxyID}, []string{})
	}
	assertFailClosed := func(f fixture) {
		t.Helper()
		var applyState, activationState string
		if err := store.db.QueryRowContext(ctx, `
			SELECT apply_state, activation_state
			FROM agent_apply_transactions
			WHERE agent_id=?::uuid AND generation=?
		`, f.agentID, f.snapshot.Generation).Scan(&applyState, &activationState); err != nil {
			t.Fatalf("read final Apply state for %s: %v", f.machineCode, err)
		}
		if applyState != "failed" || activationState == "activated" {
			t.Fatalf("revocation did not fence Apply %s: apply_state=%q activation_state=%q", f.machineCode, applyState, activationState)
		}
		var pendingEvents int
		if err := store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM agent_authorization_revocation_outbox
			WHERE agent_id=?::uuid AND delivery_state='pending'
		`, f.agentID).Scan(&pendingEvents); err != nil {
			t.Fatalf("read pending revocation event for %s: %v", f.machineCode, err)
		}
		if pendingEvents != 1 {
			t.Fatalf("revocation event count for %s = %d, want one pending durable event", f.machineCode, pendingEvents)
		}
		if err := store.ActivateAgentApply(ctx, f.machineCode, f.snapshot.RequestID, f.snapshot.Generation, f.snapshot.SHA256); err == nil {
			t.Fatalf("revoked Apply %s was allowed to activate", f.machineCode)
		}
	}

	t.Run("Apply ACK commits before revoke", func(t *testing.T) {
		f := makeFixture("ack-first")
		if err := store.AckAgentApply(ctx, f.machineCode, f.snapshot.RequestID, f.snapshot.Generation, "applied", f.snapshot.SHA256, "none", "applied"); err != nil {
			t.Fatalf("commit Apply ACK: %v", err)
		}
		if err := revoke(f); err != nil {
			t.Fatalf("commit proxy revocation: %v", err)
		}
		assertFailClosed(f)
	})

	t.Run("revoke commits before Apply ACK", func(t *testing.T) {
		f := makeFixture("revoke-first")
		if err := revoke(f); err != nil {
			t.Fatalf("commit proxy revocation: %v", err)
		}
		if err := store.AckAgentApply(ctx, f.machineCode, f.snapshot.RequestID, f.snapshot.Generation, "applied", f.snapshot.SHA256, "none", "applied"); err == nil {
			t.Fatal("stale Apply ACK succeeded after the revocation transaction committed")
		}
		assertFailClosed(f)
	})

	t.Run("concurrent Apply ACK and revoke", func(t *testing.T) {
		const attempts = 8
		start := make(chan struct{})
		type result struct {
			ackErr    error
			revokeErr error
		}
		results := make([]result, attempts)
		var wg sync.WaitGroup
		fixtures := make([]fixture, attempts)
		for i := 0; i < attempts; i++ {
			fixtures[i] = makeFixture(fmt.Sprintf("parallel-%d", i))
			f := fixtures[i]
			wg.Add(2)
			go func(index int) {
				defer wg.Done()
				<-start
				results[index].ackErr = store.AckAgentApply(ctx, f.machineCode, f.snapshot.RequestID, f.snapshot.Generation, "applied", f.snapshot.SHA256, "none", "applied")
			}(i)
			go func(index int) {
				defer wg.Done()
				<-start
				results[index].revokeErr = revoke(f)
			}(i)
		}
		close(start)
		wg.Wait()
		for i, got := range results {
			if got.revokeErr != nil {
				t.Errorf("parallel revoke %d failed: %v", i, got.revokeErr)
			}
			// ACK may win the identity-row lock before revoke, or lose to the
			// serializable transaction after revoke. Both orders must end fail-closed.
			_ = got.ackErr
		}
		for _, f := range fixtures {
			assertFailClosed(f)
		}
	})
}


func TestPostgresAgentApplySnapshotFencesExactApprovedDraft(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	prepare := func(suffix, draft string) (string, int64) {
		t.Helper()
		machineCode := "apply-draft-fence-" + suffix
		if err := store.UpdateSettings(map[string]string{
			"agent_machine_" + machineCode: "draft-fence-token-" + suffix,
		}); err != nil {
			t.Fatalf("seed Agent credential: %v", err)
		}
		agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
		if err != nil {
			t.Fatalf("create Agent identity: %v", err)
		}
		if _, err := store.db.ExecContext(ctx,
			"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid", agentID); err != nil {
			t.Fatalf("complete Agent registration: %v", err)
		}
		if err := store.SaveNodeConfig(machineCode, draft); err != nil {
			t.Fatalf("save approved draft: %v", err)
		}
		lifecycleStatus := `{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false}`
		if err := store.UpdateSettings(map[string]string{
			"agent_lastseen_" + machineCode: fmt.Sprintf("%d", time.Now().Unix()),
			"agent_status_" + machineCode: lifecycleStatus,
		}); err != nil {
			t.Fatalf("seed Agent lifecycle heartbeat: %v", err)
		}
		var revision int64
		if err := store.db.QueryRowContext(ctx,
			"SELECT authorization_revision FROM agent_identities WHERE agent_id=?::uuid", agentID).Scan(&revision); err != nil {
			t.Fatalf("read authorization revision: %v", err)
		}
		return machineCode, revision
	}

	const reviewedDraft = "secret: reviewed-secret\nmode: rule\n"
	const candidate = "secret: reviewed-secret\nmixed-port: 7890\nmode: rule\n"

	t.Run("unchanged draft persists exact candidate bytes", func(t *testing.T) {
		machineCode, revision := prepare("unchanged", reviewedDraft)
		snapshot, err := store.PrepareAgentApplySnapshotWithFence(
			ctx, machineCode, "unchanged-draft-request", candidate,
			revision, digestAgentApplyPayload(reviewedDraft),
		)
		if err != nil {
			t.Fatalf("create fenced snapshot: %v", err)
		}
		if snapshot.YAML != candidate || snapshot.SHA256 != digestAgentApplyPayload(candidate) {
			t.Fatalf("snapshot must hash exact final candidate bytes, not the saved draft: %+v", snapshot)
		}
	})

	t.Run("changed draft rejects snapshot without allocating generation", func(t *testing.T) {
		machineCode, revision := prepare("changed", reviewedDraft)
		const replacementDraft = "secret: replacement-secret\nmode: rule\n"
		if _, err := store.db.ExecContext(ctx,
			"UPDATE node_configs SET yaml_text=? WHERE machine_code=?", replacementDraft, machineCode); err != nil {
			t.Fatalf("simulate concurrent approved-draft replacement: %v", err)
		}
		if _, err := store.PrepareAgentApplySnapshotWithFence(
			ctx, machineCode, "changed-draft-request", candidate,
			revision, digestAgentApplyPayload(reviewedDraft),
		); err == nil {
			t.Fatal("stale candidate was accepted after the saved draft changed")
		}
		var count int
		if err := store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM agent_apply_transactions t JOIN agent_identities i ON i.agent_id=t.agent_id WHERE i.machine_code=?",
			machineCode).Scan(&count); err != nil {
			t.Fatalf("count Apply generations after stale rejection: %v", err)
		}
		if count != 0 {
			t.Fatalf("stale draft rejection allocated %d Apply generations", count)
		}
	})

	t.Run("caller transaction controls snapshot durability", func(t *testing.T) {
		machineCode, revision := prepare("tx-rollback", reviewedDraft)
		tx, err := store.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err != nil {
			t.Fatalf("begin caller-owned Apply transaction: %v", err)
		}
		if _, err := store.PrepareAgentApplySnapshotWithFenceTx(
			ctx, tx, machineCode, "tx-rollback-request", candidate,
			revision, digestAgentApplyPayload(reviewedDraft),
		); err != nil {
			_ = tx.Rollback()
			t.Fatalf("prepare snapshot inside caller transaction: %v", err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatalf("rollback caller-owned transaction: %v", err)
		}
		var count int
		if err := store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM agent_apply_transactions t JOIN agent_identities i ON i.agent_id=t.agent_id WHERE i.machine_code=?",
			machineCode).Scan(&count); err != nil {
			t.Fatalf("count rolled-back Apply generations: %v", err)
		}
		if count != 0 {
			t.Fatalf("rolled-back transaction left %d durable Apply generations", count)
		}

		machineCode, revision = prepare("tx-commit", reviewedDraft)
		tx, err = store.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err != nil {
			t.Fatalf("begin committed caller-owned Apply transaction: %v", err)
		}
		snapshot, err := store.PrepareAgentApplySnapshotWithFenceTx(
			ctx, tx, machineCode, "tx-commit-request", candidate,
			revision, digestAgentApplyPayload(reviewedDraft),
		)
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("prepare committed snapshot inside caller transaction: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit caller-owned Apply transaction: %v", err)
		}
		if snapshot == nil || snapshot.Generation == 0 {
			t.Fatalf("committed caller transaction returned invalid snapshot: %+v", snapshot)
		}
		if err := store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM agent_apply_transactions t JOIN agent_identities i ON i.agent_id=t.agent_id WHERE i.machine_code=?",
			machineCode).Scan(&count); err != nil {
			t.Fatalf("count committed Apply generations: %v", err)
		}
		if count != 1 {
			t.Fatalf("committed transaction persisted %d Apply generations, want 1", count)
		}
	})

}


func TestPostgresAgentApplyGenerationAdvancesPastAgentLifecycleWatermark(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	const machineCode = "apply-generation-watermark"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machineCode: "generation-watermark-token",
	}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil {
		t.Fatalf("create Agent identity: %v", err)
	}
	if _, err := store.db.ExecContext(ctx,
		"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid", agentID); err != nil {
		t.Fatalf("complete Agent registration: %v", err)
	}
	const reviewedDraft = "secret: reviewed-secret\nmode: rule\n"
	if err := store.SaveNodeConfig(machineCode, reviewedDraft); err != nil {
		t.Fatalf("save reviewed draft: %v", err)
	}

	// Simulate a Master database whose Apply history is behind an Agent that
	// has already durably activated generation 7.
	lifecycleStatus := `{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"managed","agent_lifecycle_generation":7,"agent_lifecycle_applied_generation":7,"agent_lifecycle_acknowledged_generation":7,"agent_lifecycle_activated_generation":7,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false}`
	if err := store.UpdateSettings(map[string]string{
		"agent_lastseen_" + machineCode: fmt.Sprintf("%d", time.Now().Unix()),
		"agent_status_" + machineCode: lifecycleStatus,
	}); err != nil {
		t.Fatalf("seed Agent lifecycle heartbeat: %v", err)
	}
	var revision int64
	if err := store.db.QueryRowContext(ctx,
		"SELECT authorization_revision FROM agent_identities WHERE agent_id=?::uuid", agentID).Scan(&revision); err != nil {
		t.Fatalf("read authorization revision: %v", err)
	}

	snapshot, err := store.PrepareAgentApplySnapshotWithFence(
		ctx, machineCode, "generation-watermark-request",
		"secret: reviewed-secret\nmixed-port: 7890\nmode: rule\n",
		revision, digestAgentApplyPayload(reviewedDraft),
	)
	if err != nil {
		t.Fatalf("create Apply snapshot above Agent watermark: %v", err)
	}
	if snapshot.Generation != 8 {
		t.Fatalf("Apply generation = %d, want 8 (greater than Agent activated generation 7)", snapshot.Generation)
	}
}
