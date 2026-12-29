package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func (s *Store) GetSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	return value, err
}

func (s *Store) AgentMachineCredential(machineCode string) (machineToken, legacyToken string, err error) {
	return s.AgentMachineCredentialContext(context.Background(), machineCode)
}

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

func (s *Store) CreateSettingIfAbsent(key, value string) (bool, error) {
	return s.CreateSettingIfAbsentContext(context.Background(), key, value)
}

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

func (s *Store) UpdateSettings(updates map[string]string) error {
	return s.UpdateSettingsContext(context.Background(), updates)
}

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
