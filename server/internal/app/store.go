package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"s5m-server/internal/applyprotocol"

	_ "github.com/jackc/pgx/v5/stdlib"
	"s5m-server/migrations"
)

const databaseProductIdentity = "s5m_master"

var ErrAgentCommandPending = errors.New("pending command already exists")

type Store struct{ db *postgresDB }


type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	Role         string `json:"role"`
	Enabled      bool   `json:"enabled"`
	AuthVersion  int64  `json:"-"`
}

type Instance struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	MachineCode string `json:"machine_code"`
	APIURL      string `json:"api_url"`
}

type Proxy struct {
	ID          int64          `json:"id"`
	Name        string         `json:"name"`
	Mode        string         `json:"-"`
	Type        string         `json:"type"`
	Server      string         `json:"server"`
	Port        int            `json:"port"`
	SourceCIDR  string         `json:"source_cidr"`
	MachineCode string         `json:"machine_code"`
	MachineCodes []string       `json:"machine_codes"`
	Extra       map[string]any `json:"extra"`
	Enabled     bool           `json:"enabled"`
}

func OpenStore(databaseURL string) (*Store, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, fmt.Errorf("S5M_DATABASE_URL 未配置；PostgreSQL 是唯一支持的数据库")
	}
	if !strings.HasPrefix(databaseURL, "postgres://") && !strings.HasPrefix(databaseURL, "postgresql://") {
		testURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
		if testURL == "" {
			return nil, fmt.Errorf("S5M_DATABASE_URL 必须是 PostgreSQL URL")
		}
		// Each filesystem-style test fixture gets a separate ephemeral PostgreSQL
		// database. Do not emulate SQLite files or share one schema: tests that
		// intentionally drop a table must never affect another test's database.
		hash := sha256.Sum256([]byte(databaseURL))
		testDatabase := "s5m_test_" + hex.EncodeToString(hash[:8])
		admin, err := sql.Open("pgx", testURL)
		if err != nil { return nil, fmt.Errorf("打开 PostgreSQL 测试数据库失败: %w", err) }
		defer admin.Close()
		if err := admin.Ping(); err != nil { return nil, fmt.Errorf("连接 PostgreSQL 测试数据库失败: %w", err) }
		var exists bool
		if err := admin.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", testDatabase).Scan(&exists); err != nil {
			return nil, fmt.Errorf("检查隔离 PostgreSQL 测试数据库失败: %w", err)
		}
		// Create isolated test databases with the maintenance/test-bootstrap
		// connection, but run the application and schema migrations as the
		// least-privilege application role. CI sets this explicitly so a
		// PostgreSQL superuser cannot hide missing runtime grants.
		appTestURL := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
		if appTestURL == "" {
			// Keep local development convenient; CI must always provide the
			// dedicated non-superuser test URL.
			appTestURL = testURL
		}
		adminURL, err := url.Parse(testURL)
		if err != nil { return nil, fmt.Errorf("S5M_TEST_DATABASE_URL 无效: %w", err) }
		appURL, err := url.Parse(appTestURL)
		if err != nil || appURL.User == nil || appURL.User.Username() == "" || appURL.Host != adminURL.Host {
			return nil, fmt.Errorf("S5M_TEST_APP_DATABASE_URL 必须使用同一 PostgreSQL 实例上的有效应用账号 URL")
		}
		appUser := appURL.User.Username()
		if !exists {
			quoteIdentifier := func(value string) string {
				return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
			}
			statement := "CREATE DATABASE " + quoteIdentifier(testDatabase) + " OWNER " + quoteIdentifier(appUser)
			if _, err := admin.Exec(statement); err != nil {
				return nil, fmt.Errorf("创建应用账号所有的隔离 PostgreSQL 测试数据库失败: %w", err)
			}
		}
		appURL.Path = "/" + testDatabase
		q := appURL.Query()
		q.Del("search_path")
		appURL.RawQuery = q.Encode()
		databaseURL = appURL.String()
	}
	rawDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("打开 PostgreSQL 数据库失败: %w", err)
	}
	db := &postgresDB{DB: rawDB}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接 PostgreSQL 数据库失败: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("执行 PostgreSQL 数据库迁移失败: %w", err)
	}
	if err := s.validateProductIdentity(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("PostgreSQL 数据库产品身份验证失败: %w", err)
	}
	if err := s.initializeSettings(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化数据库设置失败: %w", err)
	}
	return s, nil
}


func (s *Store) validateProductIdentity() error {
	var identity string
	if err := s.db.QueryRow("SELECT product_id FROM s5m_product_identity WHERE singleton=TRUE").Scan(&identity); err != nil {
		return fmt.Errorf("读取数据库产品身份失败: %w", err)
	}
	if identity != databaseProductIdentity {
		return fmt.Errorf("数据库产品身份不匹配：期望 %s，实际 %s", databaseProductIdentity, identity)
	}
	return nil
}

func (s *Store) migrate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("获取 PostgreSQL 迁移连接失败: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(741236987)"); err != nil {
		return fmt.Errorf("获取 PostgreSQL Schema 迁移锁失败: %w", err)
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer unlockCancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock(741236987)")
	}()

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version BIGINT PRIMARY KEY,
			checksum TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`); err != nil {
		return fmt.Errorf("创建 PostgreSQL 迁移版本表失败: %w", err)
	}

	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return fmt.Errorf("读取 PostgreSQL 迁移列表失败: %w", err)
	}
	sort.Strings(files)
	seenVersions := make(map[int64]string, len(files))
	for _, file := range files {
		prefix := strings.SplitN(file, "_", 2)[0]
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || version < 1 {
			return fmt.Errorf("无效的 PostgreSQL 迁移文件名: %s", file)
		}
		if previous, exists := seenVersions[version]; exists {
			return fmt.Errorf("重复的 PostgreSQL 迁移版本 %d: %s 与 %s", version, previous, file)
		}
		seenVersions[version] = file
	}
	appliedRows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil { return fmt.Errorf("读取 PostgreSQL 已应用迁移历史失败: %w", err) }
	var appliedVersions []int64
	for appliedRows.Next() {
		var version int64
		if err := appliedRows.Scan(&version); err != nil {
			_ = appliedRows.Close()
			return fmt.Errorf("读取 PostgreSQL 已应用迁移版本失败: %w", err)
		}
		appliedVersions = append(appliedVersions, version)
	}
	if err := appliedRows.Err(); err != nil {
		_ = appliedRows.Close()
		return fmt.Errorf("遍历 PostgreSQL 已应用迁移历史失败: %w", err)
	}
	if err := appliedRows.Close(); err != nil { return fmt.Errorf("关闭 PostgreSQL 迁移历史结果失败: %w", err) }
	for _, version := range appliedVersions {
		if _, exists := seenVersions[version]; !exists {
			return fmt.Errorf("PostgreSQL 迁移历史包含仓库中已不存在的版本 %d", version)
		}
	}
	for _, file := range files {
		prefix := strings.SplitN(file, "_", 2)[0]
		version, _ := strconv.ParseInt(prefix, 10, 64)
		migrationSQL, err := fs.ReadFile(migrations.FS, file)
		if err != nil {
			return fmt.Errorf("读取 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
		digest := sha256.Sum256(migrationSQL)
		checksum := hex.EncodeToString(digest[:])
		var appliedChecksum string
		err = conn.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=$1", version).Scan(&appliedChecksum)
		if err == nil {
			if appliedChecksum != checksum {
				return fmt.Errorf("PostgreSQL 迁移 %d 内容校验失败：已应用迁移文件不可修改", version)
			}
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("检查 PostgreSQL 迁移版本 %d 失败: %w", version, err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("启动 PostgreSQL 迁移 %s 事务失败: %w", file, err)
		}
		for _, statement := range splitPostgresStatements(string(migrationSQL)) {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("执行 PostgreSQL 迁移 %s 失败: %w", file, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,checksum) VALUES($1,$2)", version, checksum); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("记录 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("提交 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
	}
	return nil
}
func (s *Store) initializeSettings() error {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("生成 Agent 注册密钥失败: %w", err)
	}
	token := fmt.Sprintf("s5m-%x", buf)
	if _, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES('agent_token',?)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value
		WHERE BTRIM(settings.value) = ''`, token); err != nil {
		return fmt.Errorf("保存 Agent 注册密钥失败: %w", err)
	}
	var savedToken string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key='agent_token'`).Scan(&savedToken); err != nil {
		return fmt.Errorf("验证 Agent 注册密钥失败: %w", err)
	}
	if strings.TrimSpace(savedToken) == "" {
		return fmt.Errorf("Agent 注册密钥初始化后仍为空")
	}
	return nil
}

func (s *Store) GetSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	return value, err
}

// AgentMachineCredential reads only the two settings needed to validate one
// Agent JWT. It deliberately avoids loading the complete settings table on
// every heartbeat and WebSocket reconnect.
func (s *Store) AgentMachineCredential(machineCode string) (machineToken, legacyToken string, err error) {
	code := strings.TrimSpace(machineCode)
	if code == "" || len(code) > 64 {
		return "", "", fmt.Errorf("Agent machine_code 无效")
	}
	err = s.db.QueryRow(`
		SELECT
			COALESCE((SELECT value FROM settings WHERE key = ?), ''),
			COALESCE((SELECT value FROM settings WHERE key = 'agent_token'), '')
	`, "agent_machine_"+code).Scan(&machineToken, &legacyToken)
	if err != nil {
		return "", "", fmt.Errorf("读取 Agent 专属凭据失败: %w", err)
	}
	return machineToken, legacyToken, nil
}

func (s *Store) GetSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, fmt.Errorf("读取设置行失败: %w", err)
		}
		res[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历设置记录失败: %w", err)
	}
	return res, nil
}

// CreateSettingIfAbsent 原子创建配置项；若 key 已存在，不覆盖已有值。
func (s *Store) CreateSettingIfAbsent(key, value string) (bool, error) {
	result, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING`,
		key, value,
	)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// queueAuthorizedAgentCommand serializes authorization checks and command insertion
