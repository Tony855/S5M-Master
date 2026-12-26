package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A cleanup interruption may happen after one sidecar has been removed but
// before the remaining sidecars and journal are removed. Recovery must be
// restartable: an absent sidecar is harmless, and the journal remains the
// durable marker until every owned backup is cleaned.
func TestRecoverStagedJournalRetriesPartialBackupCleanup(t *testing.T) {
	dir := setupConfigTransactionFixture(t)

	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	const generation = uint64(4)
	const requestID = "staged-cleanup-retry"
	digest := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(generation, requestID, digest); err != nil {
		t.Fatal(err)
	}
	if err := markAgentManagedPolicyApplied(generation, requestID, digest); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedPolicy(generation, requestID, digest); err != nil {
		t.Fatal(err)
	}
	if err := activateAgentManagedPolicy(generation, requestID, digest); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedActivationReceipt(generation, requestID, digest); err != nil {
		t.Fatal(err)
	}

	if err := writeConfigTransactionRecoveryRecord(configTransactionRecoveryRecord{
		Version: 1,
		Phase:   "staged",
		Mihomo: transactionRecoveryFile{
			Data: []byte("old-mihomo"), Existed: true,
		},
		ManagedRoutes: transactionRecoveryFile{
			Data: []byte("old-routes"), Existed: true,
		},
		Controller: transactionRecoveryFile{
			Data: []byte("old-controller"), Existed: true,
		},
	}); err != nil {
		t.Fatal(err)
	}

	names := []string{"config.yaml", "controller-route-cidrs.json", "controller-config.yaml"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name)+".previous", []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	oldRemove := transactionRemoveBackup
	t.Cleanup(func() { transactionRemoveBackup = oldRemove })
	calls := 0
	transactionRemoveBackup = func(path string) error {
		calls++
		if calls == 2 {
			return errors.New("injected interruption during sidecar cleanup")
		}
		return removeTransactionBackup(path)
	}

	if err := recoverInterruptedConfigTransaction(); err == nil {
		t.Fatal("partial backup cleanup interruption must be reported")
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); err != nil {
		t.Fatalf("journal must remain after partial cleanup: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, names[0]) + ".previous"); !os.IsNotExist(err) {
		t.Fatalf("first sidecar should reflect the completed cleanup step: %v", err)
	}
	for _, name := range names[1:] {
		if _, err := os.Lstat(filepath.Join(dir, name) + ".previous"); err != nil {
			t.Fatalf("%s sidecar must remain for retry: %v", name, err)
		}
	}

	transactionRemoveBackup = removeTransactionBackup
	if err := recoverInterruptedConfigTransaction(); err != nil {
		t.Fatalf("retry recovery after partial cleanup: %v", err)
	}
	for _, name := range names {
		if _, err := os.Lstat(filepath.Join(dir, name) + ".previous"); !os.IsNotExist(err) {
			t.Fatalf("%s sidecar remains after successful retry: %v", name, err)
		}
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("journal remains after successful cleanup retry: %v", err)
	}
}
