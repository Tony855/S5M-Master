package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"s5m-server/internal/applyprotocol"
	"s5m-server/internal/domain"
)

const agentPolicyReviewSettingPrefix = "agent_policy_review_"
const agentLifecycleReportFreshness = 90 * time.Second

type agentLifecycleReport struct {
	Mode string
	Generation uint64
}

// readAgentLifecycleReportTx reads the most recent authenticated heartbeat
// while the Apply transaction is serialized. The report must be fresh because
// Agent-local lifecycle state may be ahead of restored Master Apply history.
func readAgentLifecycleReportTx(ctx context.Context, tx *sql.Tx, machineCode string) (*agentLifecycleReport, error) {
	var raw, lastSeenRaw string
	if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR SHARE", "agent_status_"+machineCode).Scan(&raw); err != nil {
		return nil, fmt.Errorf("读取 Agent 生命周期心跳失败；请等待设备重新上线并上报状态后再 Apply: %w", err)
	}
	if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR SHARE", "agent_lastseen_"+machineCode).Scan(&lastSeenRaw); err != nil {
		return nil, fmt.Errorf("读取 Agent 最近心跳时间失败；请等待设备重新上线并上报状态后再 Apply: %w", err)
	}
	var status struct {
		StateKnown *bool `json:"agent_lifecycle_state_known"`
		Mode *string `json:"agent_lifecycle_mode"`
		Generation *uint64 `json:"agent_lifecycle_generation"`
		AppliedGeneration *uint64 `json:"agent_lifecycle_applied_generation"`
		AcknowledgedGeneration *uint64 `json:"agent_lifecycle_acknowledged_generation"`
		ActivatedGeneration *uint64 `json:"agent_lifecycle_activated_generation"`
		FailedApplyGeneration *uint64 `json:"agent_failed_apply_generation"`
		FailedApplyReceiptPending *bool `json:"agent_failed_apply_receipt_pending"`
	}
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return nil, fmt.Errorf("Agent 生命周期心跳格式无效，拒绝创建 Apply 快照: %w", err)
	}
	if status.StateKnown == nil || !*status.StateKnown || status.Mode == nil ||
		status.Generation == nil || status.AppliedGeneration == nil ||
		status.AcknowledgedGeneration == nil || status.ActivatedGeneration == nil ||
		status.FailedApplyGeneration == nil || status.FailedApplyReceiptPending == nil {
		return nil, fmt.Errorf("Agent 尚未上报完整生命周期状态；拒绝创建可能低于本地版本的 Apply 快照")
	}
	switch *status.Mode {
	case "bootstrap_direct", "managed_pending", "managed", "locked":
	default:
		return nil, fmt.Errorf("Agent 生命周期状态 %q 不允许创建 Apply 快照", *status.Mode)
	}
	if *status.AppliedGeneration > *status.Generation ||
		*status.AcknowledgedGeneration > *status.AppliedGeneration ||
		*status.ActivatedGeneration > *status.AcknowledgedGeneration {
		return nil, fmt.Errorf("Agent 生命周期 generation 顺序不一致，拒绝创建 Apply 快照")
	}
	if *status.Mode == "bootstrap_direct" && *status.Generation != 0 {
		return nil, fmt.Errorf("Agent Bootstrap Direct 生命周期版本异常，拒绝创建 Apply 快照")
	}
	if *status.Mode == "managed" && (*status.Generation == 0 ||
		*status.AppliedGeneration != *status.Generation ||
		*status.AcknowledgedGeneration != *status.Generation ||
		*status.ActivatedGeneration != *status.Generation) {
		return nil, fmt.Errorf("Agent Managed 生命周期尚未完整激活，拒绝创建下一代 Apply 快照")
	}
	if *status.Mode == "managed_pending" && *status.Generation == 0 {
		return nil, fmt.Errorf("Agent pending 生命周期缺少有效 generation，拒绝创建 Apply 快照")
	}
	if *status.Mode == "locked" && (*status.Generation == 0 ||
		*status.FailedApplyReceiptPending || *status.FailedApplyGeneration == 0 ||
		*status.FailedApplyGeneration != *status.Generation) {
		return nil, fmt.Errorf("Agent 仍处于 Locked 或失败回执待确认状态；必须先完成失败回执确认，再执行更高版本恢复")
	}
	lastSeen, err := strconv.ParseInt(strings.TrimSpace(lastSeenRaw), 10, 64)
	if err != nil || lastSeen <= 0 {
		return nil, fmt.Errorf("Agent 最近心跳时间无效，拒绝创建 Apply 快照")
	}
	age := time.Since(time.Unix(lastSeen, 0))
	if age > agentLifecycleReportFreshness || age < -30*time.Second {
		return nil, fmt.Errorf("Agent 生命周期报告已过期；请等待设备上线并发送最新心跳后再 Apply")
	}
	return &agentLifecycleReport{Mode: *status.Mode, Generation: *status.Generation}, nil
}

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
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, fmt.Errorf("启动 Agent Apply 快照事务失败: %w", err)
	}
	defer tx.Rollback()
	snapshot, err := r.prepareAgentApplySnapshotTx(ctx, tx, machineCode, requestID, policyYAML, expectedRevision, expectedDraftSHA256)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交 Agent Apply 快照事务失败: %w", err)
	}
	return snapshot, nil
}

