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
	const smartDNS = "bind :6053\n"
	const ingress = `{"ipv4_address":"198.18.0.2"}`
	first, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-1", policy, smartDNS, ingress)
	if err != nil { t.Fatal(err) }
	if first.Generation != 1 || first.AgentID != identity1 || first.State != "pending" {
		t.Fatalf("unexpected first snapshot: %+v", first)
	}
	if first.SHA256 != digestAgentApplyPayload(policy) || first.SmartDNSSHA256 != digestAgentApplyPayload(smartDNS) {
		t.Fatalf("snapshot digests do not match immutable payload: %+v", first)
	}
	if first.IngressContractJSON != ingress { t.Fatalf("ingress contract not persisted: %s", first.IngressContractJSON) }
	otherMachine := machineCode + "-other"
	if _, err := app.store.EnsureAgentIdentity(ctx, otherMachine); err != nil { t.Fatal(err) }
	if err := app.store.AckAgentApply(ctx, otherMachine, first.RequestID, first.Generation,
		"applied", first.SHA256, first.SmartDNSSHA256, "none", "cross-agent"); err == nil {
		t.Fatal("one Agent must not acknowledge another Agent's transaction")
	}

	// Reconnect returns the original snapshot bytes even if current desired bytes
	// have changed; the same request ID cannot mutate an in-flight transaction.
	resumed, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-1", "changed: true\n", "", "{}")
	if err != nil { t.Fatal(err) }
	if resumed.Generation != first.Generation || resumed.YAML != first.YAML ||
		resumed.SHA256 != first.SHA256 || resumed.SmartDNSYAML != first.SmartDNSYAML ||
		resumed.IngressContractJSON != first.IngressContractJSON {
		t.Fatalf("pending snapshot changed during reconnect: first=%+v resumed=%+v", first, resumed)
	}
	if _, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-2", policy, smartDNS, ingress); err == nil {
		t.Fatal("new request must not replace an unresolved transaction")
	}
	if err := app.store.AckAgentApply(ctx, machineCode, "fresh-request", first.Generation,
		"unchanged", first.SHA256, first.SmartDNSSHA256, "none", "must not bypass pending"); err == nil {
		t.Fatal("unchanged receipt must not acknowledge an unresolved pending transaction")
	}

	invalidACKs := []struct {
		name, state, appliedHash, smartHash, rollback string
	}{
		{name: "unknown rollback state", state: "failed", rollback: "maybe"},
		{name: "failed without rollback outcome", state: "failed", rollback: "none"},
		{name: "successful apply with rollback outcome", state: "applied", appliedHash: first.SHA256, smartHash: first.SmartDNSSHA256, rollback: "succeeded"},
		{name: "malformed applied digest", state: "applied", appliedHash: "not-a-sha256", smartHash: first.SmartDNSSHA256, rollback: "none"},
		{name: "malformed SmartDNS digest", state: "applied", appliedHash: first.SHA256, smartHash: "bad", rollback: "none"},
	}
	for _, tc := range invalidACKs {
		t.Run("reject "+tc.name, func(t *testing.T) {
			appliedHash, smartHash := tc.appliedHash, tc.smartHash
			if tc.state == "applied" && appliedHash == "" {
				appliedHash, smartHash = first.SHA256, first.SmartDNSSHA256
			}
			if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
				tc.state, appliedHash, smartHash, tc.rollback, "invalid test receipt"); err == nil {
				t.Fatalf("invalid ACK was accepted: %+v", tc)
			}
		})
	}

	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", first.SHA256, first.SmartDNSSHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	// An exact duplicate is idempotent; a conflicting digest is rejected.
	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", first.SHA256, first.SmartDNSSHA256, "none", "applied"); err != nil {
		t.Fatalf("exact duplicate ACK should be idempotent: %v", err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, "fresh-config-request", first.Generation,
		"unchanged", first.SHA256, first.SmartDNSSHA256, "none", "unchanged"); err != nil {
		t.Fatalf("exact active generation should accept an unchanged receipt with a fresh request ID: %v", err)
	}
	if err := app.store.AckAgentApply(ctx, machineCode, first.RequestID, first.Generation,
		"applied", digestAgentApplyPayload("wrong"), first.SmartDNSSHA256, "none", "applied"); err == nil {
		t.Fatal("conflicting duplicate ACK must be rejected")
	}
	if err := app.store.ActivateAgentApply(ctx, machineCode, first.RequestID, first.Generation, first.SHA256, first.SmartDNSSHA256); err != nil {
		t.Fatalf("persist Activated receipt before marking generation active: %v", err)
	}
	active, err := app.store.LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
	if err != nil { t.Fatal(err) }
	if active == nil || active.Generation != first.Generation || active.SHA256 != first.SHA256 {
		t.Fatalf("acknowledged snapshot not durable: %+v", active)
	}

	second, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "request-2", "mixed-port: 7891\n", "", "{}")
	if err != nil { t.Fatal(err) }
	if second.Generation != 2 { t.Fatalf("generation must increase monotonically: got %d", second.Generation) }
}

func TestAgentApplyFailedAckClosesPendingTransaction(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	ctx := context.Background()
	snapshot, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "failed-request", "mixed-port: 7890\n", "", "{}")
	if err != nil { t.Fatal(err) }
	if err := app.store.AckAgentApply(ctx, machineCode, snapshot.RequestID, snapshot.Generation,
		"failed", "", "", "failed", "rollback not proven"); err != nil {
		t.Fatal(err)
	}
	terminal, err := app.store.AgentApplyTransactionByRequestID(ctx, machineCode, snapshot.RequestID)
	if err != nil { t.Fatal(err) }
	if terminal == nil || terminal.State != "failed" || terminal.RollbackState != "failed" || terminal.Generation != snapshot.Generation {
		t.Fatalf("failed transaction terminal receipt was not durably queryable: %+v", terminal)
	}
	next, err := app.store.PrepareAgentApplySnapshot(ctx, machineCode, "next-request", "mixed-port: 7891\n", "", "{}")
	if err != nil { t.Fatal(err) }
	if next.Generation != snapshot.Generation+1 { t.Fatalf("failed generation was reused: first=%d next=%d", snapshot.Generation, next.Generation) }
}