// with binding revocation, so a command cannot be queued for a just-revoked Agent.
func (s *Store) queueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	tx, err := s.db.Beginx()
	if err != nil { return err }
	defer tx.Rollback()
	var token, globalToken string
	err = tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&token)
	if err == sql.ErrNoRows {
		return fmt.Errorf("Agent binding is no longer authorized")
	}
	if err != nil {
		return fmt.Errorf("读取 Agent 绑定授权失败: %w", err)
	}
	err = tx.QueryRow(`SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("读取全局 Agent 授权配置失败: %w", err)
	}
	if token == "" || token == globalToken {
		return fmt.Errorf("Agent binding is no longer authorized")
	}
	result, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, "agent_command_"+machineCode, commandJSON)
	if err != nil { return err }
	created, err := result.RowsAffected()
	if err != nil { return err }
	if created != 1 { return ErrAgentCommandPending }
	return tx.Commit()
}

// QueueAuthorizedAgentCommand atomically verifies the Agent binding and inserts
// an Agent command using the same revocation-safe authorization boundary.
func (s *Store) QueueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	return s.queueAuthorizedAgentCommand(machineCode, commandJSON)
}

// InvalidateRestoredSecurityState prevents an older database backup from
// reviving pre-restore browser sessions, replaying commands, or redelivering
// unresolved Apply transactions that were pending when that backup was taken.
// It is safe to call only on the isolated candidate database before it replaces
// the live store.
func (s *Store) InvalidateRestoredSecurityState() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE users SET auth_version=auth_version+1`); err != nil {
		return fmt.Errorf("撤销恢复数据库中的旧登录凭证失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE substr(key,1,14)='agent_command_'`); err != nil {
		return fmt.Errorf("清理恢复数据库中的待执行 Agent 命令失败: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       rollback_state='not_attempted',
		       result_message='Database restore invalidated unresolved Agent Apply',
		       activation_state='failed',
		       activation_failure_message='Database restore invalidated unresolved Agent Apply',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE apply_state='pending'
		    OR (apply_state='acknowledged' AND activation_state='pending')
	`); err != nil {
		return fmt.Errorf("失效恢复数据库中的未完成 Agent Apply 事务失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) UpdateSettings(updates map[string]string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	keys := make([]string, 0, len(updates))
	for key := range updates {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		rank := func(key string) int {
			switch {
			case strings.HasPrefix(key, "agent_machine_"):
				return 0
			case key == "agent_token":
				return 1
			case strings.HasPrefix(key, "agent_command_"):
				return 2
			default:
				return 3
			}
		}
		left, right := rank(keys[i]), rank(keys[j])
		if left != right {
			return left < right
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		v := updates[k]
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			k, v,
		); err != nil {
			return fmt.Errorf("update setting %q: %w", k, err)
		}
	}

	return tx.Commit()
}

// AckAgentCommand atomically commits a command result and removes only the matching
// pending command. A retry is accepted only when the persisted result has the same ID.
// matched=false means the command was replaced or no longer exists.
func (s *Store) AckAgentCommand(machineCode, commandID, status, message string, updatedAt int64) (bool, bool, error) {
	return s.AckAgentCommandWithConfig(machineCode, commandID, status, message, "", updatedAt)
}

func pendingString(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}

func (s *Store) AckAgentCommandWithConfig(machineCode, commandID, status, message, config string, updatedAt int64) (duplicate bool, matched bool, err error) {
	tx, err := s.db.Beginx()
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	var bindingToken, globalToken string
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&bindingToken); err != nil {
		if err == sql.ErrNoRows {
			return false, false, nil
		}
		return false, false, fmt.Errorf("锁定 Agent 绑定授权失败: %w", err)
	}
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken); err != nil && err != sql.ErrNoRows {
		return false, false, fmt.Errorf("锁定全局 Agent 授权配置失败: %w", err)
	}
	if strings.TrimSpace(bindingToken) == "" || bindingToken == globalToken {
		return false, false, nil
	}

	pendingKey := "agent_command_" + machineCode
	resultKey := "agent_command_result_" + machineCode
	var raw string
	err = tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR UPDATE`, pendingKey).Scan(&raw)
	pendingExists := err == nil
	if err == sql.ErrNoRows {
		raw = ""
	} else if err != nil {
		return false, false, err
	}
	var pending map[string]any
	if raw != "" && json.Unmarshal([]byte(raw), &pending) == nil && pendingString(pending, "id") == commandID {
		pendingType := pendingString(pending, "type")
		resultFields := map[string]any{
			"id": commandID, "type": pendingType, "status": status,
			"message": message, "updated_at": updatedAt,
		}
		result, marshalErr := json.Marshal(resultFields)
		if marshalErr != nil { return false, false, marshalErr }

		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, resultKey, string(result)); err != nil {
			return false, false, err
		}
		if _, err := tx.Exec(`DELETE FROM settings WHERE key=? AND value=?`, pendingKey, raw); err != nil {
			return false, false, err
		}
		if err := tx.Commit(); err != nil {
			return false, false, err
		}
		return false, true, nil
	}

	// A different or malformed pending command takes precedence over an old
	// result: an ACK for that old ID must not be accepted as a duplicate while
	// a replacement command is waiting for acknowledgement.
	if pendingExists {
		return false, false, nil
	}

	var previous string
	err = tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR UPDATE`, resultKey).Scan(&previous)
	if err != nil && err != sql.ErrNoRows {
		return false, false, err
	}
	var previousResult map[string]any
	if err == nil && json.Unmarshal([]byte(previous), &previousResult) == nil && previousResult["id"] == commandID {
		return true, true, nil
	}
	return false, false, nil
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CountEnabledAdmins verifies that a restored database retains at least one
// account that can pass the application's current admin authorization gate.
func (s *Store) CountEnabledAdmins() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users
		WHERE role='admin' AND enabled=TRUE
			AND trim(username) <> '' AND trim(password_hash) <> ''`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, hash, role string) error {
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES(?,?,?)`, username, hash, role)
	return err
}

func (s *Store) UserByUsername(name string) (*User, error) {
	u := &User{}
	var en bool
	err := s.db.QueryRow(`SELECT id,username,password_hash,role,enabled,auth_version FROM users WHERE username=?`, name).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &en, &u.AuthVersion)
	if err != nil {
		return nil, err
	}
	u.Enabled = en
	return u, nil
}

// UpdatePassword atomically replaces the password only if the previously
// verified hash is still current, and increments auth_version to revoke every
// JWT issued before this change.
func (s *Store) UpdatePassword(id int64, expectedHash, hash string) error {
	result, err := s.db.Exec(`UPDATE users SET password_hash=?, auth_version=auth_version+1 WHERE id=? AND password_hash=?`, hash, id, expectedHash)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListInstances() ([]Instance, error) {
	rows, err := s.db.Query(`SELECT id,name,machine_code,api_url FROM instances ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Instance
	for rows.Next() {
		var i Instance
		if err := rows.Scan(&i.ID, &i.Name, &i.MachineCode, &i.APIURL); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历实例记录失败: %w", err)
	}
	return out, nil
}

func (s *Store) CreateInstance(i *Instance) error {
	err := s.db.QueryRow(`INSERT INTO instances(name,machine_code,api_url) VALUES(?,?,?) RETURNING id`, i.Name, i.MachineCode, i.APIURL).Scan(&i.ID)
	if err != nil {
		return err
	}
	return nil
}

func (s *Store) DeleteInstance(id int64) error {
	result, err := s.db.Exec(`DELETE FROM instances WHERE id=?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetMachineProxyMode returns the persisted routing policy for one machine.
func (s *Store) ListMachineProxyModes() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT machine_code,routing_mode FROM machine_proxy_settings ORDER BY machine_code`)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() { var code, mode string; if err := rows.Scan(&code, &mode); err != nil { return nil, err }; out[code] = mode }
	if err := rows.Err(); err != nil { return nil, err }
	return out, nil
}