// PrepareAgentApplySnapshotWithFenceTx persists an immutable Apply generation
// inside the caller's transaction. The caller owns commit/rollback and may
// combine this operation with the corresponding node config and template binding
// updates so no partial Profile Apply can become visible.
func (r *AgentApplyRepository) PrepareAgentApplySnapshotWithFenceTx(
	ctx context.Context,
	tx *sql.Tx,
	machineCode, requestID, policyYAML string,
	expectedRevision int64,
	expectedDraftSHA256 string,
) (*domain.AgentApplySnapshot, error) {
	if tx == nil {
		return nil, fmt.Errorf("Agent Apply transaction is required")
	}
	return r.prepareAgentApplySnapshotTx(ctx, tx, machineCode, requestID, policyYAML, &expectedRevision, expectedDraftSHA256)
}

func (r *AgentApplyRepository) PrepareAgentApplySnapshotWithRoutingFence(
	ctx context.Context, machineCode, requestID, policyYAML string,
	expectedAuthorizationRevision, expectedSourceRoutingRevision int64,
	expectedDraftSHA256 string,
) (*domain.AgentApplySnapshot, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil { return nil, fmt.Errorf("启动 Agent Apply 快照事务失败: %w", err) }
	defer tx.Rollback()
	snapshot, err := r.prepareAgentApplySnapshotRoutingFenceTx(ctx, tx, machineCode, requestID, policyYAML,
		&expectedAuthorizationRevision, &expectedSourceRoutingRevision, expectedDraftSHA256)
	if err != nil { return nil, err }
	if err := tx.Commit(); err != nil { return nil, fmt.Errorf("提交 Agent Apply 快照事务失败: %w", err) }
	return snapshot, nil
}

func (r *AgentApplyRepository) PrepareAgentApplySnapshotWithRoutingFenceTx(
	ctx context.Context, tx *sql.Tx, machineCode, requestID, policyYAML string,
	expectedAuthorizationRevision, expectedSourceRoutingRevision int64,
	expectedDraftSHA256 string,
) (*domain.AgentApplySnapshot, error) {
	if tx == nil { return nil, fmt.Errorf("Agent Apply transaction is required") }
	return r.prepareAgentApplySnapshotRoutingFenceTx(ctx, tx, machineCode, requestID, policyYAML,
		&expectedAuthorizationRevision, &expectedSourceRoutingRevision, expectedDraftSHA256)
}

func (r *AgentApplyRepository) prepareAgentApplySnapshotTx(
	ctx context.Context, tx *sql.Tx, machineCode, requestID, policyYAML string,
	expectedRevision *int64, expectedDraftSHA256 string,
) (*domain.AgentApplySnapshot, error) {
	return r.prepareAgentApplySnapshotRoutingFenceTx(ctx, tx, machineCode, requestID, policyYAML,
		expectedRevision, nil, expectedDraftSHA256)
}

