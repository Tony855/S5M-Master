package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func writeRecoveryFixtureFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverInterruptedConfigTransactionRestoresAllSnapshots(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	transactionReloadMihomo = func() error { return nil }
	transactionRestartSmartDNS = func() error { return nil }
	transactionWaitSmartDNSHealthy = func(time.Duration) bool { return true }
	old := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Data: []byte("old-smartdns"), Existed: true},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller-hash"), Existed: true},
	}
	for name, data := range map[string][]byte{
		"smartdns.conf": []byte("candidate-smartdns"),
		"config.yaml": []byte("candidate-mihomo"),
		"controller-route-cidrs.json": []byte("candidate-routes"),
		"controller-config.yaml": []byte("candidate-controller-hash"),
	} {
		writeRecoveryFixtureFile(t, filepath.Join(dir, name), data)
	}
	if err := writeConfigTransactionRecoveryRecord(old); err != nil {
		t.Fatalf("write recovery journal: %v", err)
	}

	if err := recoverInterruptedConfigTransaction(); err != nil {
		t.Fatalf("recover interrupted transaction: %v", err)
	}
	for name, want := range map[string][]byte{
		"smartdns.conf": []byte("old-smartdns"),
		"config.yaml": []byte("old-mihomo"),
		"controller-route-cidrs.json": []byte("old-routes"),
		"controller-config.yaml": []byte("old-controller-hash"),
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s = %q, err=%v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("recovery journal should be removed after successful recovery: %v", err)
	}
}

func TestRecoverCommittedConfigTransactionKeepsNewStateAndCleansJournal(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	transactionReloadMihomo = func() error { t.Fatal("committed transaction must not roll back/reload"); return nil }
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "committed",
		SmartDNS: transactionRecoveryFile{},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller-hash"), Existed: true},
	}
	writeRecoveryFixtureFile(t, filepath.Join(dir, "config.yaml"), []byte("committed-mihomo"))
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransaction(); err != nil {
		t.Fatalf("clean committed transaction journal: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "config.yaml"))
	if err != nil || string(got) != "committed-mihomo" {
		t.Fatalf("committed config changed: %q, err=%v", got, err)
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("committed journal should be removed: %v", err)
	}
}

func TestRecoverInterruptedConfigTransactionRetainsJournalOnRestoreFailure(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	transactionReloadMihomo = func() error { return nil }
	if err := os.Remove(filepath.Join(dir, "config.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "config.yaml"), 0700); err != nil {
		t.Fatal(err)
	}
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller-hash"), Existed: true},
	}
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransaction(); err == nil {
		t.Fatal("expected restore failure for directory at Mihomo config path")
	}
	if _, err := os.Stat(configTransactionRecoveryPath()); err != nil {
		t.Fatalf("recovery journal must remain for retry: %v", err)
	}
}

func TestReadConfigTransactionRecoveryRecordRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	target := filepath.Join(dir, "operator-state")
	writeRecoveryFixtureFile(t, target, []byte("malformed"))
	if err := os.Symlink(target, configTransactionRecoveryPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigTransactionRecoveryRecord(); err == nil {
		t.Fatal("symlink recovery journal must be rejected")
	}
}


func TestPreServiceRecoveryRestoresFilesWithoutRuntimeReload(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	transactionReloadMihomo = func() error { t.Fatal("Mihomo is not started during cont-init"); return nil }
	transactionRestartSmartDNS = func() error { t.Fatal("SmartDNS is not started during cont-init"); return nil }
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Data: []byte("old-smartdns"), Existed: true},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller-hash"), Existed: true},
	}
	writeRecoveryFixtureFile(t, filepath.Join(dir, "config.yaml"), []byte("candidate-mihomo"))
	writeRecoveryFixtureFile(t, filepath.Join(dir, "smartdns.conf"), []byte("candidate-smartdns"))
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransactionBeforeServices(); err != nil {
		t.Fatalf("pre-service recovery: %v", err)
	}
	for name, want := range map[string]string{
		"config.yaml": "old-mihomo",
		"smartdns.conf": "old-smartdns",
		"controller-route-cidrs.json": "old-routes",
		"controller-config.yaml": "old-controller-hash",
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, err=%v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("journal should be removed after durable pre-service restore: %v", err)
	}
}

