package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"s5m-server/internal/applyprotocol"
	"s5m-server/internal/domain"
	postgresstore "s5m-server/internal/persistence/postgres"
	"s5m-server/internal/proxy"
)

var ErrAgentCommandPending = errors.New("pending command already exists")

type Store struct{ db *postgresDB }

// TemplateProfiles exposes the single PostgreSQL repository for profile
// lifecycle and binding operations. Handlers should not issue profile-table SQL.
func (s *Store) TemplateProfiles() *postgresstore.TemplateProfileRepository {
	return postgresstore.NewTemplateProfileRepository(s.db.DB)
}

type User = domain.User
type Instance = domain.Instance
type Proxy = domain.Proxy
type AgentApplySnapshot = domain.AgentApplySnapshot









func OpenStore(databaseURL string) (*Store, error) {
	rawDB, err := postgresstore.Open(databaseURL)
	if err != nil {
		return nil, err
	}
	s := &Store{db: &postgresDB{DB: rawDB}}
	if err := s.initializeSettings(); err != nil {
		_ = rawDB.Close()
		return nil, fmt.Errorf("初始化数据库设置失败: %w", err)
	}
	return s, nil
}

const databaseProductIdentity = postgresstore.DatabaseProductIdentity

func (s *Store) validateProductIdentity() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return postgresstore.ValidateProductIdentity(ctx, s.db.DB)
}

func (s *Store) migrate() error {
	return postgresstore.Migrate(s.db.DB)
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
	return s.AgentMachineCredentialContext(context.Background(), machineCode)
}

