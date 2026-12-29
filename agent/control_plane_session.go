package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Per-session control-plane error state and authenticated WebSocket lifecycle.
var agentControlErrorMu sync.RWMutex
var agentLastConfigSyncError string
var agentLastRouteSyncError string

func setAgentConfigSyncError(message string) {
	agentControlErrorMu.Lock()
	agentLastConfigSyncError = strings.TrimSpace(message)
	agentControlErrorMu.Unlock()
}

func clearAgentConfigSyncError() {
	setAgentConfigSyncError("")
}

func setAgentRouteSyncError(message string) {
	agentControlErrorMu.Lock()
	agentLastRouteSyncError = strings.TrimSpace(message)
	agentControlErrorMu.Unlock()
}

func agentControlSyncErrors() (string, string) {
	agentControlErrorMu.RLock()
	defer agentControlErrorMu.RUnlock()
	return agentLastConfigSyncError, agentLastRouteSyncError
}

func applyAgentControlError(status map[string]any, controlErr string) {
	controlErr = strings.TrimSpace(controlErr)
	if controlErr == "" {
		return
	}
	controlErr = safeMihomoValidationDiagnostic([]byte(controlErr))
	if existing, ok := status["last_error"].(string); ok && strings.TrimSpace(existing) != "" {
		status["last_error"] = safeMihomoValidationDiagnostic([]byte(controlErr + "; Mihomo: " + existing))
		return
	}
	status["last_error"] = controlErr
}

func recordAgentConfigSyncFailure(err error) error {
	if err == nil {
		return nil
	}
	setAgentConfigSyncError("Agent 配置同步失败: " + err.Error())
	return err
}

func controllerWebSocketResponseError(operation, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "服务器未提供错误详情"
	}
	return fmt.Errorf("服务器%s失败: %s", operation, message)
}

