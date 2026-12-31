package app

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"s5m-server/internal/agent"
)

func (a *App) buildAgentApplyYAML(ctx context.Context, machineCode string) (string, string, error) {
	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, machineCode)
	if err != nil {
		return "", "", err
	}
	if reviewReason != "" {
		return "", "", fmt.Errorf("Agent %s 的策略授权或路由输入已变化，必须先由管理员复核并显式保存节点配置：%s", machineCode, reviewReason)
	}
	approved, err := a.store.GetNodeConfigContext(ctx, machineCode)
	if err != nil {
		return "", "", err
	}
	if approved == nil || strings.TrimSpace(approved.YAML) == "" {
		return "", "", fmt.Errorf("Agent %s 尚无管理员明确保存的 Managed YAML；保持 Bootstrap Direct，拒绝创建 Apply 快照", machineCode)
	}

	// Apply must use the same database-authoritative merge and managed DNS
	// pipeline as the candidate shown to the administrator. Do not apply the
	// saved draft directly: it may contain stale or hand-edited proxy entries
	// that are not present in the Agent's current authorization inventory.
	yml, _, err := a.buildNodeConfigCandidateContext(ctx, machineCode)
	if err != nil {
		return "", "", fmt.Errorf("构建与节点配置页一致的 Agent Apply 候选失败: %w", err)
	}

	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", "", fmt.Errorf("读取 Agent 运行能力失败: %w", err)
	}
	runtimeStatus, err := decodeAgentRuntimeCapabilitySnapshot(settings["agent_status_"+machineCode])
	if err != nil {
		return "", "", fmt.Errorf("Agent 运行能力快照无效，拒绝创建 Apply 快照: %w", err)
	}
	yml, err = applyAgentRuntimeCapabilities(yml, runtimeStatus)
	if err != nil {
		return "", "", err
	}
	return yml, digestAgentApplyPayload(approved.YAML), nil
}

func (a *App) createAgentApplySnapshot(ctx context.Context, machineCode, requestID string) (*AgentApplySnapshot, error) {
	// Shared policy inputs and approved node YAML remain stable from review-gate
	// validation through immutable snapshot persistence.
	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil { return nil, err }
	defer unlockPolicy()

	return agent.NewApplyService(a.store).CreateApprovedSnapshot(
		ctx, machineCode, requestID, a.buildAgentApplyYAML,
	)
}

func (a *App) validatePendingAgentApplyGeneration(ctx context.Context, machineCode string, pending *AgentApplySnapshot) error {
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return fmt.Errorf("读取 Agent 生命周期状态失败: %w", err)
	}
	return validatePendingAgentApplyGenerationWithSettings(machineCode, pending, settings)
}