func (r *AgentApplyRepository) prepareAgentApplySnapshotRoutingFenceTx(
	ctx context.Context,
	tx *sql.Tx,
	machineCode, requestID, policyYAML string,
	expectedRevision, expectedSourceRoutingRevision *int64,
	expectedDraftSHA256 string,
) (*domain.AgentApplySnapshot, error) {
	machineCode = strings.TrimSpace(machineCode)
	requestID = strings.TrimSpace(requestID)
	if machineCode == "" || requestID == "" || len(requestID) > 128 || strings.TrimSpace(policyYAML) == "" {
		return nil, fmt.Errorf("Agent Apply 快照字段无效")
	}
	policyHash := applyprotocol.Digest(policyYAML)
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
	// The source-routing revision is part of the candidate's policy inputs.
	// Lock it only after the stable Agent identity row, matching source-routing
	// writers' identity -> routing-state order. INSERT handles identities created
	// after the migration without allowing a missing row to bypass the fence.
	if expectedSourceRoutingRevision != nil {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO agent_source_cidr_state(agent_id) VALUES($1::uuid)
			ON CONFLICT(agent_id) DO NOTHING
		`, agentID); err != nil {
			return nil, fmt.Errorf("初始化 Agent 来源路由版本失败: %w", err)
		}
		var sourceRoutingRevision int64
		if err := tx.QueryRowContext(ctx, `
			SELECT revision FROM agent_source_cidr_state
			WHERE agent_id=$1::uuid FOR UPDATE
		`, agentID).Scan(&sourceRoutingRevision); err != nil {
			return nil, fmt.Errorf("锁定 Agent 来源路由版本失败: %w", err)
		}
		if sourceRoutingRevision != *expectedSourceRoutingRevision {
			return nil, fmt.Errorf("Agent 来源路由版本在候选配置生成期间发生变化；拒绝创建快照，请重新复核")
		}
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
	var err error
	var lifecycle *agentLifecycleReport
	if expectedDraftSHA256 != "" {
		lifecycle, err = readAgentLifecycleReportTx(ctx, tx, machineCode)
		if err != nil {
			return nil, err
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
		if lifecycle != nil {
			if lifecycle.Mode == "managed_pending" {
				if existing.Generation != lifecycle.Generation {
					return nil, fmt.Errorf("Master pending Apply generation=%d 与 Agent 本地 pending generation=%d 不一致；拒绝重发", existing.Generation, lifecycle.Generation)
				}
			} else if existing.Generation <= lifecycle.Generation {
				return nil, fmt.Errorf("Master pending Apply generation=%d 不大于 Agent 本地 generation=%d；拒绝重发旧策略，需先核对事务历史", existing.Generation, lifecycle.Generation)
			}
		}
		if existing.RequestID != requestID {
			return nil, fmt.Errorf("Agent 存在未完成 Apply generation=%d request_id=%q；拒绝被新请求覆盖", existing.Generation, existing.RequestID)
		}
		existing.AgentID = agentID
		return &existing, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("读取 Agent pending Apply 失败: %w", err)
	}
	if lifecycle != nil && lifecycle.Mode == "managed_pending" {
		return nil, fmt.Errorf("Agent 本地仍有 pending generation=%d，但 Master 没有对应事务；拒绝创建新 generation，需先恢复事务一致性", lifecycle.Generation)
	}
	var generation uint64
	var reportedGeneration int64
	if lifecycle != nil {
		reportedGeneration = int64(lifecycle.Generation)
	}
	if err := tx.QueryRowContext(ctx, "SELECT GREATEST(COALESCE(MAX(generation),0),$2)+1 FROM agent_apply_transactions WHERE agent_id=$1::uuid", agentID, reportedGeneration).Scan(&generation); err != nil {
		return nil, fmt.Errorf("分配 Agent Apply generation 失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_apply_transactions(
			agent_id,generation,request_id,policy_yaml,policy_sha256,apply_state,authorization_revision
		) VALUES($1::uuid,$2,$3,$4,$5,'pending',$6)
	`, agentID, generation, requestID, policyYAML, policyHash, authorizationRevision); err != nil {
		return nil, fmt.Errorf("持久化 Agent 不可变 Apply 快照失败: %w", err)
	}
	return &domain.AgentApplySnapshot{AgentID: agentID, Generation: generation, RequestID: requestID, YAML: policyYAML, SHA256: policyHash, State: "pending"}, nil
}