func (s *Store) GetMachineProxyMode(machineCode string) (string, error) {
	var mode string
	err := s.db.QueryRow(`SELECT routing_mode FROM machine_proxy_settings WHERE machine_code=?`, strings.TrimSpace(machineCode)).Scan(&mode)
	if err == sql.ErrNoRows { return "rule", nil }
	if err != nil { return "", err }
	return mode, nil
}

// SetMachineProxyMode atomically changes only the selected machine's routing policy.
func (s *Store) SetMachineProxyMode(machineCode, mode string) error {
	machineCode = strings.TrimSpace(machineCode)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if machineCode == "" || machineCode == "__GLOBAL__" { return fmt.Errorf("机器码无效") }
	switch mode { case "global", "split", "rule", "return", "game": default: return fmt.Errorf("代理模式无效") }
	_, err := s.db.Exec(`INSERT INTO machine_proxy_settings(machine_code,routing_mode,updated_at) VALUES(?,?,?)
		ON CONFLICT(machine_code) DO UPDATE SET routing_mode=excluded.routing_mode,updated_at=excluded.updated_at`, machineCode, mode, time.Now().Format(time.RFC3339))
	return err
}

func (s *Store) ListProxies() ([]Proxy, error) {
	rows, err := s.db.Query(`SELECT id,name,mode,type,server,port,source_cidr,machine_code,config_json,enabled FROM proxies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		var extra string
		var en bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.SourceCIDR, &p.MachineCode, &extra, &en); err != nil {
			return nil, err
		}
		p.Enabled = en
		p.Extra = map[string]any{}
		if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil {
			return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err)
		}
		if p.Extra == nil {
			p.Extra = map[string]any{}
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历代理记录失败: %w", err)
	}
	return out, nil
}

func (s *Store) GetProxy(id int64) (*Proxy, error) {
	var p Proxy
	var extra string
	var en bool
	err := s.db.QueryRow(`SELECT id,name,mode,type,server,port,source_cidr,machine_code,config_json,enabled FROM proxies WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.SourceCIDR, &p.MachineCode, &extra, &en)
	if err != nil {
		return nil, err
	}
	p.Enabled = en
	p.Extra = map[string]any{}
	if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil {
		return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err)
	}
	if p.Extra == nil {
		p.Extra = map[string]any{}
	}
	return &p, nil
}

func (s *Store) CreateProxy(p *Proxy) error {
	// Proxy rows retain a neutral mode; routing policy is stored per machine.
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理扩展配置失败: %w", err)
	}
	err = s.db.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,source_cidr,machine_code,config_json,enabled) VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, p.Name, p.Mode, p.Type, p.Server, p.Port, p.SourceCIDR, p.MachineCode, string(extra), p.Enabled).Scan(&p.ID)
	if err != nil {
		return err
	}
	return nil
}

func (s *Store) UpdateProxy(p *Proxy) error {
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理配置失败: %w", err)
	}
	result, err := s.db.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,source_cidr=?,machine_code=?,config_json=?,enabled=? WHERE id=?`, p.Name, p.Type, p.Server, p.Port, p.SourceCIDR, p.MachineCode, string(extra), p.Enabled, p.ID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteProxy(id int64) error {
	result, err := s.db.Exec(`DELETE FROM proxies WHERE id=?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteProxies(ids []int64) error {
	if len(ids) == 0 {
		return fmt.Errorf("未选择代理")
	}
	// Reject invalid and duplicate IDs before opening the transaction. A
	// duplicate could otherwise make the response count differ from rows deleted.
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("代理 ID 无效")
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("代理 ID %d 重复", id)
		}
		seen[id] = struct{}{}
	}

	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		result, err := tx.Exec(`DELETE FROM proxies WHERE id=?`, id)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("代理 ID %d 不存在，已取消整批删除", id)
		}
	}
	return tx.Commit()
}