// AgentMachineCredentialContext makes WebSocket authorization checks cancellable.
func (s *Store) AgentMachineCredentialContext(ctx context.Context, machineCode string) (machineToken, legacyToken string, err error) {
	code := strings.TrimSpace(machineCode)
	if code == "" || len(code) > 64 {
		return "", "", fmt.Errorf("Agent machine_code 无效")
	}
	err = s.db.QueryRowContext(ctx, `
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
	return s.GetSettingsContext(context.Background())
}

// GetSettingsContext makes settings reads cancellable while a WebSocket operation
// holds the per-Agent serialization lock.
func (s *Store) GetSettingsContext(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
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

// DashboardOverviewSnapshot contains only the data required to render the
// initial dashboard. Counts, Agent settings, and registered identities are
// fetched in one database round trip instead of three sequential queries.
type DashboardOverviewSnapshot struct {
	ProxyTotal          int
	ProxyEnabled        int
	AgentSettings       map[string]string
	RegisteredAgentCodes map[string]bool
}

func (s *Store) GetDashboardOverviewSnapshotContext(ctx context.Context) (*DashboardOverviewSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH proxy_counts AS (
			SELECT COUNT(*) AS total,
			       COALESCE(SUM(CASE WHEN enabled THEN 1 ELSE 0 END), 0) AS enabled
			FROM proxies
		)
		SELECT pc.total, pc.enabled, s.key, s.value,
		       (ai.registered_at IS NOT NULL) AS registered
		FROM proxy_counts pc
		LEFT JOIN settings s ON (
			s.key = 'agent_token'
			OR s.key LIKE 'agent!_machine!_%' ESCAPE '!'
			OR s.key LIKE 'agent!_lastseen!_%' ESCAPE '!'
			OR s.key LIKE 'agent!_status!_%' ESCAPE '!'
		)
		LEFT JOIN agent_identities ai ON
			ai.machine_code = SUBSTR(s.key, 15)
			AND s.key LIKE 'agent!_machine!_%' ESCAPE '!'
		ORDER BY s.key
	`)
	if err != nil {
		return nil, fmt.Errorf("读取仪表盘数据失败: %w", err)
	}
	defer rows.Close()

	snapshot := &DashboardOverviewSnapshot{
		AgentSettings: make(map[string]string),
		RegisteredAgentCodes: make(map[string]bool),
	}
	firstRow := true
	for rows.Next() {
		var total, enabled int
		var key, value sql.NullString
		var registered bool
		if err := rows.Scan(&total, &enabled, &key, &value, &registered); err != nil {
			return nil, fmt.Errorf("解析仪表盘数据失败: %w", err)
		}
		if firstRow {
			snapshot.ProxyTotal = total
			snapshot.ProxyEnabled = enabled
			firstRow = false
		}
		if !key.Valid {
			continue
		}
		snapshot.AgentSettings[key.String] = value.String
		if registered && strings.HasPrefix(key.String, "agent_machine_") {
			code := strings.TrimPrefix(key.String, "agent_machine_")
			snapshot.RegisteredAgentCodes[code] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历仪表盘数据失败: %w", err)
	}
	return snapshot, nil
}

// GetAgentSettings reads only the settings consumed by Agent lists and dashboard telemetry.
// Avoid scanning unrelated application settings on every admin-page refresh.
func (s *Store) GetAgentSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings
		WHERE key = 'agent_token'
		   OR key LIKE 'agent_machine_%'
		   OR key LIKE 'agent_lastseen_%'
		   OR key LIKE 'agent_status_%'
		   OR key LIKE 'agent_command_result_%'
		   OR key LIKE 'agent_command_%'
		   OR key LIKE 'agent_config_requested_at_%'`)
	if err != nil { return nil, err }
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil { return nil, fmt.Errorf("读取 Agent 设置失败: %w", err) }
		result[key] = value
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历 Agent 设置失败: %w", err) }
	return result, nil
}

// ListNodeConfigYAML loads all requested node configs in one query for Agent-list rendering.
func (s *Store) ListNodeConfigYAML(machineCodes []string) (map[string]string, error) {
	result := make(map[string]string, len(machineCodes))
	if len(machineCodes) == 0 { return result, nil }
	placeholders := make([]string, len(machineCodes))
	args := make([]any, len(machineCodes))
	for i, code := range machineCodes { placeholders[i] = "?"; args[i] = code }
	rows, err := s.db.Query(`SELECT machine_code, yaml_text FROM node_configs WHERE machine_code IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil { return nil, err }
	defer rows.Close()
	for rows.Next() {
		var code, yamlText string
		if err := rows.Scan(&code, &yamlText); err != nil { return nil, err }
		result[code] = yamlText
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result, nil
}

// CreateSettingIfAbsent 原子创建配置项；若 key 已存在，不覆盖已有值。
func (s *Store) CreateSettingIfAbsent(key, value string) (bool, error) {
	return s.CreateSettingIfAbsentContext(context.Background(), key, value)
}

// CreateSettingIfAbsentContext makes one-time setting creation cancellable by
// the request that needs the setting.
func (s *Store) CreateSettingIfAbsentContext(ctx context.Context, key, value string) (bool, error) {
	result, err := s.db.ExecContext(ctx,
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

// queueAuthorizedAgentCommandContext serializes authorization checks and command
// insertion with binding revocation while honoring the requesting operation's
// cancellation and deadline.
func (s *Store) queueAuthorizedAgentCommandContext(ctx context.Context, machineCode, commandJSON string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var token, globalToken string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&token)
	if err == sql.ErrNoRows {
		return fmt.Errorf("Agent binding is no longer authorized")
	}
	if err != nil {
		return fmt.Errorf("读取 Agent 绑定授权失败: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("读取全局 Agent 授权配置失败: %w", err)
	}
	if token == "" || token == globalToken {
		return fmt.Errorf("Agent binding is no longer authorized")
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, "agent_command_"+machineCode, commandJSON)
	if err != nil { return err }
	created, err := result.RowsAffected()
	if err != nil { return err }
	if created != 1 { return ErrAgentCommandPending }
	return tx.Commit()
}

// queueAuthorizedAgentCommand preserves the legacy non-request API.
func (s *Store) queueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	return s.queueAuthorizedAgentCommandContext(context.Background(), machineCode, commandJSON)
}

// QueueAuthorizedAgentCommand atomically verifies the Agent binding and inserts
// an Agent command using the same revocation-safe authorization boundary.
func (s *Store) QueueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	return s.QueueAuthorizedAgentCommandContext(context.Background(), machineCode, commandJSON)
}

// QueueAuthorizedAgentCommandContext is the cancellable request-scoped variant.
func (s *Store) QueueAuthorizedAgentCommandContext(ctx context.Context, machineCode, commandJSON string) error {
	return s.queueAuthorizedAgentCommandContext(ctx, machineCode, commandJSON)
}

// SaveAgentHostIsolationDesiredState atomically persists desired policy, queues
// the matching Agent command, and records the administrator audit event. The
// credential row lock shares the same revocation boundary as command delivery.
func (s *Store) SaveAgentHostIsolationDesiredState(machineCode, stateKey, stateJSON, commandJSON, actor string, generation int64, digest string) error {
	return s.SaveAgentHostIsolationDesiredStateContext(context.Background(), machineCode, stateKey, stateJSON, commandJSON, actor, generation, digest)
}

func (s *Store) SaveAgentHostIsolationDesiredStateContext(ctx context.Context, machineCode, stateKey, stateJSON, commandJSON, actor string, generation int64, digest string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()

	var token, globalToken string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&token); err != nil {
		if err == sql.ErrNoRows { return fmt.Errorf("Agent binding is no longer authorized") }
		return fmt.Errorf("读取 Agent 绑定授权失败: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken)
	if err != nil && err != sql.ErrNoRows { return fmt.Errorf("读取全局 Agent 授权配置失败: %w", err) }
	if strings.TrimSpace(token) == "" || token == globalToken { return fmt.Errorf("Agent binding is no longer authorized") }

	var before string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, stateKey).Scan(&before)
	if err != nil && err != sql.ErrNoRows { return fmt.Errorf("读取旧白名单审计快照失败: %w", err) }
	var currentGeneration uint64
	if before != "" {
		var current struct { Generation uint64 `json:"generation"` }
		if err := json.Unmarshal([]byte(before), &current); err != nil { return fmt.Errorf("旧白名单数据损坏，拒绝覆盖: %w", err) }
		currentGeneration = current.Generation
	}
	if generation <= 0 || uint64(generation) != currentGeneration+1 {
		return fmt.Errorf("白名单 Generation 已变化，拒绝提交并要求刷新")
	}
	var next struct {
		Generation uint64 `json:"generation"`
		SHA256 string `json:"sha256"`
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(stateJSON), &next); err != nil || next.Generation != uint64(generation) || next.SHA256 != digest {
		return fmt.Errorf("新白名单快照与审计 Generation 或摘要不一致")
	}
	var command map[string]any
	if err := json.Unmarshal([]byte(commandJSON), &command); err != nil || command["type"] != "host_isolation.apply" ||
		command["generation"] != float64(generation) || command["sha256"] != digest || command["enabled"] != next.Enabled {
		return fmt.Errorf("Agent 命令与白名单策略版本不一致")
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value`, stateKey, stateJSON); err != nil {
		return fmt.Errorf("保存白名单期望配置失败: %w", err)
	}
	queued, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, "agent_command_"+machineCode, commandJSON)
	if err != nil { return fmt.Errorf("排队 Agent 白名单命令失败: %w", err) }
	created, err := queued.RowsAffected()
	if err != nil { return err }
	if created != 1 { return ErrAgentCommandPending }

	var beforeValue any
	if before != "" {
		if err := json.Unmarshal([]byte(before), &beforeValue); err != nil { return fmt.Errorf("旧白名单审计快照损坏，拒绝提交: %w", err) }
	}
	var afterValue any
	if err := json.Unmarshal([]byte(stateJSON), &afterValue); err != nil { return fmt.Errorf("新白名单审计快照无效: %w", err) }
	beforeJSON, err := json.Marshal(beforeValue)
	if err != nil { return err }
	afterJSON, err := json.Marshal(afterValue)
	if err != nil { return err }
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_host_isolation_audit
			(machine_code,actor_username,action,generation,policy_sha256,before_state,after_state)
		VALUES(?,?,'policy_updated',?,?,NULLIF(?,'null')::jsonb,?::jsonb)
	`, machineCode, actor, generation, digest, string(beforeJSON), string(afterJSON)); err != nil {
		return fmt.Errorf("写入主机隔离管理员审计记录失败: %w", err)
	}
	return tx.Commit()
}

func (s *Store) QueueAgentHostIsolationRetry(machineCode, commandJSON, actor string, generation int64, digest, stateJSON string) error {
	return s.QueueAgentHostIsolationRetryContext(context.Background(), machineCode, commandJSON, actor, generation, digest, stateJSON)
}

func (s *Store) QueueAgentHostIsolationRetryContext(ctx context.Context, machineCode, commandJSON, actor string, generation int64, digest, stateJSON string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	var token, globalToken string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&token); err != nil {
		if err == sql.ErrNoRows { return fmt.Errorf("Agent binding is no longer authorized") }
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken)
	if err != nil && err != sql.ErrNoRows { return err }
	if strings.TrimSpace(token) == "" || token == globalToken { return fmt.Errorf("Agent binding is no longer authorized") }
	var currentState string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR SHARE`, hostIsolationSettingKey(machineCode)).Scan(&currentState); err != nil || currentState != stateJSON {
		return fmt.Errorf("重试目标白名单已变化，拒绝排队")
	}
	var previousResult map[string]any
	var resultRaw string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR SHARE`, "agent_command_result_"+machineCode).Scan(&resultRaw); err != nil ||
		json.Unmarshal([]byte(resultRaw), &previousResult) != nil || previousResult["type"] != "host_isolation.apply" ||
		previousResult["status"] != "failed" || previousResult["generation"] != float64(generation) || previousResult["sha256"] != digest {
		return fmt.Errorf("没有与当前策略版本匹配的失败结果")
	}
	var desiredState struct { Enabled bool `json:"enabled"` }
	if err := json.Unmarshal([]byte(stateJSON), &desiredState); err != nil {
		return fmt.Errorf("重试目标白名单状态无效")
	}
	var retryCommand map[string]any
	if err := json.Unmarshal([]byte(commandJSON), &retryCommand); err != nil ||
		retryCommand["type"] != "host_isolation.apply" || retryCommand["generation"] != float64(generation) ||
		retryCommand["sha256"] != digest || retryCommand["enabled"] != desiredState.Enabled {
		return fmt.Errorf("重试命令与当前策略版本不一致")
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, "agent_command_"+machineCode, commandJSON)
	if err != nil { return err }
	created, err := result.RowsAffected()
	if err != nil { return err }
	if created != 1 { return ErrAgentCommandPending }
	var state any
	if err := json.Unmarshal([]byte(stateJSON), &state); err != nil { return err }
	snapshot, err := json.Marshal(state)
	if err != nil { return err }
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_host_isolation_audit
			(machine_code,actor_username,action,generation,policy_sha256,before_state,after_state)
		VALUES(?,?,'policy_retry',?,?,?::jsonb,?::jsonb)
	`, machineCode, actor, generation, digest, string(snapshot), string(snapshot)); err != nil {
		return fmt.Errorf("写入主机隔离重试审计记录失败: %w", err)
	}
	return tx.Commit()
}

type AgentHostIsolationAuditEntry struct {
	ID int64 `json:"id"`
	MachineCode string `json:"machine_code"`
	ActorUsername string `json:"actor_username"`
	Action string `json:"action"`
	Generation int64 `json:"generation"`
	PolicySHA256 string `json:"policy_sha256"`
	ResultStatus string `json:"result_status,omitempty"`
	ResultMessage string `json:"result_message,omitempty"`
	BeforeState json.RawMessage `json:"before_state,omitempty"`
	AfterState json.RawMessage `json:"after_state"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) ListAgentHostIsolationAudit(machineCode string, limit int) ([]AgentHostIsolationAuditEntry, error) {
	if limit < 1 || limit > 100 { limit = 50 }
	rows, err := s.db.Query(`
		SELECT id,machine_code,actor_username,action,generation,policy_sha256,result_status,result_message,
		       COALESCE(before_state::text,''),after_state::text,created_at
		  FROM agent_host_isolation_audit
		 WHERE machine_code=?
		 ORDER BY id DESC
		 LIMIT ?
	`, machineCode, limit)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make([]AgentHostIsolationAuditEntry, 0)
	for rows.Next() {
		var item AgentHostIsolationAuditEntry
		var before, after string
		if err := rows.Scan(&item.ID,&item.MachineCode,&item.ActorUsername,&item.Action,&item.Generation,&item.PolicySHA256,&item.ResultStatus,&item.ResultMessage,&before,&after,&item.CreatedAt); err != nil { return nil, err }
		if before != "" { item.BeforeState = json.RawMessage(before) }
		item.AfterState = json.RawMessage(after)
		out = append(out,item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return out,nil
}

// InvalidateRestoredSecurityState prevents an older database backup from
// reviving pre-restore browser sessions, Agent credentials and grants, replaying
// commands, or redelivering unresolved Apply transactions. It is safe to call
// only on the isolated candidate database before it replaces the live store.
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
	// A backup can predate an Agent revocation. Removing the restored
	// per-Agent credentials prevents old JWTs from authenticating; revoking
	// every active grant prevents those permissions from silently returning
	// if an administrator later re-registers the same machine_code.
	for _, prefix := range []string{"agent_machine_", "agent_secret_", "agent_mihomo_secret_", "mihomo_secret_"} {
		if _, err := tx.Exec(`DELETE FROM settings WHERE LEFT(key, LENGTH(?))=?`, prefix, prefix); err != nil {
			return fmt.Errorf("清理恢复数据库中的旧 Agent 凭据失败 (%s): %w", prefix, err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key='agent_token'`); err != nil {
		return fmt.Errorf("清理恢复数据库中的旧全局 Agent 凭据失败: %w", err)
	}
	if _, err := tx.Exec(`
		WITH revoked AS (
			UPDATE proxy_agent_bindings
			   SET state='revoked', revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP)
			 WHERE state='active'
			 RETURNING agent_id
		), affected AS (
			SELECT DISTINCT agent_id FROM revoked
		)
		UPDATE agent_identities
		   SET authorization_revision=authorization_revision+1
		  FROM affected
		 WHERE agent_identities.agent_id=affected.agent_id
	`); err != nil {
		return fmt.Errorf("撤销恢复数据库中的旧 Agent 代理授权并推进授权版本失败: %w", err)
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
	return s.UpdateSettingsContext(context.Background(), updates)
}

// UpdateSettingsContext commits a settings batch while honoring request cancellation.
func (s *Store) UpdateSettingsContext(ctx context.Context, updates map[string]string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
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
		if _, err := tx.ExecContext(ctx,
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
	return s.AckAgentCommandWithConfigContext(context.Background(), machineCode, commandID, status, message, config, updatedAt)
}

// AckAgentCommandWithConfigContext bounds database-pool and row-lock waits to the
// caller's context so an Agent WebSocket cannot hold its per-node lock forever.
func (s *Store) AckAgentCommandWithConfigContext(ctx context.Context, machineCode, commandID, status, message, config string, updatedAt int64) (duplicate bool, matched bool, err error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	var bindingToken, globalToken string
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&bindingToken); err != nil {
		if err == sql.ErrNoRows {
			return false, false, nil
		}
		return false, false, fmt.Errorf("锁定 Agent 绑定授权失败: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='agent_token' FOR SHARE`).Scan(&globalToken); err != nil && err != sql.ErrNoRows {
		return false, false, fmt.Errorf("锁定全局 Agent 授权配置失败: %w", err)
	}
	if strings.TrimSpace(bindingToken) == "" || bindingToken == globalToken {
		return false, false, nil
	}

	pendingKey := "agent_command_" + machineCode
	resultKey := "agent_command_result_" + machineCode
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, pendingKey).Scan(&raw)
	pendingExists := err == nil
	if err == sql.ErrNoRows {
		raw = ""
	} else if err != nil {
		return false, false, err
	}
	var pending map[string]any
	if raw != "" && json.Unmarshal([]byte(raw), &pending) == nil && pendingString(pending, "id") == commandID {
		pendingType := pendingString(pending, "type")
		if pendingType == "host_isolation.apply" && status == "success" {
			var evidence struct {
				Generation uint64 `json:"generation"`
				SHA256 string `json:"sha256"`
				Verified bool `json:"verified"`
				Scope string `json:"scope"`
			}
			generation, generationOK := pending["generation"].(float64)
			digest, digestOK := pending["sha256"].(string)
			if !generationOK || !digestOK || json.Unmarshal([]byte(config), &evidence) != nil ||
				evidence.Generation != uint64(generation) || evidence.SHA256 != digest || !evidence.Verified || evidence.Scope != "linux-docker-host" {
				return false, false, fmt.Errorf("Host Isolation 成功 ACK 缺少与待执行命令匹配的宿主机验证证据")
			}
		}
		if pendingType == "host_isolation.apply" {
			generation, generationOK := pending["generation"].(float64)
			digest, digestOK := pending["sha256"].(string)
			var desiredRaw string
			if !generationOK || !digestOK || tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR SHARE`, hostIsolationSettingKey(machineCode)).Scan(&desiredRaw) != nil {
				return false, false, fmt.Errorf("无法读取当前 Host Isolation 期望策略，拒绝记录 ACK")
			}
			var desired struct { Generation uint64 `json:"generation"`; SHA256 string `json:"sha256"` }
			if json.Unmarshal([]byte(desiredRaw), &desired) != nil || desired.Generation != uint64(generation) || desired.SHA256 != digest {
				return false, false, fmt.Errorf("Host Isolation ACK 与当前期望策略版本不一致")
			}
			action := "apply_failed"
			if status == "success" { action = "apply_succeeded" }
			if _, err := tx.ExecContext(ctx, `INSERT INTO agent_host_isolation_audit
				(machine_code,actor_username,action,generation,policy_sha256,before_state,after_state,result_status,result_message)
				VALUES(?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?, ?)`,
				machineCode, "agent:"+machineCode, action, int64(generation), digest, desiredRaw, desiredRaw, status, message); err != nil {
				return false, false, fmt.Errorf("写入 Host Isolation 执行结果审计失败: %w", err)
			}
		}
		resultFields := map[string]any{
			"id": commandID, "type": pendingType, "status": status,
			"message": message, "updated_at": updatedAt,
		}
		if generation, ok := pending["generation"]; ok { resultFields["generation"] = generation }
		if digest, ok := pending["sha256"]; ok { resultFields["sha256"] = digest }
		if strings.TrimSpace(config) != "" {
			resultFields["config"] = config
		}
		result, marshalErr := json.Marshal(resultFields)
		if marshalErr != nil { return false, false, marshalErr }

		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, resultKey, string(result)); err != nil {
			return false, false, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=? AND value=?`, pendingKey, raw); err != nil {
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
	err = tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=? FOR UPDATE`, resultKey).Scan(&previous)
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

// CreateInitialAdmin marks only the newly bootstrapped administrator for a
// mandatory password change. Existing accounts are never changed by startup.
func (s *Store) CreateInitialAdmin(username, hash string) error {
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role,must_change_password) VALUES(?,?,'admin',TRUE)`, username, hash)
	return err
}

func (s *Store) UserByUsername(name string) (*User, error) {
	return s.UserByUsernameContext(context.Background(), name)
}

func (s *Store) UserByUsernameContext(ctx context.Context, name string) (*User, error) {
	u := &User{}
	err := s.db.QueryRowContext(ctx, `SELECT id,username,password_hash,role,enabled,auth_version,must_change_password FROM users WHERE username=?`, name).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.AuthVersion, &u.MustChangePassword)
	if err != nil {
		return nil, err
	}
	return u, nil
}

// UpdatePassword atomically replaces the password only if the previously
// verified hash is still current, and increments auth_version to revoke every
// JWT issued before this change.
func (s *Store) UpdatePassword(id int64, expectedHash, hash string) error {
	return s.UpdatePasswordContext(context.Background(), id, expectedHash, hash)
}

// UpdatePasswordContext binds the credential update to the initiating request.
func (s *Store) UpdatePasswordContext(ctx context.Context, id int64, expectedHash, hash string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash=?, must_change_password=FALSE, auth_version=auth_version+1 WHERE id=? AND password_hash=?`, hash, id, expectedHash)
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

// ListMachineProxyModes returns one routing mode for every Agent that is
// visible in the admin device list. A device without an explicit setting uses
// the same safe "rule" default as GetMachineProxyMode; proxy authorization is
// deliberately not consulted because routing mode exists independently of
// whether any proxy node has been assigned to that device.
func (s *Store) ListMachineProxyModes() (map[string]string, error) {
	rows, err := s.db.Query(`
		SELECT substr(credentials.key, 15),
		       COALESCE(machine_modes.routing_mode, 'rule')
		  FROM settings AS credentials
		  LEFT JOIN machine_proxy_settings AS machine_modes
		    ON machine_modes.machine_code = substr(credentials.key, 15)
		 WHERE substr(credentials.key, 1, 14) = 'agent_machine_'
		   AND trim(credentials.value) <> ''
		   AND substr(credentials.key, 15) <> '__GLOBAL__'
		 ORDER BY substr(credentials.key, 15)
	`)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code, mode string
		if err := rows.Scan(&code, &mode); err != nil { return nil, err }
		out[code] = mode
	}
	if err := rows.Err(); err != nil { return nil, err }
	return out, nil
}

func (s *Store) GetMachineProxyMode(machineCode string) (string, error) {
	return s.GetMachineProxyModeContext(context.Background(), machineCode)
}

// GetMachineProxyModeContext propagates request cancellation to the routing-mode read.
func (s *Store) GetMachineProxyModeContext(ctx context.Context, machineCode string) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx, `SELECT routing_mode FROM machine_proxy_settings WHERE machine_code=?`, strings.TrimSpace(machineCode)).Scan(&mode)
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
	rows, err := s.db.Query(`SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		var extra string
		var en bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &en); err != nil {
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
	err := s.db.QueryRow(`SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &en)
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
	// Authorization is stored exclusively in proxy_agent_bindings.
	p.MachineCode = ""
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理扩展配置失败: %w", err)
	}
	err = s.db.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,machine_code,config_json,enabled) VALUES(?,?,?,?,?,?,?,?) RETURNING id`, p.Name, p.Mode, p.Type, p.Server, p.Port, p.MachineCode, string(extra), p.Enabled).Scan(&p.ID)
	if err != nil {
		return err
	}
	return nil
}

func (s *Store) UpdateProxy(p *Proxy) error {
	// Never reintroduce the retired single-machine/global selector.
	p.MachineCode = ""
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理配置失败: %w", err)
	}
	result, err := s.db.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,machine_code=?,config_json=?,enabled=? WHERE id=?`, p.Name, p.Type, p.Server, p.Port, p.MachineCode, string(extra), p.Enabled, p.ID)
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
	return s.DeleteProxyContext(context.Background(), id)
}

func (s *Store) DeleteProxyContext(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("代理 ID 无效")
	}
	return s.deleteProxiesWithRevocationContext(ctx, []int64{id}, true)
}

func (s *Store) DeleteProxies(ids []int64) error {
	return s.deleteProxiesWithRevocation(ids, false)
}

// deleteProxiesWithRevocation commits proxy deletion and every affected Agent's
// authorization revision/outbox event in one transaction. The lock order is
// proxy rows -> dedicated credentials -> stable Agent identities -> binding rows,
// matching grant replacement and Agent credential revocation.
func (s *Store) deleteProxiesWithRevocation(proxyIDs []int64, single bool) error {
	return s.deleteProxiesWithRevocationContext(context.Background(), proxyIDs, single)
}

func (s *Store) deleteProxiesWithRevocationContext(ctx context.Context, proxyIDs []int64, single bool) error {
	if len(proxyIDs) == 0 {
		return fmt.Errorf("未选择代理")
	}
	if len(proxyIDs) > 500 {
		return fmt.Errorf("一次最多删除 500 个代理")
	}
	ids := append([]int64(nil), proxyIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i, id := range ids {
		if id <= 0 {
			return fmt.Errorf("代理 ID 无效")
		}
		if i > 0 && ids[i-1] == id {
			return fmt.Errorf("代理 ID %d 重复", id)
		}
	}

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始代理删除事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, id := range ids {
		var found int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM proxies WHERE id=? FOR UPDATE", id).Scan(&found); err != nil {
			if err == sql.ErrNoRows {
				if single {
					return sql.ErrNoRows
				}
				return fmt.Errorf("代理 ID %d 不存在，已取消整批删除", id)
			}
			return fmt.Errorf("锁定待删除代理 %d 失败: %w", id, err)
		}
	}

	// Discover all potentially affected identities while the proxy rows are
	// locked. Re-read active edges after credential/identity locks to serialize
	// against concurrent Agent deletion and grant replacement.
	oldCodes := make(map[string]struct{})
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, `
			SELECT a.machine_code
			  FROM proxy_agent_bindings b
			  JOIN agent_identities a ON a.agent_id=b.agent_id
			 WHERE b.proxy_id=? AND b.state='active'
			 ORDER BY a.machine_code
		`, proxyID)
		if err != nil {
			return fmt.Errorf("读取代理 %d 的 Agent 授权失败: %w", proxyID, err)
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 的 Agent 机器码失败: %w", proxyID, err)
			}
			oldCodes[code] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 的 Agent 授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 的 Agent 授权结果失败: %w", proxyID, err)
		}
	}

	orderedCodes := make([]string, 0, len(oldCodes))
	for code := range oldCodes {
		orderedCodes = append(orderedCodes, code)
	}
	sort.Strings(orderedCodes)
	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		// Serialize with DeleteAgentBinding, which removes this credential
		// before locking the stable identity. A missing credential is allowed
		// here because a concurrent revoke may already have committed.
		var credential string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=? FOR SHARE", "agent_machine_"+code).Scan(&credential); err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, err)
		}
		var agentID string
		if err := tx.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=? FOR UPDATE", code).Scan(&agentID); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("代理授权引用的 Agent 稳定身份不存在: %s", code)
			}
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, err)
		}
		agentIDByCode[code] = agentID
	}

	revokedByAgent := make(map[string][]int64)
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, `
			SELECT a.machine_code
			  FROM proxy_agent_bindings b
			  JOIN agent_identities a ON a.agent_id=b.agent_id
			 WHERE b.proxy_id=? AND b.state='active'
			 ORDER BY a.machine_code
			 FOR UPDATE OF b
		`, proxyID)
		if err != nil {
			return fmt.Errorf("锁定代理 %d 的有效授权失败: %w", proxyID, err)
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 的锁定授权失败: %w", proxyID, err)
			}
			agentID := agentIDByCode[code]
			if agentID == "" {
				_ = rows.Close()
				return fmt.Errorf("代理 %d 的 Agent 身份未完成锁定: %s", proxyID, code)
			}
			revokedByAgent[agentID] = append(revokedByAgent[agentID], proxyID)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 的锁定授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 的锁定授权结果失败: %w", proxyID, err)
		}
	}

	agentIDs := make([]string, 0, len(revokedByAgent))
	for agentID := range revokedByAgent {
		agentIDs = append(agentIDs, agentID)
	}
	sort.Strings(agentIDs)
	for _, agentID := range agentIDs {
		var revision int64
		if err := tx.QueryRowContext(ctx, `
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&revision); err != nil {
			return fmt.Errorf("递增代理删除涉及的 Agent 授权版本失败 (%s): %w", agentID, err)
		}
		if err := enqueueProxyGrantRevocation(tx, agentID, revision, revokedByAgent[agentID]); err != nil {
			return fmt.Errorf("持久化代理删除撤权事件失败 (%s): %w", agentID, err)
		}
	}

	for _, id := range ids {
		result, err := tx.ExecContext(ctx, "DELETE FROM proxies WHERE id=?", id)
		if err != nil {
			return fmt.Errorf("删除代理 %d 失败: %w", id, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("读取代理 %d 删除结果失败: %w", id, err)
		}
		if affected != 1 {
			if single {
				return sql.ErrNoRows
			}
			return fmt.Errorf("代理 ID %d 不存在，已取消整批删除", id)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交代理删除和 Agent 撤权事务失败: %w", err)
	}
	return nil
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
	return s.DeleteAgentBindingContext(context.Background(), machineCode)
}

// DeleteAgentBindingContext atomically revokes an Agent binding and honors request cancellation.
func (s *Store) DeleteAgentBindingContext(ctx context.Context, machineCode string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The credential row is the authoritative binding. Do not report a
	// successful revocation for an unknown machine code.
	credentialResult, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, "agent_machine_"+machineCode)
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, "agent_subscription_token_hash_"+machineCode); err != nil {
		return fmt.Errorf("撤销 Agent 订阅凭据失败: %w", err)
	}
	// Revoke every explicit proxy grant before removing the credential. Keep the
	// stable identity and revoked rows so a later registration cannot inherit
	// the deleted Agent's previous permissions.
	var agentID string
	identityErr := tx.QueryRowContext(ctx, `SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE`, machineCode).Scan(&agentID)
	if identityErr != nil && identityErr != sql.ErrNoRows {
		return fmt.Errorf("锁定 Agent 稳定身份失败: %w", identityErr)
	}
	if identityErr == nil {
		// Snapshot the active grants before revoking them. The durable outbox
		// event and monotonically increasing epoch are committed atomically with
		// credential deletion, so reconnect/replay can never miss this revoke.
		proxyRows, err := tx.QueryContext(ctx, `SELECT proxy_id FROM proxy_agent_bindings WHERE agent_id=$1::uuid AND state='active' ORDER BY proxy_id FOR UPDATE`, agentID)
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
		if err := tx.QueryRowContext(ctx, `
			UPDATE agent_identities
			   SET authorization_revision = authorization_revision + 1
			 WHERE agent_id = ?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("递增 Agent 撤销授权版本失败: %w", err)
		}
		var revokeEpoch int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO agent_authorization_revocation_state(agent_id, revoke_epoch)
			VALUES(?::uuid, 1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("递增 Agent 撤权 epoch 失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO agent_authorization_revocation_outbox
			    (agent_id, machine_code, event_type, revoke_epoch, authorization_revision, revoked_proxy_ids)
			VALUES(?::uuid, ?, 'authorization_revoked', ?, ?, ?::jsonb)
		`, agentID, machineCode, revokeEpoch, authorizationRevision, string(revokedProxyIDsJSON)); err != nil {
			return fmt.Errorf("持久化 Agent 撤权事件失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND state='active'`, agentID); err != nil {
			return fmt.Errorf("撤销 Agent 的代理授权失败: %w", err)
		}
		// An old pending snapshot must never survive credential revocation and
		// become deliverable after the same machine_code registers again.
		if _, err := tx.ExecContext(ctx, `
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
		if _, err := tx.ExecContext(ctx, `UPDATE agent_identities SET registered_at=NULL WHERE agent_id=?::uuid`, agentID); err != nil {
			return fmt.Errorf("清除 Agent 注册状态失败: %w", err)
		}
	}
	for _, key := range []string{"agent_lastseen_" + machineCode, "agent_config_requested_at_" + machineCode, "agent_status_" + machineCode, "agent_command_" + machineCode, "agent_command_result_" + machineCode, "agent_secret_" + machineCode, "agent_mihomo_secret_" + machineCode} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, key); err != nil {
			return err
		}
	}
	// Remove the live template binding in the same transaction as revoking the
	// machine credential. Keep node_configs and node_template_history for audit
	// and possible re-registration; only the active binding must disappear.
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_template_bindings WHERE machine_code=?`, machineCode); err != nil {
		return err
	}
	return tx.Commit()
}

type NodeConfig struct {
	MachineCode string `json:"machine_code"`
	YAML        string `json:"config_yaml"`
	CandidateSHA256 string `json:"candidate_sha256,omitempty"`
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
	return s.SaveApprovedNodeConfigContext(context.Background(), machineCode, yamlText, configSHA256)
}

// SaveApprovedNodeConfigContext ties the approved config transaction to the
// initiating request while preserving atomic Apply invalidation and provenance.
func (s *Store) SaveApprovedNodeConfigContext(ctx context.Context, machineCode, yamlText, configSHA256 string) error {
	code := strings.TrimSpace(machineCode)
	if code == "" || len(code) > 64 {
		return fmt.Errorf("Agent machine_code 无效")
	}
	if len(configSHA256) != 64 {
		return fmt.Errorf("节点配置 SHA-256 无效")
	}
	tx, err := s.db.BeginTxx(ctx, nil)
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
		ON CONFLICT(machine_code) DO UPDATE SET template_id=NULL,template_version=0,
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
	return s.SaveNodeConfigIfUnchangedContext(context.Background(), machineCode, expectedYAML, yamlText)
}

// SaveNodeConfigIfUnchangedContext keeps optimistic normalization and pending
// Apply invalidation in one transaction cancellable by the initiating request.
func (s *Store) SaveNodeConfigIfUnchangedContext(ctx context.Context, machineCode, expectedYAML, yamlText string) (bool, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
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

// ListRegisteredAgentMachineCodes returns only identities that completed the
// dedicated-token registration handshake. Token allocation alone is pending,
// not an authorized/registered Agent.
func (s *Store) ListRegisteredAgentMachineCodes() (map[string]bool, error) {
	rows, err := s.db.Query(`
		SELECT machine_code
		  FROM agent_identities
		 WHERE registered_at IS NOT NULL
		 ORDER BY machine_code
	`)
	if err != nil {
		return nil, fmt.Errorf("读取已注册 Agent 身份失败: %w", err)
	}
	defer rows.Close()
	registered := make(map[string]bool)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("读取已注册 Agent 机器码失败: %w", err)
		}
		registered[code] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历已注册 Agent 身份失败: %w", err)
	}
	return registered, nil
}