// LatestAcknowledgedAgentApplySnapshot returns the last durably Activated policy
// (or a legacy-unverified policy from before activation receipts existed). An ACK
// with activation_state=pending or failed is never eligible for config.unchanged.
func (r *AgentApplyRepository) LatestAcknowledgedAgentApplySnapshot(ctx context.Context, machineCode string) (*domain.AgentApplySnapshot, error) {
	var out domain.AgentApplySnapshot
	err := r.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.apply_state='acknowledged'
		  AND t.activation_state IN ('activated', 'legacy_unverified')
		ORDER BY t.generation DESC LIMIT 1
	`, strings.TrimSpace(machineCode)).Scan(&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,&out.State)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent 最近已确认策略失败: %w",err) }
	return &out,nil
}

// AckAgentApply durably records one Agent's exact transaction receipt. Exact
// duplicate ACKs are idempotent; conflicting or cross-generation ACKs fail.
func (r *AgentApplyRepository) AckAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, applyState, appliedHash, rollbackState, message string) error {
	validHash := func(value string, optional bool) bool {
		if value == "" {
			return optional
		}
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
	}
	validRollbackState := rollbackState == "none" || rollbackState == "succeeded" ||
		rollbackState == "failed" || rollbackState == "not_reported" || rollbackState == "not_attempted"
	if strings.TrimSpace(machineCode) == "" || strings.TrimSpace(requestID) == "" || generation == 0 ||
		(applyState != "applied" && applyState != "unchanged" && applyState != "failed") ||
		!validRollbackState || len(message) > 2048 ||
		!validHash(appliedHash, applyState == "failed") {
		return fmt.Errorf("Agent Apply ACK 字段无效")
	}
	if applyState == "failed" && rollbackState == "none" {
		return fmt.Errorf("failed Agent Apply ACK must report an explicit fail-stop disposition")
	}
	if applyState != "failed" && rollbackState != "none" {
		return fmt.Errorf("successful Agent Apply ACK cannot report rollback")
	}
	tx,err:=r.db.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelSerializable})
	if err!=nil{return fmt.Errorf("启动 Agent Apply ACK 事务失败: %w",err)}
	defer tx.Rollback()
	var agentID string
	var registeredAt sql.NullTime
	if err:=tx.QueryRowContext(ctx,`SELECT agent_id::text, registered_at FROM agent_identities WHERE machine_code=$1 FOR UPDATE`,strings.TrimSpace(machineCode)).Scan(&agentID,&registeredAt);err!=nil{return fmt.Errorf("解析 ACK 的 Agent 稳定身份失败: %w",err)}
	if !registeredAt.Valid { return fmt.Errorf("Agent 尚未完成注册，拒绝接受 Apply ACK") }
	var policyHash,state,priorApplied,priorRollback,priorMessage,activationState string
	err=tx.QueryRowContext(ctx,`
		SELECT policy_sha256,apply_state,applied_sha256,rollback_state,result_message,activation_state
		FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2 AND updated_at >= $5
		  AND (request_id=$3 OR $4='unchanged')
		FOR UPDATE
	`,agentID,generation,requestID,applyState,registeredAt.Time).Scan(&policyHash,&state,&priorApplied,&priorRollback,&priorMessage,&activationState)
	if err!=nil{return fmt.Errorf("ACK 不匹配任何持久化 Apply transaction: %w",err)}
	if state=="pending" && applyState=="unchanged" {
		return fmt.Errorf("pending Apply transaction cannot be acknowledged as unchanged")
	}
	if state!="pending" {
		if state=="acknowledged" && applyState=="unchanged" && appliedHash==policyHash &&
			(activationState=="activated" || activationState=="legacy_unverified") {
			// A fresh config.request ID may confirm an already active immutable
			// generation without creating or mutating a new Apply transaction.
			return tx.Commit()
		}
		wantState:="acknowledged"; if applyState=="failed"{wantState="failed"}
		if state==wantState && priorApplied==appliedHash && priorRollback==rollbackState && priorMessage==message &&
			!(state=="acknowledged" && activationState=="failed") {
			return tx.Commit()
		}
		return fmt.Errorf("重复或冲突的 Agent Apply ACK 被拒绝")
	}
	if applyState!="failed" && appliedHash!=policyHash {
		return fmt.Errorf("Agent Applied 摘要与不可变控制器快照不匹配")
	}
	nextState:="acknowledged"; if applyState=="failed"{nextState="failed"}
	if _,err:=tx.ExecContext(ctx,`
		UPDATE agent_apply_transactions
		SET apply_state=$4,applied_sha256=$5,
		    rollback_state=$6,result_message=$7,
		    activation_state=CASE WHEN $4='failed' THEN 'failed' ELSE activation_state END,
		    activation_failure_message=CASE WHEN $4='failed' THEN $7 ELSE activation_failure_message END,
		    activation_failure_applied_sha256=CASE WHEN $4='failed' THEN $5 ELSE activation_failure_applied_sha256 END,
		    updated_at=CURRENT_TIMESTAMP
		WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
	`,agentID,generation,requestID,nextState,appliedHash,rollbackState,message);err!=nil{
		return fmt.Errorf("持久化 Agent Apply ACK 失败: %w",err)
	}
	return tx.Commit()
}

// ActivateAgentApply durably records the Agent's post-readiness activation receipt.
// Exact duplicates are idempotent; pending or failed Apply transactions cannot activate.
func (r *AgentApplyRepository) ActivateAgentApply(ctx context.Context, machineCode, requestID string, generation uint64, appliedHash string) error {
	machineCode = strings.TrimSpace(machineCode)
	requestID = strings.TrimSpace(requestID)
	if machineCode == "" || requestID == "" || generation == 0 {
		return fmt.Errorf("Agent Activated receipt identity is invalid")
	}
	decodedHash, hashErr := hex.DecodeString(appliedHash)
	if hashErr != nil || len(decodedHash) != 32 || appliedHash != strings.ToLower(appliedHash) {
		return fmt.Errorf("Agent Activated receipt digest is invalid")
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("start Agent activation transaction: %w", err)
	}
	defer tx.Rollback()

	var agentID, transactionID, request, policyHash string
	var applyState, storedAppliedHash, activationState string
	var priorPolicyHash string
	var applyAuthorizationRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.transaction_id::text,t.request_id,t.policy_sha256,t.apply_state,
		       t.applied_sha256,t.activation_state,t.authorization_revision,t.activation_sha256
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.generation=$2
		FOR UPDATE
	`, machineCode, generation).Scan(
		&agentID, &transactionID, &request, &policyHash, &applyState,
		&storedAppliedHash, &activationState, &applyAuthorizationRevision, &priorPolicyHash,
	); err != nil {
		return fmt.Errorf("Activated receipt does not match an Agent transaction: %w", err)
	}
	if request != requestID || policyHash != appliedHash {
		return fmt.Errorf("Agent Activated receipt request ID or digest does not match immutable snapshot")
	}
	if applyState != "acknowledged" {
		return fmt.Errorf("Agent transaction must be acknowledged before activation")
	}
	if storedAppliedHash != appliedHash {
		return fmt.Errorf("persisted Applied receipt does not match activation receipt")
	}
	if activationState == "activated" {
		if priorPolicyHash == appliedHash {
			return tx.Commit()
		}
		return fmt.Errorf("conflicting duplicate Agent Activated receipt")
	}
	if activationState != "pending" {
		return fmt.Errorf("Agent transaction activation state is invalid")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE agent_apply_transactions
		SET activation_state='activated', activation_sha256=$4,
		    activated_at=CURRENT_TIMESTAMP,
		    updated_at=CURRENT_TIMESTAMP
		WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
		  AND apply_state='acknowledged' AND activation_state='pending'
	`, agentID, generation, requestID, appliedHash); err != nil {
		return fmt.Errorf("persist Agent Activated receipt: %w", err)
	}
	if err := enqueueAgentAuthorizationRevocationClearTx(ctx, tx, machineCode, agentID, transactionID, requestID, generation, applyAuthorizationRevision); err != nil {
		return fmt.Errorf("enqueue Apply-bound revocation clear authorization: %w", err)
	}
	return tx.Commit()
}

// RecordInterruptedAgentApplyFailure durably terminalizes an Agent-local failure
// receipt after restart. A pre-ACK Apply becomes failed; an ACKed but not
// Activated Apply becomes activation_state=failed. Duplicate terminal receipts are
// idempotent; an earlier controller terminal decision is preserved.
func (r *AgentApplyRepository) RecordInterruptedAgentApplyFailure(ctx context.Context, machineCode, requestID string, generation uint64, policyHash, appliedHash, rollbackState, message string) (string, error) {
	validHash := func(value string, optional bool) bool {
		if value == "" {
			return optional
		}
		decoded, err := hex.DecodeString(value)
		return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
	}
	if strings.TrimSpace(machineCode) == "" || strings.TrimSpace(requestID) == "" || generation == 0 ||
		!validHash(policyHash, false) || !validHash(appliedHash, true) ||
		(rollbackState != "not_attempted" && rollbackState != "succeeded" && rollbackState != "failed") ||
		len(message) == 0 || len(message) > 2048 {
		return "", fmt.Errorf("interrupted Agent Apply failure receipt is invalid")
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return "", fmt.Errorf("start interrupted Agent Apply receipt transaction: %w", err)
	}
	defer tx.Rollback()

	var agentID string
	var registeredAt sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id::text, registered_at FROM agent_identities
		WHERE machine_code=$1 FOR UPDATE
	`, strings.TrimSpace(machineCode)).Scan(&agentID, &registeredAt); err != nil {
		return "", fmt.Errorf("resolve interrupted Agent identity: %w", err)
	}
	if !registeredAt.Valid {
		return "", fmt.Errorf("Agent is not registered")
	}

	var storedRequest, storedPolicy, storedApplied, storedRollback, storedMessage string
	var applyState, activationState, activationFailureMessage, activationFailureApplied string
	if err := tx.QueryRowContext(ctx, `
		SELECT request_id, policy_sha256, applied_sha256, rollback_state, result_message,
		       apply_state, activation_state, activation_failure_message, activation_failure_applied_sha256
		FROM agent_apply_transactions
		WHERE agent_id=$1::uuid AND generation=$2 AND updated_at >= $3 AND request_id=$4
		FOR UPDATE
	`, agentID, generation, registeredAt.Time, requestID).Scan(
		&storedRequest, &storedPolicy, &storedApplied, &storedRollback, &storedMessage,
		&applyState, &activationState, &activationFailureMessage, &activationFailureApplied,
	); err != nil {
		return "", fmt.Errorf("interrupted receipt does not match a durable Apply transaction: %w", err)
	}
	if storedRequest != requestID || storedPolicy != policyHash {
		return "", fmt.Errorf("interrupted receipt request ID or policy digest does not match immutable Apply")
	}

	switch {
	case applyState == "pending":
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_apply_transactions
			SET apply_state='failed', applied_sha256=$4, rollback_state=$5,
			    result_message=$6, activation_state='failed',
			    activation_failure_message=$6, activation_failure_applied_sha256=$4,
			    updated_at=CURRENT_TIMESTAMP
			WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
			  AND apply_state='pending'
		`, agentID, generation, requestID, appliedHash, rollbackState, message); err != nil {
			return "", fmt.Errorf("persist interrupted pre-ACK Apply failure: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "apply_failed", nil
	case applyState == "acknowledged" && activationState == "pending":
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_apply_transactions
			SET activation_state='failed', activation_failure_message=$4,
			    activation_failure_applied_sha256=$5, updated_at=CURRENT_TIMESTAMP
			WHERE agent_id=$1::uuid AND generation=$2 AND request_id=$3
			  AND apply_state='acknowledged' AND activation_state='pending'
		`, agentID, generation, requestID, message, appliedHash); err != nil {
			return "", fmt.Errorf("persist interrupted post-ACK activation failure: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "activation_failed", nil
	case applyState == "failed":
		// Policy review or revocation may have terminalized this generation
		// before the Agent's restart receipt arrived. Never reopen or overwrite it.
		if err := tx.Commit(); err != nil {
			return "", err
		}
		return "apply_failed", nil
	case applyState == "acknowledged" && activationState == "failed":
		if activationFailureMessage == message && activationFailureApplied == appliedHash {
			if err := tx.Commit(); err != nil {
				return "", err
			}
			return "activation_failed", nil
		}
	}
	return "", fmt.Errorf("interrupted receipt conflicts with the durable Apply terminal state")
}
// PendingAgentApplySnapshot returns the sole unresolved immutable transaction,
// if any. It is used before the unchanged fast path so an older active snapshot
// can never hide a newer pending apply.
func (r *AgentApplyRepository) PendingAgentApplySnapshot(ctx context.Context, machineCode string) (*domain.AgentApplySnapshot, error) {
	var out domain.AgentApplySnapshot
	err := r.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.apply_state='pending'
		LIMIT 1
	`, strings.TrimSpace(machineCode)).Scan(&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,&out.State)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent pending Apply 快照失败: %w",err) }
	return &out,nil
}


// AgentApplyTransactionByRequestID retrieves a terminal or pending transaction
// only for the authenticated Agent's stable identity. It enables reconnect
// recovery when the ACK commit succeeded but the WebSocket response was lost.
func (r *AgentApplyRepository) AgentApplyTransactionByRequestID(ctx context.Context, machineCode, requestID string) (*domain.AgentApplySnapshot, error) {
	var out domain.AgentApplySnapshot
	err := r.db.QueryRowContext(ctx, `
		SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,
		       t.applied_sha256,t.rollback_state,t.result_message,t.apply_state,
		       t.activation_state,t.activation_failure_message
		FROM agent_identities i
		JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
		WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
		  AND t.updated_at >= i.registered_at AND t.request_id=$2
	`, strings.TrimSpace(machineCode), strings.TrimSpace(requestID)).Scan(
		&out.AgentID,&out.Generation,&out.RequestID,&out.YAML,&out.SHA256,
		&out.AppliedSHA256,&out.RollbackState,&out.Message,&out.State,
		&out.ActivationState,&out.ActivationFailureMessage)
	if err == sql.ErrNoRows { return nil,nil }
	if err != nil { return nil, fmt.Errorf("读取 Agent Apply 事务恢复状态失败: %w",err) }
	return &out,nil
}



func enqueueAgentAuthorizationRevocationClearTx(ctx context.Context, tx *sql.Tx, machineCode, agentID, applyTransactionID, applyRequestID string, generation uint64, applyAuthorizationRevision int64) error {
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT authorization_revision FROM agent_identities
		WHERE agent_id=$1::uuid AND machine_code=$2 AND registered_at IS NOT NULL
		FOR UPDATE
	`, agentID, machineCode).Scan(&currentRevision); err != nil {
		return fmt.Errorf("lock registered Agent authorization revision for clear: %w", err)
	}
	if applyAuthorizationRevision != currentRevision {
		return fmt.Errorf("Agent Apply authorization revision is stale: snapshot=%d current=%d", applyAuthorizationRevision, currentRevision)
	}
	// Multiple authenticated WebSocket sessions may lease different events for
	// the same Agent concurrently. A later revoke can be ACKed before an older
	// one; never clear the durable Fence until every event for this identity is
	// acknowledged. The identity row lock above serializes new revoke creation.
	var hasUnacknowledgedRevocations bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM agent_authorization_revocation_outbox
			WHERE agent_id=$1::uuid AND delivery_state<>'acknowledged'
		)
	`, agentID).Scan(&hasUnacknowledgedRevocations); err != nil {
		return fmt.Errorf("check all durable Agent revocations before clear: %w", err)
	}
	if hasUnacknowledgedRevocations {
		return nil
	}
	var eventID string
	var revokeEpoch, revokeRevision int64
	var deliveryState string
	err := tx.QueryRowContext(ctx, `
		SELECT event_id::text,revoke_epoch,authorization_revision,delivery_state
		FROM agent_authorization_revocation_outbox
		WHERE agent_id=$1::uuid
		ORDER BY revoke_epoch DESC LIMIT 1
		FOR UPDATE
	`, agentID).Scan(&eventID, &revokeEpoch, &revokeRevision, &deliveryState)
	if err != nil {
		if err == sql.ErrNoRows { return nil }
		return fmt.Errorf("read latest durable revoke before clear: %w", err)
	}
	if deliveryState != "acknowledged" || currentRevision <= revokeRevision {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT proxy_id FROM proxy_agent_bindings
		WHERE agent_id=$1::uuid AND state='active'
		ORDER BY proxy_id
	`, agentID)
	if err != nil { return fmt.Errorf("read active grant set for clear authorization: %w", err) }
	grantIDs := make([]int64,0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil { _ = rows.Close(); return fmt.Errorf("scan active grant set: %w",err) }
		grantIDs=append(grantIDs,id)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if len(grantIDs)==0 { return nil }
	grantJSON, err := json.Marshal(grantIDs)
	if err != nil { return fmt.Errorf("canonicalize active grant set: %w",err) }
	grantDigest := sha256.Sum256(grantJSON)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_clear_outbox(
			agent_id,machine_code,supersedes_event_id,supersedes_revoke_epoch,
			supersedes_authorization_revision,current_authorization_revision,grant_set_sha256,
			apply_transaction_id,apply_request_id,apply_generation
		) VALUES ($1::uuid,$2,$3::uuid,$4,$5,$6,$7,$8::uuid,$9,$10)
		ON CONFLICT(supersedes_event_id) DO NOTHING
	`, agentID,machineCode,eventID,revokeEpoch,revokeRevision,currentRevision,hex.EncodeToString(grantDigest[:]),applyTransactionID,applyRequestID,generation)
	if err != nil { return fmt.Errorf("persist one-time Agent revocation clear authorization: %w",err) }
	return nil
}