// validatePendingAgentApplyGenerationTx reads lifecycle settings through the
// delivery transaction itself. Do not acquire another pool connection while
// the identity fence owns one: small pools (including the one-connection
// regression fixture) would self-deadlock until the WebSocket deadline.
func validatePendingAgentApplyGenerationTx(ctx context.Context, tx *sql.Tx, machineCode string, pending *AgentApplySnapshot) error {
	settings := make(map[string]string, 2)
	rows, err := tx.QueryContext(ctx,
		"SELECT key,value FROM settings WHERE key IN ($1,$2)",
		"agent_lastseen_"+machineCode, "agent_status_"+machineCode,
	)
	if err != nil {
		return fmt.Errorf("读取 Agent 生命周期状态失败: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil { return fmt.Errorf("读取 Agent 生命周期状态失败: %w", err) }
		settings[key] = value
	}
	if err := rows.Err(); err != nil { return fmt.Errorf("读取 Agent 生命周期状态失败: %w", err) }
	return validatePendingAgentApplyGenerationWithSettings(machineCode, pending, settings)
}

func validatePendingAgentApplyGenerationWithSettings(machineCode string, pending *AgentApplySnapshot, settings map[string]string) error {
	if pending == nil || pending.Generation == 0 {
		return fmt.Errorf("Master pending Apply generation 无效")
	}
	lastSeen, parseErr := strconv.ParseInt(strings.TrimSpace(settings["agent_lastseen_"+machineCode]), 10, 64)
	if parseErr != nil || lastSeen <= 0 {
		return fmt.Errorf("Agent 最近认证心跳时间缺失或无效，拒绝下发 pending Apply")
	}
	heartbeatAge := time.Since(time.Unix(lastSeen, 0))
	if heartbeatAge > 90*time.Second || heartbeatAge < -30*time.Second {
		return fmt.Errorf("Agent 生命周期报告已过期或时间异常，拒绝下发 pending Apply")
	}
	status, err := decodeAgentRuntimeCapabilitySnapshot(settings["agent_status_"+machineCode])
	if err != nil {
		return fmt.Errorf("Agent 生命周期状态不可用，拒绝下发 pending Apply: %w", err)
	}
	known, ok := status["agent_lifecycle_state_known"].(bool)
	if !ok || !known {
		return fmt.Errorf("Agent 尚未报告可信的本地生命周期状态，拒绝下发 pending Apply")
	}
	mode, ok := status["agent_lifecycle_mode"].(string)
	if !ok {
		return fmt.Errorf("Agent 生命周期模式缺失，拒绝下发 pending Apply")
	}
	readGeneration := func(key string) (uint64, bool) {
		raw, exists := status[key].(float64)
		if !exists || raw < 0 || raw > 9.0e15 || raw != float64(uint64(raw)) {
			return 0, false
		}
		return uint64(raw), true
	}
	generation, generationOK := readGeneration("agent_lifecycle_generation")
	applied, appliedOK := readGeneration("agent_lifecycle_applied_generation")
	acknowledged, acknowledgedOK := readGeneration("agent_lifecycle_acknowledged_generation")
	activated, activatedOK := readGeneration("agent_lifecycle_activated_generation")
	failedGeneration, failedGenerationOK := readGeneration("agent_failed_apply_generation")
	failedReceiptPending, failedReceiptFieldOK := status["agent_failed_apply_receipt_pending"].(bool)
	if !generationOK || !appliedOK || !acknowledgedOK || !activatedOK ||
		!failedGenerationOK || !failedReceiptFieldOK ||
		applied > generation || acknowledged > applied || activated > acknowledged {
		return fmt.Errorf("Agent 生命周期 generation 字段缺失或顺序不一致，拒绝下发 pending Apply")
	}
	switch mode {
	case "bootstrap_direct":
		if generation != 0 || applied != 0 || acknowledged != 0 || activated != 0 || pending.Generation == 0 {
			return fmt.Errorf("Agent Bootstrap Direct 生命周期与 Master pending generation 不一致")
		}
	case "managed_pending":
		if generation == 0 || activated >= generation || pending.Generation != generation {
			return fmt.Errorf("Master pending generation=%d 与 Agent 本地 pending generation=%d 不一致", pending.Generation, generation)
		}
	case "managed":
		if generation == 0 || applied != generation || acknowledged != generation ||
			activated != generation || pending.Generation <= generation {
			return fmt.Errorf("Agent Managed 生命周期不完整，或 Master pending generation=%d 不高于 Agent 已激活 generation=%d", pending.Generation, generation)
		}
	case "locked":
		if generation == 0 || failedGeneration == 0 || failedGeneration != generation ||
			failedReceiptPending || pending.Generation <= generation {
			return fmt.Errorf("Agent 处于 Locked 或失败回执待确认状态；Master pending generation=%d 不能作为更高版本恢复", pending.Generation)
		}
	default:
		return fmt.Errorf("Agent 生命周期模式 %q 不允许接收 pending Apply", mode)
	}
	return nil
}

// withAgentApplyDeliveryFence holds a PostgreSQL shared lock on the stable
// Agent identity until the delivery callback has completed. Every policy
// mutation that can invalidate a pending Apply takes FOR UPDATE on this row;
// this extends the in-process policyMutationMu guarantee across Master replicas.
// The caller must provide a bounded context because the lock spans the socket write.
func (a *App) withAgentApplyDeliveryFence(ctx context.Context, machineCode string, deliver func(*sql.Tx) error) error {
	if deliver == nil { return fmt.Errorf("Agent Apply delivery callback is required") }
	tx, err := a.store.db.BeginTxx(ctx, nil)
	if err != nil { return fmt.Errorf("begin Agent Apply delivery fence: %w", err) }
	defer tx.Rollback()
	var agentID string
	if err := tx.Tx.QueryRowContext(ctx, `
		SELECT agent_id::text FROM agent_identities
		WHERE machine_code=$1 AND registered_at IS NOT NULL
		FOR SHARE
	`, strings.TrimSpace(machineCode)).Scan(&agentID); err != nil {
		return fmt.Errorf("lock registered Agent identity for Apply delivery: %w", err)
	}
	if err := deliver(tx.Tx); err != nil { return err }
	if err := tx.Commit(); err != nil { return fmt.Errorf("commit Agent Apply delivery fence: %w", err) }
	return nil
}

func (a *App) sendAgentWSConfig(ctx context.Context, conn *websocket.Conn, machineCode string, msg agentWSMessage) error {
	// Keep the review gate and pending snapshot stable until the exact response
	// is written. Otherwise a concurrent policy/config mutation can invalidate a
	// snapshot after it was read but before the stale YAML reaches the Agent.
	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil { return err }
	defer unlockPolicy()
	requestID, clientHash := msg.ID, msg.ConfigHash
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// An Agent that restarted before its Apply became Managed persists a
	// fail-closed receipt locally. Reconcile that receipt before policy-review
	// gates or ordinary config delivery can hide the unresolved generation.
	if msg.FailedApplyReceiptPending {
		if msg.FailedApplyRequestID != requestID || msg.FailedApplyGeneration == 0 {
			return fmt.Errorf("Agent interrupted Apply receipt identity does not match config request")
		}
		message := sanitizeAgentWebSocketText(msg.FailedApplyMessage)
		if message == "" {
			message = "Agent restarted before Managed activation; runtime remains Locked"
		}
		state, receiptErr := a.store.RecordInterruptedAgentApplyFailure(
			ctx, machineCode, requestID, msg.FailedApplyGeneration,
			msg.FailedApplyPolicySHA256, msg.FailedApplyAppliedSHA256,
			msg.FailedApplyRollbackState, message,
		)
		if receiptErr != nil {
			return fmt.Errorf("persist interrupted Agent Apply receipt: %w", receiptErr)
		}
		if state == "apply_failed" {
			terminal, lookupErr := a.store.AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
			if lookupErr != nil || terminal == nil || terminal.State != "failed" {
				return fmt.Errorf("interrupted Apply terminal state could not be reloaded: %v", lookupErr)
			}
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.failed", "id": requestID,
				"config_generation": terminal.Generation,
				"sha256": terminal.SHA256,
				"applied_sha256": terminal.AppliedSHA256,
				"apply_state": "failed", "rollback_state": terminal.RollbackState,
				"message": terminal.Message, "ok": false,
			})
		}
		if state == "activation_failed" {
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.activation_failed.acknowledged", "id": requestID,
				"config_generation": msg.FailedApplyGeneration,
				"sha256": msg.FailedApplyPolicySHA256, "ok": true,
				"message": message,
			})
		}
		return fmt.Errorf("unknown interrupted Agent Apply receipt state %q", state)
	}

	// Resolve a receipt for this exact request before considering any pending
	// snapshot. ACK persistence and its WebSocket response are separate failure
	// boundaries: if the peer disconnects after the database commit, reconnect
	// must replay the durable terminal receipt rather than redeliver config.sync.
	terminal, err := a.store.AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
	if err != nil {
		return err
	}
	if terminal != nil && (terminal.State == "failed" ||
		(terminal.State == "acknowledged" && terminal.ActivationState != "failed")) {
		response := map[string]any{
			"type": "config.acknowledged", "id": requestID,
			"config_generation": terminal.Generation, "ok": true,
			"sha256": terminal.SHA256, "applied_sha256": terminal.AppliedSHA256,
			"apply_state": terminal.State, "rollback_state": terminal.RollbackState,
			"message": terminal.Message,
		}
		if terminal.State == "failed" {
			response["type"] = "config.failed"
			response["ok"] = false
		}
		return writeAgentWSJSON(conn, machineCode, response)
	}

	deliveryHandled := false
	err = a.withAgentApplyDeliveryFence(ctx, machineCode, func(tx *sql.Tx) error {
		var reviewReason string
		reviewErr := tx.QueryRowContext(ctx,
			"SELECT value FROM settings WHERE key=$1", agentPolicyReviewSettingPrefix+machineCode,
		).Scan(&reviewReason)
		if reviewErr != nil && reviewErr != sql.ErrNoRows {
			return fmt.Errorf("读取 Agent 策略复核状态失败: %w", reviewErr)
		}
		if strings.TrimSpace(reviewReason) != "" {
			deliveryHandled = true
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.not_approved", "id": requestID,
				"code": "policy_review_required",
				"message": "节点策略待管理员复核并保存；当前保持现有运行配置。",
			})
		}

		var pending AgentApplySnapshot
		pendingErr := tx.QueryRowContext(ctx, `
			SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
			FROM agent_identities i
			JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
			WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
			  AND t.updated_at >= i.registered_at AND t.apply_state='pending'
			LIMIT 1
		`, machineCode).Scan(&pending.AgentID,&pending.Generation,&pending.RequestID,&pending.YAML,&pending.SHA256,&pending.State)
		if pendingErr != sql.ErrNoRows && pendingErr != nil {
			return fmt.Errorf("读取 Agent pending Apply 快照失败: %w", pendingErr)
		}
		if pendingErr == nil {
			deliveryHandled = true
			if generationErr := validatePendingAgentApplyGenerationTx(ctx, tx, machineCode, &pending); generationErr != nil {
				return writeAgentWSJSON(conn, machineCode, map[string]any{
					"type": "config.not_approved", "id": requestID,
					"code": "generation_conflict",
					"message": "Master 与 Agent 的策略版本记录不一致，已阻止旧配置下发；请核对 Apply 事务与设备生命周期状态。详细原因: " + sanitizeAgentWebSocketText(generationErr.Error()),
				})
			}
			// The database identity lock remains held until this exact frame has
			// been written, so another Master replica cannot invalidate the snapshot
			// between the pending read and config.sync delivery.
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.sync", "id": pending.RequestID,
				"config_generation": pending.Generation, "sha256": pending.SHA256,
				"yaml": pending.YAML,
			})
		}

		var active AgentApplySnapshot
		activeErr := tx.QueryRowContext(ctx, `
			SELECT i.agent_id::text,t.generation,t.request_id,t.policy_yaml,t.policy_sha256,t.apply_state
			FROM agent_identities i
			JOIN agent_apply_transactions t ON t.agent_id=i.agent_id
			WHERE i.machine_code=$1 AND i.registered_at IS NOT NULL
			  AND t.updated_at >= i.registered_at AND t.apply_state='acknowledged'
			  AND t.activation_state IN ('activated', 'legacy_unverified')
			ORDER BY t.generation DESC LIMIT 1
		`, machineCode).Scan(&active.AgentID,&active.Generation,&active.RequestID,&active.YAML,&active.SHA256,&active.State)
		if activeErr != nil && activeErr != sql.ErrNoRows {
			return fmt.Errorf("读取 Agent 最近已确认策略失败: %w", activeErr)
		}
		deliveryHandled = true
		if activeErr == nil && clientHash == active.SHA256 {
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.unchanged", "id": requestID,
				"sha256": active.SHA256, "config_generation": active.Generation,
			})
		}
		message := "没有管理员批准的 pending Apply 快照；普通 config.request 不会创建新 generation。请在主控端节点配置页点击“应用配置”。"
		if activeErr == sql.ErrNoRows {
			message = "该 Agent 尚无管理员批准的 Apply 快照；保持 Bootstrap Direct，等待管理员在主控端节点配置页点击“应用配置”。"
		}
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "config.not_approved", "id": requestID,
			"code": "apply_required", "message": message,
		})
	})
	if err != nil { return err }
	if !deliveryHandled { return fmt.Errorf("Agent Apply delivery fence completed without a response") }
	return nil
}

