package app

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const postgresRestoreJournalVersion = 1
const postgresRestoreJournalFile = "postgres-restore-journal.json"
const maxPostgresRestoreJournalSize = 64 << 10

var postgresRestoreDatabaseNamePattern = regexp.MustCompile("^[A-Za-z0-9_]{1,63}$")

// Restore staging names append the longest suffix, "_before_restore_" plus
// 16 hexadecimal characters, to the configured target database name. Validate
// the derived identifiers before creating any database or writing a journal.
func validatePostgresRestoreTargetName(target string) error {
	if !postgresRestoreDatabaseNamePattern.MatchString(target) {
		return errors.New("PostgreSQL restore target database name is not a safe identifier")
	}
	const retainedSuffixLength = len("_before_restore_") + 16
	if len(target)+retainedSuffixLength > 63 {
		return fmt.Errorf("PostgreSQL restore target database name is too long: auxiliary name would exceed 63 bytes")
	}
	return nil
}

type postgresRestoreJournal struct {
	Version           int       `json:"version"`
	TargetDatabase    string    `json:"target_database"`
	AppUsername       string    `json:"app_username"`
	CandidateDatabase string    `json:"candidate_database"`
	RetainedDatabase  string    `json:"retained_database"`
	Stage             string    `json:"stage"`
	UpdatedAt         time.Time `json:"updated_at"`
}

var postgresRestoreJournalStages = map[string]struct{}{
	"prepared": {},
	"original_connections_disabled": {},
	"original_renamed": {},
	"security_state_merged": {},
	"candidate_promoted": {},
	"store_reopened": {},
	"rollback_started": {},
}

func (j postgresRestoreJournal) validate() error {
	if j.Version != postgresRestoreJournalVersion {
		return fmt.Errorf("unsupported PostgreSQL restore journal version %d", j.Version)
	}
	for field, value := range map[string]string{
		"target_database": j.TargetDatabase,
		"candidate_database": j.CandidateDatabase,
		"retained_database": j.RetainedDatabase,
	} {
		if !postgresRestoreDatabaseNamePattern.MatchString(value) {
			return fmt.Errorf("invalid PostgreSQL restore journal %s", field)
		}
	}
	if strings.TrimSpace(j.AppUsername) == "" || len(j.AppUsername) > 128 {
		return errors.New("invalid PostgreSQL restore journal app_username")
	}
	if j.TargetDatabase == j.CandidateDatabase || j.TargetDatabase == j.RetainedDatabase ||
		j.CandidateDatabase == j.RetainedDatabase {
		return errors.New("PostgreSQL restore journal database names must be distinct")
	}
	// The online restore path derives both auxiliary names from one random
	// 64-bit suffix. Requiring that exact relationship prevents a valid-looking
	// journal from referring to an unrelated database on startup recovery.
	candidatePrefix := j.TargetDatabase + "_restore_"
	retainedPrefix := j.TargetDatabase + "_before_restore_"
	if !strings.HasPrefix(j.CandidateDatabase, candidatePrefix) ||
		!strings.HasPrefix(j.RetainedDatabase, retainedPrefix) {
		return errors.New("PostgreSQL restore journal auxiliary database names do not match target")
	}
	candidateSuffix := strings.TrimPrefix(j.CandidateDatabase, candidatePrefix)
	retainedSuffix := strings.TrimPrefix(j.RetainedDatabase, retainedPrefix)
	if len(candidateSuffix) != 16 || candidateSuffix != retainedSuffix {
		return errors.New("PostgreSQL restore journal auxiliary database suffixes do not match")
	}
	for _, ch := range candidateSuffix {
		if ch < '0' || ch > '9' {
			if ch < 'a' || ch > 'f' {
				return errors.New("PostgreSQL restore journal auxiliary database suffix is invalid")
			}
		}
	}
	if _, ok := postgresRestoreJournalStages[j.Stage]; !ok {
		return fmt.Errorf("invalid PostgreSQL restore journal stage %q", j.Stage)
	}
	if j.UpdatedAt.IsZero() {
		return errors.New("PostgreSQL restore journal updated_at is required")
	}
	return nil
}

type postgresRestoreDatabaseState struct {
	owner string
	allowConnections bool
}

type postgresRestoreCatalogRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

type postgresRestoreCatalogQueryer interface {
	QueryRestoreCatalog(ctx context.Context, databaseNames []string) (postgresRestoreCatalogRows, error)
}

