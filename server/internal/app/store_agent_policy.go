package app

import (
	"sort"
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const agentPolicyReviewSettingPrefix = "agent_policy_review_"

func (s *Store) AgentPolicyReview(machineCode string) (string, error) {
	return s.AgentPolicyReviewContext(context.Background(), machineCode)
}

func (s *Store) AgentPolicyReviewContext(ctx context.Context, machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" { return "", fmt.Errorf("Agent machine_code 不能为空") }
	value, err := s.GetSettingContext(ctx, agentPolicyReviewSettingPrefix + machineCode)
	if err == sql.ErrNoRows { return "", nil }
	if err != nil { return "", fmt.Errorf("读取 Agent 策略复核状态失败: %w", err) }
	return strings.TrimSpace(value), nil
}

func (s *Store) SetAgentPolicyReview(machineCode, reason string) error {
	return s.SetAgentPolicyReviews(map[string]string{machineCode: reason})
}

func (s *Store) SetAgentPolicyReviews(reasons map[string]string) error {
	return s.SetAgentPolicyReviewsContext(context.Background(), reasons)
}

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