func (a *App) ackAgentWSApply(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSApplyContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSApplyContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if msg.ConfigGeneration == 0 || strings.TrimSpace(msg.ID) == "" {
		return fmt.Errorf("Agent Apply ACK 缺少 generation 或 request ID")
	}
	message := sanitizeAgentWebSocketText(msg.Message)
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := a.store.AckAgentApply(ctx, machineCode, msg.ID, msg.ConfigGeneration,
		msg.ApplyState, msg.AppliedSHA256,
		msg.RollbackState, message); err != nil {
		return fmt.Errorf("持久化 Agent Apply ACK 失败: %w", err)
	}
	fmt.Printf("agent_ws: config ack durably persisted machine_code=%q generation=%d request_id=%q state=%q\\n",
		machineCode, msg.ConfigGeneration, msg.ID, msg.ApplyState)
	return nil
}

func (a *App) ackAgentWSActivated(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSActivatedContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSActivatedContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if strings.TrimSpace(msg.ID) == "" || msg.ConfigGeneration == 0 {
		return fmt.Errorf("Agent activation receipt 缺少 request ID 或 generation")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := a.store.ActivateAgentApply(ctx, machineCode, msg.ID, msg.ConfigGeneration,
		msg.AppliedSHA256); err != nil {
		return fmt.Errorf("持久化 Agent Activated receipt 失败: %w", err)
	}
	a.publishBrowserEvent(map[string]any{
		"type": "agent.config.updated", "machine_code": machineCode,
		"generation": msg.ConfigGeneration, "request_id": msg.ID,
		"state": "activated", "applied_sha256": msg.AppliedSHA256,
		"activated_at": time.Now().Unix(),
	})
	return nil
}