type postgresRestoreSQLCatalogQueryer struct {
	conn *sql.Conn
}

func (q postgresRestoreSQLCatalogQueryer) QueryRestoreCatalog(ctx context.Context, databaseNames []string) (postgresRestoreCatalogRows, error) {
	rows, err := q.conn.QueryContext(ctx, `
		SELECT d.datname, r.rolname, d.datallowconn
		FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba
		WHERE d.datname = ANY($1::text[])
	`, pqTextArray(databaseNames))
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// readPostgresRestoreDatabaseStates keeps the catalog query/iteration boundary
// injectable so driver failures can be tested without changing PostgreSQL
// system-catalog permissions in the CI database.
func readPostgresRestoreDatabaseStates(
	ctx context.Context,
	queryer postgresRestoreCatalogQueryer,
	databaseNames []string,
) (map[string]postgresRestoreDatabaseState, error) {
	rows, err := queryer.QueryRestoreCatalog(ctx, databaseNames)
	if err != nil {
		return nil, fmt.Errorf("核验 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
	}
	if rows == nil {
		return nil, errors.New("核验 PostgreSQL 恢复数据库目录失败，拒绝启动: query returned nil rows")
	}
	states := make(map[string]postgresRestoreDatabaseState, len(databaseNames))
	for rows.Next() {
		var name, owner string
		var allow bool
		if err := rows.Scan(&name, &owner, &allow); err != nil {
			scanErr := fmt.Errorf("读取 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
			if closeErr := rows.Close(); closeErr != nil {
				scanErr = errors.Join(scanErr, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败: %w", closeErr))
			}
			return nil, scanErr
		}
		states[name] = postgresRestoreDatabaseState{owner: owner, allowConnections: allow}
	}
	if err := rows.Err(); err != nil {
		iterationErr := fmt.Errorf("遍历 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
		if closeErr := rows.Close(); closeErr != nil {
			iterationErr = errors.Join(iterationErr, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败: %w", closeErr))
		}
		return nil, iterationErr
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败，拒绝启动: %w", err)
	}
	return states, nil
}


// inspectPendingPostgresRestoreJournal checks a pending operation against the
// PostgreSQL catalog under the same advisory lock used by online restore.
// It only renames databases for narrowly recognized states, never drops any
// database, and leaves every ambiguous state fail-closed.
func inspectPendingPostgresRestoreJournal(ctx context.Context, cfg Config) error {
	journal, err := readPostgresRestoreJournal(cfg.BackupDir)
	if err != nil {
		return fmt.Errorf("读取 PostgreSQL 恢复记录失败，拒绝启动: %w", err)
	}
	if journal == nil { return nil }
	targetName, appUser, targetURL, err := postgresURLParts(cfg.DatabaseURL)
	if err != nil { return fmt.Errorf("恢复记录存在，但主数据库连接配置无效，拒绝启动: %w", err) }
	if targetName != journal.TargetDatabase || appUser != journal.AppUsername {
		return fmt.Errorf("恢复记录目标数据库或应用用户与当前配置不一致，拒绝启动并保留所有数据库")
	}
	if strings.TrimSpace(cfg.DatabaseAdminURL) == "" {
		return fmt.Errorf("检测到未完成的 PostgreSQL 恢复记录，但未配置 S5M_DATABASE_ADMIN_URL；拒绝启动")
	}
	adminName, _, adminURL, err := postgresURLParts(cfg.DatabaseAdminURL)
	if err != nil || !strings.EqualFold(targetURL.Host, adminURL.Host) || adminName == targetName {
		return fmt.Errorf("恢复记录存在，但维护数据库 URL 未指向同一实例上的独立维护数据库；拒绝启动")
	}
	admin, err := sql.Open("pgx", cfg.DatabaseAdminURL)
	if err != nil { return fmt.Errorf("打开 PostgreSQL 维护连接失败，拒绝启动: %w", err) }
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil {
		return fmt.Errorf("PostgreSQL 维护数据库不可用，拒绝启动: %w", err)
	}
	lockConn, release, err := acquirePostgresRestoreLock(ctx, admin, targetName)
	if err != nil {
		return fmt.Errorf("无法取得 PostgreSQL 恢复互斥锁（可能仍有恢复进程运行），拒绝启动: %w", err)
	}
	defer release()
	// Re-read only after obtaining the lock. A restore may have completed and
	// removed its journal between the first read and lock acquisition.
	journal, err = readPostgresRestoreJournal(cfg.BackupDir)
	if err != nil {
		return fmt.Errorf("取得恢复锁后重新读取 PostgreSQL 恢复记录失败，拒绝启动: %w", err)
	}
	if journal == nil { return nil }
	if journal.TargetDatabase != targetName || journal.AppUsername != appUser {
		return fmt.Errorf("取得恢复锁后发现恢复记录身份已变化，拒绝启动")
	}
	states, err := readPostgresRestoreDatabaseStates(ctx, postgresRestoreSQLCatalogQueryer{conn: lockConn},
		[]string{journal.TargetDatabase, journal.CandidateDatabase, journal.RetainedDatabase})
	if err != nil {
		return err
	}
	for _, name := range []string{journal.TargetDatabase, journal.CandidateDatabase, journal.RetainedDatabase} {
		if state, ok := states[name]; ok && state.owner != appUser {
			return fmt.Errorf("恢复记录涉及的数据库 %q 所有者与应用数据库用户不一致；拒绝启动并保留所有数据库", name)
		}
	}
	return reconcilePendingPostgresRestoreCatalog(ctx, lockConn, cfg, *journal, states)
}



func reconcilePendingPostgresRestoreCatalog(
	ctx context.Context,
	conn *sql.Conn,
	cfg Config,
	journal postgresRestoreJournal,
	states map[string]postgresRestoreDatabaseState,
) error {
	target, targetExists := states[journal.TargetDatabase]
	candidate, candidateExists := states[journal.CandidateDatabase]
	_, retainedExists := states[journal.RetainedDatabase]

	activeConnections := func(database string) (int, error) {
		var count int
		err := conn.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM pg_stat_activity WHERE datname=$1 AND pid<>pg_backend_pid()", database,
		).Scan(&count)
		return count, err
	}
	verifyTargetAndRemoveJournal := func() error {
		probe, err := sql.Open("pgx", cfg.DatabaseURL)
		if err != nil {
			return fmt.Errorf("恢复后打开正式数据库连接失败；保留 journal 并拒绝启动: %w", err)
		}
		defer probe.Close()
		if err := probe.PingContext(ctx); err != nil {
			return fmt.Errorf("恢复后正式数据库不可由应用用户连接；保留 journal 并拒绝启动: %w", err)
		}
		if err := removePostgresRestoreJournal(cfg.BackupDir); err != nil {
			return fmt.Errorf("数据库目录已恢复，但清理 journal 失败；拒绝启动: %w", err)
		}
		return nil
	}
	ensureNoActive := func(database string) error {
		count, err := activeConnections(database)
		if err != nil {
			return fmt.Errorf("检查数据库 %q 活动连接失败；拒绝自动恢复: %w", database, err)
		}
		if count != 0 {
			return fmt.Errorf("数据库 %q 仍有 %d 个活动连接；拒绝自动恢复并保留所有数据库", database, count)
		}
		return nil
	}
	rename := func(from, to string) error {
		statement := "ALTER DATABASE " + pgx.Identifier{from}.Sanitize() + " RENAME TO " + pgx.Identifier{to}.Sanitize()
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("数据库 %q 重命名为 %q 失败；保留 journal 供下次启动继续恢复: %w", from, to, err)
		}
		return nil
	}
	enable := func(database string) error {
		statement := "ALTER DATABASE " + pgx.Identifier{database}.Sanitize() + " WITH ALLOW_CONNECTIONS true"
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("重新启用数据库 %q 连接失败；保留 journal: %w", database, err)
		}
		return nil
	}
	disable := func(database string) error {
		statement := "ALTER DATABASE " + pgx.Identifier{database}.Sanitize() + " WITH ALLOW_CONNECTIONS false"
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("隔离数据库 %q 连接失败；保留 journal: %w", database, err)
		}
		return nil
	}

	// store_reopened is persisted only after OpenStore succeeded. Preserve the
	// promoted target and retained backup; remove only the completed journal.
	if isCompletedPostgresRestoreCatalogState(journal, states) {
		if err := ensureNoActive(journal.TargetDatabase); err != nil { return err }
		return verifyTargetAndRemoveJournal()
	}

	// These shapes prove the original target database is already at its
	// production name. This covers prepared, connection-disabled, and a
	// process that died part-way through rollback after restoring the name.
	if targetExists && candidateExists && !retainedExists &&
		(journal.Stage == "prepared" ||
			journal.Stage == "original_connections_disabled" ||
			journal.Stage == "rollback_started") {
		if err := ensureNoActive(journal.TargetDatabase); err != nil { return err }
		if !target.allowConnections {
			if err := enable(journal.TargetDatabase); err != nil { return err }
		}
		if !candidate.allowConnections {
			if err := enable(journal.CandidateDatabase); err != nil { return err }
		}
		return verifyTargetAndRemoveJournal()
	}

	// The original database was renamed, but the candidate has not become the
	// production target (or rollback already moved it back to its candidate
	// name). Restore only the retained original; never drop the candidate.
	if !targetExists && candidateExists && retainedExists &&
		(journal.Stage == "original_connections_disabled" ||
			journal.Stage == "original_renamed" ||
			journal.Stage == "security_state_merged" ||
			journal.Stage == "candidate_promoted" ||
			journal.Stage == "rollback_started") {
		if err := ensureNoActive(journal.RetainedDatabase); err != nil { return err }
		if err := disable(journal.RetainedDatabase); err != nil { return err }
		if err := ensureNoActive(journal.RetainedDatabase); err != nil {
			if enableErr := enable(journal.RetainedDatabase); enableErr != nil {
				return fmt.Errorf("保留库仍有活动连接: %w；重新启用保留库失败: %v", err, enableErr)
			}
			return err
		}
		if err := rename(journal.RetainedDatabase, journal.TargetDatabase); err != nil { return err }
		if err := enable(journal.TargetDatabase); err != nil { return err }
		if !candidate.allowConnections {
			if err := enable(journal.CandidateDatabase); err != nil { return err }
		}
		return verifyTargetAndRemoveJournal()
	}

	// If the candidate was promoted but Store reopen was not durably recorded,
	// conservatively roll back to the retained original. Disable new target
	// connections, re-check active sessions, and preserve the rejected candidate
	// under its journaled candidate name.
	if (journal.Stage == "candidate_promoted" || journal.Stage == "rollback_started") &&
		targetExists && !candidateExists && retainedExists {
		if err := ensureNoActive(journal.TargetDatabase); err != nil { return err }
		if err := ensureNoActive(journal.RetainedDatabase); err != nil { return err }
		if err := disable(journal.TargetDatabase); err != nil { return err }
		if err := ensureNoActive(journal.TargetDatabase); err != nil {
			if enableErr := enable(journal.TargetDatabase); enableErr != nil {
				return fmt.Errorf("候选数据库仍有活动连接: %w；重新启用数据库失败: %v", err, enableErr)
			}
			return err
		}
		if err := disable(journal.RetainedDatabase); err != nil {
			if compensationErr := reenablePostgresRestoreDatabases(enable, journal.TargetDatabase); compensationErr != nil {
				return fmt.Errorf("隔离保留数据库失败，且恢复候选数据库连接状态时发生错误: %w", errors.Join(err, compensationErr))
			}
			return err
		}
		if err := ensureNoActive(journal.RetainedDatabase); err != nil {
			if compensationErr := reenablePostgresRestoreDatabases(enable, journal.TargetDatabase, journal.RetainedDatabase); compensationErr != nil {
				return fmt.Errorf("保留数据库活动连接检查失败，且恢复数据库连接状态时发生错误: %w", errors.Join(err, compensationErr))
			}
			return err
		}
		if err := rename(journal.TargetDatabase, journal.CandidateDatabase); err != nil {
			if compensationErr := reenablePostgresRestoreDatabases(enable, journal.TargetDatabase, journal.RetainedDatabase); compensationErr != nil {
				return fmt.Errorf("候选数据库回退重命名失败，且恢复数据库连接状态时发生错误: %w", errors.Join(err, compensationErr))
			}
			return err
		}
		if err := enable(journal.CandidateDatabase); err != nil { return err }
		if err := rename(journal.RetainedDatabase, journal.TargetDatabase); err != nil {
			return err
		}
		if err := enable(journal.TargetDatabase); err != nil { return err }
		return verifyTargetAndRemoveJournal()
	}

	return fmt.Errorf(
		"检测到无法无歧义恢复的 PostgreSQL 数据库目录（阶段 %s）；目标库=%s，候选库=%s，保留库=%s。拒绝启动并保留所有数据库",
		journal.Stage, describeRestoreDatabaseState(states, journal.TargetDatabase),
		describeRestoreDatabaseState(states, journal.CandidateDatabase),
		describeRestoreDatabaseState(states, journal.RetainedDatabase),
	)
}


// reenablePostgresRestoreDatabases attempts every best-effort compensation and
// returns all failures so callers never hide a second failure behind the primary
// catalog transition error.
func reenablePostgresRestoreDatabases(enable func(string) error, databases ...string) error {
	var failures []error
	for _, database := range databases {
		if err := enable(database); err != nil {
			failures = append(failures, fmt.Errorf("重新启用数据库 %q 失败: %w", database, err))
		}
	}
	return errors.Join(failures...)
}

func isCompletedPostgresRestoreCatalogState(journal postgresRestoreJournal, states map[string]postgresRestoreDatabaseState) bool {
	if journal.Stage != "store_reopened" {
		return false
	}
	target, targetExists := states[journal.TargetDatabase]
	retained, retainedExists := states[journal.RetainedDatabase]
	_, candidateExists := states[journal.CandidateDatabase]
	return targetExists && target.owner == journal.AppUsername && target.allowConnections &&
		retainedExists && retained.owner == journal.AppUsername && !candidateExists
}

type pqTextArray []string

func (a pqTextArray) Value() (driver.Value, error) {
	values := make([]string, len(a))
	for i, value := range a {
		values[i] = "\"" + strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), "\"", "\\\"") + "\""
	}
	return "{" + strings.Join(values, ",") + "}", nil
}