func (s *Store) BindProxiesToMachine(ids []int64, machineCode string) error {
	if len(ids) == 0 {
		return fmt.Errorf("未选择代理")
	}
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" || len(machineCode) > 64 {
		return fmt.Errorf("节点实例机器码无效")
	}
	for _, ch := range machineCode {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return fmt.Errorf("节点实例机器码无效")
		}
	}
	// Validate the complete request before mutation. Duplicate IDs must not
	// inflate the API's updated count or silently repeat the same association.
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("代理 ID 无效")
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("代理 ID %d 重复", id)
		}
		seen[id] = struct{}{}
	}

	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		result, err := tx.Exec(`UPDATE proxies SET machine_code=? WHERE id=?`, machineCode, id)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("代理 ID %d 不存在，已取消整批关联", id)
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteSettings(keys []string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, k := range keys {
		if _, err := tx.Exec("DELETE FROM settings WHERE key=?", k); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteAgentBinding atomically revokes a machine credential and clears live node status.
// The node's YAML is retained for audit/re-registration.
func (s *Store) DeleteAgentBinding(machineCode string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The credential row is the authoritative binding. Do not report a
	// successful revocation for an unknown machine code.
	credentialResult, err := tx.Exec(`DELETE FROM settings WHERE key=?`, "agent_machine_"+machineCode)
	if err != nil {
		return err
	}
	credentialRows, err := credentialResult.RowsAffected()
	if err != nil {
		return err
	}
	if credentialRows == 0 {
		return sql.ErrNoRows
	}
	// Subscription credentials are bound to the same Agent binding and must
	// be revoked atomically with the Agent credential.
	if _, err := tx.Exec(`DELETE FROM settings WHERE key=?`, "agent_subscription_token_hash_"+machineCode); err != nil {
		return fmt.Errorf("撤销 Agent 订阅凭据失败: %w", err)
	}
	// Revoke every explicit proxy grant before removing the credential. Keep the
	// stable identity and revoked rows so a later registration cannot inherit
	// the deleted Agent's previous permissions.
	var agentID string
	identityErr := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE`, machineCode).Scan(&agentID)
	if identityErr != nil && identityErr != sql.ErrNoRows {
		return fmt.Errorf("锁定 Agent 稳定身份失败: %w", identityErr)
	}
	if identityErr == nil {
		// Snapshot the active grants before revoking them. The durable outbox
		// event and monotonically increasing epoch are committed atomically with
		// credential deletion, so reconnect/replay can never miss this revoke.
		proxyRows, err := tx.Query(`SELECT proxy_id FROM proxy_agent_bindings WHERE agent_id=$1::uuid AND state='active' ORDER BY proxy_id FOR UPDATE`, agentID)
		if err != nil {
			return fmt.Errorf("读取待撤销的 Agent 代理授权失败: %w", err)
		}
		revokedProxyIDs := make([]int64, 0)
		for proxyRows.Next() {
			var proxyID int64
			if err := proxyRows.Scan(&proxyID); err != nil {
				_ = proxyRows.Close()
				return fmt.Errorf("读取待撤销的代理 ID 失败: %w", err)
			}
			revokedProxyIDs = append(revokedProxyIDs, proxyID)
		}
		if err := proxyRows.Err(); err != nil {
			_ = proxyRows.Close()
			return fmt.Errorf("遍历待撤销的代理授权失败: %w", err)
		}
		if err := proxyRows.Close(); err != nil {
			return fmt.Errorf("关闭待撤销代理授权结果失败: %w", err)
		}
		revokedProxyIDsJSON, err := json.Marshal(revokedProxyIDs)
		if err != nil {
			return fmt.Errorf("序列化撤销代理授权事件失败: %w", err)
		}
		var authorizationRevision int64
		if err := tx.QueryRow(`
			UPDATE agent_identities
			   SET authorization_revision = authorization_revision + 1
			 WHERE agent_id = ?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("递增 Agent 撤销授权版本失败: %w", err)
		}
		var revokeEpoch int64
		if err := tx.QueryRow(`
			INSERT INTO agent_authorization_revocation_state(agent_id, revoke_epoch)
			VALUES(?::uuid, 1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("递增 Agent 撤权 epoch 失败: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO agent_authorization_revocation_outbox
			    (agent_id, machine_code, event_type, revoke_epoch, authorization_revision, revoked_proxy_ids)
			VALUES(?::uuid, ?, 'authorization_revoked', ?, ?, ?::jsonb)
		`, agentID, machineCode, revokeEpoch, authorizationRevision, string(revokedProxyIDsJSON)); err != nil {
			return fmt.Errorf("持久化 Agent 撤权事件失败: %w", err)
		}
		if _, err := tx.Exec(`UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND state='active'`, agentID); err != nil {
			return fmt.Errorf("撤销 Agent 的代理授权失败: %w", err)
		}
		// An old pending snapshot must never survive credential revocation and
		// become deliverable after the same machine_code registers again.
		if _, err := tx.Exec(`
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent credential revoked; pending Apply invalidated',
			       rollback_state='credential_revoked',
			       activation_state='failed',
			       activation_failure_message='Agent credential revoked; pending Apply invalidated',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("终止已撤销 Agent 的 pending Apply 失败: %w", err)
		}
		// Retain the stable identity and revoked history, but clear registration
		// proof so a newly preallocated token cannot inherit registered status.
		if _, err := tx.Exec(`UPDATE agent_identities SET registered_at=NULL WHERE agent_id=?::uuid`, agentID); err != nil {
			return fmt.Errorf("清除 Agent 注册状态失败: %w", err)
		}
	}
	for _, key := range []string{"agent_lastseen_" + machineCode, "agent_config_requested_at_" + machineCode, "agent_status_" + machineCode, "agent_command_" + machineCode, "agent_command_result_" + machineCode, "agent_secret_" + machineCode, "agent_mihomo_secret_" + machineCode} {
		if _, err := tx.Exec(`DELETE FROM settings WHERE key=?`, key); err != nil {
			return err
		}
	}
	// Remove the live template binding in the same transaction as revoking the
	// machine credential. Keep node_configs and node_template_history for audit
	// and possible re-registration; only the active binding must disappear.
	if _, err := tx.Exec(`DELETE FROM node_template_bindings WHERE machine_code=?`, machineCode); err != nil {
		return err
	}
	return tx.Commit()
}

type NodeConfig struct {
	MachineCode string `json:"machine_code"`
	YAML        string `json:"config_yaml"`
	UpdatedAt   string `json:"updated_at"`
	NeedsReview bool `json:"needs_review,omitempty"`
	ReviewReason string `json:"review_reason,omitempty"`
}


func (s *Store) GetNodeConfig(machineCode string) (*NodeConfig, error) {
	c := &NodeConfig{}
	err := s.db.QueryRow(
		`SELECT machine_code, yaml_text, updated_at
         FROM node_configs WHERE machine_code=?`,
		machineCode,
	).Scan(&c.MachineCode, &c.YAML, &c.UpdatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) SaveNodeConfig(machineCode, yamlText string) error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// An explicit node-config save supersedes every unresolved immutable
	// Apply snapshot. Keep invalidation and YAML replacement atomic.
	if err := invalidatePendingAgentApplyTx(tx, machineCode); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES(?,?,?) ON CONFLICT(machine_code) DO UPDATE SET yaml_text=excluded.yaml_text, updated_at=excluded.updated_at`, machineCode, yamlText, time.Now().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveApprovedNodeConfig commits the administrator-approved YAML, clears its
// review gate, and records independent-template provenance as one operation.
// A failure in any part leaves the previous draft, gate, binding and Apply state
// intact.
func (s *Store) SaveApprovedNodeConfig(machineCode, yamlText, configSHA256 string) error {
	code := strings.TrimSpace(machineCode)
	if code == "" || len(code) > 64 {
		return fmt.Errorf("Agent machine_code 无效")
	}
	if len(configSHA256) != 64 {
		return fmt.Errorf("节点配置 SHA-256 无效")
	}
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := invalidatePendingAgentApplyTx(tx, code); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at)
		VALUES(?,?,?) ON CONFLICT(machine_code) DO UPDATE
		SET yaml_text=excluded.yaml_text,updated_at=excluded.updated_at`,
		code, yamlText, now); err != nil {
		return fmt.Errorf("保存节点配置失败: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?, '')
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`,
		agentPolicyReviewSettingPrefix+code); err != nil {
		return fmt.Errorf("清除 Agent 策略复核标记失败: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO node_template_bindings
		(machine_code,template_version,config_sha256,source,updated_at)
		VALUES(?,0,?,'independent',?)
		ON CONFLICT(machine_code) DO UPDATE SET template_version=0,
		config_sha256=EXCLUDED.config_sha256,source='independent',updated_at=EXCLUDED.updated_at`,
		code, configSHA256, now); err != nil {
		return fmt.Errorf("更新节点独立配置来源记录失败: %w", err)
	}
	return tx.Commit()
}

// SaveNodeConfigIfUnchanged performs an optimistic write. It updates an existing
// row only when the YAML still matches the caller's snapshot; an absent row may
// be initialized only when expectedYAML is empty. This prevents background
// normalization from overwriting a newer manual edit.
func (s *Store) SaveNodeConfigIfUnchanged(machineCode, expectedYAML, yamlText string) (bool, error) {
	tx, err := s.db.Beginx()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Agent config normalization is also a live node-config replacement.
	// Invalidate any unresolved Apply in the same transaction, but roll the
	// invalidation back if the optimistic YAML compare finds a newer edit.
	if err := invalidatePendingAgentApplyTx(tx, machineCode); err != nil {
		return false, err
	}
	result, err := tx.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES(?,?,?)
		ON CONFLICT(machine_code) DO UPDATE SET yaml_text=excluded.yaml_text, updated_at=excluded.updated_at
		WHERE node_configs.yaml_text=?`,
		machineCode, yamlText, time.Now().Format(time.RFC3339), expectedYAML)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if affected != 1 {
		return false, nil
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// SaveNodeConfigIfEmpty 只初始化不存在或内容为空的节点配置。
// 已存在的非空 YAML 不会被自动同步覆盖。
// SaveNodeConfigs atomically replaces a batch of node configurations.
// If any write fails, the transaction rolls back so nodes cannot be left on a
// partially synchronized generation.
func (s *Store) SaveNodeConfigs(configs map[string]string) error {
	if len(configs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(configs))
	for machineCode := range configs {
		if strings.TrimSpace(machineCode) == "" {
			return fmt.Errorf("机器码不能为空")
		}
		keys = append(keys, machineCode)
	}
	sort.Strings(keys)

	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES(?,?,?) ON CONFLICT(machine_code) DO UPDATE SET yaml_text=excluded.yaml_text, updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Format(time.RFC3339)
	for _, machineCode := range keys {
		if _, err := stmt.Exec(machineCode, configs[machineCode], now); err != nil {
			return fmt.Errorf("保存机器 %s 的配置失败: %w", machineCode, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

// SaveNodeConfigsIfUnchanged atomically refreshes a batch only when every row
// still matches the snapshot used to generate it. Any concurrent manual edit
// aborts the entire batch instead of being overwritten by stale generated YAML.
func (s *Store) SaveNodeConfigsIfUnchanged(expected, configs map[string]string) error {
	if len(configs) != len(expected) {
		return fmt.Errorf("节点配置快照与候选数量不一致")
	}
	if len(configs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(configs))
	for machineCode := range configs {
		if strings.TrimSpace(machineCode) == "" {
			return fmt.Errorf("机器码不能为空")
		}
		if _, ok := expected[machineCode]; !ok {
			return fmt.Errorf("机器 %s 缺少配置快照", machineCode)
		}
		keys = append(keys, machineCode)
	}
	sort.Strings(keys)
	tx, err := s.db.Beginx()
	if err != nil { return err }
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES(?,?,?)
		ON CONFLICT(machine_code) DO UPDATE SET yaml_text=excluded.yaml_text,updated_at=excluded.updated_at
		WHERE node_configs.yaml_text=?`)
	if err != nil { return err }
	defer stmt.Close()
	now := time.Now().Format(time.RFC3339)
	for _, machineCode := range keys {
		result, err := stmt.Exec(machineCode, configs[machineCode], now, expected[machineCode])
		if err != nil { return fmt.Errorf("刷新机器 %s 的配置失败: %w", machineCode, err) }
		affected, err := result.RowsAffected()
		if err != nil { return err }
		if affected != 1 {
			return fmt.Errorf("机器 %s 的配置在同步期间已被修改；已取消本次批量同步，请重试", machineCode)
		}
	}
	return tx.Commit()
}

func (s *Store) SaveNodeConfigIfEmpty(machineCode, yamlText string) error {
	_, err := s.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at)
                VALUES(?,?,?)
                ON CONFLICT(machine_code) DO UPDATE SET
                        yaml_text=excluded.yaml_text,
                        updated_at=excluded.updated_at
                WHERE trim(node_configs.yaml_text) = ''`,
		machineCode, yamlText, time.Now().Format(time.RFC3339))
	return err
}


// AgentApplySnapshot is an immutable controller-side configuration snapshot.
// AgentID is the stable database identity; MachineCode remains a compatibility
// key used only to resolve the authenticated credential.
type AgentApplySnapshot struct {
	AgentID string
	Generation uint64
	RequestID string
	YAML string
	SHA256 string
	AppliedSHA256 string
	RollbackState string
	Message string
	State string
	ActivationState string
	ActivationFailureMessage string
}

func digestAgentApplyPayload(value string) string { return applyprotocol.Digest(value) }

// EnsureAgentIdentity returns the durable UUID bound to an authenticated
// machine_code. The UUID is generated once and survives credential rotation.
func (s *Store) EnsureAgentIdentity(ctx context.Context, machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" { return "", fmt.Errorf("Agent machine_code 不能为空") }
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO agent_identities(machine_code) VALUES($1)
		ON CONFLICT(machine_code) DO NOTHING
	`, machineCode); err != nil {
		return "", fmt.Errorf("创建 Agent 稳定身份失败: %w", err)
	}
	var agentID string
	if err := s.db.QueryRowContext(ctx, `SELECT agent_id::text FROM agent_identities WHERE machine_code=$1`, machineCode).Scan(&agentID); err != nil {
		return "", fmt.Errorf("读取 Agent 稳定身份失败: %w", err)
	}
	return agentID, nil
}

// AgentAuthorizationRevision returns the registered Agent's current authorization revision.
// Apply generation compares this value again under the identity row lock so a
// candidate built across a concurrent binding change cannot be approved.
func (s *Store) AgentAuthorizationRevision(ctx context.Context, machineCode string) (int64, error) {
	var revision int64
	err := s.db.QueryRowContext(ctx, `
		SELECT authorization_revision
		FROM agent_identities
		WHERE machine_code=$1 AND registered_at IS NOT NULL
	`, strings.TrimSpace(machineCode)).Scan(&revision)
	if err != nil {
		return 0, fmt.Errorf("读取 Agent 授权版本失败: %w", err)
	}
	return revision, nil
}

// PrepareAgentApplySnapshot allocates one immutable generation for an Agent.
// Existing callers retain the compatibility form without a prebuilt revision.
func (s *Store) PrepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string) (*AgentApplySnapshot, error) {
	return s.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, nil, "")
}

// PrepareAgentApplySnapshotAtRevision rejects a candidate if its authorization
// inputs changed between candidate generation and the durable snapshot commit.
func (s *Store) PrepareAgentApplySnapshotAtRevision(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64) (*AgentApplySnapshot, error) {
	return s.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, &expectedRevision, "")
}

// PrepareAgentApplySnapshotWithFence binds the candidate to both the exact saved
// draft and the authorization revision observed before candidate construction.
func (s *Store) PrepareAgentApplySnapshotWithFence(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64, expectedDraftSHA256 string) (*AgentApplySnapshot, error) {
	return s.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, &expectedRevision, expectedDraftSHA256)
}

func (s *Store) prepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision *int64, expectedDraftSHA256 string) (*AgentApplySnapshot, error) {
	machineCode = strings.TrimSpace(machineCode)
	requestID = strings.TrimSpace(requestID)
	if machineCode == "" || requestID == "" || len(requestID) > 128 || strings.TrimSpace(policyYAML) == "" {
		return nil, fmt.Errorf("Agent Apply 快照字段无效")
	}
	policyHash := digestAgentApplyPayload(policyYAML)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, fmt.Errorf("启动 Agent Apply 快照事务失败: %w", err)
	}
	defer tx.Rollback()
	// Apply is a privileged operation, not an identity-allocation path.
	// Lock the dedicated credential first (the same order used by grant and
	// credential-revocation transactions), then require completed registration
	// on the durable identity. A preallocated token or identity row alone must
	// never make an Agent eligible for an Apply snapshot.
	var credential, globalToken string
	if err := tx.QueryRowContext(ctx, `
		SELECT value FROM settings WHERE key=$1 FOR SHARE
	`, "agent_machine_"+machineCode).Scan(&credential); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("Agent 未绑定专属凭据，拒绝创建 Apply 快照")
		}
		return nil, fmt.Errorf("锁定 Agent 专属凭据失败: %w", err)
	}
	if strings.TrimSpace(credential) == "" {
		return nil, fmt.Errorf("Agent 专属凭据为空，拒绝创建 Apply 快照")
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT value FROM settings WHERE key='agent_token' FOR SHARE
	`).Scan(&globalToken); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("锁定全局 Agent 注册凭据失败: %w", err)
	}
	if credential == globalToken {
		return nil, fmt.Errorf("Agent 尚未完成独立注册，拒绝创建 Apply 快照")
	}
	var agentID string
	var registeredAt sql.NullTime
	var authorizationRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id::text, registered_at, authorization_revision
		FROM agent_identities WHERE machine_code=$1 FOR UPDATE
	`, machineCode).Scan(&agentID, &registeredAt, &authorizationRevision); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("Agent 稳定身份不存在，拒绝创建 Apply 快照")
		}
		return nil, fmt.Errorf("锁定 Agent 稳定身份失败: %w", err)
	}
	if !registeredAt.Valid {
		return nil, fmt.Errorf("Agent 尚未完成注册，拒绝创建 Apply 快照")
	}
	// A newer Apply changes the Agent lifecycle binding used by the durable
	// revocation-clear ticket. Do not advance that lifecycle until the exact
	// ticket has been consumed and acknowledged. This check is serialized with
	// ticket creation by the Agent identity row lock held above.
	var pendingClear bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM agent_authorization_revocation_clear_outbox
			WHERE agent_id=$1::uuid AND delivery_state='pending'
		)
	`, agentID).Scan(&pendingClear); err != nil {
		return nil, fmt.Errorf("检查 Agent 撤权清除授权状态失败: %w", err)
	}
	if pendingClear {
		return nil, fmt.Errorf("Agent 存在尚未确认的撤权清除授权；必须先完成精确 ACK，再创建下一代 Apply")
	}
	if expectedRevision != nil && authorizationRevision != *expectedRevision {
		return nil, fmt.Errorf("Agent 授权版本在候选配置生成期间发生变化；拒绝创建快照，请重新复核")
	}
	if expectedDraftSHA256 != "" {
		decoded, decodeErr := hex.DecodeString(expectedDraftSHA256)
		if decodeErr != nil || len(decoded) != 32 || expectedDraftSHA256 != strings.ToLower(expectedDraftSHA256) {
			return nil, fmt.Errorf("Apply 草稿摘要无效")
		}
		var currentDraft string
		if err := tx.QueryRowContext(ctx, `
			SELECT yaml_text FROM node_configs WHERE machine_code=$1 FOR SHARE
		`, machineCode).Scan(&currentDraft); err != nil {
			return nil, fmt.Errorf("锁定管理员保存的节点配置草稿失败: %w", err)
		}
		if digestAgentApplyPayload(currentDraft) != expectedDraftSHA256 {
			return nil, fmt.Errorf("节点配置草稿在 Apply 候选生成期间发生变化；拒绝创建快照，请重新加载")
		}
		var reviewReason string
		err := tx.QueryRowContext(ctx, `
			SELECT value FROM settings WHERE key=$1 FOR SHARE
		`, agentPolicyReviewSettingPrefix+machineCode).Scan(&reviewReason)
		if err != nil && err != sql.ErrNoRows {
			return nil, fmt.Errorf("锁定节点策略复核状态失败: %w", err)
		}
		if strings.TrimSpace(reviewReason) != "" {
			return nil, fmt.Errorf("节点策略在 Apply 候选生成期间被标记为待复核；拒绝创建快照")
		}
	}
	var existing AgentApplySnapshot
	var activationState string
	err = tx.QueryRowContext(ctx, `
		SELECT generation, request_id, policy_yaml, policy_sha256, apply_state, activation_state
		FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND updated_at >= $2
		  AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		FOR UPDATE
	`, agentID, registeredAt.Time).Scan(&existing.Generation, &existing.RequestID, &existing.YAML,
		&existing.SHA256, &existing.State, &activationState)
	if err == nil {
		if existing.RequestID != requestID {
			return nil, fmt.Errorf("Agent 存在未完成 Apply generation=%d request_id=%q；拒绝被新请求覆盖", existing.Generation, existing.RequestID)
		}
		existing.AgentID = agentID
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("提交 Agent Apply 恢复事务失败: %w", err)
		}
		return &existing, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("读取 Agent pending Apply 失败: %w", err)
	}
	var generation uint64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(generation),0)+1 FROM agent_apply_transactions WHERE agent_id=$1::uuid
	`, agentID).Scan(&generation); err != nil {
		return nil, fmt.Errorf("分配 Agent Apply generation 失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_apply_transactions(
			agent_id,generation,request_id,policy_yaml,policy_sha256,apply_state,authorization_revision
		) VALUES($1::uuid,$2,$3,$4,$5,'pending',$6)
	`, agentID, generation, requestID, policyYAML, policyHash, authorizationRevision); err != nil {
		return nil, fmt.Errorf("持久化 Agent 不可变 Apply 快照失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交 Agent Apply 快照失败: %w", err)
	}
	return &AgentApplySnapshot{AgentID: agentID, Generation: generation, RequestID: requestID, YAML: policyYAML, SHA256: policyHash, State: "pending"}, nil
}

// LatestAcknowledgedAgentApplySnapshot returns the last durably Activated policy
// (or a legacy-unverified policy from before activation receipts existed). An ACK
// with activation_state=pending or failed is never eligible for config.unchanged.
func (s *Store) LatestAcknowledgedAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
	var out AgentApplySnapshot
	err := s.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.apply_state='acknowledged'
		  AND t.activation_state IN ('activated', 'legacy_unverified')
		ORDER BY t.generation DESC LIMIT 1
	`, strings.TrimSpace(machineCode)).Scan(&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,&out.State)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent 最近已确认策略失败: %w",err) }
	return &out,nil
}

// AckAgentApply durably records one Agent's exact transaction receipt. Exact
// duplicate ACKs are idempotent; conflicting or cross-generation ACKs fail.
func (s *Store) AckAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, applyState, appliedHash, rollbackState, message string) error {
	validHash := func(value string, optional bool) bool {
		if value == "" {
			return optional
		}
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
	}
	validRollbackState := rollbackState == "none" || rollbackState == "succeeded" ||
		rollbackState == "failed" || rollbackState == "not_reported" || rollbackState == "not_attempted"
	if strings.TrimSpace(machineCode) == "" || strings.TrimSpace(requestID) == "" || generation == 0 ||
		(applyState != "applied" && applyState != "unchanged" && applyState != "failed") ||
		!validRollbackState || len(message) > 2048 ||
		!validHash(appliedHash, applyState == "failed") {
		return fmt.Errorf("Agent Apply ACK 字段无效")
	}
	if applyState == "failed" && rollbackState == "none" {
		return fmt.Errorf("failed Agent Apply ACK must report an explicit fail-stop disposition")
	}
	if applyState != "failed" && rollbackState != "none" {
		return fmt.Errorf("successful Agent Apply ACK cannot report rollback")
	}
	tx,err:=s.db.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelSerializable})
	if err!=nil{return fmt.Errorf("启动 Agent Apply ACK 事务失败: %w",err)}
	defer tx.Rollback()
	var agentID string
	var registeredAt sql.NullTime
	if err:=tx.QueryRowContext(ctx,`SELECT agent_id::text, registered_at FROM agent_identities WHERE machine_code=$1 FOR UPDATE`,strings.TrimSpace(machineCode)).Scan(&agentID,&registeredAt);err!=nil{return fmt.Errorf("解析 ACK 的 Agent 稳定身份失败: %w",err)}
	if !registeredAt.Valid { return fmt.Errorf("Agent 尚未完成注册，拒绝接受 Apply ACK") }
	var policyHash,state,priorApplied,priorRollback,priorMessage,activationState string
	err=tx.QueryRowContext(ctx,`
		SELECT policy_sha256,apply_state,applied_sha256,rollback_state,result_message,activation_state
		FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2 AND updated_at >= $5
		  AND (request_id=$3 OR $4='unchanged')
		FOR UPDATE
	`,agentID,generation,requestID,applyState,registeredAt.Time).Scan(&policyHash,&state,&priorApplied,&priorRollback,&priorMessage,&activationState)
	if err!=nil{return fmt.Errorf("ACK 不匹配任何持久化 Apply transaction: %w",err)}
	if state=="pending" && applyState=="unchanged" {
		return fmt.Errorf("pending Apply transaction cannot be acknowledged as unchanged")
	}
	if state!="pending" {
		if state=="acknowledged" && applyState=="unchanged" && appliedHash==policyHash &&
			(activationState=="activated" || activationState=="legacy_unverified") {
			// A fresh config.request ID may confirm an already active immutable
			// generation without creating or mutating a new Apply transaction.
			return tx.Commit()
		}
		wantState:="acknowledged"; if applyState=="failed"{wantState="failed"}
		if state==wantState && priorApplied==appliedHash && priorRollback==rollbackState && priorMessage==message &&
			!(state=="acknowledged" && activationState=="failed") {
			return tx.Commit()
		}
		return fmt.Errorf("重复或冲突的 Agent Apply ACK 被拒绝")
	}
	if applyState!="failed" && appliedHash!=policyHash {
		return fmt.Errorf("Agent Applied 摘要与不可变控制器快照不匹配")
	}
	nextState:="acknowledged"; if applyState=="failed"{nextState="failed"}
	if _,err:=tx.ExecContext(ctx,`
		UPDATE agent_apply_transactions
		SET apply_state=$4,applied_sha256=$5,
		    rollback_state=$6,result_message=$7,
		    activation_state=CASE WHEN $4='failed' THEN 'failed' ELSE activation_state END,
		    activation_failure_message=CASE WHEN $4='failed' THEN $7 ELSE activation_failure_message END,
		    activation_failure_applied_sha256=CASE WHEN $4='failed' THEN $5 ELSE activation_failure_applied_sha256 END,
		    updated_at=CURRENT_TIMESTAMP
		WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
	`,agentID,generation,requestID,nextState,appliedHash,rollbackState,message);err!=nil{
		return fmt.Errorf("持久化 Agent Apply ACK 失败: %w",err)
	}
	return tx.Commit()
}

// ActivateAgentApply durably records the Agent's post-readiness activation receipt.
// Exact duplicates are idempotent; pending or failed Apply transactions cannot activate.
func (s *Store) ActivateAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, appliedHash string) error {
	machineCode = strings.TrimSpace(machineCode)
	requestID = strings.TrimSpace(requestID)
	if machineCode == "" || requestID == "" || generation == 0 {
		return fmt.Errorf("Agent Activated receipt identity is invalid")
	}
	decodedHash, hashErr := hex.DecodeString(appliedHash)
	if hashErr != nil || len(decodedHash) != 32 || appliedHash != strings.ToLower(appliedHash) {
		return fmt.Errorf("Agent Activated receipt digest is invalid")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("start Agent activation transaction: %w", err)
	}
	defer tx.Rollback()

	var agentID, transactionID, request, policyHash string
	var applyState, storedAppliedHash, activationState string
	var priorPolicyHash string
	var applyAuthorizationRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.transaction_id::text,t.request_id,t.policy_sha256,t.apply_state,
		       t.applied_sha256,t.activation_state,t.authorization_revision,t.activation_sha256
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.generation=$2
		FOR UPDATE
	`, machineCode, generation).Scan(
		&agentID, &transactionID, &request, &policyHash, &applyState,
		&storedAppliedHash, &activationState, &applyAuthorizationRevision, &priorPolicyHash,
	); err != nil {
		return fmt.Errorf("Activated receipt does not match an Agent transaction: %w", err)
	}
	if request != requestID || policyHash != appliedHash {
		return fmt.Errorf("Agent Activated receipt request ID or digest does not match immutable snapshot")
	}
	if applyState != "acknowledged" {
		return fmt.Errorf("Agent transaction must be acknowledged before activation")
	}
	if storedAppliedHash != appliedHash {
		return fmt.Errorf("persisted Applied receipt does not match activation receipt")
	}
	if activationState == "activated" {
		if priorPolicyHash == appliedHash {
			return tx.Commit()
		}
		return fmt.Errorf("conflicting duplicate Agent Activated receipt")
	}
	if activationState != "pending" {
		return fmt.Errorf("Agent transaction activation state is invalid")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE agent_apply_transactions
		SET activation_state='activated', activation_sha256=$4,
		    activated_at=CURRENT_TIMESTAMP,
		    updated_at=CURRENT_TIMESTAMP
		WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
		  AND apply_state='acknowledged' AND activation_state='pending'
	`, agentID, generation, requestID, appliedHash); err != nil {
		return fmt.Errorf("persist Agent Activated receipt: %w", err)
	}
	if err := enqueueAgentAuthorizationRevocationClearTx(ctx, tx, machineCode, agentID, transactionID, requestID, generation, applyAuthorizationRevision); err != nil {
		return fmt.Errorf("enqueue Apply-bound revocation clear authorization: %w", err)
	}
	return tx.Commit()
}

// RecordInterruptedAgentApplyFailure durably terminalizes an Agent-local failure
// receipt after restart. A pre-ACK Apply becomes failed; an ACKed but not
// Activated Apply becomes activation_state=failed. Duplicate terminal receipts are
// idempotent; an earlier controller terminal decision is preserved.
func (s *Store) RecordInterruptedAgentApplyFailure(ctx context.Context, machineCode, requestID string, generation uint64, policyHash, appliedHash, rollbackState, message string) (string, error) {
	validHash := func(value string, optional bool) bool {
		if value == "" {
			return optional
		}
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
	}
	if strings.TrimSpace(machineCode) == "" || strings.TrimSpace(requestID) == "" || generation == 0 ||
		!validHash(policyHash, false) || !validHash(appliedHash, true) ||
		(rollbackState != "not_attempted" && rollbackState != "succeeded" && rollbackState != "failed") ||
		len(message) == 0 || len(message) > 2048 {
		return "", fmt.Errorf("interrupted Agent Apply failure receipt is invalid")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return "", fmt.Errorf("start interrupted Agent Apply receipt transaction: %w", err)
	}
	defer tx.Rollback()

	var agentID string
	var registeredAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id::text, registered_at FROM agent_identities
		WHERE machine_code=$1 FOR UPDATE
	`, strings.TrimSpace(machineCode)).Scan(&agentID, &registeredAt); err != nil {
		return "", fmt.Errorf("resolve interrupted Agent identity: %w", err)
	}
	if !registeredAt.Valid {
		return "", fmt.Errorf("Agent is not registered")
	}

	var storedRequest, storedPolicy, storedApplied, storedRollback, storedMessage string
	var applyState, activationState, activationFailureMessage, activationFailureApplied string
	if err := tx.QueryRowContext(ctx, `
		SELECT request_id, policy_sha256, applied_sha256, rollback_state, result_message,
		       apply_state, activation_state, activation_failure_message, activation_failure_applied_sha256
		FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2 AND updated_at >= $3 AND request_id=$4
		FOR UPDATE
	`, agentID, generation, registeredAt.Time, requestID).Scan(
		&storedRequest, &storedPolicy, &storedApplied, &storedRollback, &storedMessage,
		&applyState, &activationState, &activationFailureMessage, &activationFailureApplied,
	); err != nil {
		return "", fmt.Errorf("interrupted receipt does not match a durable Apply transaction: %w", err)
	}
	if storedRequest != requestID || storedPolicy != policyHash {
		return "", fmt.Errorf("interrupted receipt request ID or policy digest does not match immutable Apply")
	}

	switch {
	case applyState == "pending":
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_apply_transactions
			SET apply_state='failed', applied_sha256=$4, rollback_state=$5,
			    result_message=$6, activation_state='failed',
			    activation_failure_message=$6, activation_failure_applied_sha256=$4,
			    updated_at=CURRENT_TIMESTAMP
			WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
			  AND apply_state='pending'
		`, agentID, generation, requestID, appliedHash, rollbackState, message); err != nil {
			return "", fmt.Errorf("persist interrupted pre-ACK Apply failure: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "apply_failed", nil
	case applyState == "acknowledged" && activationState == "pending":
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_apply_transactions
			SET activation_state='failed', activation_failure_message=$4,
			    activation_failure_applied_sha256=$5, updated_at=CURRENT_TIMESTAMP
			WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
			  AND apply_state='acknowledged' AND activation_state='pending'
		`, agentID, generation, requestID, message, appliedHash); err != nil {
			return "", fmt.Errorf("persist interrupted post-ACK activation failure: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "activation_failed", nil
	case applyState == "failed":
		// Policy review or revocation may have terminalized this generation
		// before the Agent's restart receipt arrived. Never reopen or overwrite it.
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "apply_failed", nil
	case applyState == "acknowledged" && activationState == "failed":
		if activationFailureMessage == message && activationFailureApplied == appliedHash {
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return "activation_failed", nil
		}
	}
	return "", fmt.Errorf("interrupted receipt conflicts with the durable Apply terminal state")
}
// PendingAgentApplySnapshot returns the sole unresolved immutable transaction,
// if any. It is used before the unchanged fast path so an older active snapshot
// can never hide a newer pending apply.
func (s *Store) PendingAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
	var out AgentApplySnapshot
	err := s.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.apply_state='pending'
		LIMIT 1
	`, strings.TrimSpace(machineCode)).Scan(&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,&out.State)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent pending Apply 快照失败: %w",err) }
	return &out,nil
}


// AgentApplyTransactionByRequestID retrieves a terminal or pending transaction
// only for the authenticated Agent's stable identity. It enables reconnect
// recovery when the ACK commit succeeded but the WebSocket response was lost.
func (s *Store) AgentApplyTransactionByRequestID(ctx context.Context, machineCode, requestID string) (*AgentApplySnapshot, error) {
	var out AgentApplySnapshot
	err := s.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,
		       t.applied_sha256,t.rollback_state,t.result_message,t.apply_state,
		       t.activation_state,t.activation_failure_message
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.request_id=$2
	`, strings.TrimSpace(machineCode), strings.TrimSpace(requestID)).Scan(
		&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,
		&out.AppliedSHA256,&out.RollbackState,&out.Message,&out.State,
		&out.ActivationState,&out.ActivationFailureMessage)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent Apply 事务恢复状态失败: %w",err) }
	return &out,nil
}