func TestRecoverInterruptedConfigTransactionRetainsJournalWhenSmartDNSDirectorySyncFails(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	oldSync := smartDNSDirectorySync
	oldReload := transactionReloadMihomo
	oldRestart := transactionRestartSmartDNS
	oldWait := transactionWaitSmartDNSHealthy
	t.Cleanup(func() {
		smartDNSDirectorySync = oldSync
		transactionReloadMihomo = oldReload
		transactionRestartSmartDNS = oldRestart
		transactionWaitSmartDNSHealthy = oldWait
	})
	syncErr := errors.New("injected SmartDNS directory fsync failure")
	smartDNSDirectorySync = func(string) error { return syncErr }
	restartCalls := 0
	transactionRestartSmartDNS = func() error { restartCalls++; return nil }
	transactionWaitSmartDNSHealthy = func(time.Duration) bool { return true }
	transactionReloadMihomo = func() error { return nil }

	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Data: []byte("old-smartdns"), Existed: true},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller-hash"), Existed: true},
	}
	writeRecoveryFixtureFile(t, filepath.Join(dir, "smartdns.conf"), []byte("candidate-smartdns"))
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}

	err := recoverInterruptedConfigTransaction()
	if !errors.Is(err, syncErr) {
		t.Fatalf("expected durability warning, got %v", err)
	}
	if restartCalls != 1 {
		t.Fatalf("restored SmartDNS bytes must be restarted and health-checked, calls=%d", restartCalls)
	}
	if _, statErr := os.Stat(configTransactionRecoveryPath()); statErr != nil {
		t.Fatalf("journal must remain until directory sync succeeds: %v", statErr)
	}
	got, readErr := os.ReadFile(filepath.Join(dir, "smartdns.conf"))
	if readErr != nil || string(got) != "old-smartdns" {
		t.Fatalf("SmartDNS bytes were not restored: %q err=%v", got, readErr)
	}
}


func TestConfigTransactionRecoverySubprocessHelper(t *testing.T) {
	if os.Getenv("S5M_TEST_CONFIG_RECOVERY_CHILD") != "1" {
		return
	}
	smartDNSConfigPath = filepath.Join(mihomoHome(), "smartdns.conf")
	if err := recoverInterruptedConfigTransactionBeforeServices(); err != nil {
		t.Fatalf("subprocess startup recovery: %v", err)
	}
}

func TestConfigTransactionRecoverySurvivesAgentProcessRestart(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Data: []byte("pre-crash-smartdns"), Existed: true},
		Mihomo: transactionRecoveryFile{Data: []byte("pre-crash-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("pre-crash-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("pre-crash-controller"), Existed: true},
	}
	for name, data := range map[string][]byte{
		"smartdns.conf": []byte("partially-applied-smartdns"),
		"config.yaml": []byte("partially-applied-mihomo"),
		"controller-route-cidrs.json": []byte("partially-applied-routes"),
		"controller-config.yaml": []byte("partially-applied-controller"),
	} {
		writeRecoveryFixtureFile(t, filepath.Join(dir, name), data)
	}
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestConfigTransactionRecoverySubprocessHelper$")
	cmd.Env = append(os.Environ(), "S5M_TEST_CONFIG_RECOVERY_CHILD=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("new Agent process failed recovery: %v; output=%s", err, output)
	}
	for name, want := range map[string]string{
		"smartdns.conf": "pre-crash-smartdns",
		"config.yaml": "pre-crash-mihomo",
		"controller-route-cidrs.json": "pre-crash-routes",
		"controller-config.yaml": "pre-crash-controller",
	} {
		got, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil || string(got) != want {
			t.Fatalf("%s after subprocess recovery = %q, err=%v; want %q", name, got, readErr, want)
		}
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("subprocess recovery must clear journal after durable restore: %v", err)
	}
}


