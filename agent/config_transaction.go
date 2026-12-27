package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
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
	if errors.As(err, &rollbackErr) && (rollbackErr.state == "succeeded" || rollbackErr.state == "failed" || rollbackErr.state == "not_attempted") {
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
 transactionReloadMihomo = reloadMihomo // test seam only; V2 Apply never calls it
 transactionValidateMihomo = validateMihomoConfigOnDisk
 transactionWriteControllerConfig = writeControllerConfig
 transactionRemoveBackup = removeTransactionBackup
 transactionSnapshotFile = snapshotFileForTransaction
)

func applyAgentConfigTransaction(mihomoYAML []byte, centralURL string) error {
 return applyAgentConfigTransactionWithControllerPayload(mihomoYAML, centralURL, mihomoYAML)
}

func applyAgentConfigTransactionWithControllerPayload(mihomoYAML []byte, centralURL string, controllerPayload []byte) error {
 return applyAgentConfigTransactionWithOptions(mihomoYAML, centralURL, controllerPayload)
}

// A transaction covers only Mihomo's atomic config, managed-route state and
// the canonical controller payload hash. The durable journal is written before
// the first mutation and remains until Master acknowledges the exact terminal success/failure receipt.
func applyAgentConfigTransactionWithOptions(mihomoYAML []byte, centralURL string, controllerPayload []byte) error {
 if isRouterOSRuntime() {
  normalized, err := normalizeRouterOSRuntimeYAML(mihomoYAML)
  if err != nil { return fmt.Errorf("RouterOS Agent 拒绝不兼容的 Mihomo 配置: %w", err) }
  mihomoYAML = normalized
 }
	unlockConfig, lockErr := lockMihomoConfigApply(context.Background())
	if lockErr != nil {
		return fmt.Errorf("等待 Mihomo 配置事务锁失败: %w", lockErr)
	}
	defer unlockConfig()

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

 // V2 failure is terminal and fail-stop. Do not restore or reload the
 // previous policy: preserve the candidate/partial files and durable journal
 // as evidence until the failed receipt is persisted by the lifecycle layer.
 rollback := func(cause error) error {
  return &configTransactionRollbackError{
   cause: fmt.Errorf("%w；未执行回滚，候选现场与事务恢复记录已保留，运行时必须保持 Locked", cause),
   state: "not_attempted",
  }
 }
 if _, err := transactionMergeMihomo(mihomoYAML, centralURL); err != nil { return rollback(fmt.Errorf("写入候选 Mihomo 配置失败: %w", err)) }
 // Keep Mihomo stopped throughout Pending/Applied. Validate the exact on-disk
 // candidate offline; never hot-reload an unactivated policy.
 if err := transactionValidateMihomo(); err != nil { return rollback(fmt.Errorf("候选 Mihomo 配置离线校验失败: %w", err)) }
 if err := transactionWriteControllerConfig(controllerPayload); err != nil { return rollback(fmt.Errorf("提交主控配置哈希失败: %w", err)) }
 journal.Phase = "staged"
 if err := transactionWriteRecoveryRecord(journal); err != nil { return rollback(fmt.Errorf("持久化候选配置阶段失败: %w", err)) }
 // Preserve sidecars and journal until the exact terminal receipt is ACKed.
 return nil
}

// finalizeAgentConfigTransaction removes transaction-owned sidecars only after
// Master durably acknowledges the matching success/failure receipt.
func finalizeAgentConfigTransaction() error {
 configTransactionRecoveryMu.Lock()
 defer configTransactionRecoveryMu.Unlock()
 path := configTransactionRecoveryPath()
 if _, err := os.Lstat(path); os.IsNotExist(err) { return nil } else if err != nil { return err }
 var errs []error
 for _, target := range []string{mihomoConfigPath(), managedRouteCIDRsPath(), controllerConfigPath()} {
  if err := transactionRemoveBackup(target); err != nil { errs = append(errs, err) }
 }
 if len(errs) != 0 { return fmt.Errorf("清理已确认 Apply 事务备份失败，恢复记录保留: %w", errors.Join(errs...)) }
 if err := removeConfigTransactionRecoveryRecord(); err != nil { return fmt.Errorf("清理已确认 Apply 事务记录失败: %w", err) }
 return nil
}