func (s *Store) AgentAuthorizationRevision(ctx context.Context, machineCode string) (int64, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AgentAuthorizationRevision(ctx, machineCode)
}

// PrepareAgentApplySnapshot allocates one immutable generation for an Agent.
func (s *Store) PrepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML)
}

// PrepareAgentApplySnapshotAtRevision rejects a candidate if authorization inputs changed.
func (s *Store) PrepareAgentApplySnapshotAtRevision(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotAtRevision(ctx, machineCode, requestID, policyYAML, expectedRevision)
}

// PrepareAgentApplySnapshotWithFence binds the candidate to the saved draft and authorization revision.
func (s *Store) PrepareAgentApplySnapshotWithFence(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64, expectedDraftSHA256 string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotWithFence(ctx, machineCode, requestID, policyYAML, expectedRevision, expectedDraftSHA256)
}

// PrepareAgentApplySnapshotWithFenceTx creates the immutable generation inside
// a caller-owned transaction. Use this when config YAML, template provenance,
// and the Apply generation must commit or roll back together.
func (s *Store) PrepareAgentApplySnapshotWithFenceTx(
	ctx context.Context,
	tx *sql.Tx,
	machineCode, requestID, policyYAML string,
	expectedRevision int64,
	expectedDraftSHA256 string,
) (*AgentApplySnapshot, error) {
	return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotWithFenceTx(
		ctx, tx, machineCode, requestID, policyYAML, expectedRevision, expectedDraftSHA256,
	)
}