func TestRecoverInterruptedConfigTransactionStopsSmartDNSWhenNoPriorConfigExisted(t *testing.T) {
	if !smartDNSFeatureSupported() {
		t.Skip("SmartDNS runtime is not included in this Agent build")
	}
	dir, _ := setupConfigTransactionFixture(t)
	oldStop := transactionStopSmartDNS
	oldRunning := transactionSmartDNSProcessRunning
	oldReload := transactionReloadMihomo
	t.Cleanup(func() {
		transactionStopSmartDNS = oldStop
		transactionSmartDNSProcessRunning = oldRunning
		transactionReloadMihomo = oldReload
	})
	running := true
	stopCalls := 0
	transactionStopSmartDNS = func() error {
		stopCalls++
		running = false
		return nil
	}
	transactionSmartDNSProcessRunning = func() bool { return running }
	transactionReloadMihomo = func() error { return nil }

	writeRecoveryFixtureFile(t, filepath.Join(dir, "smartdns.conf"), []byte("uncommitted-smartdns"))
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Existed: false},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller"), Existed: true},
	}
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransaction(); err != nil {
		t.Fatalf("recover interrupted first-time SmartDNS transaction: %v", err)
	}
	if stopCalls != 1 || running {
		t.Fatalf("SmartDNS stop calls=%d running=%v; want one stop and no process", stopCalls, running)
	}
	if _, err := os.Lstat(filepath.Join(dir, "smartdns.conf")); !os.IsNotExist(err) {
		t.Fatalf("uncommitted SmartDNS config should be absent after recovery: %v", err)
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("recovery journal should be removed after runtime reconciliation: %v", err)
	}
}

func TestRecoverInterruptedConfigTransactionRetainsJournalIfResidualSmartDNSCannotStop(t *testing.T) {
	if !smartDNSFeatureSupported() { t.Skip("SmartDNS runtime is not included in this Agent build") }
	dir, _ := setupConfigTransactionFixture(t)
	oldStop := transactionStopSmartDNS
	oldRunning := transactionSmartDNSProcessRunning
	oldReload := transactionReloadMihomo
	t.Cleanup(func() {
		transactionStopSmartDNS = oldStop
		transactionSmartDNSProcessRunning = oldRunning
		transactionReloadMihomo = oldReload
	})
	stopErr := errors.New("injected s6 stop failure")
	transactionStopSmartDNS = func() error { return stopErr }
	transactionSmartDNSProcessRunning = func() bool { return true }
	transactionReloadMihomo = func() error { return nil }

	writeRecoveryFixtureFile(t, filepath.Join(dir, "smartdns.conf"), []byte("uncommitted-smartdns"))
	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Existed: false},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller"), Existed: true},
	}
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransaction(); err == nil {
		t.Fatal("expected failure while residual SmartDNS process remains active")
	}
	if _, err := os.Stat(configTransactionRecoveryPath()); err != nil {
		t.Fatalf("recovery journal must remain for retry: %v", err)
	}
}


