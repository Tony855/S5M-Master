package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const configTransactionCrashExitCode = 86

// TestConfigTransactionCrashRecoveryAtDurableBoundaries terminates a child
// process after each important multi-file transaction boundary, then verifies
// that startup recovery either restores the prior snapshot or retains a fully
// committed candidate. The child uses the same production transaction path;
// only external Mihomo operations are replaced with deterministic test seams.
func TestConfigTransactionCrashRecoveryAtDurableBoundaries(t *testing.T) {
	if crashCase := os.Getenv("S5M_CONFIG_TX_CRASH_CASE"); crashCase != "" {
		exitAtBoundary := func() { os.Exit(configTransactionCrashExitCode) }

		transactionMergeMihomo = func(candidate []byte, _ string) (bool, error) {
			if err := atomicWriteFile(mihomoConfigPath(), candidate, 0600); err != nil {
				return false, err
			}
			if err := atomicWriteFile(managedRouteCIDRsPath(), []byte("candidate-routes"), 0600); err != nil {
				return false, err
			}
			if crashCase == "after-mihomo-and-routes" {
				exitAtBoundary()
			}
			return true, nil
		}
		transactionReloadMihomo = func() error { return nil }
		transactionWriteControllerConfig = func(candidate []byte) error {
			if err := atomicWriteFile(controllerConfigPath(), candidate, 0600); err != nil {
				return err
			}
			if crashCase == "after-controller-write" {
				exitAtBoundary()
			}
			return nil
		}
		transactionWriteRecoveryRecord = func(record configTransactionRecoveryRecord) error {
			if err := writeConfigTransactionRecoveryRecord(record); err != nil {
				return err
			}
			if crashCase == "after-prepared-journal" && record.Phase == "prepared" {
				exitAtBoundary()
			}
			if crashCase == "after-committed-journal" && record.Phase == "committed" {
				exitAtBoundary()
			}
			return nil
		}

		if err := applyAgentConfigTransactionWithControllerPayload(
			[]byte("candidate-mihomo"), "", []byte("candidate-controller"),
		); err != nil {
			t.Fatalf("transaction before injected crash: %v", err)
		}
		t.Fatalf("crash boundary %q was not reached", crashCase)
	}

	tests := []struct {
		name             string
		wantMihomo       string
		wantRoutes       string
		wantController   string
	}{
		{
			name:           "after-prepared-journal",
			wantMihomo:     "old-mihomo",
			wantRoutes:     "old-routes",
			wantController: "old-controller",
		},
		{
			name:           "after-mihomo-and-routes",
			wantMihomo:     "old-mihomo",
			wantRoutes:     "old-routes",
			wantController: "old-controller",
		},
		{
			name:           "after-controller-write",
			wantMihomo:     "old-mihomo",
			wantRoutes:     "old-routes",
			wantController: "old-controller",
		},
		{
			name:           "after-committed-journal",
			wantMihomo:     "candidate-mihomo",
			wantRoutes:     "candidate-routes",
			wantController: "candidate-controller",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			initial := map[string]string{
				"config.yaml":                 "old-mihomo",
				"controller-route-cidrs.json": "old-routes",
				"controller-config.yaml":      "old-controller",
			}
			for name, value := range initial {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestConfigTransactionCrashRecoveryAtDurableBoundaries$")
			cmd.Env = append(os.Environ(),
				"MIHOMO_HOME="+dir,
				"S5M_CONFIG_TX_CRASH_CASE="+tc.name,
			)
			err := cmd.Run()
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != configTransactionCrashExitCode {
				t.Fatalf("child did not terminate at %s: err=%v", tc.name, err)
			}

			// Recovery runs before services in production, so it restores files
			// without attempting to contact a Mihomo process that is not started.
			if err := recoverInterruptedConfigTransactionWithRuntimeChecks(false); err != nil {
				t.Fatalf("recover after %s: %v", tc.name, err)
			}

			want := map[string]string{
				"config.yaml":                 tc.wantMihomo,
				"controller-route-cidrs.json": tc.wantRoutes,
				"controller-config.yaml":      tc.wantController,
			}
			for name, value := range want {
				got, readErr := os.ReadFile(filepath.Join(dir, name))
				if readErr != nil || string(got) != value {
					t.Errorf("%s after %s = %q, err=%v; want %q", name, tc.name, got, readErr, value)
				}
				if _, statErr := os.Lstat(filepath.Join(dir, name) + ".previous"); !os.IsNotExist(statErr) {
					t.Errorf("%s transaction sidecar remains after recovery: %v", name, statErr)
				}
			}
			if _, statErr := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(statErr) {
				t.Errorf("recovery journal remains after %s recovery: %v", tc.name, statErr)
			}
		})
	}
}
