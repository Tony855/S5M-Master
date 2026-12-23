package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"s5m-server/internal/agent"
)

var ErrAgentRegistrationCredentialInvalid = errors.New("Agent 专属凭据无效或已撤销")

// CompleteAgentRegistration atomically verifies the currently allocated
// dedicated credential and records successful enrollment. Token allocation
// alone must never make an Agent eligible for proxy authorization or Apply.
func (s *Store) CompleteAgentRegistration(ctx context.Context, machineCode, presentedSecret string) error {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return fmt.Errorf("%w", ErrAgentRegistrationCredentialInvalid)
	}

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始 Agent 注册事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var currentCredential string
	if err := tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key = ? FOR UPDATE",
		"agent_machine_"+machineCode,
	).Scan(&currentCredential); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrAgentRegistrationCredentialInvalid
		}
		return fmt.Errorf("读取 Agent 专属凭据失败: %w", err)
	}

	var globalCredential string
	if err := tx.QueryRowContext(ctx,
		"SELECT COALESCE(value, '') FROM settings WHERE key = 'agent_token' FOR SHARE",
	).Scan(&globalCredential); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取主控端全局凭据失败: %w", err)
	}
	if strings.TrimSpace(currentCredential) == "" ||
		agent.ConstantTimeSecretEqual(currentCredential, globalCredential) ||
		!agent.ConstantTimeSecretEqual(currentCredential, presentedSecret) {
		return ErrAgentRegistrationCredentialInvalid
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_identities(machine_code, registered_at)
		VALUES (?, CURRENT_TIMESTAMP)
		ON CONFLICT(machine_code) DO UPDATE
		   SET registered_at = COALESCE(agent_identities.registered_at, CURRENT_TIMESTAMP)
	`, machineCode); err != nil {
		return fmt.Errorf("持久化 Agent 注册状态失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交 Agent 注册状态失败: %w", err)
	}
	return nil
}