// LatestAcknowledgedAgentApplySnapshot returns the latest durably activated policy.
func (s *Store) LatestAcknowledgedAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
}

// AckAgentApply records the exact immutable Apply receipt.
func (s *Store) AckAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, applyState, appliedHash, rollbackState, message string) error {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AckAgentApply(ctx, machineCode, requestID, generation, applyState, appliedHash, rollbackState, message)
}

// ActivateAgentApply records the post-readiness activation receipt.
func (s *Store) ActivateAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, appliedHash string) error {
    return postgresstore.NewAgentApplyRepository(s.db.DB).ActivateAgentApply(ctx, machineCode, requestID, generation, appliedHash)
}

// RecordInterruptedAgentApplyFailure persists a restart-recovered terminal receipt.
func (s *Store) RecordInterruptedAgentApplyFailure(ctx context.Context, machineCode, requestID string, generation uint64, policyHash, appliedHash, rollbackState, message string) (string, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).RecordInterruptedAgentApplyFailure(ctx, machineCode, requestID, generation, policyHash, appliedHash, rollbackState, message)
}

// PendingAgentApplySnapshot returns the sole unresolved immutable transaction.
func (s *Store) PendingAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PendingAgentApplySnapshot(ctx, machineCode)
}

// AgentApplyTransactionByRequestID retrieves one Agent-scoped transaction receipt.
func (s *Store) AgentApplyTransactionByRequestID(ctx context.Context, machineCode, requestID string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
}

