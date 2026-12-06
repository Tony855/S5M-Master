package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentRuntimeLifecycleInitializesOnlyCleanUnboundVolume(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	allowed, err := agentRuntimeBootstrapAllowed()
	if err != nil || !allowed {
		t.Fatalf("Bootstrap Direct should be allowed on a clean volume: allowed=%v err=%v", allowed, err)
	}

	boundDir := t.TempDir()
	t.Setenv("MIHOMO_HOME", boundDir)
	if err := os.WriteFile(filepath.Join(boundDir, "agent.json"), []byte(`{"central_url":"https://controller.example","token":"bound"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	if allowed, err := agentRuntimeBootstrapAllowed(); err != nil || allowed {
		t.Fatalf("legacy bound volume must be quarantined, not Bootstrap Direct: allowed=%v err=%v", allowed, err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeLocked || !state.EverManaged {
		t.Fatalf("legacy bound volume should be locked until policy reapply: %+v", state)
	}
}

func TestAgentRuntimeLifecycleManagedActivationIsIrreversible(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	if err := beginAgentManagedPolicyApply(1); err != nil {
		t.Fatal(err)
	}
	if allowed, err := agentRuntimeBootstrapAllowed(); err != nil || allowed {
		t.Fatalf("Bootstrap must be denied while a Managed policy is pending: allowed=%v err=%v", allowed, err)
	}
	if err := activateAgentManagedPolicy(1, "sha256:policy-one"); err != nil {
		t.Fatal(err)
	}
	if err := beginAgentManagedPolicyApply(2); err != nil {
		t.Fatal(err)
	}
	if err := abortAgentManagedPolicyApply(true); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeManagedRecovery || !state.EverManaged || !state.PolicyActivated {
		t.Fatalf("post-activation rollback must remain managed/recovery: %+v", state)
	}
	if allowed, err := agentRuntimeBootstrapAllowed(); err != nil || allowed {
		t.Fatalf("Bootstrap must never reopen after Managed activation: allowed=%v err=%v", allowed, err)
	}
}

func TestAgentRuntimeLifecycleBootstrapRollbackRequiresSuccessfulRollback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	if err := beginAgentManagedPolicyApply(1); err != nil {
		t.Fatal(err)
	}
	if err := abortAgentManagedPolicyApply(true); err != nil {
		t.Fatal(err)
	}
	if allowed, err := agentRuntimeBootstrapAllowed(); err != nil || !allowed {
		t.Fatalf("pre-activation successful rollback should restore Bootstrap: allowed=%v err=%v", allowed, err)
	}

	if err := beginAgentManagedPolicyApply(1); err != nil {
		t.Fatal(err)
	}
	if err := abortAgentManagedPolicyApply(false); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeLocked {
		t.Fatalf("failed rollback must lock runtime, got %q", state.Mode)
	}
}

func TestAgentRuntimeLifecycleRejectsCorruptAndSymlinkState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	path := agentRuntimeLifecycleStatePath()
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"mode":"bootstrap_direct","mode":"managed","ever_managed":false,"policy_activated":false,"generation":0,"applied_generation":0,"acknowledged_generation":0,"policy_sha256":"","last_known_good_sha256":"","capability":"smartdns"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAgentRuntimeLifecycleState(); err == nil {
		t.Fatal("duplicate JSON keys must be rejected")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := readAgentRuntimeLifecycleState(); err == nil {
		t.Fatal("symlink lifecycle state must be rejected")
	}
}
