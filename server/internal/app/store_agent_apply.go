package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"s5m-server/internal/applyprotocol"
	postgresstore "s5m-server/internal/persistence/postgres"
)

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

func (s *Store) AgentAuthorizationRevision(ctx context.Context, machineCode string) (int64, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AgentAuthorizationRevision(ctx, machineCode)
}

func (s *Store) AgentSourceRoutingRevision(ctx context.Context, machineCode string) (int64, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" { return 0, fmt.Errorf("Agent machine_code 无效") }
	var agentID string
	if err := s.db.QueryRowContext(ctx,
		"SELECT agent_id::text FROM agent_identities WHERE machine_code=? AND registered_at IS NOT NULL",
		machineCode,
	).Scan(&agentID); err != nil {
		return 0, fmt.Errorf("读取 Agent 来源路由稳定身份失败: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		"INSERT INTO agent_source_cidr_state(agent_id) VALUES(?::uuid) ON CONFLICT(agent_id) DO NOTHING", agentID,
	); err != nil {
		return 0, fmt.Errorf("初始化 Agent 来源路由版本失败: %w", err)
	}
	var revision int64
	if err := s.db.QueryRowContext(ctx,
		"SELECT revision FROM agent_source_cidr_state WHERE agent_id=?::uuid", agentID,
	).Scan(&revision); err != nil {
		return 0, fmt.Errorf("读取 Agent 来源路由版本失败: %w", err)
	}
	return revision, nil
}

func (s *Store) PrepareAgentApplySnapshotWithRoutingFence(
	ctx context.Context, machineCode, requestID, policyYAML string,
	expectedAuthorizationRevision, expectedSourceRoutingRevision int64,
	expectedDraftSHA256 string,
) (*AgentApplySnapshot, error) {
	return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotWithRoutingFence(
		ctx, machineCode, requestID, policyYAML, expectedAuthorizationRevision,
		expectedSourceRoutingRevision, expectedDraftSHA256,
	)
}

func (s *Store) PrepareAgentApplySnapshotWithRoutingFenceTx(
	ctx context.Context, tx *sql.Tx, machineCode, requestID, policyYAML string,
	expectedAuthorizationRevision, expectedSourceRoutingRevision int64,
	expectedDraftSHA256 string,
) (*AgentApplySnapshot, error) {
	return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotWithRoutingFenceTx(
		ctx, tx, machineCode, requestID, policyYAML, expectedAuthorizationRevision,
		expectedSourceRoutingRevision, expectedDraftSHA256,
	)
}

func (s *Store) PrepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML)
}

func (s *Store) PrepareAgentApplySnapshotAtRevision(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotAtRevision(ctx, machineCode, requestID, policyYAML, expectedRevision)
}

func (s *Store) PrepareAgentApplySnapshotWithFence(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64, expectedDraftSHA256 string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PrepareAgentApplySnapshotWithFence(ctx, machineCode, requestID, policyYAML, expectedRevision, expectedDraftSHA256)
}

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

func (s *Store) LatestAcknowledgedAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
}

func (s *Store) AckAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, applyState, appliedHash, rollbackState, message string) error {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AckAgentApply(ctx, machineCode, requestID, generation, applyState, appliedHash, rollbackState, message)
}

func (s *Store) ActivateAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, appliedHash string) error {
    return postgresstore.NewAgentApplyRepository(s.db.DB).ActivateAgentApply(ctx, machineCode, requestID, generation, appliedHash)
}

func (s *Store) RecordInterruptedAgentApplyFailure(ctx context.Context, machineCode, requestID string, generation uint64, policyHash, appliedHash, rollbackState, message string) (string, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).RecordInterruptedAgentApplyFailure(ctx, machineCode, requestID, generation, policyHash, appliedHash, rollbackState, message)
}

func (s *Store) PendingAgentApplySnapshot(ctx context.Context, machineCode string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).PendingAgentApplySnapshot(ctx, machineCode)
}

func (s *Store) AgentApplyTransactionByRequestID(ctx context.Context, machineCode, requestID string) (*AgentApplySnapshot, error) {
    return postgresstore.NewAgentApplyRepository(s.db.DB).AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
}
