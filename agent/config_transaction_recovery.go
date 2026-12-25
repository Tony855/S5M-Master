package main

import (
 "bytes"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "os"
 "path/filepath"
 "sync"
)

const configTransactionRecoveryMaxBytes = 24 << 20

type transactionRecoveryFile struct {
 Data []byte `json:"data"`
 Existed bool `json:"existed"`
}

type configTransactionRecoveryRecord struct {
 Version int `json:"version"`
 Phase string `json:"phase"`
 Mihomo transactionRecoveryFile `json:"mihomo"`
 ManagedRoutes transactionRecoveryFile `json:"managed_routes"`
 Controller transactionRecoveryFile `json:"controller"`
}

var (
 configTransactionRecoveryMu sync.Mutex
 transactionWriteRecoveryRecord = writeConfigTransactionRecoveryRecord
 transactionRestoreFileSnapshot = restoreFileSnapshot
 transactionRemoveRecoveryJournal = os.Remove
 transactionSyncRecoveryDirectory = syncTransactionDirectory
)

func configTransactionRecoveryPath() string {
 return filepath.Join(mihomoHome(), ".s5m-config-transaction.json")
}

func writeConfigTransactionRecoveryRecord(record configTransactionRecoveryRecord) error {
 if record.Version != 1 || (record.Phase != "prepared" && record.Phase != "staged" && record.Phase != "committed") {
  return fmt.Errorf("配置事务恢复记录版本或阶段无效")
 }
 data, err := json.Marshal(record)
 if err != nil { return err }
 if len(data) == 0 || len(data) > configTransactionRecoveryMaxBytes { return fmt.Errorf("配置事务恢复记录超过大小限制") }
 return atomicWriteFile(configTransactionRecoveryPath(), data, 0600)
}

func removeConfigTransactionRecoveryRecord() error {
 path := configTransactionRecoveryPath()
 journal, err := readTransactionFileNoFollow(path, configTransactionRecoveryMaxBytes)
 if os.IsNotExist(err) { return nil }
 if err != nil { return fmt.Errorf("读取待清理的配置事务恢复记录失败: %w", err) }
 if err := transactionRemoveRecoveryJournal(path); err != nil {
  if os.IsNotExist(err) { return nil }
  return fmt.Errorf("删除配置事务恢复记录失败: %w", err)
 }
 if err := transactionSyncRecoveryDirectory(filepath.Dir(path)); err != nil {
  restoreErr := atomicWriteFile(path, journal, 0600)
  if restoreErr != nil { return errors.Join(fmt.Errorf("同步恢复记录目录失败: %w", err), fmt.Errorf("恢复待重试的配置事务记录失败: %w", restoreErr)) }
  return fmt.Errorf("同步恢复记录目录失败，已恢复记录以供重试: %w", err)
 }
 return nil
}

func isCanonicalAgentJSONMemberName(key string) bool {
 if key == "" { return false }
 for i := 0; i < len(key); i++ {
  c := key[i]
  if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') { return false }
 }
 return true
}

func rejectDuplicateJSONKeys(data []byte) error {
 decoder := json.NewDecoder(bytes.NewReader(data))
 var consume func() error
 consume = func() error {
  token, err := decoder.Token()
  if err != nil { return err }
  delim, ok := token.(json.Delim)
  if !ok { return nil }
  switch delim {
  case '{':
   seen := make(map[string]struct{})
   for decoder.More() {
    keyToken, err := decoder.Token()
    if err != nil { return err }
    key, ok := keyToken.(string)
    if !ok || !isCanonicalAgentJSONMemberName(key) { return fmt.Errorf("non-canonical JSON member") }
    if _, exists := seen[key]; exists { return fmt.Errorf("duplicate JSON member %q", key) }
    seen[key] = struct{}{}
    if err := consume(); err != nil { return err }
   }
   end, err := decoder.Token()
   if err != nil { return err }
   if end != json.Delim('}') { return fmt.Errorf("unterminated JSON object") }
  case '[':
   for decoder.More() { if err := consume(); err != nil { return err } }
   end, err := decoder.Token()
   if err != nil { return err }
   if end != json.Delim(']') { return fmt.Errorf("unterminated JSON array") }
  default:
   return fmt.Errorf("unexpected JSON delimiter %q", delim)
  }
  return nil
 }
 if err := consume(); err != nil { return err }
 if _, err := decoder.Token(); err != io.EOF {
  if err == nil { return fmt.Errorf("multiple JSON values") }
  return err
 }
 return nil
}