func runAgentRouteRefreshLoop(ctx context.Context, centralURL string, interval time.Duration) {
	if interval < 30*time.Second {
		interval = 30 * time.Second
	}
	refresh := func() {
		if ctx.Err() != nil {
			return
		}
		if err := refreshAndApplyCentralRouteExclusionsContext(ctx, centralURL); err != nil {
			if ctx.Err() != nil {
				return
			}
			setAgentRouteSyncError("主控直连路由更新失败: " + err.Error())
			fmt.Printf("刷新主控直连排除地址失败: %s\n", safeMihomoValidationDiagnostic([]byte(err.Error())))
			return
		}
		setAgentRouteSyncError("")
	}
	refresh()
	if ctx.Err() != nil {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}

// agentConfigResponseIsNonFatal identifies policy states that do not require
// a configuration Apply and must not tear down the authenticated control socket.
func agentConfigResponseIsNonFatal(responseType string) bool {
	return responseType == "config.not_approved"
}

func runAgentWebSocketSession(cfg Config, bindingGeneration uint64) error {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return fmt.Errorf("主控地址无效")
	}
	switch strings.ToLower(base.Scheme) {
	case "http":
		base.Scheme = "ws"
	case "https":
		base.Scheme = "wss"
	default:
		return fmt.Errorf("主控地址协议不支持")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/agent/ws"
	base.RawPath = ""
	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.Token)
	dialer := newAgentWebSocketDialer()
	conn, response, err := dialer.Dial(base.String(), header)
	if err != nil {
		if response != nil {
			if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
				return &agentCredentialRejectedError{statusCode: response.StatusCode}
			}
			return fmt.Errorf("WebSocket 握手失败：HTTP %d：%w", response.StatusCode, err)
		}
		return fmt.Errorf("WebSocket 连接失败：%w", err)
	}
	if !setAgentActiveWebSocket(conn, bindingGeneration) {
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Agent binding changed during connect"),
			time.Now().Add(time.Second))
		_ = conn.Close()
		return fmt.Errorf("绑定凭证已更新，取消旧 WebSocket 会话")
	}
	defer clearAgentActiveWebSocket(conn)
	defer conn.Close()
	defer forgetAgentWSWriteLock(conn)
	conn.SetReadLimit(3 << 20)
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	var welcome struct {
		Type                 string `json:"type"`
		Protocol             int    `json:"protocol"`
		HeartbeatIntervalSec int    `json:"heartbeat_interval_sec"`
	}
	if err := conn.ReadJSON(&welcome); err != nil {
		return fmt.Errorf("读取 WebSocket 欢迎消息失败：%w", err)
	}
	if welcome.Type != "welcome" || welcome.Protocol != 1 {
		return fmt.Errorf("WebSocket 协议版本或欢迎消息无效")
	}
	// One reader owns the authenticated socket after welcome. Asynchronous
	// config.available hints are separated from synchronous request responses.
	readMux := startAgentWSReadMux(conn)
	defer stopAgentWSReadMux(conn, readMux)
	heartbeatInterval := time.Duration(welcome.HeartbeatIntervalSec) * time.Second
	if heartbeatInterval < 5*time.Second || heartbeatInterval > 60*time.Second {
		heartbeatInterval = 30 * time.Second
	}
	// Telemetry and dynamic controller-route refresh run independently from
	// heartbeat/config/command exchanges so DNS or route operations cannot stall
	// the control-plane read/write cycle.
	telemetryCtx, stopTelemetry := context.WithCancel(context.Background())
	telemetryDone := make(chan struct{})
	go func() {
		defer close(telemetryDone)
		runAgentTelemetryPublisher(telemetryCtx, conn)
	}()
	// The per-connection write lock must remain registered until every
	// telemetry write has returned. Otherwise a reconnect teardown could
	// delete the lock while a writer is waiting on it, allowing a second
	// mutex to be created for the same live connection.
	routeRefreshDone := make(chan struct{})
	go func() {
		defer close(routeRefreshDone)
		runAgentRouteRefreshLoop(telemetryCtx, cfg.CentralURL, heartbeatInterval)
	}()
	defer func() {
		stopTelemetry()
		<-telemetryDone
		<-routeRefreshDone
	}()

	for {
		// 1. Status/heartbeat is WebSocket-only.
		status := collectMihomoStatus()
		configSyncError, routeSyncError := agentControlSyncErrors()
		controlError := configSyncError
		if routeSyncError != "" {
			if controlError != "" {
				controlError += "; "
			}
			controlError += routeSyncError
		}
		applyAgentControlError(status, controlError)
		heartbeatID := fmt.Sprintf("hb-%d", time.Now().UnixNano())
		if err := writeAgentWSJSON(conn, map[string]any{
			"type": "heartbeat", "id": heartbeatID, "status": status,
		}); err != nil {
			return fmt.Errorf("发送状态心跳失败：%w", err)
		}
		var heartbeatAck struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			OK      bool   `json:"ok"`
			Message string `json:"message"`
		}
		if err := readAgentWSJSON(conn, &heartbeatAck, 90*time.Second); err != nil {
			return fmt.Errorf("读取状态心跳确认失败：%w", err)
		}
		if heartbeatAck.Type != "heartbeat.ack" || heartbeatAck.ID != heartbeatID || !heartbeatAck.OK {
			return fmt.Errorf("服务器状态心跳确认无效: %s", heartbeatAck.Message)
		}
		// A successful socket upgrade/welcome is not an online confirmation.
		// Wait until the Master has authenticated, persisted, and acknowledged
		// the first heartbeat before publishing the connected state.
		if !markAgentWebSocketConnected(conn, bindingGeneration) {
			return fmt.Errorf("绑定凭证已更新，拒绝确认旧 WebSocket 会话")
		}
		agentConnectionFailed.Store(false)

		// 2. Fetch config on the same socket. A hash prevents needless YAML transfers.
		localHash := ""
		if localData, readErr := configHashSource(); readErr == nil && len(localData) > 0 {
			localHash = controllerConfigHash(localData)
		}
		sendActivationReceipt := func(state agentRuntimeLifecycleState) error {
			if !state.ActivationReceiptPending {
				if !state.FailedApplyReceiptPending && (state.Mode == agentRuntimeManaged || state.Mode == agentRuntimeLocked) {
					return finalizeAgentConfigTransaction()
				}
				return nil
			}
			if (state.Mode != agentRuntimeManaged && state.Mode != agentRuntimeLocked) || state.ActivatedGeneration == 0 || state.LastActivatedRequestID == "" || state.PolicySHA256 == "" {
				return fmt.Errorf("本地 Activated receipt retry state 不完整")
			}
			if state.Mode == agentRuntimeManaged {
				if err := startMihomoDataPlane(state.PolicySHA256); err != nil {
					stopErr := stopMihomoDataPlane()
					failureErr := recordAgentManagedActivationFailure(state.ActivatedGeneration, state.LastActivatedRequestID,
						state.PolicySHA256, currentAgentAppliedDigest(), "Mihomo 启动或运行规则健康检查失败: "+safeMihomoValidationDiagnostic([]byte(err.Error())))
					if failureErr != nil { return fmt.Errorf("Activation readiness failed (%v), stop=%v, and Locked receipt persistence failed: %w", err, stopErr, failureErr) }
					return fmt.Errorf("Activation readiness failed; Mihomo stopped and Agent Locked: %w", err)
				}
			}
			if err := writeAgentWSJSON(conn, map[string]any{"type":"config.activated","id":state.LastActivatedRequestID,
				"config_generation":state.ActivatedGeneration,"applied_sha256":state.PolicySHA256,}); err != nil { return fmt.Errorf("发送 Activated receipt 失败: %w",err) }
			var ack struct { Type string `json:"type"`; ID string `json:"id"`; ConfigGeneration uint64 `json:"config_generation"`; OK bool `json:"ok"`; Code string `json:"code"`; SHA256 string `json:"sha256"`; Message string `json:"message"` }
			if err := readAgentWSJSONStrict(conn,&ack,30*time.Second); err != nil { return fmt.Errorf("读取 Activated receipt 确认失败: %w",err) }
			if ack.Type == "config.activated.rejected" && ack.ID == state.LastActivatedRequestID &&
				ack.ConfigGeneration == state.ActivatedGeneration && ack.SHA256 == state.PolicySHA256 &&
				!ack.OK && ack.Code == "apply_invalidated" {
				if err := rejectAgentManagedActivationReceipt(state.ActivatedGeneration, state.LastActivatedRequestID,
					state.PolicySHA256, ack.Message); err != nil {
					return fmt.Errorf("持久化服务器 Apply 失效终态失败，Agent 保持 Locked: %w", err)
				}
				if err := finalizeAgentConfigTransaction(); err != nil { return fmt.Errorf("服务器已确认失效终态，但事务证据清理失败: %w", err) }
				return nil
			}
			if ack.Type != "config.activated.acknowledged" || ack.ID != state.LastActivatedRequestID || ack.ConfigGeneration != state.ActivatedGeneration || !ack.OK {
				return fmt.Errorf("服务器 Activated receipt 确认无效: %s",ack.Message)
			}
			if err := acknowledgeAgentManagedActivationReceipt(state.ActivatedGeneration,state.LastActivatedRequestID,state.PolicySHA256); err != nil {
				return fmt.Errorf("持久化 Activated receipt 确认失败: %w",err)
			}
			if err := finalizeAgentConfigTransaction(); err != nil { return fmt.Errorf("Activated receipt 已确认，但事务证据清理失败: %w",err) }
			return nil
		}
		lifecycleState, stateErr := readAgentRuntimeLifecycleState()
		if stateErr != nil { return recordAgentConfigSyncFailure(fmt.Errorf("读取 Agent 生命周期状态以恢复待处理 Apply 失败: %w",stateErr)) }
		// Retry after reconnect before requesting another generation.
		if err := sendActivationReceipt(lifecycleState); err != nil { return recordAgentConfigSyncFailure(err) }
		lifecycleState, stateErr = readAgentRuntimeLifecycleState()
		if stateErr != nil { return recordAgentConfigSyncFailure(stateErr) }
		configRequestID := agentRuntimeConfigRequestID(lifecycleState, fmt.Sprintf("cfg-%d", time.Now().UnixNano()))
		configRequest := map[string]any{
			"type": "config.request", "id": configRequestID,
			"config_sha256": localHash,
		}
		if lifecycleState.Mode == agentRuntimeLocked && lifecycleState.FailedApplyReceiptPending {
			configRequest["failed_apply_receipt_pending"] = true
			configRequest["failed_apply_generation"] = lifecycleState.FailedApplyGeneration
			configRequest["failed_apply_request_id"] = lifecycleState.FailedApplyRequestID
			configRequest["failed_apply_policy_sha256"] = lifecycleState.FailedApplyPolicySHA256
			configRequest["failed_apply_applied_sha256"] = lifecycleState.FailedApplyAppliedSHA256
			configRequest["failed_apply_rollback_state"] = lifecycleState.FailedApplyRollbackState
			configRequest["failed_apply_message"] = lifecycleState.FailedApplyMessage
		}
		if err := writeAgentWSJSON(conn, configRequest); err != nil {
			return recordAgentConfigSyncFailure(fmt.Errorf("请求配置失败：%w", err))
		}
		var configResponse struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Code    string `json:"code"`
			SHA256         string `json:"sha256"`
			YAML           string `json:"yaml"`
			ConfigGeneration uint64 `json:"config_generation"`
			ApplyState string `json:"apply_state"`
			AppliedSHA256 string `json:"applied_sha256"`
			RollbackState string `json:"rollback_state"`
			Message        string `json:"message"`
			OK bool `json:"ok"`
		}
		if err := readAgentWSJSONStrict(conn, &configResponse, 90*time.Second); err != nil {
			return recordAgentConfigSyncFailure(fmt.Errorf("读取配置响应失败：%w", err))
		}
		resolvedRequestID, idErr := resolveAgentConfigResponseRequestID(
			configRequestID, configResponse.ID, configResponse.Type, lifecycleState,
		)
		if idErr != nil {
			return recordAgentConfigSyncFailure(idErr)
		}
		configRequestID = resolvedRequestID
		if configResponse.Type == "error" {
			return recordAgentConfigSyncFailure(controllerWebSocketResponseError("配置请求", configResponse.Message))
		}
		if agentConfigResponseIsNonFatal(configResponse.Type) {
			// No approved pending snapshot exists. Keep the current runtime mode
			// (Bootstrap Direct or the last activated generation) unchanged; an
			// administrator must explicitly Apply a saved draft. This is a normal
			// policy state, not a reason to close the authenticated control socket.
			fmt.Printf("agent: config not approved code=%q: %s\n", configResponse.Code, configResponse.Message)
		} else {
		if err := validateAgentConfigResponseForLifecycle(
			configResponse.Type, configResponse.ConfigGeneration, configResponse.SHA256,
		); err != nil {
			return recordAgentConfigSyncFailure(err)
		}

		sendConfigACK := func(applyState, appliedHash, rollbackState, message string) error {
			if configResponse.ConfigGeneration == 0 {
				return fmt.Errorf("拒绝发送缺少 config_generation 的配置 ACK")
			}
			if err := writeAgentWSJSON(conn, map[string]any{
				"type": "config.ack", "id": configRequestID,
				"config_generation": configResponse.ConfigGeneration,
				"apply_state": applyState, "applied_sha256": appliedHash,
				"rollback_state": rollbackState, "message": message,
			}); err != nil {
				return fmt.Errorf("发送配置事务 ACK 失败: %w", err)
			}
			var ack struct {
				Type string `json:"type"`
				ID string `json:"id"`
				ConfigGeneration uint64 `json:"config_generation"`
				OK bool `json:"ok"`
				Message string `json:"message"`
			}
			if err := readAgentWSJSONStrict(conn, &ack, 30*time.Second); err != nil {
				return fmt.Errorf("读取配置事务 ACK 确认失败: %w", err)
			}
			if ack.Type != "config.acknowledged" || ack.ID != configRequestID ||
				ack.ConfigGeneration != configResponse.ConfigGeneration || !ack.OK {
				return fmt.Errorf("服务器配置事务 ACK 确认无效: %s", ack.Message)
			}
			return nil
		}
		switch configResponse.Type {
		case "config.acknowledged":
			lifecycleState, stateErr := readAgentRuntimeLifecycleState()
			if stateErr != nil || lifecycleState.Mode != agentRuntimeManagedPending ||
				lifecycleState.Generation != configResponse.ConfigGeneration ||
				lifecycleState.PendingRequestID != configRequestID ||
				lifecycleState.PendingPolicySHA256 != configResponse.SHA256 ||
				configResponse.ApplyState != "acknowledged" ||
				lifecycleState.AppliedGeneration != configResponse.ConfigGeneration ||
				lifecycleState.AppliedSHA256 != configResponse.SHA256 ||
				configResponse.AppliedSHA256 != configResponse.SHA256 {
				_ = lockAgentRuntimeLifecycle("Master reports durable ACK but local pending Applied snapshot does not match")
				return recordAgentConfigSyncFailure(fmt.Errorf("服务器已持久化 ACK，但本地 Pending/Applied 摘要不匹配，Agent 已锁定"))
			}
			currentConfig, readErr := configHashSource()
			if readErr != nil || controllerConfigHash(currentConfig) != configResponse.SHA256 {
				_ = lockAgentRuntimeLifecycle("Master ACK recovery found active Mihomo bytes do not match")
				return recordAgentConfigSyncFailure(fmt.Errorf("恢复主控 ACK 时本地 Mihomo 配置摘要不匹配，Agent 已锁定"))
			}
			if err := acknowledgeAgentManagedPolicy(configResponse.ConfigGeneration, configRequestID, configResponse.SHA256); err != nil {
				_ = lockAgentRuntimeLifecycle("cannot persist recovered Master acknowledgement")
				return recordAgentConfigSyncFailure(fmt.Errorf("恢复主控 ACK 持久化失败，Agent 已锁定: %w", err))
			}
			if err := activateAgentManagedPolicy(configResponse.ConfigGeneration, configRequestID, configResponse.SHA256); err != nil {
				_ = lockAgentRuntimeLifecycle("recovered acknowledged policy failed activation gate")
				return recordAgentConfigSyncFailure(fmt.Errorf("恢复 Managed 激活失败，Agent 已锁定: %w", err))
			}
			activatedState, stateErr := readAgentRuntimeLifecycleState()
			if stateErr != nil { return recordAgentConfigSyncFailure(stateErr) }
			if err := sendActivationReceipt(activatedState); err != nil { return recordAgentConfigSyncFailure(err) }
		case "config.activation_failed.acknowledged":
			lifecycleState, stateErr := readAgentRuntimeLifecycleState()
			if stateErr != nil {
				return recordAgentConfigSyncFailure(stateErr)
			}
			if lifecycleState.Mode != agentRuntimeLocked || !lifecycleState.FailedApplyReceiptPending ||
				!agentManagedPolicyFailureReceiptMatches(lifecycleState, configResponse.ConfigGeneration, configRequestID, configResponse.SHA256) ||
				!configResponse.OK {
				return recordAgentConfigSyncFailure(fmt.Errorf("服务器激活中断终态与本地持久化失败收据不一致，Agent 保持 Locked"))
			}
			if err := acknowledgeAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID, configResponse.SHA256); err != nil {
				return recordAgentConfigSyncFailure(fmt.Errorf("确认服务器激活中断终态失败，Agent 保持 Locked: %w", err))
			}
			if err := finalizeAgentConfigTransaction(); err != nil { return recordAgentConfigSyncFailure(fmt.Errorf("Activation 失败收据已确认，但事务证据清理失败: %w", err)) }
		case "config.failed":
			lifecycleState, stateErr := readAgentRuntimeLifecycleState()
			if stateErr != nil {
				return recordAgentConfigSyncFailure(stateErr)
			}
			if lifecycleState.Mode == agentRuntimeLocked && lifecycleState.FailedApplyGeneration > 0 {
				if !agentManagedPolicyFailureReceiptMatches(lifecycleState, configResponse.ConfigGeneration, configRequestID, configResponse.SHA256) ||
					configResponse.ApplyState != "failed" {
					return recordAgentConfigSyncFailure(fmt.Errorf("服务器失败终态身份与本地持久化失败收据不一致，Agent 保持 Locked"))
				}
				// Policy review or revocation may have terminalized the same
				// generation first. Consuming its matching identity never unlocks
				// the runtime; the Agent remains Locked.
				if err := acknowledgeAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID, configResponse.SHA256); err != nil {
					return recordAgentConfigSyncFailure(fmt.Errorf("确认服务器失败收据失败，Agent 保持 Locked: %w", err))
				}
				if err := finalizeAgentConfigTransaction(); err != nil { return recordAgentConfigSyncFailure(fmt.Errorf("失败 Apply 收据已确认，但事务证据清理失败: %w", err)) }
				break
			}
			if lifecycleState.Mode != agentRuntimeManagedPending ||
				lifecycleState.Generation != configResponse.ConfigGeneration ||
				lifecycleState.PendingRequestID != configRequestID ||
				lifecycleState.PendingPolicySHA256 != configResponse.SHA256 ||
				configResponse.ApplyState != "failed" {
				_ = lockAgentRuntimeLifecycle("Master failed receipt does not match local pending transaction")
				return recordAgentConfigSyncFailure(fmt.Errorf("服务器失败结果与本地 Pending 事务不匹配，Agent 已锁定"))
			}
			if err := recordAgentManagedPolicyFailure(
				configResponse.ConfigGeneration, configRequestID, configResponse.SHA256,
				configResponse.AppliedSHA256, configResponse.RollbackState, configResponse.Message,
			); err != nil {
				return recordAgentConfigSyncFailure(fmt.Errorf("持久化主控终态失败 Apply 收据失败，Agent 保持 Pending/Locked: %w", err))
			}
			if err := acknowledgeAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID,
				configResponse.SHA256); err != nil {
				return recordAgentConfigSyncFailure(fmt.Errorf("确认主控终态失败 Apply 收据失败，Agent 保持 Locked: %w", err))
			}
			if err := finalizeAgentConfigTransaction(); err != nil { return recordAgentConfigSyncFailure(fmt.Errorf("主控失败收据已确认，但事务证据清理失败: %w", err)) }
		case "config.unchanged":
			// The response was already checked against the exact durable active
			// generation and digest before dispatch; it is not a new Apply.
			clearAgentConfigSyncError()
			if err := sendConfigACK("unchanged", configResponse.SHA256, "none", "本地配置摘要与主控期望一致"); err != nil {
				return recordAgentConfigSyncFailure(err)
			}
		case "config.sync":
			if strings.TrimSpace(configResponse.YAML) == "" {
				return recordAgentConfigSyncFailure(fmt.Errorf("服务器返回空配置"))
			}
			configHash := controllerConfigHash([]byte(configResponse.YAML))
			if !strings.EqualFold(configHash, strings.TrimSpace(configResponse.SHA256)) {
				// Keep strict verification, and expose hashes/size rather than the YAML
				// body so operators can diagnose stale Agent builds or payload mutation.
				return recordAgentConfigSyncFailure(fmt.Errorf("WebSocket 配置 SHA-256 不匹配，拒绝应用（收到=%s，计算=%s，字节数=%d）", strings.TrimSpace(configResponse.SHA256), configHash, len(configResponse.YAML)))
			}
			if configResponse.ConfigGeneration > 0 {
				lifecycleState, stateErr := readAgentRuntimeLifecycleState()
				if stateErr != nil { return recordAgentConfigSyncFailure(stateErr) }
				if lifecycleState.Mode == agentRuntimeLocked && lifecycleState.FailedApplyGeneration > 0 {
					if !agentManagedPolicyFailureReceiptMatches(lifecycleState, configResponse.ConfigGeneration, configRequestID, configHash) {
						return recordAgentConfigSyncFailure(fmt.Errorf("Agent 已 Locked；收到的配置不是原失败事务，拒绝重新应用"))
					}
					if err := sendConfigACK("failed", lifecycleState.FailedApplyAppliedSHA256,
						lifecycleState.FailedApplyRollbackState,
						lifecycleState.FailedApplyMessage); err != nil {
						return recordAgentConfigSyncFailure(err)
					}
					if err := acknowledgeAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
						return recordAgentConfigSyncFailure(fmt.Errorf("重送失败 Apply 收据后无法清除重试锁存: %w", err))
					}
					if err := finalizeAgentConfigTransaction(); err != nil { return recordAgentConfigSyncFailure(fmt.Errorf("重送失败 Apply 收据已确认，但事务证据清理失败: %w", err)) }
					break
				}
				if err := beginAgentManagedPolicyApplySerialized(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
					return recordAgentConfigSyncFailure(err)
				}
			}

			var applyErr error
			if configResponse.ConfigGeneration > 0 { applyErr = stopMihomoDataPlane() }
			if applyErr == nil { applyErr = applyAgentConfigTransaction([]byte(configResponse.YAML), cfg.CentralURL) }
			if applyErr != nil {
				setAgentConfigSyncError("Mihomo 配置事务失败: " + applyErr.Error())
				fmt.Printf("WebSocket Mihomo 配置应用失败: %s\n", safeMihomoValidationDiagnostic([]byte(applyErr.Error())))
				appliedHash := ""
				if currentConfig, readErr := configHashSource(); readErr == nil && len(currentConfig) > 0 {
					appliedHash = controllerConfigHash(currentConfig)
				}
				rollbackState := configTransactionRollbackState(applyErr)
				if rollbackState == "not_reported" {
					rollbackState = "not_attempted"
				}
				failureMessage := safeMihomoValidationDiagnostic([]byte(applyErr.Error()))
				if configResponse.ConfigGeneration > 0 {
					lifecycleState, stateErr := readAgentRuntimeLifecycleState()
					if stateErr != nil {
						return recordAgentConfigSyncFailure(fmt.Errorf("读取失败 Apply 收据上下文失败: %w", stateErr))
					}
					if rollbackState == "succeeded" && lifecycleState.PendingFrom == agentRuntimeManaged &&
						appliedHash != lifecycleState.LastKnownGoodSHA256 {
						rollbackState = "failed"
					}
					if err := recordAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID,
						configHash, appliedHash, rollbackState, failureMessage); err != nil {
						return recordAgentConfigSyncFailure(fmt.Errorf("持久化终态失败 Apply 收据失败，保留 Pending 现场: %w", err))
					}
				}
				if err := sendConfigACK("failed", appliedHash, rollbackState, failureMessage); err != nil {
					return recordAgentConfigSyncFailure(err)
				}
				if configResponse.ConfigGeneration > 0 {
					if err := acknowledgeAgentManagedPolicyFailure(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
						return recordAgentConfigSyncFailure(fmt.Errorf("服务器已确认失败 Apply，但本地无法清除收据重试锁存: %w", err))
					}
					if err := finalizeAgentConfigTransaction(); err != nil { return recordAgentConfigSyncFailure(fmt.Errorf("失败 Apply 收据已确认，但事务证据清理失败: %w", err)) }
				}
				break
			}
			if configResponse.ConfigGeneration > 0 {
				if err := markAgentManagedPolicyApplied(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
					_ = lockAgentRuntimeLifecycle("successful runtime apply could not be durably recorded as Applied")
					return recordAgentConfigSyncFailure(fmt.Errorf("配置已应用但无法持久化 Applied 状态，Agent 已锁定: %w", err))
				}
			}
			clearAgentConfigSyncError()
			if err := sendConfigACK("applied", configHash, "none", "Mihomo 配置事务已完成健康检查并提交"); err != nil {
				// Keep the durable Pending/Applied state. A reconnect must not silently
				// issue another generation or claim Managed before Master ACK.
				return recordAgentConfigSyncFailure(err)
			}
			if configResponse.ConfigGeneration > 0 {
				if err := acknowledgeAgentManagedPolicy(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
					_ = lockAgentRuntimeLifecycle("Master acknowledged apply but Agent could not persist acknowledgement")
					return recordAgentConfigSyncFailure(fmt.Errorf("服务器已确认但 Agent 无法持久化 ACK，Agent 已锁定: %w", err))
				}
				if err := activateAgentManagedPolicy(configResponse.ConfigGeneration, configRequestID, configHash); err != nil {
					_ = lockAgentRuntimeLifecycle("acknowledged policy failed Managed activation gate")
					return recordAgentConfigSyncFailure(fmt.Errorf("配置已确认但 Managed 激活失败，Agent 已锁定: %w", err))
				}
				activatedState, stateErr := readAgentRuntimeLifecycleState()
				if stateErr != nil { return recordAgentConfigSyncFailure(stateErr) }
				if err := sendActivationReceipt(activatedState); err != nil { return recordAgentConfigSyncFailure(err) }
			}
			fmt.Println("WebSocket 下发的 Mihomo 配置已完成健康检查并提交")
		default:
			return recordAgentConfigSyncFailure(fmt.Errorf("未知的 WebSocket 配置响应类型: %s", configResponse.Type))
		}

		}

		// 3. Fetch and acknowledge commands over this same persistent socket.
		commandRequestID := fmt.Sprintf("cmd-%d", time.Now().UnixNano())
		if err := writeAgentWSJSON(conn, map[string]string{
			"type": "command.request", "id": commandRequestID,
		}); err != nil {
			return fmt.Errorf("请求待执行命令失败：%w", err)
		}
		var commandEnvelope struct {
			Type    string        `json:"type"`
			ID      string        `json:"id"`
			Command *agentCommand `json:"command"`
			Message string        `json:"message"`
		}
		if err := readAgentWSJSONStrict(conn, &commandEnvelope, 90*time.Second); err != nil {
			return fmt.Errorf("读取命令响应失败：%w", err)
		}
		if commandEnvelope.ID != commandRequestID {
			return fmt.Errorf("WebSocket 命令响应 ID 不匹配")
		}
		if commandEnvelope.Type == "error" {
			return controllerWebSocketResponseError("命令请求", commandEnvelope.Message)
		}
		switch commandEnvelope.Type {
		case "command.none":
		case "command.deliver":
			if commandEnvelope.Command == nil || strings.TrimSpace(commandEnvelope.Command.ID) == "" {
				return fmt.Errorf("WebSocket 命令缺少有效 ID")
			}
			cmd := *commandEnvelope.Command
			var commandConfig string
			commandStatus, message, commandConfig, journalErr := executeAgentCommandWithJournal(cmd, func() (string, string, error) {
				lifecycleState, lifecycleErr := readAgentRuntimeLifecycleState()
				if lifecycleErr != nil {
					return "", "", fmt.Errorf("无法验证 Agent 生命周期状态，拒绝执行命令: %w", lifecycleErr)
				}
				if err := validateAgentCommandAllowedInLifecycle(lifecycleState, cmd.Type); err != nil {
					return "", "", err
				}
				var commandErr error
				message := ""
				switch cmd.Type {
				case "update_mihomo":
					message, commandErr = updateMihomoKernel(cmd)
				case "host_isolation.apply":
					message, commandConfig, commandErr = applyAgentHostIsolationCommand(cmd)
				default:
					commandErr = fmt.Errorf("不支持的 Agent 命令类型: %s", cmd.Type)
				}
				return message, commandConfig, commandErr
			})
			if journalErr != nil {
				// A journal error is not an executed command result. ACKing it as
				// "failed" would make the controller delete the pending command,
				// even when intent/result persistence failed before or after the
				// side effect. Keep the command pending and reconnect so the same
				// command ID can be safely replayed from the durable journal.
				diagnostic := safeMihomoValidationDiagnostic([]byte(journalErr.Error()))
				return fmt.Errorf("Agent 命令执行记录无法可靠持久化，未发送 ACK，等待主控重投: %s", diagnostic)
			}
			message = safeMihomoValidationDiagnostic([]byte(message))
			if len(message) > 2048 {
				message = message[:2048]
			}
			ackPayload := map[string]any{
				"type": "command.ack", "id": cmd.ID,
				"command_status": commandStatus, "message": message,
			}
			if commandConfig != "" { ackPayload["config"] = commandConfig }
			if err := writeAgentWSJSON(conn, ackPayload); err != nil {
				return fmt.Errorf("命令已执行但 ACK 发送失败（服务端将按命令 ID 幂等重投）: %w", err)
			}
			var ack struct {
				Type    string `json:"type"`
				ID      string `json:"id"`
				OK      bool   `json:"ok"`
				Message string `json:"message"`
			}
			if err := readAgentWSJSON(conn, &ack, 30*time.Second); err != nil {
				return fmt.Errorf("读取命令 ACK 确认失败：%w", err)
			}
			if ack.Type != "command.acknowledged" || ack.ID != cmd.ID || !ack.OK {
				return fmt.Errorf("服务器命令 ACK 确认无效: %s", ack.Message)
			}
			if commandStatus != "success" {
				fmt.Printf("Agent 命令 %s 执行失败: %s\n", cmd.ID, message)
			}
		default:
			return fmt.Errorf("未知的 WebSocket 命令响应类型: %s", commandEnvelope.Type)
		}

		// Authorization revocation is polled on this same authenticated,
		// persistent control channel. A Locked data plane must not disable it.
		if err := processAgentAuthorizationRevocationV2(conn, &cfg, bindingGeneration); err != nil {
			return recordAgentConfigSyncFailure(fmt.Errorf("处理授权撤权事件失败: %w", err))
		}

		// A config.available hint bypasses the normal heartbeat interval. The
		// durable snapshot remains authoritative; the next cycle still requests it.
		select {
		case <-readMux.configAvailable:
		case <-time.After(heartbeatInterval):
		}
	}
}