const agentPolicyReviewSettingPrefix = "agent_policy_review_"

// AgentPolicyReview returns a non-empty reason while the stored approved YAML
// is stale relative to proxy authorization or routing inputs.
func (s *Store) AgentPolicyReview(machineCode string) (string, error) {
	return s.AgentPolicyReviewContext(context.Background(), machineCode)
}

// AgentPolicyReviewContext allows browser RPC cancellation to reach the setting read.
func (s *Store) AgentPolicyReviewContext(ctx context.Context, machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" { return "", fmt.Errorf("Agent machine_code 不能为空") }
	value, err := s.GetSettingContext(ctx, agentPolicyReviewSettingPrefix + machineCode)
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
	return s.SetAgentPolicyReviewsContext(context.Background(), reasons)
}

// SetAgentPolicyReviewsContext atomically updates review gates and invalidates
// pending Apply snapshots using the caller's cancellation context.
func (s *Store) SetAgentPolicyReviewsContext(ctx context.Context, reasons map[string]string) error {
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

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("启动 Agent 策略复核事务失败: %w", err)
	}
	defer tx.Rollback()

	// Acquire credentials and stable identities in deterministic machine-code
	// order. This preserves the credential -> identity lock order shared with
	// Apply creation and authorization revocation.
	for _, code := range codes {
		var credential string
		credentialErr := tx.QueryRowContext(ctx, `
			SELECT value FROM settings WHERE key=$1 FOR SHARE
		`, "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, credentialErr)
		}
		var agentID string
		identityErr := tx.QueryRowContext(ctx, `
			SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE
		`, code).Scan(&agentID)
		if identityErr != nil && identityErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, identityErr)
		}
		reason := normalizedReasons[code]
		if reason != "" && identityErr == nil {
			if _, err := tx.ExecContext(ctx, `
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
		if _, err := tx.ExecContext(ctx, `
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
	return proxy.NormalizeAgentMachineCodes(machineCodes)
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

	// Re-saving an unchanged grant set is not an authorization change. Keep
	// pending Apply snapshots valid and avoid generating unnecessary revisions.
	unchanged := len(lockedOldCodes) == len(codes)
	if unchanged {
		for i := range codes {
			if lockedOldCodes[i] != codes[i] {
				unchanged = false
				break
			}
		}
	}
	if unchanged {
		return nil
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
	return s.CreateProxyWithAgentBindingsContext(context.Background(), p, machineCodes)
}

// CreateProxyWithAgentBindingsContext ties the proxy and grant transaction to
// the initiating request so a disconnected browser cannot leave DB work running.
func (s *Store) CreateProxyWithAgentBindingsContext(ctx context.Context, p *Proxy, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	p.MachineCode = ""
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理扩展配置失败: %w", err) }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	if err := tx.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,machine_code,config_json,enabled)
		VALUES(?,?,?,?,?,?,?,?) RETURNING id`, p.Name,p.Mode,p.Type,p.Server,p.Port,p.MachineCode,string(extra),p.Enabled).Scan(&p.ID); err != nil {
		return err
	}
	if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
	return tx.Commit()
}

// UpdateProxyWithOptionalAgentBindings keeps grants unchanged when machineCodes
// is nil; a non-nil empty slice explicitly revokes all grants.


func (s *Store) UpdateProxyWithOptionalAgentBindings(p *Proxy, machineCodes *[]string) error {
	return s.UpdateProxyWithOptionalAgentBindingsContext(context.Background(), p, machineCodes)
}

// UpdateProxyWithOptionalAgentBindingsContext preserves the existing nil versus
// empty grant semantics while binding the transaction to the request context.
func (s *Store) UpdateProxyWithOptionalAgentBindingsContext(ctx context.Context, p *Proxy, machineCodes *[]string) error {
	p.MachineCode = ""
	var codes []string
	var err error
	if machineCodes != nil {
		codes, err = normalizeProxyAgentCodes(*machineCodes)
		if err != nil { return err }
	}
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理配置失败: %w", err) }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,machine_code=?,config_json=?,enabled=? WHERE id=?`,
		p.Name,p.Type,p.Server,p.Port,p.MachineCode,string(extra),p.Enabled,p.ID)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return sql.ErrNoRows }
	if machineCodes != nil {
		if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
	}
	return tx.Commit()
}



