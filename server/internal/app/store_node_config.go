package app

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

type NodeConfig struct {
	MachineCode string `json:"machine_code"`
	YAML        string `json:"config_yaml"`
	CandidateSHA256 string `json:"candidate_sha256,omitempty"`
	UpdatedAt   string `json:"updated_at"`
	NeedsReview bool `json:"needs_review,omitempty"`
	ReviewReason string `json:"review_reason,omitempty"`
}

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

func (s *Store) SaveApprovedNodeConfig(machineCode, yamlText, configSHA256 string) error {
	return s.SaveApprovedNodeConfigContext(context.Background(), machineCode, yamlText, configSHA256)
}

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

func (s *Store) SaveNodeConfigIfUnchanged(machineCode, expectedYAML, yamlText string) (bool, error) {
	return s.SaveNodeConfigIfUnchangedContext(context.Background(), machineCode, expectedYAML, yamlText)
}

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

func (s *Store) GetNodeConfigContext(ctx context.Context, machineCode string) (*NodeConfig, error) {
	config := &NodeConfig{}
	err := s.db.QueryRowContext(ctx, `SELECT machine_code, yaml_text, updated_at FROM node_configs WHERE machine_code=?`, machineCode).
		Scan(&config.MachineCode, &config.YAML, &config.UpdatedAt)
	if err == sql.ErrNoRows { return nil, nil }
	if err != nil { return nil, err }
	return config, nil
}