// Serialize the complete registration exchange and credential commit. Concurrent
// bind requests must not interleave controller registrations and local token writes.
var agentBindMu sync.Mutex


// agentWSReadMux enforces one reader per authenticated control socket. Responses
// stay ordered in a bounded queue while config.available is coalesced separately.
type agentWSInboundFrame struct {
	messageType int
	payload []byte
	err error
}

type agentWSReadMux struct {
	responses chan agentWSInboundFrame
	configAvailable chan struct{}
	stop chan struct{}
	done chan struct{}
	stopOnce sync.Once
}

var agentWSReadMuxes sync.Map

func startAgentWSReadMux(conn *websocket.Conn) *agentWSReadMux {
	mux := &agentWSReadMux{
		responses: make(chan agentWSInboundFrame, 16),
		configAvailable: make(chan struct{}, 1),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	agentWSReadMuxes.Store(conn, mux)
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
	})
	go mux.readLoop(conn)
	return mux
}

func (m *agentWSReadMux) readLoop(conn *websocket.Conn) {
	defer close(m.done)
	defer close(m.responses)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			select {
			case m.responses <- agentWSInboundFrame{err: err}:
			case <-m.stop:
			}
			return
		}
		if messageType == websocket.TextMessage {
			// Reject ambiguous JSON on every text frame before routing by type.
			// Otherwise a duplicate discriminator could disguise a config hint as
			// a synchronous response consumed by a less-strict legacy reader.
			if err := rejectDuplicateJSONKeys(payload); err != nil {
				select {
				case m.responses <- agentWSInboundFrame{err: fmt.Errorf("Master WebSocket frame contains duplicate or invalid JSON members: %w", err)}:
				case <-m.stop:
				}
				return
			}
			// Inspect only the discriminator first. Once this is a config.available
			// frame, apply the same unknown-field, size, and single-JSON-value checks
			// as every other strict control-plane response.
			var discriminator struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(payload, &discriminator) == nil && discriminator.Type == "config.available" {
				var hint struct {
					Type string `json:"type"`
					RequestID string `json:"request_id"`
					Generation uint64 `json:"config_generation"`
					SHA256 string `json:"sha256"`
				}
				if err := decodeAgentWSJSONStrict(payload, &hint); err != nil {
					select {
					case m.responses <- agentWSInboundFrame{err: fmt.Errorf("Master config.available hint is not strict JSON: %w", err)}:
					case <-m.stop:
					}
					return
				}
				digest, digestErr := hex.DecodeString(strings.TrimSpace(hint.SHA256))
				if hint.Generation == 0 || strings.TrimSpace(hint.RequestID) == "" || len(digest) != 32 || digestErr != nil {
					select {
					case m.responses <- agentWSInboundFrame{err: fmt.Errorf("Master config.available hint has invalid generation, request ID, or SHA-256")}:
					case <-m.stop:
					}
					return
				}
				select {
				case m.configAvailable <- struct{}{}:
				default: // Coalesce duplicate hints; PostgreSQL remains authoritative.
				}
				continue
			}
		}
		select {
		case m.responses <- agentWSInboundFrame{messageType: messageType, payload: payload}:
		case <-m.stop:
			return
		default:
			select {
			case m.responses <- agentWSInboundFrame{err: fmt.Errorf("Agent WebSocket response queue is full")}:
			case <-m.stop:
			}
			return
		}
	}
}

