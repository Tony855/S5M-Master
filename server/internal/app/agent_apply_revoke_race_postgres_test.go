package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// TestPostgresApplyActivationRacesWithGrantRevocation uses a start barrier rather
// than sleeps. Activation and grant reduction contend on the same stable Agent
// identity. Either activation commits first and revocation follows, or revocation
// invalidates the acknowledged-but-not-activated transaction before activation.
func TestPostgresApplyActivationRacesWithGrantRevocation(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	const races = 12
	for i := 0; i < races; i++ {
		machineCode := fmt.Sprintf("apply-revoke-race-%02d", i)
		secret := machineCode + "-secret"
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: secret}); err != nil {
			t.Fatalf("seed Agent credential %s: %v", machineCode, err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil {
			t.Fatalf("ensure Agent identity %s: %v", machineCode, err)
		}
		proxy := &Proxy{
			Name: fmt.Sprintf("apply-revoke-race-proxy-%02d", i),
			Type: "socks5", Server: "127.0.0.1", Port: 20000 + i,
			SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
		}
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatalf("create proxy %s: %v", machineCode, err)
		}
		if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil {
			t.Fatalf("grant proxy to %s: %v", machineCode, err)
		}
		snapshot, err := store.PrepareAgentApplySnapshot(ctx, machineCode,
			fmt.Sprintf("apply-revoke-request-%02d", i),
			"mixed-port: 7890\n", "bind :6053\n", "{}")
		if err != nil {
			t.Fatalf("prepare Apply for %s: %v", machineCode, err)
		}
		if err := store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
			"applied", snapshot.SHA256, snapshot.SmartDNSSHA256, "none", ""); err != nil {
			t.Fatalf("persist Apply ACK for %s: %v", machineCode, err)
		}

		start := make(chan struct{})
		type outcome struct {
			name string
			err  error
		}
		results := make(chan outcome, 2)
		var ready sync.WaitGroup
		ready.Add(2)
		go func() {
			defer ready.Done()
			<-start
			results <- outcome{name: "activation", err: store.ActivateAgentApply(ctx,
				machineCode, snapshot.RequestID, snapshot.Generation, snapshot.SHA256, snapshot.SmartDNSSHA256)}
		}()
		go func() {
			defer ready.Done()
			<-start
			results <- outcome{name: "revocation", err: store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, nil)}
		}()
		ready.Wait()
		close(start)

		var activationErr, revocationErr error
		for n := 0; n < 2; n++ {
			result := <-results
			if result.name == "activation" {
				activationErr = result.err
			} else {
				revocationErr = result.err
			}
		}
		if revocationErr != nil {
			t.Fatalf("grant revocation failed for %s (activation err=%v): %v", machineCode, activationErr, revocationErr)
		}

		var applyState, activationState, rollbackState string
		if err := store.db.QueryRowContext(ctx, `
			SELECT apply_state, activation_state, rollback_state
			  FROM agent_apply_transactions
			 WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=$1)
			   AND generation=$2
		`, machineCode, snapshot.Generation).Scan(&applyState, &activationState, &rollbackState); err != nil {
			t.Fatalf("read final Apply state for %s: %v", machineCode, err)
		}
		switch {
		case applyState == "acknowledged" && activationState == "activated":
			// Activation won the serialization race; the already committed
			// revocation outbox event must fence the Agent after this point.
		case applyState == "failed" && rollbackState == "authorization_revoked":
			// Revocation won; the pending activation was invalidated.
		default:
			t.Fatalf("unsafe Apply/Revoke result for %s: apply=%q activation=%q rollback=%q activationErr=%v",
				machineCode, applyState, activationState, rollbackState, activationErr)
		}

		var pendingEvents, revokedGrants int
		if err := store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM agent_authorization_revocation_outbox
			 WHERE machine_code=$1 AND delivery_state='pending'
		`, machineCode).Scan(&pendingEvents); err != nil {
			t.Fatalf("read pending revocation event for %s: %v", machineCode, err)
		}
		if pendingEvents != 1 {
			t.Fatalf("pending revocation events for %s = %d, want exactly 1", machineCode, pendingEvents)
		}
		if err := store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM proxy_agent_bindings b
			 JOIN agent_identities a ON a.agent_id=b.agent_id
			 WHERE a.machine_code=$1 AND b.proxy_id=$2 AND b.state='revoked'
		`, machineCode, proxy.ID).Scan(&revokedGrants); err != nil {
			t.Fatalf("read revoked grant for %s: %v", machineCode, err)
		}
		if revokedGrants != 1 {
			t.Fatalf("revoked grant rows for %s = %d, want 1", machineCode, revokedGrants)
		}
	}
}
