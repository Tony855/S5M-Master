package main

import (
 "bytes"
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "gopkg.in/yaml.v3"
)

func TestSnapshotFileForTransactionPreservesExactPreviousBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	old := []byte("{\n  \"cidrs\": [\"198.51.100.8/32\"]\n}\n")
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}

	got, existed, err := snapshotFileForTransaction(path)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if !existed || !bytes.Equal(got, old) {
		t.Fatalf("snapshot mismatch: existed=%v got=%q", existed, got)
	}
	backup, err := os.ReadFile(path + ".previous")
	if err != nil {
		t.Fatalf("read durable snapshot: %v", err)
	}
	if !bytes.Equal(backup, old) {
		t.Fatalf("backup mismatch: got %q want %q", backup, old)
	}
}

func TestSnapshotFileForTransactionRecordsMissingFileAndRemovesStaleBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path+".previous", []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}

	got, existed, err := snapshotFileForTransaction(path)
	if err != nil {
		t.Fatalf("snapshot missing file: %v", err)
	}
	if existed || got != nil {
		t.Fatalf("expected absent snapshot, existed=%v data=%q", existed, got)
	}
	if _, err := os.Lstat(path + ".previous"); !os.IsNotExist(err) {
		t.Fatalf("stale backup must be removed, Lstat error=%v", err)
	}
}

