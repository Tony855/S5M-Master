package app

import (
	"context"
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
