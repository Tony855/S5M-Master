package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRuntimeDigest(ch byte) string {
	value := make([]byte, 64)
	for i := range value { value[i] = ch }
	return string(value)
}

func TestAgentConfigGenerationRejectsLegacyZeroAndDowngrade(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	if err := validateAgentConfigGenerationForLifecycle(0); err == nil {
		t.Fatal("generation-zero legacy Apply must be rejected even on first-install Bootstrap Direct")
	}
	if err := beginAgentManagedPolicyApply(1, "req-1", testRuntimeDigest('a'), ""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(1, "req-1", testRuntimeDigest('a'), ""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(1, "req-1", testRuntimeDigest('a')); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(1, "req-1", testRuntimeDigest('a')); err != nil { t.Fatal(err) }
	if err := validateAgentConfigGenerationForLifecycle(0); err == nil {
		t.Fatal("generation-zero legacy config must be rejected after Managed activation")
	}
	if err := validateAgentConfigGenerationForLifecycle(2); err != nil {
		t.Fatalf("a strictly newer generation should be eligible in Managed mode: %v", err)
	}
}

func TestAgentRuntimeLifecycleInitializesOnlyCleanUnboundVolume(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	allowed, err := agentRuntimeBootstrapAllowed()
	if err != nil || !allowed { t.Fatalf("clean volume should bootstrap: allowed=%v err=%v", allowed, err) }

	boundDir := t.TempDir()
	t.Setenv("MIHOMO_HOME", boundDir)
	if err := os.WriteFile(filepath.Join(boundDir, "agent.json"), []byte(`{"central_url":"https://controller.example","token":"bound"}`), 0600); err != nil { t.Fatal(err) }
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	if allowed, err := agentRuntimeBootstrapAllowed(); err != nil || allowed { t.Fatalf("legacy bound volume must not bootstrap: allowed=%v err=%v", allowed, err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || !state.EverManaged { t.Fatalf("legacy bound volume should be locked: %+v", state) }
}

func TestAgentRuntimeLifecycleSeparatesAppliedAcknowledgedAndActivated(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('a')
	smartDigest := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(1, "req-1", digest, smartDigest); err != nil { t.Fatal(err) }

	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeManagedPending || state.AppliedGeneration != 0 || state.AcknowledgedGeneration != 0 || state.ActivatedGeneration != 0 {
		t.Fatalf("begin must only reserve a pending generation: %+v", state)
	}
	if err := markAgentManagedPolicyApplied(1, "req-1", digest, smartDigest); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.AppliedGeneration != 1 || state.AcknowledgedGeneration != 0 || state.ActivatedGeneration != 0 || state.Mode != agentRuntimeManagedPending {
		t.Fatalf("Applied must not imply ACK or activation: %+v", state)
	}
	if err := activateAgentManagedPolicy(1, "req-1", digest); err == nil {
		t.Fatal("activation must require Master acknowledgement")
	}
	if err := acknowledgeAgentManagedPolicy(1, "req-1", digest); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.AcknowledgedGeneration != 1 || state.ActivatedGeneration != 0 || state.Mode != agentRuntimeManagedPending {
		t.Fatalf("Master ACK must not imply activation: %+v", state)
	}
	if err := activateAgentManagedPolicy(1, "req-1", digest); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeManaged || !state.EverManaged || !state.PolicyActivated ||
		state.AppliedGeneration != 1 || state.AcknowledgedGeneration != 1 || state.ActivatedGeneration != 1 ||
		state.LastKnownGoodSHA256 != digest || state.LastKnownGoodGeneration != 1 ||
		!state.ActivationReceiptPending || state.LastActivatedRequestID != "req-1" {
		t.Fatalf("activation must persist a pending controller receipt: %+v", state)
	}
	if err := acknowledgeAgentManagedActivationReceipt(1,"req-1",digest,smartDigest); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.ActivationReceiptPending { t.Fatalf("receipt ACK should clear retry latch: %+v",state) }
	if err := acknowledgeAgentManagedActivationReceipt(1,"req-1",digest,smartDigest); err == nil { t.Fatal("duplicate local receipt ACK after latch cleared must be rejected") }
}

func TestAgentRuntimeLifecycleRejectsWrongIdentityDigestAndGeneration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('c')
	if err := beginAgentManagedPolicyApply(4, "req-4", digest, ""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(4, "wrong-request", digest, ""); err == nil { t.Fatal("wrong request ID must be rejected") }
	if err := markAgentManagedPolicyApplied(3, "req-4", digest, ""); err == nil { t.Fatal("stale generation must be rejected") }
	if err := markAgentManagedPolicyApplied(4, "req-4", testRuntimeDigest('d'), ""); err == nil { t.Fatal("wrong digest must be rejected") }
	if err := markAgentManagedPolicyApplied(4, "req-4", digest, ""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(4, "req-4", testRuntimeDigest('d')); err == nil { t.Fatal("wrong ACK digest must be rejected") }
	if err := acknowledgeAgentManagedPolicy(4, "req-4", digest); err != nil { t.Fatal(err) }
	if err := beginAgentManagedPolicyApply(4, "req-4b", digest, ""); err == nil { t.Fatal("generation replay must be rejected") }
}

func TestAgentRuntimeLifecycleBootstrapRollbackDoesNotReuseGeneration(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	first := testRuntimeDigest('e')
	if err := beginAgentManagedPolicyApply(7, "req-7", first, ""); err != nil { t.Fatal(err) }
	if err := abortAgentManagedPolicyApply(true, ""); err != nil { t.Fatal(err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeBootstrapDirect || state.Generation != 7 || state.AppliedGeneration != 0 {
		t.Fatalf("rollback must restore Bootstrap without lowering highest-seen generation: %+v", state)
	}
	if err := beginAgentManagedPolicyApply(7, "replay-7", first, ""); err == nil {
		t.Fatal("rolled-back generation must never be reusable")
	}
	if err := beginAgentManagedPolicyApply(8, "req-8", first, ""); err != nil {
		t.Fatalf("next higher generation should be accepted: %v", err)
	}
}

func TestAgentRuntimeLifecycleLKGRestoreRequiresVerifiedDigest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	first := testRuntimeDigest('a')
	if err := beginAgentManagedPolicyApply(1, "req-1", first, ""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(1, "req-1", first, ""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(1, "req-1", first); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(1, "req-1", first); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedActivationReceipt(1, "req-1", first, ""); err != nil { t.Fatal(err) }

	second := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(2, "req-2", second, ""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(2, "req-2", second, ""); err != nil { t.Fatal(err) }
	if err := abortAgentManagedPolicyApply(true, ""); err != nil { t.Fatal(err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked { t.Fatalf("unverified LKG rollback must lock, got %+v", state) }

	// Re-create a known Managed state and prove only the exact restored LKG
	// digest can return the runtime to Managed after an interrupted update.
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	if err := beginAgentManagedPolicyApply(1, "req-1", first, ""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(1, "req-1", first, ""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(1, "req-1", first); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(1, "req-1", first); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedActivationReceipt(1, "req-1", first, ""); err != nil { t.Fatal(err) }
	if err := beginAgentManagedPolicyApply(2, "req-2", second, ""); err != nil { t.Fatal(err) }
	if err := abortAgentManagedPolicyApply(true, first); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeManaged || state.Generation != 2 || state.PolicySHA256 != first || state.ActivatedGeneration != 1 {
		t.Fatalf("verified LKG rollback should restore prior Managed policy without lowering highest-seen generation: %+v", state)
	}
	if err := beginAgentManagedPolicyApply(3, "req-3", testRuntimeDigest('c'), ""); err != nil {
		t.Fatalf("next apply must advance beyond failed generation 2: %v", err)
	}
}

func TestActivationReceiptCanBeRetriedWithoutUnlockingLockedRuntime(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('a')
	if err := beginAgentManagedPolicyApply(1,"req-locked",digest,""); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(1,"req-locked",digest,""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(1,"req-locked",digest); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(1,"req-locked",digest); err != nil { t.Fatal(err) }
	if err := lockAgentRuntimeLifecycle("test locked state"); err != nil { t.Fatal(err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || !state.ActivationReceiptPending { t.Fatalf("Locked must preserve the pending historical activation receipt: %+v",state) }
	if err := acknowledgeAgentManagedActivationReceipt(1,"req-locked",digest,""); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || state.ActivationReceiptPending { t.Fatalf("receipt ACK must not unlock the runtime: %+v",state) }
}

func TestAgentRuntimeLifecycleRejectsCorruptAndSymlinkState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	path := agentRuntimeLifecycleStatePath()
	if err := os.WriteFile(path, []byte(`{"schema_version":2,"mode":"bootstrap_direct","mode":"managed","ever_managed":false,"policy_activated":false,"generation":0,"applied_generation":0,"acknowledged_generation":0,"activated_generation":0,"policy_sha256":"","last_known_good_sha256":"","last_known_good_generation":0,"capability":"smartdns"}`), 0600); err != nil { t.Fatal(err) }
	if _, err := readAgentRuntimeLifecycleState(); err == nil { t.Fatal("duplicate JSON keys must be rejected") }
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, path); err != nil { t.Fatal(err) }
	if _, err := readAgentRuntimeLifecycleState(); err == nil { t.Fatal("symlink lifecycle state must be rejected") }
}

func TestAgentUnchangedConfigRequiresExactActivatedGenerationAndDigests(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	if err := validateAgentUnchangedConfigForLifecycle(0, "", ""); err != nil {
		t.Fatalf("first-install Bootstrap Direct may accept legacy unchanged response: %v", err)
	}
	policyDigest := testRuntimeDigest('a')
	smartDNSDigest := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(3, "req-3", policyDigest, smartDNSDigest); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(3, "req-3", policyDigest, smartDNSDigest); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(3, "req-3", policyDigest); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(3, "req-3", policyDigest); err != nil { t.Fatal(err) }
	if err := validateAgentUnchangedConfigForLifecycle(3, policyDigest, smartDNSDigest); err != nil {
		t.Fatalf("exact active generation and digest set should be accepted: %v", err)
	}
	cases := []struct { name string; generation uint64; policy, smart string }{
		{name: "stale generation", generation: 2, policy: policyDigest, smart: smartDNSDigest},
		{name: "future generation", generation: 4, policy: policyDigest, smart: smartDNSDigest},
		{name: "wrong policy digest", generation: 3, policy: testRuntimeDigest('c'), smart: smartDNSDigest},
		{name: "wrong SmartDNS digest", generation: 3, policy: policyDigest, smart: testRuntimeDigest('d')},
		{name: "missing SmartDNS digest", generation: 3, policy: policyDigest, smart: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateAgentUnchangedConfigForLifecycle(tc.generation, tc.policy, tc.smart); err == nil {
				t.Fatalf("mismatched unchanged snapshot was accepted: %+v", tc)
			}
		})
	}
}

func TestAgentSmartDNSSnapshotRequiresPayloadDigestPair(t *testing.T) {
	valid := testRuntimeDigest('f')
	cases := []struct { name, payload, digest string; wantErr bool }{
		{name: "both omitted"},
		{name: "both supplied", payload: "bind :6053", digest: valid},
		{name: "payload without digest", payload: "bind :6053", wantErr: true},
		{name: "digest without payload", digest: valid, wantErr: true},
		{name: "invalid digest", payload: "bind :6053", digest: "not-a-digest", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAgentSmartDNSSnapshotPair(tc.payload, tc.digest)
			if (err != nil) != tc.wantErr { t.Fatalf("validation error=%v, wantErr=%v", err, tc.wantErr) }
		})
	}
}

func TestAgentPendingPolicyTransactionResumesOnlyExactIdentityAfterReconnect(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	policy := testRuntimeDigest('a')
	smart := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(9, "stable-request-9", policy, smart); err != nil { t.Fatal(err) }
	if err := markAgentManagedPolicyApplied(9, "stable-request-9", policy, smart); err != nil { t.Fatal(err) }
	if err := validateAgentConfigGenerationForLifecycle(9); err != nil {
		t.Fatalf("the exact pending generation must be eligible for recovery: %v", err)
	}
	if err := beginAgentManagedPolicyApply(9, "stable-request-9", policy, smart); err != nil {
		t.Fatalf("exact pending transaction must resume idempotently: %v", err)
	}
	if err := beginAgentManagedPolicyApply(9, "new-request-9", policy, smart); err == nil {
		t.Fatal("pending transaction must reject a different request ID")
	}
	if err := beginAgentManagedPolicyApply(9, "stable-request-9", testRuntimeDigest('c'), smart); err == nil {
		t.Fatal("pending transaction must reject a different policy digest")
	}
	if err := validateAgentConfigGenerationForLifecycle(10); err == nil {
		t.Fatal("pending transaction must reject a newer generation before resolution")
	}
}

func TestAgentFailedApplyReceiptSurvivesReconnectAndNeverReapplies(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	policy := testRuntimeDigest('a')
	smart := testRuntimeDigest('b')
	applied := testRuntimeDigest('c')
	appliedSmart := testRuntimeDigest('d')
	if err := beginAgentManagedPolicyApply(11, "stable-failed-request", policy, smart); err != nil { t.Fatal(err) }
	message := "candidate apply failed; diagnostics retained"
	if err := recordAgentManagedPolicyFailure(11, "stable-failed-request", policy, smart,
		applied, appliedSmart, "not_attempted", message); err != nil { t.Fatal(err) }

	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || !state.FailedApplyReceiptPending ||
		state.FailedApplyGeneration != 11 || state.FailedApplyRequestID != "stable-failed-request" ||
		state.FailedApplyPolicySHA256 != policy || state.FailedApplySmartDNSSHA256 != smart ||
		state.FailedApplyAppliedSHA256 != applied || state.FailedApplyAppliedSmartDNSSHA256 != appliedSmart ||
		state.FailedApplyRollbackState != "not_attempted" || state.FailedApplyMessage != message {
		t.Fatalf("terminal failed receipt must be durable and keep runtime Locked: %+v", state)
	}
	if !agentManagedPolicyFailureReceiptMatches(state, 11, "stable-failed-request", policy, smart) {
		t.Fatal("exact failed receipt must match after re-reading durable state")
	}
	if err := validateAgentConfigGenerationForLifecycle(11); err != nil {
		t.Fatalf("exact failed generation must be allowed only for receipt replay: %v", err)
	}
	if err := validateAgentConfigGenerationForLifecycle(12); err == nil {
		t.Fatal("a different generation must remain blocked while Locked")
	}
	if err := beginAgentManagedPolicyApply(11, "stable-failed-request", policy, smart); err == nil {
		t.Fatal("a terminal failed receipt must never re-enter the apply path")
	}
	if err := acknowledgeAgentManagedPolicyFailure(11, "wrong-request", policy, smart); err == nil {
		t.Fatal("wrong request identity must not clear the failed receipt latch")
	}
	if err := acknowledgeAgentManagedPolicyFailure(11, "stable-failed-request", policy, smart); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || state.FailedApplyReceiptPending ||
		!agentManagedPolicyFailureReceiptMatches(state, 11, "stable-failed-request", policy, smart) {
		t.Fatalf("receipt acknowledgement must clear only retry latch and retain Locked identity: %+v", state)
	}
	if err := acknowledgeAgentManagedPolicyFailure(11, "stable-failed-request", policy, smart); err != nil {
		t.Fatalf("duplicate terminal receipt acknowledgement must be idempotent: %v", err)
	}
}


func TestAgentRuntimeConfigRequestIDReusesPendingAndFailedIdentity(t *testing.T) {
	fresh := "new-request"
	if got := agentRuntimeConfigRequestID(agentRuntimeLifecycleState{Mode: agentRuntimeBootstrapDirect}, fresh); got != fresh {
		t.Fatalf("bootstrap should use fresh request ID, got %q", got)
	}
	if got := agentRuntimeConfigRequestID(agentRuntimeLifecycleState{Mode: agentRuntimeManagedPending, PendingRequestID: "pending-request"}, fresh); got != "pending-request" {
		t.Fatalf("pending transaction must reuse its request ID, got %q", got)
	}
	if got := agentRuntimeConfigRequestID(agentRuntimeLifecycleState{Mode: agentRuntimeLocked, FailedApplyGeneration: 5, FailedApplyRequestID: "failed-request"}, fresh); got != "failed-request" {
		t.Fatalf("terminal failed receipt must reuse its request ID, got %q", got)
	}
	if got := agentRuntimeConfigRequestID(agentRuntimeLifecycleState{Mode: agentRuntimeLocked}, fresh); got != fresh {
		t.Fatalf("Locked state without a failed receipt must not invent an old request ID, got %q", got)
	}
}


func TestAgentLockedLifecycleRejectsStateChangingCommands(t *testing.T) {
	locked := agentRuntimeLifecycleState{Mode: agentRuntimeLocked}
	for _, command := range []string{"update_mihomo", "configure_smartdns", "set_smartdns_enabled"} {
		if err := validateAgentCommandAllowedInLifecycle(locked, command); err == nil {
			t.Fatalf("Locked runtime must reject state-changing command %q", command)
		}
	}
	if err := validateAgentCommandAllowedInLifecycle(locked, "read_smartdns_config"); err != nil {
		t.Fatalf("read-only diagnostics should remain available while Locked: %v", err)
	}
	if err := validateAgentCommandAllowedInLifecycle(agentRuntimeLifecycleState{Mode: agentRuntimeManaged}, "configure_smartdns"); err != nil {
		t.Fatalf("Managed runtime should retain normal command behavior: %v", err)
	}
}



func TestInterruptedManagedPendingStartupPersistsTerminalFailureReceipt(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('f')
	smartDigest := testRuntimeDigest('e')
	if err := beginAgentManagedPolicyApply(9, "interrupted-9", digest, smartDigest); err != nil { t.Fatal(err) }

	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || !state.FailedApplyReceiptPending ||
		state.FailedApplyGeneration != 9 || state.FailedApplyRequestID != "interrupted-9" ||
		state.FailedApplyPolicySHA256 != digest || state.FailedApplySmartDNSSHA256 != smartDigest ||
		state.FailedApplyRollbackState != "not_attempted" ||
		!strings.Contains(state.FailedApplyMessage, "restarted") {
		t.Fatalf("interrupted Pending Apply was not durably converted to a terminal Locked receipt: %+v", state)
	}
	if err := acknowledgeAgentManagedPolicyFailure(9, "interrupted-9", digest, smartDigest); err != nil { t.Fatal(err) }
	state, err = readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || state.FailedApplyReceiptPending {
		t.Fatalf("receipt ACK must clear only the retry latch and retain Locked: %+v", state)
	}
}

func TestLockingManagedPendingPreservesExactFailureReceipt(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('d')
	smartDigest := testRuntimeDigest('c')
	if err := beginAgentManagedPolicyApply(5, "lock-pending-5", digest, smartDigest); err != nil { t.Fatal(err) }
	if err := lockAgentRuntimeLifecycle("injected lifecycle integrity failure"); err != nil { t.Fatal(err) }
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if state.Mode != agentRuntimeLocked || !state.FailedApplyReceiptPending ||
		state.FailedApplyGeneration != 5 || state.FailedApplyRequestID != "lock-pending-5" ||
		state.FailedApplyPolicySHA256 != digest || state.FailedApplySmartDNSSHA256 != smartDigest ||
		state.FailedApplyRollbackState != "not_attempted" ||
		state.LockReason != "injected lifecycle integrity failure" {
		t.Fatalf("locking discarded pending transaction identity or reason: %+v", state)
	}
	if err := beginAgentManagedPolicyApply(5, "replay-5", digest, smartDigest); err == nil {
		t.Fatal("terminal failed generation must not be reusable")
	}
}


func TestDataPlaneStartupGuardAllowsOnlyBootstrapOrActivatedManaged(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err != nil { t.Fatalf("clean Bootstrap Direct should start data plane: %v", err) }

	policyDigest := testRuntimeDigest('e')
	if err := beginAgentManagedPolicyApply(1, "guard-pending-1", policyDigest, ""); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err == nil { t.Fatal("ManagedPending must not start data-plane services") }
	if err := recordAgentManagedPolicyFailure(1, "guard-pending-1", policyDigest, "", "", "", "not_attempted", "test lock"); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err == nil { t.Fatal("Locked must not start data-plane services") }

	if err := beginAgentManagedPolicyApply(2, "guard-repair-2", testRuntimeDigest('f'), ""); err == nil {
		t.Fatal("higher-generation repair must wait until Master acknowledges the terminal failure receipt")
	}
	if err := acknowledgeAgentManagedPolicyFailure(1, "guard-pending-1", policyDigest, ""); err != nil { t.Fatal(err) }
	if err := beginAgentManagedPolicyApply(2, "guard-repair-2", testRuntimeDigest('f'), ""); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err == nil { t.Fatal("repair remains non-ready while ManagedPending") }
	if err := markAgentManagedPolicyApplied(2, "guard-repair-2", testRuntimeDigest('f'), ""); err != nil { t.Fatal(err) }
	if err := acknowledgeAgentManagedPolicy(2, "guard-repair-2", testRuntimeDigest('f')); err != nil { t.Fatal(err) }
	if err := activateAgentManagedPolicy(2, "guard-repair-2", testRuntimeDigest('f')); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err != nil { t.Fatalf("activated higher generation should re-enable data-plane startup: %v", err) }
}