func validateRecoverySnapshot(raw json.RawMessage, name string) error {
 var snapshot map[string]json.RawMessage
 if err := json.Unmarshal(raw, &snapshot); err != nil { return fmt.Errorf("%s snapshot must be an object: %w", name, err) }
 if len(snapshot) != 2 { return fmt.Errorf("%s snapshot must contain data/existed only", name) }
 dataRaw, hasData := snapshot["data"]
 existedRaw, hasExisted := snapshot["existed"]
 if !hasData || !hasExisted || bytes.Equal(bytes.TrimSpace(existedRaw), []byte("null")) { return fmt.Errorf("%s snapshot is incomplete", name) }
 var existed bool
 if err := json.Unmarshal(existedRaw, &existed); err != nil { return fmt.Errorf("%s snapshot existed must be boolean", name) }
 if bytes.Equal(bytes.TrimSpace(dataRaw), []byte("null")) && existed { return fmt.Errorf("%s existing snapshot data cannot be null", name) }
 return nil
}

// Legacy prepared journals included a SmartDNS snapshot. It is validated but
// deliberately ignored: the new Agent no longer owns that service or file.
// Mihomo, managed routes and controller hash are still recovered atomically.
func validateConfigTransactionRecoveryShape(data []byte) (map[string]json.RawMessage, error) {
 if err := rejectDuplicateJSONKeys(data); err != nil { return nil, fmt.Errorf("invalid recovery JSON: %w", err) }
 var root map[string]json.RawMessage
 if err := json.Unmarshal(data, &root); err != nil { return nil, err }
 if len(root) != 5 && len(root) != 6 { return nil, fmt.Errorf("recovery journal has unexpected top-level fields") }
 for _, key := range []string{"version","phase","mihomo","managed_routes","controller"} {
  if raw, ok := root[key]; !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) { return nil, fmt.Errorf("missing required field %q", key) }
 }
 for _, key := range []string{"mihomo","managed_routes","controller"} {
  if err := validateRecoverySnapshot(root[key], key); err != nil { return nil, err }
 }
 if raw, ok := root["smartdns"]; ok {
  if err := validateRecoverySnapshot(raw, "legacy smartdns"); err != nil { return nil, err }
 }
 for key := range root {
  if key != "version" && key != "phase" && key != "mihomo" && key != "managed_routes" && key != "controller" && key != "smartdns" {
   return nil, fmt.Errorf("unknown recovery field %q", key)
  }
 }
 return root, nil
}

func readConfigTransactionRecoveryRecord() (configTransactionRecoveryRecord, error) {
 var record configTransactionRecoveryRecord
 data, err := readTransactionFileNoFollow(configTransactionRecoveryPath(), configTransactionRecoveryMaxBytes)
 if err != nil { return record, err }
 root, err := validateConfigTransactionRecoveryShape(data)
 if err != nil { return record, fmt.Errorf("配置事务恢复记录结构无效: %w", err) }
 // Remove the retired field before strict decoding. This accepts old volumes
 // without reintroducing SmartDNS state into the new runtime model.
 delete(root, "smartdns")
 normalized, err := json.Marshal(root)
 if err != nil { return record, err }
 decoder := json.NewDecoder(bytes.NewReader(normalized))
 decoder.DisallowUnknownFields()
 if err := decoder.Decode(&record); err != nil { return record, fmt.Errorf("解析配置事务恢复记录失败: %w", err) }
 if err := decoder.Decode(new(any)); err != io.EOF { return record, fmt.Errorf("配置事务恢复记录尾部数据无效") }
 if record.Version != 1 || (record.Phase != "prepared" && record.Phase != "staged" && record.Phase != "committed") { return record, fmt.Errorf("配置事务恢复记录版本或阶段无效") }
 for name, snapshot := range map[string]transactionRecoveryFile{"Mihomo":record.Mihomo,"managed routes":record.ManagedRoutes,"controller":record.Controller} {
  if len(snapshot.Data) > transactionSnapshotMaxBytes || (!snapshot.Existed && len(snapshot.Data) != 0) { return record, fmt.Errorf("%s snapshot content is invalid", name) }
 }
 return record, nil
}

