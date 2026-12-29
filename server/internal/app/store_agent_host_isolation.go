package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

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
