package postgres

import (
    "context"
    "database/sql"
    "encoding/hex"
    "fmt"
    "strings"

    "s5m-server/internal/applyprotocol"
    "s5m-server/internal/domain"
)

const agentPolicyReviewSettingPrefix = "agent_policy_review_"

// AgentApplyRepository owns PostgreSQL transactions for immutable Agent Apply snapshots.
type AgentApplyRepository struct { db *sql.DB }

func NewAgentApplyRepository(db *sql.DB) *AgentApplyRepository {
    return &AgentApplyRepository{db: db}
}

// AgentAuthorizationRevision returns the registered Agent's current authorization revision.
// Apply generation compares this value again under the identity row lock so a
// candidate built across a concurrent binding change cannot be approved.
func (r *AgentApplyRepository) AgentAuthorizationRevision(ctx context.Context, machineCode string) (int64, error) {
	var revision int64
	err := r.db.QueryRowContext(ctx, `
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
func (r *AgentApplyRepository) PrepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string) (*domain.AgentApplySnapshot, error) {
	return r.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, nil, "")
}

// PrepareAgentApplySnapshotAtRevision rejects a candidate if its authorization
// inputs changed between candidate generation and the durable snapshot commit.
func (r *AgentApplyRepository) PrepareAgentApplySnapshotAtRevision(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64) (*domain.AgentApplySnapshot, error) {
	return r.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, &expectedRevision, "")
}

// PrepareAgentApplySnapshotWithFence binds the candidate to both the exact saved
// draft and the authorization revision observed before candidate construction.
func (r *AgentApplyRepository) PrepareAgentApplySnapshotWithFence(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision int64, expectedDraftSHA256 string) (*domain.AgentApplySnapshot, error) {
	return r.prepareAgentApplySnapshot(ctx, machineCode, requestID, policyYAML, &expectedRevision, expectedDraftSHA256)
}

func (r *AgentApplyRepository) prepareAgentApplySnapshot(ctx context.Context, machineCode, requestID, policyYAML string, expectedRevision *int64, expectedDraftSHA256 string) (*domain.AgentApplySnapshot, error) {
	machineCode = strings.TrimSpace(machineCode)
	requestID = strings.TrimSpace(requestID)
	if machineCode == "" || requestID == "" || len(requestID) > 128 || strings.TrimSpace(policyYAML) == "" {
		return nil, fmt.Errorf("Agent Apply 快照字段无效")
	}
	policyHash := applyprotocol.Digest(policyYAML)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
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
		if applyprotocol.Digest(currentDraft) != expectedDraftSHA256 {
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
	var existing domain.AgentApplySnapshot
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
	return &domain.AgentApplySnapshot{AgentID: agentID, Generation: generation, RequestID: requestID, YAML: policyYAML, SHA256: policyHash, State: "pending"}, nil
}

