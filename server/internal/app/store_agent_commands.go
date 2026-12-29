package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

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

func (s *Store) queueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	return s.queueAuthorizedAgentCommandContext(context.Background(), machineCode, commandJSON)
}

func (s *Store) QueueAuthorizedAgentCommand(machineCode, commandJSON string) error {
	return s.QueueAuthorizedAgentCommandContext(context.Background(), machineCode, commandJSON)
}

func (s *Store) QueueAuthorizedAgentCommandContext(ctx context.Context, machineCode, commandJSON string) error {
	return s.queueAuthorizedAgentCommandContext(ctx, machineCode, commandJSON)
}

func (s *Store) AckAgentCommand(machineCode, commandID, status, message string, updatedAt int64) (bool, bool, error) {
	return s.AckAgentCommandContext(context.Background(), machineCode, commandID, status, message, updatedAt)
}

func (s *Store) AckAgentCommandContext(ctx context.Context, machineCode, commandID, status, message string, updatedAt int64) (bool, bool, error) {
	return s.AckAgentCommandWithConfigContext(ctx, machineCode, commandID, status, message, "", updatedAt)
}

func (s *Store) AckAgentCommandWithConfig(machineCode, commandID, status, message, config string, updatedAt int64) (duplicate bool, matched bool, err error) {
	return s.AckAgentCommandWithConfigContext(context.Background(), machineCode, commandID, status, message, config, updatedAt)
}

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

func pendingString(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}
