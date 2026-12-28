package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const maxPostgresBackupSize = int64(128 << 20)

var errPostgresRestoreInProgress = errors.New("PostgreSQL restore already in progress")

func postgresRestoreRecoveryContext() (context.Context, context.CancelFunc) {
	// Client disconnects and request deadlines must not cancel database recovery.
	return context.WithTimeout(context.Background(), 2*time.Minute)
}

func execPostgresRestoreRecovery(conn *sql.Conn, statement string) (sql.Result, error) {
	ctx, cancel := postgresRestoreRecoveryContext()
	defer cancel()
	return conn.ExecContext(ctx, statement)
}

type postgresRestoreRecoveryStep struct {
	stage     string
	statement string
}

// rollbackPostgresRestore aggregates every compensating SQL failure and never
// reopens the runtime Store unless all database recovery steps succeeded.
func rollbackPostgresRestore(
	recoverStep func(string, string) error,
	reopenStore func() error,
	steps ...postgresRestoreRecoveryStep,
) error {
	var recoveryErrors []error
	for _, step := range steps {
		if err := recoverStep(step.stage, step.statement); err != nil {
			recoveryErrors = append(recoveryErrors, fmt.Errorf("%s: %w", step.stage, err))
		}
	}
	if len(recoveryErrors) > 0 {
		return errors.Join(recoveryErrors...)
	}
	if reopenStore != nil {
		if err := reopenStore(); err != nil {
			return fmt.Errorf("reopen PostgreSQL Store after rollback: %w", err)
		}
	}
	return nil
}

// acquirePostgresRestoreLock serializes restore/swap operations for one target
// database across all server processes sharing the PostgreSQL instance.
func acquirePostgresRestoreLock(ctx context.Context, db *sql.DB, targetName string) (*sql.Conn, func(), error) {
	// A failed unlock must not return a still-locked session to the pool.
	db.SetMaxIdleConns(0)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	key := "s5m-postgres-restore:" + targetName
	var acquired bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, key).Scan(&acquired); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if !acquired {
		_ = conn.Close()
		return nil, nil, errPostgresRestoreInProgress
	}

	var once sync.Once
	release := func() {
		once.Do(func() {
			unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var unlocked bool
			if err := conn.QueryRowContext(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key).Scan(&unlocked); err != nil {
				slog.Error("failed to release PostgreSQL restore advisory lock", "error", err)
			} else if !unlocked {
				slog.Error("PostgreSQL restore advisory lock was not held during release")
			}
			if err := conn.Close(); err != nil {
				slog.Error("failed to close PostgreSQL restore lock connection", "error", err)
			}
		})
	}
	return conn, release, nil
}

func postgresDatabaseURL(raw, databaseName string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" && u.Scheme != "postgresql" || u.Host == "" {
		return "", fmt.Errorf("PostgreSQL URL 无效")
	}
	if strings.TrimSpace(databaseName) == "" || strings.Contains(databaseName, "/") {
		return "", fmt.Errorf("PostgreSQL 数据库名无效")
	}
	u.Path = "/" + databaseName
	return u.String(), nil
}

func postgresURLParts(raw string) (databaseName, username string, parsed *url.URL, err error) {
	parsed, err = url.Parse(raw)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" || parsed.Host == "" {
		return "", "", nil, fmt.Errorf("PostgreSQL URL 无效")
	}
	databaseName = strings.TrimPrefix(parsed.Path, "/")
	if databaseName == "" || strings.Contains(databaseName, "/") {
		return "", "", nil, fmt.Errorf("PostgreSQL URL 必须包含单一数据库名")
	}
	if parsed.User == nil {
		return "", "", nil, fmt.Errorf("PostgreSQL URL 缺少数据库用户名")
	}
	username = parsed.User.Username()
	if username == "" {
		return "", "", nil, fmt.Errorf("PostgreSQL URL 缺少数据库用户名")
	}
	return databaseName, username, parsed, nil
}

// postgresCLIURL removes the password from process arguments and passes it
// through the child process environment instead.
func postgresCLIURL(raw string) (string, []string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return "", nil, fmt.Errorf("PostgreSQL URL 无效")
	}
	username := u.User.Username()
	password, hasPassword := u.User.Password()
	u.User = url.User(username)
	env := []string{}
	if hasPassword {
		env = append(env, "PGPASSWORD="+password)
	}
	return u.String(), env, nil
}

