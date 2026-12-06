package main

import (
	"os"
	"path/filepath"
	"testing"
)

func testRuntimeDigest(ch byte) string {
	value := make([]byte, 64)
	for i := range value { value[i] = ch }
	return string(value)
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
		state.LastKnownGoodSHA256 != digest || state.LastKnownGoodGeneration != 1 {
		t.Fatalf("activation must be a distinct final transition: %+v", state)
	}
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