const agentPolicyReviewSettingPrefix = "agent_policy_review_"

// AgentPolicyReview returns a non-empty reason while the stored approved YAML
// is stale relative to proxy authorization or routing inputs.
func (s *Store) AgentPolicyReview(machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" { return "", fmt.Errorf("Agent machine_code 不能为空") }
	value, err := s.GetSetting(agentPolicyReviewSettingPrefix + machineCode)
	if err == sql.ErrNoRows { return "", nil }
	if err != nil { return "", fmt.Errorf("读取 Agent 策略复核状态失败: %w", err) }
	return strings.TrimSpace(value), nil
}

// SetAgentPolicyReview marks an existing policy as requiring explicit review.
// An empty reason clears the marker after an administrator saves the policy.
// SetAgentPolicyReview marks or clears one Agent policy review state.
func (s *Store) SetAgentPolicyReview(machineCode, reason string) error {
	return s.SetAgentPolicyReviews(map[string]string{machineCode: reason})
}

// SetAgentPolicyReviews applies a batch of policy review states atomically.
// Setting a non-empty reason also terminalizes unresolved Apply snapshots in
// the same transaction, so a previously delivered or redelivered stale
// snapshot cannot become Managed after the review gate is set.
func (s *Store) SetAgentPolicyReviews(reasons map[string]string) error {
	if len(reasons) == 0 {
		return nil
	}
	normalizedReasons := make(map[string]string, len(reasons))
	codes := make([]string, 0, len(reasons))
	for rawCode, rawReason := range reasons {
		code := strings.TrimSpace(rawCode)
		reason := strings.TrimSpace(rawReason)
		if code == "" || len(code) > 64 {
			return fmt.Errorf("Agent machine_code 无效")
		}
		if len(reason) > 512 {
			return fmt.Errorf("Agent 策略复核原因过长")
		}
		if _, exists := normalizedReasons[code]; exists {
			return fmt.Errorf("Agent machine_code 重复: %s", code)
		}
		normalizedReasons[code] = reason
		codes = append(codes, code)
	}
	sort.Strings(codes)

	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("启动 Agent 策略复核事务失败: %w", err)
	}
	defer tx.Rollback()

	// Acquire credentials and stable identities in deterministic machine-code
	// order. This preserves the credential -> identity lock order shared with
	// Apply creation and authorization revocation.
	for _, code := range codes {
		var credential string
		credentialErr := tx.QueryRow(`
			SELECT value FROM settings WHERE key=$1 FOR SHARE
		`, "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, credentialErr)
		}
		var agentID string
		identityErr := tx.QueryRow(`
			SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE
		`, code).Scan(&agentID)
		if identityErr != nil && identityErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, identityErr)
		}
		reason := normalizedReasons[code]
		if reason != "" && identityErr == nil {
			if _, err := tx.Exec(`
				UPDATE agent_apply_transactions
				   SET apply_state='failed',
				       rollback_state='not_attempted',
				       result_message='Agent policy inputs changed; pending Apply invalidated',
				       activation_state='failed',
				       activation_failure_message='Agent policy inputs changed; pending Apply invalidated',
				       updated_at=CURRENT_TIMESTAMP
				 WHERE agent_id=$1::uuid
				   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
			`, agentID); err != nil {
				return fmt.Errorf("失效待复核 Agent Apply 快照失败 (%s): %w", code, err)
			}
		}
		if _, err := tx.Exec(`
			INSERT INTO settings(key,value) VALUES($1,$2)
			ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value
		`, agentPolicyReviewSettingPrefix+code, reason); err != nil {
			return fmt.Errorf("保存 Agent 策略复核状态失败 (%s): %w", code, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交 Agent 策略复核事务失败: %w", err)
	}
	return nil
}