func TestRestoreFileSnapshotRestoresExactBytesAndRemovesFirstInstall(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	old := []byte("old state\n")
	if err := os.WriteFile(path, []byte("candidate state"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := restoreFileSnapshot(path, old, true); err != nil {
		t.Fatalf("restore old state: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, old) {
		t.Fatalf("restored bytes differ: got %q want %q", got, old)
	}
	if err := restoreFileSnapshot(path, nil, false); err != nil {
		t.Fatalf("restore first-install absence: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("first-install rollback must remove the file, Lstat error=%v", err)
	}
}

func TestRemoveTransactionBackupDeletesSidecar(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path+".previous", []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeTransactionBackup(path); err != nil {
		t.Fatalf("remove transaction backup: %v", err)
	}
	if _, err := os.Lstat(path + ".previous"); !os.IsNotExist(err) {
		t.Fatalf("transaction backup should be removed, Lstat error=%v", err)
	}
}



func setupConfigTransactionFixture(t *testing.T) string {
 t.Helper()
 dir := t.TempDir()
 t.Setenv("MIHOMO_HOME",dir)
 oldMerge,oldReload,oldValidate := transactionMergeMihomo,transactionReloadMihomo,transactionValidateMihomo
 oldWrite,oldRemove,oldSnapshot := transactionWriteControllerConfig,transactionRemoveBackup,transactionSnapshotFile
 oldRestore,oldJournal := transactionRestoreFileSnapshot,transactionWriteRecoveryRecord
 t.Cleanup(func(){
  transactionMergeMihomo,transactionReloadMihomo,transactionValidateMihomo=oldMerge,oldReload,oldValidate
  transactionWriteControllerConfig,transactionRemoveBackup,transactionSnapshotFile=oldWrite,oldRemove,oldSnapshot
  transactionRestoreFileSnapshot,transactionWriteRecoveryRecord=oldRestore,oldJournal
 })
 for name,data := range map[string][]byte{
  "config.yaml":[]byte("old-mihomo"),
  "controller-route-cidrs.json":[]byte("[\"192.0.2.10/32\"]"),
  "controller-config.yaml":[]byte("old-controller-hash"),
 } {
  if err:=os.WriteFile(filepath.Join(dir,name),data,0600);err!=nil {t.Fatal(err)}
 }
 return dir
}

func setSuccessfulMihomoTransactionSeams(t *testing.T) {
 t.Helper()
 transactionMergeMihomo=func(data []byte,_ string)(bool,error){
  if err:=atomicWriteFile(mihomoConfigPath(),data,0600);err!=nil{return false,err}
  if err:=atomicWriteFile(managedRouteCIDRsPath(),[]byte("[\"198.51.100.44/32\"]"),0600);err!=nil{return false,err}
  return true,nil
 }
 transactionReloadMihomo=func()error{return errors.New("reload must not be called during Pending")}
 transactionValidateMihomo=func()error{return nil}
 transactionWriteControllerConfig=func(data []byte)error{return atomicWriteFile(controllerConfigPath(),data,0600)}
}

func TestRouterOSProductionConfigTransactionKeepsTUNRouteOptionsDisabled(t *testing.T) {
	dir := setupConfigTransactionFixture(t)
	t.Setenv("S5M_ROUTEROS", "1")
	originalTUNProbe := routerOSTUNCapabilityProbe
	originalTUNCreationProbe := routerOSTUNCreationCapabilityProbe
	routerOSTUNCapabilityProbe = func() bool { return true }
	routerOSTUNCreationCapabilityProbe = func() bool { return true }
	t.Cleanup(func() {
		routerOSTUNCapabilityProbe = originalTUNProbe
		routerOSTUNCreationCapabilityProbe = originalTUNCreationProbe
	})
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	fakeMihomo := filepath.Join(binDir, "mihomo")
	if err := os.WriteFile(fakeMihomo, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}

	oldConfig := []byte(`secret: local-secret
mode: rule
tun:
  enable: false
  route-exclude-address: []
dns:
  enable: true
  listen: 127.0.0.1:5353
rules:
  - MATCH,DIRECT
`)
	if err := os.WriteFile(mihomoConfigPath(), oldConfig, 0600); err != nil {
		t.Fatal(err)
	}

	transactionMergeMihomo = mergeConfigWithCentralURLLocked
	transactionValidateMihomo = validateMihomoConfigOnDisk
	transactionWriteControllerConfig = writeControllerConfig
	transactionSnapshotFile = snapshotFileForTransaction
	transactionRemoveBackup = removeTransactionBackup
	transactionRestoreFileSnapshot = restoreFileSnapshot
	transactionWriteRecoveryRecord = writeConfigTransactionRecoveryRecord

	controllerPayload := []byte(`secret: controller-secret
mode: rule
tun:
  enable: true
  auto-route: true
  route-exclude-address:
    - 192.0.2.0/24
dns:
  enable: true
  listen: 0.0.0.0:53
  nameserver:
    - tls://1.1.1.1
rules:
  - MATCH,PROXY
`)
	if err := applyAgentConfigTransaction(controllerPayload, "https://203.0.113.8"); err != nil {
		t.Fatalf("production RouterOS config transaction: %v", err)
	}

	runtimeYAML, err := os.ReadFile(mihomoConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	var runtimeConfig map[string]interface{}
	if err := yaml.Unmarshal(runtimeYAML, &runtimeConfig); err != nil {
		t.Fatalf("decode runtime YAML: %v", err)
	}
	tun, ok := runtimeConfig["tun"].(map[string]interface{})
	if !ok || tun["enable"] != true || tun["device"] != "mihomo-tun" || tun["stack"] != "gvisor" {
		t.Fatalf("RouterOS must enable the managed gVisor TUN: %#v", runtimeConfig["tun"])
	}
	for key, want := range map[string]any{"auto-route": false, "auto-redirect": false, "auto-detect-interface": false, "strict-route": false} {
		if tun[key] != want { t.Errorf("RouterOS TUN %s = %#v, want %#v", key, tun[key], want) }
	}
	for _, key := range []string{"route-exclude-address", "route-exclude-address6"} {
		if _, exists := tun[key]; exists {
			t.Errorf("RouterOS production transaction reintroduced forbidden TUN key %q: %#v", key, tun)
		}
	}
	if got := fmt.Sprint(tun["dns-hijack"]); got != "[any:53 tcp://any:53]" {
		t.Errorf("RouterOS DNS hijack = %s, want UDP and TCP port 53", got)
	}
	dns, ok := runtimeConfig["dns"].(map[string]interface{})
	if !ok || dns["listen"] != "192.168.16.254:53" || dns["ipv6"] != false {
		t.Errorf("RouterOS IPv4 LAN DNS policy mismatch: %#v", runtimeConfig["dns"])
	}
	if runtimeConfig["secret"] != "local-secret" {
		t.Fatalf("runtime Mihomo secret = %#v, want preserved local secret", runtimeConfig["secret"])
	}
	controllerOnDisk, err := os.ReadFile(controllerConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(controllerOnDisk, controllerPayload) {
		t.Fatalf("controller payload bytes changed: got %q want %q", controllerOnDisk, controllerPayload)
	}
	hashSource, err := configHashSource()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hashSource, controllerPayload) {
		t.Fatalf("controller hash source is not the exact acknowledged payload: %q", hashSource)
	}
}

func TestStandardProductionConfigTransactionEnforcesManagedDNSAndV2NetDirectForIPController(t *testing.T) {
	dir := setupConfigTransactionFixture(t)
	t.Setenv("S5M_ROUTEROS", "0")
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	fakeMihomo := filepath.Join(binDir, "mihomo")
	if err := os.WriteFile(fakeMihomo, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}

	oldBinaryPathOverride := mihomoBinaryPathOverrideForTest
	mihomoBinaryPathOverrideForTest = func() string { return fakeMihomo }
	t.Cleanup(func() { mihomoBinaryPathOverrideForTest = oldBinaryPathOverride })

	oldConfig := []byte(`secret: local-secret
mode: rule
tun:
  enable: true
dns:
  enable: true
  listen: 127.0.0.1:5353
rules:
  - MATCH,REJECT
`)
	if err := os.WriteFile(mihomoConfigPath(), oldConfig, 0600); err != nil {
		t.Fatal(err)
	}

	transactionMergeMihomo = mergeConfigWithCentralURLLocked
	transactionValidateMihomo = validateMihomoConfigOnDisk
	transactionWriteControllerConfig = writeControllerConfig
	transactionSnapshotFile = snapshotFileForTransaction
	transactionRemoveBackup = removeTransactionBackup
	transactionRestoreFileSnapshot = restoreFileSnapshot
	transactionWriteRecoveryRecord = writeConfigTransactionRecoveryRecord

	controllerPayload := []byte(`secret: controller-secret
mode: rule
tun:
  enable: true
  stack: system
  auto-route: true
  auto-detect-interface: true
dns:
  enable: true
  listen: 127.0.0.1:5353
  default-nameserver:
    - tls://223.5.5.5
    - tls://223.6.6.6
  nameserver:
    - "https://dns.example/dns-query#PROXY"
  nameserver-policy:
    "geosite:cn":
      - "https://dns.example/dns-query#PROXY"
    "+.v2net.cc":
      - "https://dns.example/dns-query#PROXY"
  fallback:
    - "https://fallback.example/dns-query"
  fallback-filter:
    geoip: true
rules:
  - MATCH,PROXY
`)
	if err := applyAgentConfigTransaction(controllerPayload, "https://203.0.113.8"); err != nil {
		t.Fatalf("production standard config transaction: %v", err)
	}

	runtimeYAML, err := os.ReadFile(mihomoConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	var runtimeConfig map[string]interface{}
	if err := yaml.Unmarshal(runtimeYAML, &runtimeConfig); err != nil {
		t.Fatalf("decode runtime YAML: %v", err)
	}
	if runtimeConfig["secret"] != "local-secret" {
		t.Fatalf("runtime Mihomo secret = %#v, want preserved local secret", runtimeConfig["secret"])
	}
	tun, ok := runtimeConfig["tun"].(map[string]interface{})
	if !ok || tun["enable"] != true {
		t.Fatalf("standard Agent TUN must remain enabled: %#v", runtimeConfig["tun"])
	}

	dns, ok := runtimeConfig["dns"].(map[string]interface{})
	if !ok || dns["enable"] != true || dns["respect-rules"] != true {
		t.Fatalf("standard Agent DNS must be enabled and respect routing rules: %#v", runtimeConfig["dns"])
	}
	if _, exists := dns["fallback"]; exists {
		t.Fatalf("unmanaged DNS fallback survived production normalization: %#v", dns["fallback"])
	}
	if _, exists := dns["fallback-filter"]; exists {
		t.Fatalf("unmanaged DNS fallback-filter survived production normalization: %#v", dns["fallback-filter"])
	}
	policy, ok := dns["nameserver-policy"].(map[string]interface{})
	if !ok {
		t.Fatalf("managed encrypted nameserver policy missing: %#v", dns["nameserver-policy"])
	}
	if _, exists := policy["+.v2net.cc"]; exists {
		t.Fatalf("v2net.cc must not receive a dedicated nameserver policy: %#v", policy)
	}
	if _, exists := policy["geosite:cn"]; !exists {
		t.Fatalf("unrelated managed encrypted DNS policy was lost: %#v", policy)
	}
	for _, field := range []string{"default-nameserver", "proxy-server-nameserver"} {
		servers, ok := dns[field].([]interface{})
		if !ok || len(servers) != 2 || servers[0] != "tls://223.5.5.5" || servers[1] != "tls://223.6.6.6" {
			t.Fatalf("%s = %#v, want the two literal-IP DoT bootstrap resolvers", field, dns[field])
		}
	}
	filterMode, _ := dns["fake-ip-filter-mode"].(string)
	if !strings.EqualFold(filterMode, "blacklist") {
		t.Fatalf("fake-ip-filter-mode = %#v, want blacklist", dns["fake-ip-filter-mode"])
	}

	rules, ok := runtimeConfig["rules"].([]interface{})
	if !ok {
		t.Fatalf("runtime rules missing: %#v", runtimeConfig["rules"])
	}
	rulePositions := make(map[string]int, len(rules))
	for i, raw := range rules {
		if value, ok := raw.(string); ok {
			rulePositions[value] = i
		}
	}
	for _, required := range []string{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve",
		"IP-CIDR,223.6.6.6/32,DIRECT,no-resolve",
	} {
		if _, exists := rulePositions[required]; !exists {
			t.Fatalf("required production DNS/controller routing rule %q missing: %#v", required, rules)
		}
	}
	if rulePositions["DOMAIN-SUFFIX,v2net.cc,DIRECT"] >= rulePositions["MATCH,PROXY"] {
		t.Fatalf("v2net.cc DIRECT exception must precede the terminal proxy rule: %#v", rules)
	}

	controllerOnDisk, err := os.ReadFile(controllerConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(controllerOnDisk, controllerPayload) {
		t.Fatalf("controller payload bytes changed: got %q want %q", controllerOnDisk, controllerPayload)
	}
	hashSource, err := configHashSource()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hashSource, controllerPayload) {
		t.Fatalf("controller hash source is not the exact acknowledged payload: %q", hashSource)
	}
}

func TestConfigTransactionCommitsMihomoRoutesAndControllerHash(t *testing.T) {
 dir:=setupConfigTransactionFixture(t)
 setSuccessfulMihomoTransactionSeams(t)
 payload:=[]byte("controller-payload")
 if err:=applyAgentConfigTransactionWithControllerPayload([]byte("candidate-mihomo"),"https://master.example",payload);err!=nil{t.Fatal(err)}
 for name,want:=range map[string]string{
  "config.yaml":"candidate-mihomo",
  "controller-route-cidrs.json":"[\"198.51.100.44/32\"]",
  "controller-config.yaml":string(payload),
 }{
  got,err:=os.ReadFile(filepath.Join(dir,name));if err!=nil||string(got)!=want{t.Fatalf("%s=%q err=%v want=%q",name,got,err,want)}
  if _,err:=os.Lstat(filepath.Join(dir,name)+".previous");err!=nil{t.Fatalf("%s backup must remain until terminal receipt ACK: %v",name,err)}
 }
 record,err:=readConfigTransactionRecoveryRecord();if err!=nil||record.Phase!="staged"{t.Fatalf("staged journal=%+v err=%v",record,err)}
 if err:=finalizeAgentConfigTransaction();err!=nil{t.Fatalf("finalize acknowledged transaction: %v",err)}
 for _,name:=range []string{"config.yaml","controller-route-cidrs.json","controller-config.yaml"}{if _,err:=os.Lstat(filepath.Join(dir,name)+".previous");!os.IsNotExist(err){t.Fatalf("%s backup remains after finalization: %v",name,err)}}
 if _,err:=os.Lstat(configTransactionRecoveryPath());!os.IsNotExist(err){t.Fatalf("journal remains after finalization: %v",err)}
}

func TestConfigTransactionFailurePreservesCandidateAndDoesNotReloadOldPolicy(t *testing.T) {
 dir:=setupConfigTransactionFixture(t)
 setSuccessfulMihomoTransactionSeams(t)
 validations:=0
 transactionValidateMihomo=func()error{validations++;return errors.New("offline candidate validation failed")}
 reloads:=0
 transactionReloadMihomo=func()error{reloads++;return errors.New("unexpected reload")}
 err:=applyAgentConfigTransaction([]byte("candidate-mihomo"),"")
 if err==nil||configTransactionRollbackState(err)!="not_attempted"{t.Fatalf("expected fail-stop receipt, got %v",err)}
 if validations!=1||reloads!=0{t.Fatalf("validation calls=%d reload calls=%d; want 1/0",validations,reloads)}
 for name,want:=range map[string]string{
  "config.yaml":"candidate-mihomo",
  "controller-route-cidrs.json":"[\"198.51.100.44/32\"]",
  "controller-config.yaml":"old-controller-hash",
 }{
  got,readErr:=os.ReadFile(filepath.Join(dir,name));if readErr!=nil||string(got)!=want{t.Fatalf("%s candidate state mismatch: %q err=%v want=%q",name,got,readErr,want)}
 }
 if _,statErr:=os.Stat(configTransactionRecoveryPath());statErr!=nil{t.Fatalf("failed Apply journal must remain: %v",statErr)}
}

func TestConfigTransactionMergeFailureDoesNotAttemptRollback(t *testing.T) {
 setupConfigTransactionFixture(t)
 setSuccessfulMihomoTransactionSeams(t)
 transactionMergeMihomo=func([]byte,string)(bool,error){return false,errors.New("merge failed")}
 reloads:=0
 transactionReloadMihomo=func()error{reloads++;return nil}
 err:=applyAgentConfigTransaction([]byte("candidate-mihomo"),"")
 if err==nil||configTransactionRollbackState(err)!="not_attempted"{t.Fatalf("expected not_attempted, got %v",err)}
 if reloads!=0{t.Fatalf("merge failure must not reload any policy, got %d",reloads)}
 if _,statErr:=os.Stat(configTransactionRecoveryPath());statErr!=nil{t.Fatalf("failed Apply journal must remain: %v",statErr)}
}

func TestConfigTransactionDoesNotMutateBeforeJournalIsDurable(t *testing.T) {
 dir:=setupConfigTransactionFixture(t)
 setSuccessfulMihomoTransactionSeams(t)
 journalErr:=errors.New("journal fsync failed")
 transactionWriteRecoveryRecord=func(configTransactionRecoveryRecord)error{return journalErr}
 mergeCalls:=0
 transactionMergeMihomo=func([]byte,string)(bool,error){mergeCalls++;return true,nil}
 err:=applyAgentConfigTransaction([]byte("candidate"),"")
 if !errors.Is(err,journalErr){t.Fatalf("expected journal failure, got %v",err)}
 if mergeCalls!=0{t.Fatalf("Mihomo mutated before journal durability: %d",mergeCalls)}
 got,readErr:=os.ReadFile(filepath.Join(dir,"config.yaml"))
 if readErr!=nil||string(got)!="old-mihomo"{t.Fatalf("config changed before journal: %q %v",got,readErr)}
}

func TestConfigTransactionRollbackStateReportsOnlyObservedOutcomes(t *testing.T) {
 if got:=configTransactionRollbackState(errors.New("unclassified"));got!="not_reported"{t.Fatalf("got %q",got)}
 if got:=configTransactionRollbackState(&configTransactionRollbackError{cause:errors.New("failed"),state:"succeeded"});got!="succeeded"{t.Fatalf("got %q",got)}
 if got:=configTransactionRollbackState(&configTransactionRollbackError{cause:errors.New("failed"),state:"failed"});got!="failed"{t.Fatalf("got %q",got)}
 if got:=configTransactionRollbackState(&configTransactionRollbackError{cause:errors.New("failed"),state:"not_attempted"});got!="not_attempted"{t.Fatalf("got %q",got)}
}
