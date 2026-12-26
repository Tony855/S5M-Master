package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const configTransactionCrashExitCode = 86

func TestConfigTransactionCrashRecoveryAtDurableBoundaries(t *testing.T) {
	if crashCase := os.Getenv("S5M_CONFIG_TX_CRASH_CASE"); crashCase != "" {
		crash := func() { os.Exit(configTransactionCrashExitCode) }
		transactionMergeMihomo = func(candidate []byte, _ string) (bool, error) {
			if err := atomicWriteFile(mihomoConfigPath(), candidate, 0600); err != nil { return false, err }
			if crashCase == "after-mihomo-only" { crash() }
			if err := atomicWriteFile(managedRouteCIDRsPath(), []byte("candidate-routes"), 0600); err != nil { return false, err }
			if crashCase == "after-mihomo-and-routes" { crash() }
			return true, nil
		}
		transactionReloadMihomo = func() error { return errors.New("reload must not occur during Pending") }
		transactionValidateMihomo = func() error { return nil }
		transactionWriteControllerConfig = func(candidate []byte) error {
			if err := atomicWriteFile(controllerConfigPath(), candidate, 0600); err != nil { return err }
			if crashCase == "after-controller-write" { crash() }
			return nil
		}
		transactionWriteRecoveryRecord = func(record configTransactionRecoveryRecord) error {
			if err := writeConfigTransactionRecoveryRecord(record); err != nil { return err }
			if crashCase == "after-prepared-journal" && record.Phase == "prepared" { crash() }
			if crashCase == "after-staged-journal" && record.Phase == "staged" { crash() }
			return nil
		}
		if err := applyAgentConfigTransactionWithControllerPayload([]byte("candidate-mihomo"), "", []byte("candidate-controller")); err != nil {
			t.Fatalf("transaction before injected crash: %v", err)
		}
		t.Fatalf("crash boundary %q was not reached", crashCase)
	}

	tests := []struct {
		name, wantMihomo, wantRoutes, wantController string
	}{
		{"after-prepared-journal", "old-mihomo", "old-routes", "old-controller"},
		{"after-mihomo-only", "candidate-mihomo", "old-routes", "old-controller"},
		{"after-mihomo-and-routes", "candidate-mihomo", "candidate-routes", "old-controller"},
		{"after-controller-write", "candidate-mihomo", "candidate-routes", "candidate-controller"},
		{"after-staged-journal", "candidate-mihomo", "candidate-routes", "candidate-controller"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("MIHOMO_HOME", dir)
			for name, value := range map[string]string{
				"config.yaml": "old-mihomo",
				"controller-route-cidrs.json": "old-routes",
				"controller-config.yaml": "old-controller",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil { t.Fatal(err) }
			}
			// The child process simulates a crash after an Apply has begun.
			// Persist the matching Pending lifecycle identity before launching it.
			prepareInterruptedApplyLifecycle(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestConfigTransactionCrashRecoveryAtDurableBoundaries$")
			cmd.Env = append(os.Environ(), "MIHOMO_HOME="+dir, "S5M_CONFIG_TX_CRASH_CASE="+tc.name)
			err := cmd.Run()
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != configTransactionCrashExitCode {
				t.Fatalf("child did not terminate at %s: err=%v", tc.name, err)
			}
			if err := recoverInterruptedConfigTransactionWithRuntimeChecks(false); err != nil {
				t.Fatalf("recover after %s: %v", tc.name, err)
			}
			for name, want := range map[string]string{
				"config.yaml": tc.wantMihomo,
				"controller-route-cidrs.json": tc.wantRoutes,
				"controller-config.yaml": tc.wantController,
			} {
				got, readErr := os.ReadFile(filepath.Join(dir, name))
				if readErr != nil || string(got) != want { t.Errorf("%s after %s = %q, err=%v; want %q", name, tc.name, got, readErr, want) }
				if _, statErr := os.Lstat(filepath.Join(dir, name)+".previous"); statErr != nil { t.Errorf("%s transaction sidecar must remain until Master receipt ACK: %v", name, statErr) }
			}
			state, stateErr := readAgentRuntimeLifecycleState()
			if stateErr != nil || state.Mode != agentRuntimeLocked || !state.FailedApplyReceiptPending { t.Errorf("recovery did not persist failure receipt: %+v err=%v", state, stateErr) }
			if _, statErr := os.Lstat(configTransactionRecoveryPath()); statErr != nil { t.Errorf("recovery journal must remain until Master ACK after %s: %v", tc.name, statErr) }
		})
	}
}
