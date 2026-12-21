package app

import (
	"context"
	"testing"
)

func TestAgentApplySnapshotDurableGenerationAckAndIdempotency(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()

	identity1, err := app.store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	identity2, err := app.store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if identity1 == "" || identity1 != identity2 { t.Fatalf("stable Agent identity changed: %q != %q", identity1, identity2) }

	const policy = "mixed-port: 7890\n"
	first, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-1", policy)
	if err != nil { t.Fatal(err) }
	if first.Generation != 1 || first.AgentID != identity1 || first.State != "pending" {
		t.Fatalf("unexpected first snapshot: %+v", first)
	}
	if first.SHA256 != digestAgentApplyPayload(policy) {
		t.Fatalf("snapshot digests do not match immutable payload: %+v", first)
	}
	otherMachine := machineCode + "-other"
	if _, err := app.store.EnsureAgentIdentity(ctx, otherMachine); err != nil { t.Fatal(err) }
	if err := app.store.AckAgentApply(ctx, otherMachine, first.RequestID, first.Generation,
		"applied", first.SHA256, "none", "cross-agent"); err == nil {
		t.Fatal("one Agent must not acknowledge another Agent's transaction")
	}

	// Reconnect returns the original snapshot bytes even if current desired bytes
	// have changed; the same request ID cannot mutate an in-flight transaction.
	resumed, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-1", "changed: true\n")
	if err != nil { t.Fatal(err) }
	if resumed.Generation != first.Generation || resumed.YAML != first.YAML ||
		resumed.SHA256 != first.SHA256 {
		t.Fatalf("pending snapshot changed during reconnect: first=%+v resumed=%+v", first, resumed)
	}
	if _, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-2", policy); err == nil {
		t.Fatal("new request must not replace an unresolved transaction")
	}
	if err := app.store.AckAgentApply(ctx, machineCode, "fresh-request", first.Generation,
		"unchanged", first.SHA256, "none", "must not bypass pending"); err == nil {
		t.Fatal("unchanged receipt must not acknowledge an unresolved pending transaction")
	}

	invalidACKs := []struct {
		name, state, appliedHash, rollback string
	}{
		{name: "unknown rollback state", state: "failed", rollback: "maybe"},
		{name: "failed without fail-stop disposition", state: "failed", rollback: "none"},
		{name: "successful apply with rollback outcome", state: "applied", appliedHash: first.SHA256, rollback: "succeeded"},
		{name: "malformed applied digest", state: "applied", appliedHash: "not-a-sha256", rollback: "none"},
			}
	for _, tc := range invalidACKs {
		t.Run("reject "+tc.name, func(t *testing.T) {
			appliedHash := tc.appliedHash
			if tc.state == "applied" && appliedHash == "" {
				appliedHash = first.SHA256
			}
			if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
				tc.state, appliedHash, tc.rollback, "invalid test receipt"); err == nil {
				t.Fatalf("invalid ACK was accepted: %+v", tc)
			}
		})
	}

	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", first.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	// An exact duplicate is idempotent; a conflicting digest is rejected.
	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", first.SHA256, "none", "applied"); err != nil {
		t.Fatalf("exact duplicate ACK should be idempotent: %v", err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, "fresh-config-request", first.Generation,
		"unchanged", first.SHA256, "none", "unchanged"); err == nil {
		t.Fatal("unchanged ACK must not treat a merely acknowledged but not Activated generation as active")
	}
	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", digestAgentApplyPayload("wrong"), "none", "applied"); err == nil {
		t.Fatal("conflicting duplicate ACK must be rejected")
	}
	active, err := app.store.LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if active != nil {
		t.Fatalf("ACKed but not Activated snapshot must not be advertised as active: %+v", active)
	}
	if err := app.store.ActivateAgentApply(ctx, machineCode, first.RequestID, first.Generation, first.SHA256); err != nil {
		t.Fatalf("complete exact post-readiness activation before next generation: %v", err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, "fresh-config-request", first.Generation,
		"unchanged", first.SHA256, "none", "unchanged"); err != nil {
		t.Fatalf("activated generation should accept an unchanged receipt with a fresh request ID: %v", err)
	}
	active, err = app.store.LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if active == nil || active.Generation != first.Generation || active.SHA256 != first.SHA256 {
		t.Fatalf("activated snapshot not durable: %+v", active)
	}
	second, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-2", "mixed-port: 7891\n")
	if err != nil { t.Fatal(err) }
	if second.Generation != 2 { t.Fatalf("generation must increase monotonically: got %d", second.Generation) }
}

func TestAgentApplyFailedAckClosesPendingTransaction(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "failed-request", "mixed-port: 7890\n")
	if err != nil { t.Fatal(err) }
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"failed", "", "not_attempted", "fail-stop: no automatic restore attempted"); err != nil {
		t.Fatal(err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if terminal == nil || terminal.State != "failed" || terminal.RollbackState != "not_attempted" || terminal.Generation != snapshot.Generation {
		t.Fatalf("failed transaction terminal receipt was not durably queryable: %+v", terminal)
	}
	next, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "next-request", "mixed-port: 7891\n")
	if err != nil { t.Fatal(err) }
	if next.Generation != snapshot.Generation+1 { t.Fatalf("failed generation was reused: first=%d next=%d", snapshot.Generation, next.Generation) }
}