// Context-aware read methods are used by browser WebSocket RPC handlers so a
// disconnected browser can cancel database work instead of occupying an RPC slot.
func (s *Store) GetSettingContext(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	return value, err
}

func (s *Store) GetAgentSettingsContext(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE key = 'agent_token' OR key LIKE 'agent_machine_%' OR key LIKE 'agent_lastseen_%'
		   OR key LIKE 'agent_status_%' OR key LIKE 'agent_remark_%' OR key LIKE 'agent_command_result_%'
		   OR key LIKE 'agent_command_%' OR key LIKE 'agent_config_requested_at_%'`)
	if err != nil { return nil, err }
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil { return nil, fmt.Errorf("读取 Agent 设置失败: %w", err) }
		result[key] = value
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历 Agent 设置失败: %w", err) }
	return result, nil
}

func (s *Store) ListNodeConfigYAMLContext(ctx context.Context, machineCodes []string) (map[string]string, error) {
	result := make(map[string]string, len(machineCodes))
	if len(machineCodes) == 0 { return result, nil }
	placeholders := make([]string, len(machineCodes))
	args := make([]any, len(machineCodes))
	for i, code := range machineCodes { placeholders[i] = "?"; args[i] = code }
	rows, err := s.db.QueryContext(ctx, `SELECT machine_code, yaml_text FROM node_configs WHERE machine_code IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil { return nil, err }
	defer rows.Close()
	for rows.Next() {
		var code, yamlText string
		if err := rows.Scan(&code, &yamlText); err != nil { return nil, err }
		result[code] = yamlText
	}
	if err := rows.Err(); err != nil { return nil, err }
	return result, nil
}