func (m *agentWSReadMux) read(timeout time.Duration) (int, []byte, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case frame, ok := <-m.responses:
		if !ok {
			return 0, nil, fmt.Errorf("Agent WebSocket reader stopped")
		}
		if frame.err != nil {
			return 0, nil, frame.err
		}
		return frame.messageType, frame.payload, nil
	case <-timer.C:
		return 0, nil, fmt.Errorf("Agent WebSocket response timed out after %s", timeout)
	case <-m.stop:
		return 0, nil, fmt.Errorf("Agent WebSocket reader stopped")
	}
}

func stopAgentWSReadMux(conn *websocket.Conn, mux *agentWSReadMux) {
	if mux == nil { return }
	agentWSReadMuxes.Delete(conn)
	mux.stopOnce.Do(func() { close(mux.stop) })
	_ = conn.Close() // Interrupt ReadMessage before joining the sole reader.
	<-mux.done
}

// Strict WebSocket frame helpers preserve the existing protocol validation.
func writeAgentWSJSON(conn *websocket.Conn, value any) error {
	unlock := lockAgentWSWrite(conn)
	defer unlock()
	if err := conn.SetWriteDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	return conn.WriteJSON(value)
}

func readAgentWSJSON(conn *websocket.Conn, target any, timeout time.Duration) error {
	if value, ok := agentWSReadMuxes.Load(conn); ok {
		messageType, payload, err := value.(*agentWSReadMux).read(timeout)
		if err != nil { return err }
		if messageType != websocket.TextMessage && messageType != websocket.BinaryMessage {
			return fmt.Errorf("unsupported Agent WebSocket response frame type %d", messageType)
		}
		return json.Unmarshal(payload, target)
	}
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil { return err }
	return conn.ReadJSON(target)
}

func decodeAgentWSJSONStrict(data []byte, target any) error {
	if len(data) == 0 || len(data) > 3<<20 {
		return fmt.Errorf("WebSocket JSON message is empty or exceeds 3 MiB")
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return fmt.Errorf("WebSocket JSON message contains duplicate or invalid members: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode strict WebSocket JSON message: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("WebSocket JSON message contains multiple values")
		}
		return fmt.Errorf("WebSocket JSON message contains trailing data: %w", err)
	}
	return nil
}

func readAgentWSJSONStrict(conn *websocket.Conn, target any, timeout time.Duration) error {
	if value, ok := agentWSReadMuxes.Load(conn); ok {
		messageType, data, err := value.(*agentWSReadMux).read(timeout)
		if err != nil { return err }
		if messageType != websocket.TextMessage {
			return fmt.Errorf("WebSocket instruction must use a text frame")
		}
		return decodeAgentWSJSONStrict(data, target)
	}
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil { return err }
	messageType, data, err := conn.ReadMessage()
	if err != nil { return err }
	if messageType != websocket.TextMessage { return fmt.Errorf("WebSocket instruction must use a text frame") }
	return decodeAgentWSJSONStrict(data, target)
}