func recoverInterruptedConfigTransaction() error {
 return recoverInterruptedConfigTransactionWithRuntimeChecks(true)
}

func recoverInterruptedConfigTransactionBeforeServices() error {
 return recoverInterruptedConfigTransactionWithRuntimeChecks(false)
}

func recoverInterruptedConfigTransactionWithRuntimeChecks(_ bool) error {
 configTransactionRecoveryMu.Lock()
 defer configTransactionRecoveryMu.Unlock()
 record, err := readConfigTransactionRecoveryRecord()
 if os.IsNotExist(err) { return nil }
 if err != nil { return fmt.Errorf("发现配置事务恢复记录但无法安全读取，拒绝继续启动: %w", err) }

 mihomoPath, managedPath, controllerPath := mihomoConfigPath(), managedRouteCIDRsPath(), controllerConfigPath()
 // A prepared journal means the candidate transaction was interrupted. V2
 // forbids restoring its previous snapshot as an active policy. Leave all
 // candidate/partial files untouched and terminalize the exact pending Apply
 // as failed before deleting any transaction evidence.
 if record.Phase == "prepared" || record.Phase == "staged" {
  state, stateErr := readAgentRuntimeLifecycleState()
  if stateErr != nil {
   return fmt.Errorf("read lifecycle state before reconciling interrupted Apply; transaction evidence retained: %w", stateErr)
  }
  switch {
  case state.Mode == agentRuntimeManagedPending:
   generation, requestID, digest := state.Generation, state.PendingRequestID, state.PendingPolicySHA256
   if err := finalizeInterruptedAgentManagedPolicyApply("not_attempted", "Agent restarted during Apply before authorized activation; data plane remains stopped"); err != nil {
    return fmt.Errorf("persist interrupted Managed Apply terminal receipt; transaction evidence retained: %w", err)
   }
   finalized, verifyErr := readAgentRuntimeLifecycleState()
   if verifyErr != nil || finalized.Mode != agentRuntimeLocked ||
    finalized.FailedApplyGeneration != generation || finalized.FailedApplyRequestID != requestID ||
    finalized.FailedApplyPolicySHA256 != digest || !finalized.FailedApplyReceiptPending {
    return fmt.Errorf("interrupted Apply failure receipt was not durably verified; transaction evidence retained: %w", verifyErr)
   }
   return nil
  case state.Mode == agentRuntimeLocked && state.FailedApplyReceiptPending &&
   state.FailedApplyGeneration > 0 && state.FailedApplyGeneration == state.Generation &&
   state.FailedApplyRequestID != "" && validAgentRuntimeSHA256(state.FailedApplyPolicySHA256, false):
   return nil
  case record.Phase == "staged" && (state.Mode == agentRuntimeManaged || state.Mode == agentRuntimeLocked) && state.ActivationReceiptPending:
   return nil
  case state.Mode == agentRuntimeManaged && record.Phase == "staged":
   // A staged Managed generation with no pending receipt has completed activation ACK.
  case state.Mode == agentRuntimeLocked && !state.FailedApplyReceiptPending && !state.ActivationReceiptPending:
   // Locked with no pending receipt remains fail-closed; finish interrupted cleanup.
  default:
   return fmt.Errorf("prepared/staged transaction has no matching durable lifecycle receipt; preserve journal and refuse startup")
  }
 }
 // Legacy committed journals are safe to clean. New staged journals reach
 // this block only after the exact terminal receipt latch has been cleared.
 for _, path := range []string{mihomoPath, managedPath, controllerPath} {
  if err := transactionRemoveBackup(path); err != nil {
   return fmt.Errorf("清理已终结事务的备份失败（恢复记录保留）: %w", err)
  }
 }
 if err := removeConfigTransactionRecoveryRecord(); err != nil {
  return fmt.Errorf("清理已终结事务的恢复记录失败: %w", err)
 }
 return nil
}