// CountProxiesContext returns dashboard proxy counters without loading or decoding every proxy row.
func (s *Store) CountProxiesContext(ctx context.Context) (total, enabled int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE enabled) FROM proxies`).Scan(&total, &enabled)
	if err != nil {
		return 0, 0, fmt.Errorf("统计代理数量失败: %w", err)
	}
	return total, enabled, nil
}

func (s *Store) ListProxiesContext(ctx context.Context) ([]Proxy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies ORDER BY id`)
	if err != nil { return nil, err }
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		var extra string
		var enabled bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &enabled); err != nil { return nil, err }
		p.Enabled = enabled
		p.Extra = map[string]any{}
		if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil { return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err) }
		if p.Extra == nil { p.Extra = map[string]any{} }
		out = append(out, p)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历代理记录失败: %w", err) }
	return out, nil
}

func (s *Store) ListRegisteredAgentMachineCodesContext(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT machine_code FROM agent_identities WHERE registered_at IS NOT NULL ORDER BY machine_code`)
	if err != nil { return nil, fmt.Errorf("读取已注册 Agent 身份失败: %w", err) }
	defer rows.Close()
	registered := make(map[string]bool)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil { return nil, fmt.Errorf("读取已注册 Agent 机器码失败: %w", err) }
		registered[code] = true
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历已注册 Agent 身份失败: %w", err) }
	return registered, nil
}

func (s *Store) GetNodeConfigContext(ctx context.Context, machineCode string) (*NodeConfig, error) {
	config := &NodeConfig{}
	err := s.db.QueryRowContext(ctx, `SELECT machine_code, yaml_text, updated_at FROM node_configs WHERE machine_code=?`, machineCode).
		Scan(&config.MachineCode, &config.YAML, &config.UpdatedAt)
	if err == sql.ErrNoRows { return nil, nil }
	if err != nil { return nil, err }
	return config, nil
}
