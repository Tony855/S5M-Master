package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Store) ValidateProxyAgentCodes(machineCodes []string) error {
	return s.ValidateProxyAgentCodesContext(context.Background(), machineCodes)
}

// ValidateProxyAgentCodesContext binds credential and identity validation to
// the initiating request.
func (s *Store) ValidateProxyAgentCodesContext(ctx context.Context, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	for _, code := range codes {
		var credential string
		if err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", "agent_machine_"+code).Scan(&credential); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册或已删除，拒绝授权: %s", code) }
			return fmt.Errorf("读取 Agent 专属凭据失败: %w", err)
		}
		if strings.TrimSpace(credential) == "" { return fmt.Errorf("Agent 专属凭据为空，拒绝授权: %s", code) }
		var identity string
		if err := s.db.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code = ? AND registered_at IS NOT NULL", code).Scan(&identity); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册，拒绝授权: %s", code) }
			return fmt.Errorf("读取 Agent 身份失败: %w", err)
		}
	}
	return nil
}
