package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"path/filepath"
)

const transactionSnapshotMaxBytes = 4 << 20

// configTransactionRollbackError carries the observed rollback outcome to the
// WebSocket ACK layer without changing the public transaction function APIs.
type configTransactionRollbackError struct {
	cause error
	state string
}

func (e *configTransactionRollbackError) Error() string { return e.cause.Error() }
func (e *configTransactionRollbackError) Unwrap() error { return e.cause }

func configTransactionRollbackState(err error) string {
	var rollbackErr *configTransactionRollbackError
	if errors.As(err, &rollbackErr) && (rollbackErr.state == "succeeded" || rollbackErr.state == "failed") {
		return rollbackErr.state
	}
	return "not_reported"
}

// readTransactionFileNoFollow reads only a bounded regular file and refuses
// symlinks. Transaction snapshots must never follow a replaced config/sidecar
// path outside the Agent data directory.
func readTransactionFileNoFollow(path string, maxBytes int64) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("事务快照路径不是普通文件")
	}
	if info.Size() < 0 || info.Size() > maxBytes {
		return nil, fmt.Errorf("事务快照文件超过 %d 字节", maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("事务快照文件超过 %d 字节", maxBytes)
	}
	return data, nil
}

// snapshotFileForTransaction preserves the exact previous bytes and whether
// the live file existed. The sidecar is durable before any live file changes.
func snapshotFileForTransaction(path string) ([]byte, bool, error) {
	data, err := readTransactionFileNoFollow(path, transactionSnapshotMaxBytes)
	if os.IsNotExist(err) {
		backupPath := path + ".previous"
		if removeErr := os.Remove(backupPath); removeErr == nil {
			if syncErr := syncTransactionDirectory(filepath.Dir(backupPath)); syncErr != nil {
				return nil, false, fmt.Errorf("同步过期事务备份目录失败: %w", syncErr)
			}
		} else if !os.IsNotExist(removeErr) {
			return nil, false, fmt.Errorf("清理过期事务备份失败: %w", removeErr)
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := writeTransactionBackupPreservingPrior(path+".previous", data, atomicWriteFile); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// writeTransactionBackupPreservingPrior keeps an existing recovery sidecar
// intact if writing its replacement fails at any point, including after rename
// but before the containing-directory fsync completes.
func writeTransactionBackupPreservingPrior(path string, data []byte, write func(string, []byte, os.FileMode) error) error {
	previous, readErr := readTransactionFileNoFollow(path, transactionSnapshotMaxBytes)
	previousExists := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("读取已有事务备份失败: %w", readErr)
	}
	if err := write(path, data, 0600); err != nil {
		var restoreErr error
		if previousExists {
			restoreErr = atomicWriteFile(path, previous, 0600)
		} else {
			restoreErr = os.Remove(path)
			if os.IsNotExist(restoreErr) {
				restoreErr = nil
			}
			if restoreErr == nil {
				restoreErr = syncTransactionDirectory(filepath.Dir(path))
			}
		}
		if restoreErr != nil {
			return fmt.Errorf("写入事务备份失败: %v；恢复原备份副本失败: %w", err, restoreErr)
		}
		return err
	}
	return nil
}

func syncTransactionDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func restoreFileSnapshot(path string, data []byte, existed bool) error {
	if existed {
		return atomicWriteFile(path, data, 0600)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func removeTransactionBackup(path string) error {
	if err := os.Remove(path + ".previous"); err != nil && !os.IsNotExist(err) {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}


var (
 transactionMergeMihomo = mergeConfigWithCentralURLLocked
 transactionReloadMihomo = reloadMihomo
 transactionWriteControllerConfig = writeControllerConfig
 transactionRemoveBackup = removeTransactionBackup
 transactionSnapshotFile = snapshotFileForTransaction
 transactionRestoreFileSnapshot = restoreFileSnapshot
 transactionProbeMihomoDNS = probeMihomoDNSFallback
)

func applyAgentConfigTransaction(mihomoYAML []byte, centralURL string) error {
 return applyAgentConfigTransactionWithControllerPayload(mihomoYAML, centralURL, mihomoYAML)
}

func applyAgentConfigTransactionWithFallbackProbe(mihomoYAML []byte, centralURL string, verifyFallbackDNS bool) error {
 return applyAgentConfigTransactionWithOptions(mihomoYAML, centralURL, mihomoYAML, verifyFallbackDNS)
}

func applyAgentConfigTransactionWithControllerPayload(mihomoYAML []byte, centralURL string, controllerPayload []byte) error {
 return applyAgentConfigTransactionWithOptions(mihomoYAML, centralURL, controllerPayload, false)
}

// A transaction covers only Mihomo's atomic config, managed-route state and
// the canonical controller payload hash. The durable journal is written before
// the first mutation, and remains until rollback or committed cleanup completes.
func applyAgentConfigTransactionWithOptions(mihomoYAML []byte, centralURL string, controllerPayload []byte, verifyFallbackDNS bool) error {
 if isRouterOSRuntime() {
  normalized, err := normalizeRouterOSRuntimeYAML(mihomoYAML)
  if err != nil { return fmt.Errorf("RouterOS Agent 拒绝不兼容的 Mihomo 配置: %w", err) }
  mihomoYAML = normalized
 }
 mihomoConfigApplyMu.Lock()
 defer mihomoConfigApplyMu.Unlock()

 mihomoPath := mihomoConfigPath()
 managedPath := managedRouteCIDRsPath()
 controllerPath := controllerConfigPath()
 prepared := []string{}
 cleanupPrepared := func(cause error) error {
  var errs []error
  for _, path := range prepared {
   if err := transactionRemoveBackup(path); err != nil { errs = append(errs, fmt.Errorf("清理事务备份 %s 失败: %w", filepath.Base(path), err)) }
  }
  if len(errs) != 0 { return fmt.Errorf("%w；事务预备清理失败: %w", cause, errors.Join(errs...)) }
  return cause
 }
 oldMihomo, hadMihomo, err := transactionSnapshotFile(mihomoPath)
 if err != nil { return fmt.Errorf("保存 Mihomo 事务回滚点失败: %w", err) }
 if !hadMihomo { return cleanupPrepared(fmt.Errorf("Mihomo 当前配置不存在，拒绝开始事务")) }
 prepared = append(prepared, mihomoPath)
 oldManaged, hadManaged, err := transactionSnapshotFile(managedPath)
 if err != nil { return cleanupPrepared(fmt.Errorf("保存 managed CIDR 事务回滚点失败: %w", err)) }
 if hadManaged { prepared = append(prepared, managedPath) }
 oldController, hadController, err := transactionSnapshotFile(controllerPath)
 if err != nil { return cleanupPrepared(fmt.Errorf("保存主控配置哈希事务回滚点失败: %w", err)) }
 if hadController { prepared = append(prepared, controllerPath) }

 journal := configTransactionRecoveryRecord{
  Version: 1, Phase: "prepared",
  Mihomo: transactionRecoveryFile{Data: oldMihomo, Existed: hadMihomo},
  ManagedRoutes: transactionRecoveryFile{Data: oldManaged, Existed: hadManaged},
  Controller: transactionRecoveryFile{Data: oldController, Existed: hadController},
 }
 if err := transactionWriteRecoveryRecord(journal); err != nil {
  return cleanupPrepared(fmt.Errorf("持久化配置事务恢复记录失败，拒绝修改运行配置: %w", err))
 }

 rollback := func(cause error) error {
  var rollbackErrors []error
  journal.Phase = "prepared"
  if err := transactionWriteRecoveryRecord(journal); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("重置事务恢复阶段失败: %w", err)) }
  if err := atomicWriteFile(mihomoPath+".previous", oldMihomo, 0600); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("重建 Mihomo 回滚备份失败: %w", err)) }
  if err := transactionRestoreFileSnapshot(mihomoPath, oldMihomo, hadMihomo); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("恢复 Mihomo 配置失败: %w", err)) }
  if err := transactionRestoreFileSnapshot(managedPath, oldManaged, hadManaged); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("恢复 managed CIDR 记录失败: %w", err)) }
  if err := transactionRestoreFileSnapshot(controllerPath, oldController, hadController); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("恢复主控配置哈希失败: %w", err)) }
  if err := transactionReloadMihomo(); err != nil { rollbackErrors = append(rollbackErrors, fmt.Errorf("回滚后的 Mihomo 未通过运行规则验证: %w", err)) }
  if len(rollbackErrors) != 0 {
   return &configTransactionRollbackError{cause: fmt.Errorf("%w；回滚存在错误，恢复记录保留供下次启动重试: %w", cause, errors.Join(rollbackErrors...)), state:"failed"}
  }
  if err := removeConfigTransactionRecoveryRecord(); err != nil {
   return &configTransactionRollbackError{cause: fmt.Errorf("%w；配置已恢复，但清理事务恢复记录失败: %w", cause, err), state:"failed"}
  }
  return &configTransactionRollbackError{cause:cause,state:"succeeded"}
 }
 if _, err := transactionMergeMihomo(mihomoYAML, centralURL); err != nil { return rollback(fmt.Errorf("应用 Mihomo 配置失败: %w", err)) }
 if err := transactionReloadMihomo(); err != nil { return rollback(fmt.Errorf("Mihomo 事务健康检查失败: %w", err)) }
 if verifyFallbackDNS && (transactionProbeMihomoDNS == nil || !transactionProbeMihomoDNS(mihomoYAML)) {
  return rollback(fmt.Errorf("Mihomo DNS A/AAAA 实际查询探测失败"))
 }
 if err := transactionWriteControllerConfig(controllerPayload); err != nil { return rollback(fmt.Errorf("提交主控配置哈希失败: %w", err)) }
 journal.Phase = "committed"
 if err := transactionWriteRecoveryRecord(journal); err != nil { return rollback(fmt.Errorf("提交配置事务恢复记录失败: %w", err)) }
 var cleanupErrors []error
 for _, path := range []string{mihomoPath, managedPath, controllerPath} {
  if err := transactionRemoveBackup(path); err != nil { cleanupErrors = append(cleanupErrors, err) }
 }
 if len(cleanupErrors) != 0 {
  fmt.Printf("Mihomo 配置已提交，但事务备份清理失败；保留提交记录等待启动恢复重试: %v\\n", errors.Join(cleanupErrors...))
  return nil
 }
 if err := removeConfigTransactionRecoveryRecord(); err != nil { fmt.Printf("Mihomo 配置已提交，但清理恢复记录失败: %v\\n", err) }
 return nil
}