// invalidatePendingAgentApplyTx terminalizes unresolved snapshots while the
// caller holds the same transaction used to replace or restore node config.
// Lock order matches Apply creation and authorization revocation.
func invalidatePendingAgentApplyTx(tx *postgresTx, machineCode string) error {
	code := strings.TrimSpace(machineCode)
	if code == "" || len(code) > 64 {
		return fmt.Errorf("Agent machine_code 无效")
	}
	var credential string
	credentialErr := tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR SHARE`, "agent_machine_"+code).Scan(&credential)
	if credentialErr != nil && credentialErr != sql.ErrNoRows {
		return fmt.Errorf("锁定 Agent 专属凭据失败: %w", credentialErr)
	}
	var agentID string
	identityErr := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code=? FOR UPDATE`, code).Scan(&agentID)
	if identityErr == sql.ErrNoRows {
		return nil
	}
	if identityErr != nil {
		return fmt.Errorf("锁定 Agent 稳定身份失败: %w", identityErr)
	}
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       rollback_state='not_attempted',
		       result_message='Agent node configuration replaced; pending Apply invalidated',
		       activation_state='failed',
		       activation_failure_message='Agent node configuration replaced; pending Apply invalidated',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE agent_id=?::uuid
		   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
	`, agentID); err != nil {
		return fmt.Errorf("失效待处理 Agent Apply 快照失败: %w", err)
	}
	return nil
}

func normalizeProxyAgentCodes(machineCodes []string) ([]string, error) {
	codes := make([]string, 0, len(machineCodes))
	seen := make(map[string]struct{}, len(machineCodes))
	for _, raw := range machineCodes {
		code := strings.TrimSpace(raw)
		if code == "" || code == "__GLOBAL__" || len(code) > 64 {
			return nil, fmt.Errorf("Agent machine_code 无效")
		}
		for _, ch := range code {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
				return nil, fmt.Errorf("Agent machine_code 无效: %s", code)
			}
		}
		if _, ok := seen[code]; ok {
			return nil, fmt.Errorf("Agent machine_code 重复: %s", code)
		}
		seen[code] = struct{}{}
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}


func replaceProxyAgentBindingsTx(tx *postgresTx, proxyID int64, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil {
		return err
	}
	newCodes := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		newCodes[code] = struct{}{}
	}

	// Discover the currently active identities without locking binding rows.
	// Lock order is credential -> stable identity -> binding rows, matching
	// DeleteAgentBinding and serializing changes to the same Agent across proxies.
	rows, err := tx.Query(`
		SELECT i.machine_code
		  FROM proxy_agent_bindings b
		  JOIN agent_identities i ON i.agent_id=b.agent_id
		 WHERE b.proxy_id=? AND b.state='active'
		 ORDER BY i.machine_code
	`, proxyID)
	if err != nil {
		return fmt.Errorf("读取代理现有 Agent 授权失败: %w", err)
	}
	oldCodes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			_ = rows.Close()
			return fmt.Errorf("读取代理现有 Agent 身份失败: %w", err)
		}
		oldCodes = append(oldCodes, code)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("遍历代理现有 Agent 授权失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭代理授权查询失败: %w", err)
	}

	affectedCodes := make(map[string]struct{}, len(oldCodes)+len(codes))
	for _, code := range oldCodes {
		affectedCodes[code] = struct{}{}
	}
	for _, code := range codes {
		affectedCodes[code] = struct{}{}
	}
	orderedCodes := make([]string, 0, len(affectedCodes))
	for code := range affectedCodes {
		orderedCodes = append(orderedCodes, code)
	}
	sort.Strings(orderedCodes)

	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		var credential string
		credentialErr := tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR SHARE`, "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败: %w", credentialErr)
		}
		if _, isNewGrant := newCodes[code]; isNewGrant {
			if credentialErr == sql.ErrNoRows || strings.TrimSpace(credential) == "" {
				return fmt.Errorf("Agent 未注册或专属凭据为空，拒绝授权: %s", code)
			}
		}
		var agentID string
		var registered bool
		if err := tx.QueryRow(`SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE`, code).Scan(&agentID, &registered); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("Agent 稳定身份不存在，拒绝修改授权: %s", code)
			}
			return fmt.Errorf("锁定 Agent 稳定身份失败: %w", err)
		}
		if _, isSelected := newCodes[code]; isSelected && !registered {
			return fmt.Errorf("Agent 尚未完成注册，拒绝新增或保留授权: %s", code)
		}
		agentIDByCode[code] = agentID
	}

	// Re-read and lock the active binding set after all Agent identity locks.
	rows, err = tx.Query(`
		SELECT i.machine_code
		  FROM proxy_agent_bindings b
		  JOIN agent_identities i ON i.agent_id=b.agent_id
		 WHERE b.proxy_id=? AND b.state='active'
		 ORDER BY i.machine_code
		 FOR UPDATE OF b
	`, proxyID)
	if err != nil {
		return fmt.Errorf("锁定代理现有 Agent 授权失败: %w", err)
	}
	lockedOldCodes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			_ = rows.Close()
			return fmt.Errorf("读取锁定的代理 Agent 授权失败: %w", err)
		}
		lockedOldCodes = append(lockedOldCodes, code)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("遍历锁定的代理 Agent 授权失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭锁定的代理授权查询失败: %w", err)
	}

	if _, err := tx.Exec(`UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE proxy_id=? AND state='active'`, proxyID); err != nil {
		return fmt.Errorf("撤销旧代理授权失败: %w", err)
	}
	for _, code := range codes {
		agentID := agentIDByCode[code]
		if _, err := tx.Exec(`INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,revoked_at)
			VALUES (?,?::uuid,'active',NULL)
			ON CONFLICT(proxy_id,agent_id) DO UPDATE SET state='active',revoked_at=NULL`, proxyID, agentID); err != nil {
			return fmt.Errorf("写入代理授权失败: %w", err)
		}
	}

	// A removed grant is a dataplane authorization reduction. Persist its
	// revision, epoch and immutable outbox event in this same transaction;
	// additions are intentionally not mislabeled as revocations.
	oldCodeSet := make(map[string]struct{}, len(lockedOldCodes))
	for _, code := range lockedOldCodes {
		oldCodeSet[code] = struct{}{}
	}
	for _, code := range lockedOldCodes {
		if _, retained := newCodes[code]; retained {
			continue
		}
		agentID := agentIDByCode[code]
		revokedProxyIDsJSON, err := json.Marshal([]int64{proxyID})
		if err != nil {
			return fmt.Errorf("序列化撤销代理 ID 失败: %w", err)
		}
		var authorizationRevision int64
		if err := tx.QueryRow(`
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("递增被撤销 Agent 的授权版本失败: %w", err)
		}
		var revokeEpoch int64
		if err := tx.QueryRow(`
			INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
			VALUES(?::uuid,1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("递增被撤销 Agent 的撤权 epoch 失败: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO agent_authorization_revocation_outbox
			    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
			VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
		`, agentID, code, revokeEpoch, authorizationRevision, string(revokedProxyIDsJSON)); err != nil {
			return fmt.Errorf("写入代理授权撤销 Outbox 失败: %w", err)
		}
		if _, err := tx.Exec(`
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent proxy grant removed; pending Apply invalidated',
			       rollback_state='authorization_revoked',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("使被撤销 Agent 的 pending Apply 失效失败: %w", err)
		}
	}
	// New grants are not revocations, but they still advance the authorization
	// revision so an older pending Apply cannot be activated against a stale
	// grant snapshot. They do not create a revoke epoch or outbox event.
	for _, code := range codes {
		if _, existed := oldCodeSet[code]; existed {
			continue
		}
		agentID := agentIDByCode[code]
		if _, err := tx.Exec(`
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
		`, agentID); err != nil {
			return fmt.Errorf("递增新增 Agent 授权版本失败: %w", err)
		}
		if _, err := tx.Exec(`
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent proxy grant changed; pending Apply invalidated',
			       rollback_state='authorization_changed',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("使新增授权 Agent 的 pending Apply 失效失败: %w", err)
		}
	}
	return nil
}

// CreateProxyWithAgentBindings persists the proxy and its explicit grants in
// one transaction. A failed grant can never leave an orphan proxy row.


func (s *Store) CreateProxyWithAgentBindings(p *Proxy, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理扩展配置失败: %w", err) }
	tx, err := s.db.BeginTxx(context.Background(), nil)
	if err != nil { return err }
	defer tx.Rollback()
	if err := tx.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,source_cidr,machine_code,config_json,enabled)
		VALUES(?,?,?,?,?,?,?,?,?) RETURNING id`, p.Name,p.Mode,p.Type,p.Server,p.Port,p.SourceCIDR,p.MachineCode,string(extra),p.Enabled).Scan(&p.ID); err != nil {
		return err
	}
	if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
	return tx.Commit()
}

// UpdateProxyWithOptionalAgentBindings keeps grants unchanged when machineCodes
// is nil; a non-nil empty slice explicitly revokes all grants.


func (s *Store) UpdateProxyWithOptionalAgentBindings(p *Proxy, machineCodes *[]string) error {
	var codes []string
	var err error
	if machineCodes != nil {
		codes, err = normalizeProxyAgentCodes(*machineCodes)
		if err != nil { return err }
	}
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理配置失败: %w", err) }
	tx, err := s.db.BeginTxx(context.Background(), nil)
	if err != nil { return err }
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,source_cidr=?,machine_code=?,config_json=?,enabled=? WHERE id=?`,
		p.Name,p.Type,p.Server,p.Port,p.SourceCIDR,p.MachineCode,string(extra),p.Enabled,p.ID)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return sql.ErrNoRows }
	if machineCodes != nil {
		if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
	}
	return tx.Commit()
}