func TestRecoverInterruptedPerClientTransactionUsesIngressAwareHealthProbe(t *testing.T) {
	dir, _ := setupConfigTransactionFixture(t)
	oldDisabledPath := smartDNSDisabledPath
	smartDNSDisabledPath = filepath.Join(dir, "smartdns.disabled")
	t.Cleanup(func() { smartDNSDisabledPath = oldDisabledPath })

	oldConfig := []byte("proxy-server socks5://127.0.0.1:15000 -name s5m-smartdns-15000\\n")
	writeRecoveryFixtureFile(t, filepath.Join(dir, "smartdns.conf"), []byte("uncommitted-smartdns"))
	restartCalls, perClientProbeCalls := 0, 0
	transactionRestartSmartDNS = func() error { restartCalls++; return nil }
	transactionReloadMihomo = func() error { return nil }
	transactionWaitSmartDNSHealthy = func(time.Duration) bool {
		t.Fatal("per-client recovery must not use the shared loopback health probe")
		return false
	}
	transactionReadSmartDNSHostIngressAttestation = func() (smartDNSHostIngressAttestation, error) {
		return smartDNSHostIngressAttestation{
			Version: 1, UpdatedAt: time.Now().Unix(), Interface: "eth1",
			IPv4Address: "172.31.10.2", ClientCIDRs: []string{"192.168.50.0/24"},
			SourceIPPreserved: true, FirewallReady: true, FirewallPersistent: true,
			UDPReady: true, TCPReady: true,
		}, nil
	}
	transactionWaitSmartDNSPerClientHealthy = func(data []byte, attestation smartDNSHostIngressAttestation, timeout time.Duration) bool {
		perClientProbeCalls++
		if !bytes.Equal(data, oldConfig) {
			t.Fatalf("recovery probe received %q, want restored config %q", data, oldConfig)
		}
		if attestation.IPv4Address != "172.31.10.2" || timeout != 5*time.Second {
			t.Fatalf("recovery probe received wrong attestation/timeout: %#v %s", attestation, timeout)
		}
		return true
	}

	record := configTransactionRecoveryRecord{
		Version: 1, Phase: "prepared",
		SmartDNS: transactionRecoveryFile{Data: oldConfig, Existed: true},
		Mihomo: transactionRecoveryFile{Data: []byte("old-mihomo"), Existed: true},
		ManagedRoutes: transactionRecoveryFile{Data: []byte("old-routes"), Existed: true},
		Controller: transactionRecoveryFile{Data: []byte("old-controller"), Existed: true},
	}
	if err := writeConfigTransactionRecoveryRecord(record); err != nil {
		t.Fatal(err)
	}
	if err := recoverInterruptedConfigTransaction(); err != nil {
		t.Fatalf("recover per-client transaction: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "smartdns.conf"))
	if err != nil || !bytes.Equal(got, oldConfig) {
		t.Fatalf("recovered per-client SmartDNS config = %q, err=%v; want %q", got, err, oldConfig)
	}
	if restartCalls != 1 || perClientProbeCalls != 1 {
		t.Fatalf("per-client recovery must restart and run the contract-aware probe: restarts=%d probes=%d", restartCalls, perClientProbeCalls)
	}
	if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
		t.Fatalf("journal should be removed only after successful per-client recovery: %v", err)
	}
}


func TestReadConfigTransactionRecoveryRecordRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	journal := []byte(`{"version":1,"phase":"prepared","unexpected_runtime_override":true}`)
	if err := os.WriteFile(configTransactionRecoveryPath(), journal, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigTransactionRecoveryRecord(); err == nil {
		t.Fatal("recovery journal with unknown fields must be rejected")
	}
}

func TestReadConfigTransactionRecoveryRecordRejectsMultipleJSONValues(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	journal := []byte(`{"version":1,"phase":"prepared"} {"version":1,"phase":"committed"}`)
	if err := os.WriteFile(configTransactionRecoveryPath(), journal, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfigTransactionRecoveryRecord(); err == nil {
		t.Fatal("recovery journal with multiple JSON values must be rejected")
	}
}


func TestReadConfigTransactionRecoveryRecordRejectsIncompleteSnapshots(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	valid := `{"version":1,"phase":"prepared","smartdns":{"data":"","existed":false},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`
	cases := []struct {
		name string
		data string
	}{
		{name: "missing SmartDNS snapshot", data: `{"version":1,"phase":"prepared","mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "null SmartDNS snapshot", data: `{"version":1,"phase":"prepared","smartdns":null,"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "missing snapshot existed", data: `{"version":1,"phase":"prepared","smartdns":{"data":""},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "null data for existing snapshot", data: `{"version":1,"phase":"prepared","smartdns":{"data":null,"existed":true},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "snapshot not object", data: `{"version":1,"phase":"prepared","smartdns":[],"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "null version", data: `{"version":null,"phase":"prepared","smartdns":{"data":"","existed":false},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
		{name: "valid control", data: valid},
		{name: "null data for absent snapshot", data: `{"version":1,"phase":"prepared","smartdns":{"data":null,"existed":false},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(configTransactionRecoveryPath(), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := readConfigTransactionRecoveryRecord()
			if tc.name == "valid control" || tc.name == "null data for absent snapshot" {
				if err != nil { t.Fatalf("valid journal rejected: %v", err) }
			} else if err == nil {
				t.Fatal("incomplete recovery journal must be rejected")
			}
		})
	}
}

func TestReadConfigTransactionRecoveryRecordRejectsDuplicateJSONKeys(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	cases := []struct {
		name string
		data string
	}{
		{
			name: "duplicate top-level version",
			data: `{"version":1,"version":1,"phase":"prepared","smartdns":{"data":"","existed":false},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
		},
		{
			name: "duplicate nested existed",
			data: `{"version":1,"phase":"prepared","smartdns":{"data":"","existed":false,"existed":true},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(configTransactionRecoveryPath(), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readConfigTransactionRecoveryRecord(); err == nil {
				t.Fatal("recovery journal with duplicate JSON keys must be rejected")
			}
		})
	}
}


// JSON member names are compared after escape decoding. Otherwise an attacker
// could spell the same schema key in two different JSON encodings and rely on
// downstream decoders' last-key-wins behavior.
func TestReadConfigTransactionRecoveryRecordRejectsEscapedDuplicateJSONKeys(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	cases := []struct {
		name string
		data string
	}{
		{
			name: "escaped top-level alias",
			data: `{"version":1,"vers\u0069on":1,"phase":"prepared","smartdns":{"data":"","existed":false},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
		},
		{
			name: "escaped nested alias",
			data: `{"version":1,"phase":"prepared","smartdns":{"data":"","existed":false,"ex\u0069sted":true},"mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(configTransactionRecoveryPath(), []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readConfigTransactionRecoveryRecord(); err == nil {
				t.Fatal("recovery journal with escaped duplicate JSON keys must be rejected")
			}
		})
	}
}

func TestRejectDuplicateJSONKeysChecksNestedObjectsWithoutCrossObjectCollisions(t *testing.T) {
	if err := rejectDuplicateJSONKeys([]byte(`{"items":[{"name":"one"},{"name":"two"}]}`)); err != nil {
		t.Fatalf("same member name in separate objects should be accepted: %v", err)
	}
	if err := rejectDuplicateJSONKeys([]byte(`{"items":[{"name":"one","na\u006de":"two"}]}`)); err == nil {
		t.Fatal("escaped duplicate member in nested array object must be rejected")
	}
}


// TestConfigTransactionCrashSubprocessHelper exits without running defers at
// selected durable transaction boundaries. The parent test then starts a new
// Agent process path and verifies prepared rollback vs committed preservation.
func TestConfigTransactionCrashSubprocessHelper(t *testing.T) {
	if os.Getenv("S5M_TEST_CONFIG_TRANSACTION_CRASH_CHILD") != "1" {
		return
	}
	dir := os.Getenv("MIHOMO_HOME")
	if dir == "" {
		t.Fatal("MIHOMO_HOME is required")
	}
	smartDNSConfigPath = filepath.Join(dir, "smartdns.conf")
	stage := os.Getenv("S5M_TEST_CONFIG_TRANSACTION_CRASH_STAGE")

	transactionMergeMihomo = func(_ []byte, _ string) (bool, error) {
		if err := atomicWriteFile(mihomoConfigPath(), []byte("candidate-mihomo"), 0600); err != nil {
			return false, err
		}
		if err := atomicWriteFile(managedRouteCIDRsPath(), []byte("candidate-routes"), 0600); err != nil {
			return false, err
		}
		return true, nil
	}
	transactionReloadMihomo = func() error { return nil }
	transactionWaitSmartDNSHealthy = func(time.Duration) bool { return true }
	transactionApplySmartDNS = func(data []byte, _ bool) (string, error) {
		if err := atomicWriteFile(smartDNSConfigPath, data, 0600); err != nil {
			return "", err
		}
		if stage == "after-smartdns" {
			os.Exit(77)
		}
		return "", nil
	}
	transactionWriteControllerConfig = func(data []byte) error {
		if err := atomicWriteFile(controllerConfigPath(), data, 0600); err != nil {
			return err
		}
		if stage == "after-controller" {
			os.Exit(78)
		}
		return nil
	}
	actualWriteJournal := transactionWriteRecoveryRecord
	transactionWriteRecoveryRecord = func(record configTransactionRecoveryRecord) error {
		if err := actualWriteJournal(record); err != nil {
			return err
		}
		if stage == "after-commit" && record.Phase == "committed" {
			os.Exit(79)
		}
		return nil
	}

	if err := applyAgentConfigTransactionWithSmartDNSApply(
		[]byte("candidate-mihomo-yaml"),
		[]byte("candidate-smartdns"),
		true,
		"",
		false,
		[]byte("candidate-controller"),
		false,
		transactionApplySmartDNS,
		nil,
	); err != nil {
		t.Fatalf("run crash-injected joint transaction: %v", err)
	}
	t.Fatalf("crash injection stage %q did not terminate the child", stage)
}

func TestConfigTransactionCrashBoundariesRecoverAsAtomicSet(t *testing.T) {
	stages := []struct {
		name       string
		exitCode   int
		committed  bool
	}{
		{name: "after-smartdns", exitCode: 77},
		{name: "after-controller", exitCode: 78},
		{name: "after-commit", exitCode: 79, committed: true},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			dir, _ := setupConfigTransactionFixture(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestConfigTransactionCrashSubprocessHelper$")
			cmd.Env = append(os.Environ(),
				"S5M_TEST_CONFIG_TRANSACTION_CRASH_CHILD=1",
				"S5M_TEST_CONFIG_TRANSACTION_CRASH_STAGE="+stage.name,
				"MIHOMO_HOME="+dir,
			)
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != stage.exitCode {
				t.Fatalf("crash subprocess exit = %v, want code %d; output=%s", err, stage.exitCode, output)
			}

			// This is the same recovery entrypoint called before supervised
			// services start after a real Agent/container process restart.
			if err := recoverInterruptedConfigTransactionBeforeServices(); err != nil {
				t.Fatalf("recover %s transaction after process exit: %v", stage.name, err)
			}

			want := map[string]string{
				"smartdns.conf": "old-smartdns",
				"config.yaml": "old-mihomo",
				"controller-route-cidrs.json": "[\\"192.0.2.10/32\\"]",
				"controller-config.yaml": "old-controller-hash",
			}
			if stage.committed {
				want = map[string]string{
					"smartdns.conf": "candidate-smartdns",
					"config.yaml": "candidate-mihomo",
					"controller-route-cidrs.json": "candidate-routes",
					"controller-config.yaml": "candidate-controller",
				}
			}
			for name, expected := range want {
				got, readErr := os.ReadFile(filepath.Join(dir, name))
				if readErr != nil || string(got) != expected {
					t.Fatalf("%s after %s recovery = %q, err=%v; want %q", name, stage.name, got, readErr, expected)
				}
			}
			if _, err := os.Lstat(configTransactionRecoveryPath()); !os.IsNotExist(err) {
				t.Fatalf("%s recovery journal should be removed only after full reconciliation: %v", stage.name, err)
			}
			for _, name := range []string{"smartdns.conf.previous", "config.yaml.previous", "controller-route-cidrs.json.previous", "controller-config.yaml.previous"} {
				if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Fatalf("%s left transaction sidecar %s after reconciliation: %v", stage.name, name, err)
				}
			}
		})
	}
}