func describeRestoreDatabaseState(states map[string]postgresRestoreDatabaseState, name string) string {
	state, ok := states[name]
	if !ok { return name + ":不存在" }
	return fmt.Sprintf("%s:存在(owner=%s,allow_connections=%t)", name, state.owner, state.allowConnections)
}

func postgresRestoreJournalPath(backupDir string) string {
	return filepath.Join(backupDir, postgresRestoreJournalFile)
}

// writePostgresRestoreJournal atomically replaces the journal and fsyncs both
// file and containing directory so a completed stage survives process failure.
func writePostgresRestoreJournal(backupDir string, journal postgresRestoreJournal) error {
	if err := journal.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return fmt.Errorf("create PostgreSQL restore journal directory: %w", err)
	}
	dir, err := os.Open(backupDir)
	if err != nil {
		return fmt.Errorf("open PostgreSQL restore journal directory: %w", err)
	}
	defer dir.Close()

	tmp, err := os.CreateTemp(backupDir, ".postgres-restore-journal-*")
	if err != nil {
		return fmt.Errorf("create PostgreSQL restore journal temporary file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure PostgreSQL restore journal: %w", err)
	}
	if err := json.NewEncoder(tmp).Encode(journal); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("encode PostgreSQL restore journal: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync PostgreSQL restore journal: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close PostgreSQL restore journal: %w", err)
	}
	if err := os.Rename(tmpName, postgresRestoreJournalPath(backupDir)); err != nil {
		return fmt.Errorf("publish PostgreSQL restore journal: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync PostgreSQL restore journal directory: %w", err)
	}
	return nil
}

func readPostgresRestoreJournal(backupDir string) (*postgresRestoreJournal, error) {
	path := postgresRestoreJournalPath(backupDir)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat PostgreSQL restore journal: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 ||
		info.Size() > maxPostgresRestoreJournalSize {
		return nil, errors.New("PostgreSQL restore journal is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL restore journal: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, maxPostgresRestoreJournalSize))
	decoder.DisallowUnknownFields()
	var journal postgresRestoreJournal
	if err := decoder.Decode(&journal); err != nil {
		return nil, fmt.Errorf("decode PostgreSQL restore journal: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("PostgreSQL restore journal contains trailing data")
	}
	if err := journal.validate(); err != nil {
		return nil, err
	}
	return &journal, nil
}

func removePostgresRestoreJournal(backupDir string) error {
	path := postgresRestoreJournalPath(backupDir)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove PostgreSQL restore journal: %w", err)
	}
	dir, err := os.Open(backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open PostgreSQL restore journal directory: %w", err)
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync PostgreSQL restore journal removal: %w", err)
	}
	return nil
}