func TestAgentApplyFailedReceiptIsImmutableAndIdempotent(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "terminal-failed-receipt", "mixed-port: 7890\n")
	if err != nil { t.Fatal(err) }
	const message = "interrupted apply; runtime locked; no automatic restore attempted"
	ack := func(state, applied, disposition, detail string) error {
		return app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation, state, applied, disposition, detail)
	}
	if err := ack("failed", "", "not_attempted", message); err != nil { t.Fatalf("persist terminal fail-stop receipt: %v", err) }
	if err := ack("failed", "", "not_attempted", message); err != nil { t.Fatalf("exact duplicate failed receipt must be idempotent: %v", err) }
	if err := ack("failed", "", "failed", message); err == nil { t.Fatal("conflicting failed disposition must be rejected") }
	if err := ack("applied", snapshot.SHA256, "none", "late success"); err == nil { t.Fatal("terminal failed receipt must never be upgraded to success") }
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if pending != nil { t.Fatalf("terminal failed transaction must not remain pending: %+v", pending) }
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if terminal == nil || terminal.State != "failed" || terminal.RollbackState != "not_attempted" || terminal.Message != message ||
		terminal.Generation != snapshot.Generation || terminal.SHA256 != snapshot.SHA256 {
		t.Fatalf("terminal failure receipt changed after replay/conflict attempts: %+v", terminal)
	}
	next, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "terminal-next-generation", "mixed-port: 7891\n")
	if err != nil { t.Fatal(err) }
	if next.Generation != snapshot.Generation+1 { t.Fatalf("next generation must advance beyond terminal failure: old=%d next=%d", snapshot.Generation, next.Generation) }
}




// TestPolicyReviewBatchInvalidatesPendingApplySnapshots verifies that marking
// a policy for review also terminalizes unresolved snapshots atomically.
func TestPolicyReviewBatchInvalidatesPendingApplySnapshots(t *testing.T) {
	for _, acknowledged := range []bool{false, true} {
		name := "pending"
		if acknowledged { name = "acknowledged-but-not-activated" }
		t.Run(name, func(t *testing.T) {
			app, machineCode, _ := websocketTestApp(t)
			ctx := context.Background()
			snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "review-invalidate-"+name, "mixed-port: 7890\n")
			if err != nil { t.Fatal(err) }
			if acknowledged {
				if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
					"applied", snapshot.SHA256, "none", "applied before review"); err != nil {
					t.Fatal(err)
				}
			}
			if err := app.store.SetAgentPolicyReviews(map[string]string{
				machineCode: "shared policy inputs changed",
			}); err != nil { t.Fatal(err) }

			terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
			if err != nil { t.Fatal(err) }
			if terminal == nil || terminal.State != "failed" || terminal.ActivationState != "failed" {
				t.Fatalf("review did not invalidate unresolved Apply transaction: %+v", terminal)
			}
			pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
			if err != nil { t.Fatal(err) }
			if pending != nil { t.Fatalf("invalidated snapshot is still deliverable: %+v", pending) }

			if err := app.store.SetAgentPolicyReviews(map[string]string{machineCode: ""}); err != nil {
				t.Fatal(err)
			}
			pending, err = app.store.PendingAgentApplySnapshot(ctx, machineCode)
			if err != nil { t.Fatal(err) }
			if pending != nil { t.Fatalf("clearing review marker resurrected stale snapshot: %+v", pending) }
		})
	}
}


// TestExplicitNodeConfigReplacementInvalidatesPendingApplySnapshots verifies
// that template apply/rollback can terminalize both pending and post-ACK
// pre-activation snapshots without leaving them deliverable.
func TestExplicitNodeConfigReplacementInvalidatesPendingApplySnapshots(t *testing.T) {
	for _, acknowledged := range []bool{false, true} {
		name := "pending"
		if acknowledged {
			name = "acknowledged-but-not-activated"
		}
		t.Run(name, func(t *testing.T) {
			app, machineCode, _ := websocketTestApp(t)
			ctx := context.Background()
			snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "node-replace-"+name, "mixed-port: 7890\n")
			if err != nil {
				t.Fatal(err)
			}
			if acknowledged {
				if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
					"applied", snapshot.SHA256, "none", "applied before node config replacement"); err != nil {
					t.Fatal(err)
				}
			}
			storeTx, err := app.store.db.Beginx()
			if err != nil {
				t.Fatal(err)
			}
			if err := invalidatePendingAgentApplyTx(storeTx, machineCode); err != nil {
				storeTx.Rollback()
				t.Fatal(err)
			}
			if err := storeTx.Commit(); err != nil {
				t.Fatal(err)
			}
			terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
			if err != nil {
				t.Fatal(err)
			}
			if terminal == nil || terminal.State != "failed" || terminal.ActivationState != "failed" {
				t.Fatalf("node config replacement did not terminalize unresolved Apply: %+v", terminal)
			}
			pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
			if err != nil {
				t.Fatal(err)
			}
			if pending != nil {
				t.Fatalf("replaced node config left stale snapshot deliverable: %+v", pending)
			}
		})
	}
}


func TestAgentConfigNormalizationInvalidatesPendingApplyAtomically(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	const original = "mode: rule\\n"
	const normalized = "mode: rule\\nallow-lan: false\\n"
	if err := app.store.SaveNodeConfigIfEmpty(machineCode, original); err != nil {
		t.Fatal(err)
	}
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "normalization-replace-request", "mixed-port: 7890\\n")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := app.store.SaveNodeConfigIfUnchanged(machineCode, original, normalized)
	if err != nil || !updated {
		t.Fatalf("conditional normalization update = (%v, %v), want (true, nil)", updated, err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if terminal == nil || terminal.State != "failed" || terminal.ActivationState != "failed" {
		t.Fatalf("normalization did not invalidate pending Apply: %+v", terminal)
	}
	pending, err := app.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil {
		t.Fatal(err)
	}
	if pending != nil {
		t.Fatalf("stale Apply remained deliverable after normalization: %+v", pending)
	}
}