func runPostgresCLI(ctx context.Context, name string, args []string, databaseURL string) error {
	cliURL, extraEnv, err := postgresCLIURL(databaseURL)
	if err != nil {
		return err
	}
	args = append([]string{"--dbname", cliURL}, args...)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		// Do not echo command arguments: the DSN may contain non-secret routing data.
		return fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (a *App) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil || !u.Enabled {
		writeErr(w, http.StatusUnauthorized, "未登录或账号已禁用")
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "需要管理员权限")
		return
	}
	if err := os.MkdirAll(a.cfg.BackupDir, 0o700); err != nil { writeErr(w, http.StatusInternalServerError, "创建备份目录失败"); return }
	tmp, err := os.CreateTemp(a.cfg.BackupDir, ".s5m-postgres-backup-*.dump")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建 PostgreSQL 备份临时文件失败")
		return
	}
	path := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(path)
		writeErr(w, http.StatusInternalServerError, "设置备份文件权限失败")
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		writeErr(w, http.StatusInternalServerError, "准备备份文件失败")
		return
	}
	defer os.Remove(path)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	if err := runPostgresCLI(ctx, "pg_dump", []string{"--format=custom", "--no-owner", "--no-privileges", "--file", path}, a.cfg.DatabaseURL); err != nil {
		slog.Error("PostgreSQL backup failed", "error", err)
		writeErr(w, http.StatusInternalServerError, "PostgreSQL 数据库备份失败")
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || info.Size() > maxPostgresBackupSize {
		writeErr(w, http.StatusInternalServerError, "PostgreSQL 备份为空或超过 128 MiB 限制")
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=s5m_master_postgres_backup.dump")
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
}

func (a *App) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil || !u.Enabled {
		writeErr(w, http.StatusUnauthorized, "未登录或账号已禁用")
		return
	}
	if u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "需要管理员权限")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPostgresBackupSize+(1<<20))
	file, _, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "上传失败：请提供 PostgreSQL custom-format 备份文件")
		return
	}
	defer file.Close()
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err := os.MkdirAll(a.cfg.BackupDir, 0o700); err != nil { writeErr(w, http.StatusInternalServerError, "创建恢复目录失败"); return }
	tmp, err := os.CreateTemp(a.cfg.BackupDir, ".s5m-postgres-restore-*.dump")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建恢复临时文件失败")
		return
	}
	archivePath := tmp.Name()
	defer os.Remove(archivePath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		writeErr(w, http.StatusInternalServerError, "设置恢复文件权限失败")
		return
	}
	written, err := io.Copy(tmp, io.LimitReader(file, maxPostgresBackupSize+1))
	if err != nil || written == 0 || written > maxPostgresBackupSize {
		_ = tmp.Close()
		writeErr(w, http.StatusBadRequest, "备份文件读取失败、为空或超过 128 MiB 限制")
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		writeErr(w, http.StatusInternalServerError, "同步恢复文件失败")
		return
	}
	if err := tmp.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, "关闭恢复文件失败")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	if err := exec.CommandContext(ctx, "pg_restore", "--list", archivePath).Run(); err != nil {
		writeErr(w, http.StatusBadRequest, "文件不是有效的 PostgreSQL custom-format 备份")
		return
	}
	if strings.TrimSpace(a.cfg.DatabaseAdminURL) == "" {
		writeErr(w, http.StatusServiceUnavailable, "未配置 S5M_DATABASE_ADMIN_URL；数据库恢复需要独立维护账号")
		return
	}

	targetName, appUser, targetURL, err := postgresURLParts(a.cfg.DatabaseURL)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "主数据库连接配置无效")
		return
	}
	if err := validatePostgresRestoreTargetName(targetName); err != nil {
		writeErr(w, http.StatusBadRequest, "主数据库名称不符合 PostgreSQL 恢复命名限制（仅允许字母、数字、下划线，且长度不超过 31 字节）")
		return
	}
	adminName, _, adminURL, err := postgresURLParts(a.cfg.DatabaseAdminURL)
	if err != nil || !strings.EqualFold(targetURL.Host, adminURL.Host) || adminName == targetName {
		writeErr(w, http.StatusInternalServerError, "维护数据库 URL 必须连接同一 PostgreSQL 实例上的独立维护数据库")
		return
	}
	admin, err := sql.Open("pgx", a.cfg.DatabaseAdminURL)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "连接 PostgreSQL 维护数据库失败")
		return
	}
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "PostgreSQL 维护数据库不可用")
		return
	}


	restoreConn, releaseRestoreLock, err := acquirePostgresRestoreLock(ctx, admin, targetName)
	if errors.Is(err, errPostgresRestoreInProgress) {
		writeErr(w, http.StatusConflict, "当前数据库已有恢复任务运行；请等待该任务完成后重试")
		return
	}
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "获取 PostgreSQL 恢复锁失败")
		return
	}
	defer releaseRestoreLock()

	reopenStore := func() error {
		store, err := OpenStore(a.cfg.DatabaseURL)
		if err != nil {
			a.markStoreRestoreFailed("reopen live PostgreSQL Store", err)
			return err
		}
		a.store = store
		return nil
	}

	suffix := randomHex(8)
	// Prefix staging databases with this product's target database name so
	// concurrent restores of different product databases cannot collide.
	tempName := targetName + "_restore_" + suffix
	backupName := targetName + "_before_restore_" + suffix
	qTemp := pgx.Identifier{tempName}.Sanitize()
	qBackup := pgx.Identifier{backupName}.Sanitize()
	qTarget := pgx.Identifier{targetName}.Sanitize()
	qOwner := pgx.Identifier{appUser}.Sanitize()

	if _, err := restoreConn.ExecContext(ctx, "CREATE DATABASE "+qTemp+" OWNER "+qOwner); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建隔离恢复数据库失败")
		return
	}
	tempCreated := true
	defer func() {
		if tempCreated {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := restoreConn.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS " + qTemp + " WITH (FORCE)"); err != nil {
				slog.Error("failed to drop temporary PostgreSQL restore database", "error", err)
			}
		}
	}()
	tempURL, err := postgresDatabaseURL(a.cfg.DatabaseURL, tempName)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成临时数据库连接失败")
		return
	}
	if err := runPostgresCLI(ctx, "pg_restore", []string{"--exit-on-error", "--no-owner", "--no-privileges", archivePath}, tempURL); err != nil {
		slog.Error("PostgreSQL restore archive failed", "error", err)
		writeErr(w, http.StatusBadRequest, "备份恢复到隔离数据库失败")
		return
	}

	candidate, err := OpenStore(tempURL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "恢复数据库未通过结构迁移和连接验证")
		return
	}
	if err := candidate.InvalidateRestoredSecurityState(); err != nil {
		_ = candidate.db.Close()
		writeErr(w, http.StatusInternalServerError, "清理恢复数据库中的旧会话、待执行命令和未完成 Apply 事务失败")
		return
	}
	// User accounts are merged from the live database below; validating the
	// backup's older user rows here could reject a valid restore unnecessarily.
	if err := candidate.db.Close(); err != nil {
		writeErr(w, http.StatusInternalServerError, "关闭隔离恢复数据库失败")
		return
	}

	// Stop new API work, close long-lived WebSockets, and wait for every
	// in-flight Store user before closing or replacing the connection pool.
	releaseStoreAccess, gateErr := a.beginStoreRestore()
	if gateErr != nil {
		writeErr(w, http.StatusConflict, "主控端数据库恢复任务已在运行")
		return
	}
	defer releaseStoreAccess()

	restoreJournal := postgresRestoreJournal{
		Version:            postgresRestoreJournalVersion,
		TargetDatabase:     targetName,
		AppUsername:        appUser,
		CandidateDatabase:  tempName,
		RetainedDatabase:   backupName,
		Stage:              "prepared",
		UpdatedAt:          time.Now().UTC(),
	}
	if err := writePostgresRestoreJournal(a.cfg.BackupDir, restoreJournal); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "无法持久化数据库恢复状态；已取消恢复")
		return
	}
	updateRestoreJournal := func(stage string) error {
		restoreJournal.Stage = stage
		restoreJournal.UpdatedAt = time.Now().UTC()
		return writePostgresRestoreJournal(a.cfg.BackupDir, restoreJournal)
	}
	recoverDatabase := func(stage, statement string) error {
		if _, err := execPostgresRestoreRecovery(restoreConn, statement); err != nil {
			a.markStoreRestoreFailed(stage, err)
			return err
		}
		return nil
	}
	rollbackWithJournal := func(recoverStep func(string, string) error, reopenStore func() error, steps ...postgresRestoreRecoveryStep) error {
		journalErr := updateRestoreJournal("rollback_started")
		if journalErr != nil {
			slog.Error("failed to persist PostgreSQL restore rollback stage; startup recovery will remain fail-closed if rollback is interrupted", "error", journalErr)
		}
		rollbackErr := rollbackPostgresRestore(recoverStep, reopenStore, steps...)
		if rollbackErr != nil && journalErr != nil {
			return errors.Join(fmt.Errorf("persist rollback stage: %w", journalErr), rollbackErr)
		}
		return rollbackErr
	}
	respondAfterRollback := func(status int, message string, rollbackErr error) {
		if rollbackErr == nil {
			if journalErr := removePostgresRestoreJournal(a.cfg.BackupDir); journalErr != nil {
				rollbackErr = fmt.Errorf("remove PostgreSQL restore journal after rollback: %w", journalErr)
			}
		}
		if rollbackErr != nil {
			a.markStoreRestoreFailed("PostgreSQL restore rollback incomplete", rollbackErr)
			slog.Error("PostgreSQL restore rollback incomplete", "error", rollbackErr)
			writeErr(w, http.StatusServiceUnavailable, "PostgreSQL 数据库恢复失败，且回滚或恢复记录清理未能完整完成；主控 API 已保持 fail-closed，请人工检查数据库")
			return
		}
		writeErr(w, status, message)
	}

	// Stop accepting connections before checking for other server processes.
	if err := a.store.db.Close(); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore)
		respondAfterRollback(http.StatusInternalServerError, "关闭当前数据库连接池失败", rollbackErr)
		return
	}
	if _, err := restoreConn.ExecContext(ctx, "ALTER DATABASE "+qTarget+" WITH ALLOW_CONNECTIONS false"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore)
		respondAfterRollback(http.StatusInternalServerError, "无法进入数据库维护窗口", rollbackErr)
		return
	}
	if err := updateRestoreJournal("original_connections_disabled"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "re-enable original database after journal failure", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusServiceUnavailable, "持久化数据库恢复阶段失败；已取消恢复", rollbackErr)
		return
	}

	var active int
	if err := restoreConn.QueryRowContext(ctx, "SELECT COUNT(*) FROM pg_stat_activity WHERE datname=$1 AND pid<>pg_backend_pid()", targetName).Scan(&active); err != nil || active != 0 {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusConflict, "检测到其他主控进程仍连接数据库；已取消恢复，请先停止其他主控实例", rollbackErr)
		return
	}
	if _, err := restoreConn.ExecContext(ctx, "ALTER DATABASE "+qTarget+" RENAME TO "+qBackup); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "保留恢复前数据库失败", rollbackErr)
		return
	}

	if err := updateRestoreJournal("original_renamed"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name after journal failure", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after journal failure", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusServiceUnavailable, "持久化数据库恢复阶段失败；已取消恢复", rollbackErr)
		return
	}
	// The old live database is now isolated under backupName. Re-enable only
	// that retained database and merge its latest Agent security snapshot into
	// the still-isolated candidate before the candidate can become production.
	if _, err := restoreConn.ExecContext(ctx, "ALTER DATABASE "+qBackup+" WITH ALLOW_CONNECTIONS true"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "无法读取恢复前线上数据库；已取消恢复", rollbackErr)
		return
	}
	backupURL, err := postgresDatabaseURL(a.cfg.DatabaseURL, backupName)
	if err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "生成线上安全状态连接失败；已取消恢复", rollbackErr)
		return
	}
	liveSecurityDB, err := sql.Open("pgx", backupURL)
	if err == nil {
		err = liveSecurityDB.PingContext(ctx)
	}
	if err != nil {
		if liveSecurityDB != nil { _ = liveSecurityDB.Close() }
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "连接恢复前线上数据库失败；已取消恢复", rollbackErr)
		return
	}
	candidateForMerge, mergeOpenErr := OpenStore(tempURL)
	if mergeOpenErr == nil {
		mergeOpenErr = mergeLiveAgentSecurityState(ctx, liveSecurityDB, candidateForMerge.db.DB)
	}
	if mergeOpenErr == nil && candidateForMerge != nil {
		enabledAdmins, adminErr := candidateForMerge.CountEnabledAdmins()
		if adminErr != nil {
			mergeOpenErr = fmt.Errorf("验证合并后的管理员账户失败: %w", adminErr)
		} else if enabledAdmins < 1 {
			mergeOpenErr = fmt.Errorf("线上安全状态中没有启用的管理员账户")
		}
	}
	if candidateForMerge != nil {
		if closeErr := candidateForMerge.db.Close(); mergeOpenErr == nil && closeErr != nil {
			mergeOpenErr = fmt.Errorf("关闭合并后的恢复候选库失败: %w", closeErr)
		}
	}
	if closeErr := liveSecurityDB.Close(); mergeOpenErr == nil && closeErr != nil {
		mergeOpenErr = fmt.Errorf("关闭线上安全状态快照连接失败: %w", closeErr)
	}
	if mergeOpenErr != nil {
		slog.Error("PostgreSQL restore live Agent security merge failed", "error", mergeOpenErr)
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "合并线上 Agent 安全状态失败；已回滚并保留原数据库", rollbackErr)
		return
	}

	if err := updateRestoreJournal("security_state_merged"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name after journal failure", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after journal failure", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusServiceUnavailable, "持久化数据库恢复阶段失败；已取消恢复", rollbackErr)
		return
	}
	if _, err := restoreConn.ExecContext(ctx, "ALTER DATABASE "+qTemp+" RENAME TO "+qTarget); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "restore original database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after aborted restore", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "切换恢复数据库失败；已尝试回滚", rollbackErr)
		return
	}
	tempCreated = false
	if err := updateRestoreJournal("candidate_promoted"); err != nil {
		rollbackErr := rollbackWithJournal(recoverDatabase, reopenStore,
			postgresRestoreRecoveryStep{stage: "move candidate aside after journal failure", statement: "ALTER DATABASE " + qTarget + " RENAME TO " + qTemp},
			postgresRestoreRecoveryStep{stage: "restore original database name after journal failure", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable original database after journal failure", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusServiceUnavailable, "持久化数据库恢复阶段失败；已尝试恢复原数据库", rollbackErr)
		return
	}
	backupEnableWarning := ""
	if _, backupEnableErr := execPostgresRestoreRecovery(restoreConn, "ALTER DATABASE "+qBackup+" WITH ALLOW_CONNECTIONS true"); backupEnableErr != nil {
		slog.Error("PostgreSQL restore succeeded but retained backup database could not be re-enabled", "error", backupEnableErr)
		backupEnableWarning = "；恢复前数据库未能重新启用，请人工检查后再清理"
	}
	restored, err := OpenStore(a.cfg.DatabaseURL)
	if err != nil {
		// Roll back to the retained pre-restore database if the new database
		// cannot be reopened by the runtime role.
		recoverRejectedCandidate := func(stage, statement string) error {
			recoveryErr := recoverDatabase(stage, statement)
			if stage == "move rejected restored database aside" && recoveryErr == nil {
				tempCreated = true
			}
			return recoveryErr
		}
		rollbackErr := rollbackWithJournal(recoverRejectedCandidate, reopenStore,
			postgresRestoreRecoveryStep{stage: "move rejected restored database aside", statement: "ALTER DATABASE " + qTarget + " RENAME TO " + qTemp},
			postgresRestoreRecoveryStep{stage: "restore pre-restore database name", statement: "ALTER DATABASE " + qBackup + " RENAME TO " + qTarget},
			postgresRestoreRecoveryStep{stage: "re-enable pre-restore database", statement: "ALTER DATABASE " + qTarget + " WITH ALLOW_CONNECTIONS true"},
		)
		respondAfterRollback(http.StatusInternalServerError, "恢复数据库无法由主控账号重新打开；已恢复旧数据库", rollbackErr)
		return
	}
	a.store = restored
	if err := updateRestoreJournal("store_reopened"); err != nil {
		a.markStoreRestoreFailed("persist PostgreSQL restore completion stage", err)
		writeErr(w, http.StatusServiceUnavailable, "恢复数据库已切换并打开，但无法持久化完成状态；主控 API 已保持关闭，请人工检查恢复记录")
		return
	}
	if err := removePostgresRestoreJournal(a.cfg.BackupDir); err != nil {
		a.markStoreRestoreFailed("remove completed PostgreSQL restore journal", err)
		writeErr(w, http.StatusServiceUnavailable, "恢复数据库已打开，但无法清理恢复记录；主控 API 已保持关闭，请人工检查")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"message": "PostgreSQL 数据库恢复成功；恢复前数据库已保留，可在确认后由管理员清理" + backupEnableWarning,
		"backup_database": backupName,
	})
}
