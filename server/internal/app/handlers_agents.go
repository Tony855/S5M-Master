package app

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var agentTokenGenerateMu contextMutex

func (a *App) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if code == "" {
		writeErr(w, 400, "机器码和密钥不能为空")
		return
	}
	// Serialize revocation with token allocation as well as command delivery/ACK.
	// Without the shared token lock, a concurrent generator could insert a new
	// credential after this delete commits, effectively resurrecting the binding.
	// The per-node command lock closes the gap between a WebSocket authorization
	// check and its subsequent DB read/write: revocation must not race a command
	// frame onto an already-revoked Agent connection.
	unlockToken, ok := lockRequestContext(w, r, &agentTokenGenerateMu, "等待 Agent Token 锁超时")
	if !ok { return }
	defer unlockToken()
	unlockCommand, lockErr := a.lockAgentWSCommandContext(r.Context(), code)
	if lockErr != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusRequestTimeout, "等待 Agent 命令锁超时")
		return
	}
	defer unlockCommand()
	// Drain any in-flight telemetry snapshot before committing revocation. The
	// same fence is used by the telemetry worker and heartbeat status writer.
	unlockTelemetry, telemetryLockErr := a.lockAgentTelemetryPersistenceContext(r.Context(), code)
	if telemetryLockErr != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusRequestTimeout, "等待 Agent 遥测持久化锁超时")
		return
	}
	defer unlockTelemetry()
	// The per-node lock fences concurrent heartbeats, commands, ACKs and
	// reconnects. Keep the global session mutex free while PostgreSQL revokes the
	// credential and removes its associated records.
	if err := a.store.DeleteAgentBindingContext(r.Context(), code); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "Agent 绑定不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "删除失败")
		return
	}
	a.agentWSMu.Lock()
	// Removing the active session pointer is the revocation fence: every
	// in-flight frame must still own the current session before mutating state.
	delete(a.agentHeartbeatAt, code)
	// Telemetry timestamps are per-Agent caches too; unlike the generation
	// counter, they have no ABA/revocation role and must be reclaimed on delete.
	delete(a.agentTelemetryPersistAt, code)
	delete(a.agentTelemetryLogAt, code)
	// Detach the live socket under the session mutex, then close it after
	// releasing the global lock: WebSocket close writes can block on network I/O.
	var revokedSession *agentWSConnection
	if session := a.agentWSConnections[code]; session != nil {
		delete(a.agentWSConnections, code)
		revokedSession = session
	}
	revokedPending := make([]*agentWSConnection, 0)
	for session := range a.agentWSPending {
		if session != nil && session.machineCode == code {
			delete(a.agentWSPending, session)
			revokedPending = append(revokedPending, session)
		}
	}
	// Sequence state belongs to the binding, not only to a live socket.
	// Always clear it on revocation, including when the Agent is offline.
	delete(a.agentTelemetrySeq, code)
	a.agentWSMu.Unlock()
	if revokedSession != nil {
		if revokedSession.cancel != nil { revokedSession.cancel() }
		if revokedSession.conn != nil { closeAgentWebSocket(revokedSession.conn, "Agent authorization revoked") }
	}
	for _, session := range revokedPending {
		if session.cancel != nil { session.cancel() }
		if session.conn != nil { closeAgentWebSocket(session.conn, "Agent authorization revoked") }
	}

	// Publish only after revocation is committed and the Agent heartbeat lock is released.
	a.publishBrowserEvent(map[string]any{
		"type": "agent.binding.revoked", "machine_code": code, "at": time.Now().Unix(),
	})
	writeJSON(w, 200, map[string]string{"message": "已删除"})
}

func dedicatedAgentConfigCodes(settings map[string]string, codes map[string]bool) []string {
	result := make([]string, 0, len(codes))
	for code := range codes {
		token := settings["agent_machine_"+code]
		if strings.TrimSpace(token) == "" || token == settings["agent_token"] {
			continue
		}
		result = append(result, code)
	}
	return result
}

func (a *App) handleGetAgents(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetAgentSettingsContext(r.Context())
	if err != nil {
		writeErr(w, 500, "读取 Agent 设置失败: "+err.Error())
		return
	}
	registeredCodes, err := a.store.ListRegisteredAgentMachineCodesContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取 Agent 注册状态失败")
		return
	}
	type AgentInfo struct {
		Authorized            bool              `json:"authorized"`
		TokenConfigured       bool              `json:"token_configured"`
		Remark                string            `json:"remark"`
		LastSeen              int64             `json:"last_seen"`
		LastConfigRequestedAt int64             `json:"last_config_requested_at"`
		ServerTime            int64             `json:"server_time"`
		Status                map[string]any    `json:"status,omitempty"`
		CommandResult         map[string]any    `json:"command_result,omitempty"`
		PendingCommand        map[string]any    `json:"pending_command,omitempty"`
		DesiredConfigSHA256   string            `json:"desired_config_sha256,omitempty"`
	}
	result := make(map[string]AgentInfo)

	// 1. 收集所有出现过的机器码（来自 agent_machine_ 或 agent_lastseen_）
	codes := make(map[string]bool)
	for k := range settings {
		if strings.HasPrefix(k, "agent_machine_") {
			codes[strings.TrimPrefix(k, "agent_machine_")] = true
		}
		if strings.HasPrefix(k, "agent_lastseen_") {
			codes[strings.TrimPrefix(k, "agent_lastseen_")] = true
		}
	}

	// Only load and hash YAML for Agents that will actually appear in the
	// response. Historical heartbeat-only keys and empty/global-token entries
	// are excluded by the same dedicated-token rule used below.
	configCodes := dedicatedAgentConfigCodes(settings, codes)
	nodeConfigs, configErr := a.store.ListNodeConfigYAMLContext(r.Context(), configCodes)
	if configErr != nil {
		writeErr(w, http.StatusInternalServerError, "读取 Agent 节点配置失败")
		return
	}

	// 2. 仅返回具有有效专属 Token 的设备；registered/authorized 必须由
	// agent_identities.registered_at 证明，刚分配 Token 的设备只显示为待注册。
	// 不使用全局 Token 回退，也不展示只有心跳记录的未授权设备。
	for _, code := range configCodes {
		var lastSeen int64
		if tsStr := settings["agent_lastseen_"+code]; tsStr != "" {
			lastSeen, _ = strconv.ParseInt(tsStr, 10, 64)
		}

		var status map[string]any
		if raw := settings["agent_status_"+code]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &status)
		}
		var commandResult map[string]any
		if raw := settings["agent_command_result_"+code]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &commandResult)
		}
		var pendingCommand map[string]any
		if raw := settings["agent_command_"+code]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &pendingCommand)
		}
		var lastConfigRequestedAt int64
		if tsStr := settings["agent_config_requested_at_"+code]; tsStr != "" {
			lastConfigRequestedAt, _ = strconv.ParseInt(tsStr, 10, 64)
		}
		registered := registeredCodes[code]
		info := AgentInfo{
			Authorized: registered, TokenConfigured: true,
			Remark: settings["agent_remark_"+code],
			LastSeen: lastSeen, LastConfigRequestedAt: lastConfigRequestedAt, ServerTime: time.Now().Unix(), Status: status,
			CommandResult: commandResult, PendingCommand: pendingCommand,
		}
		// This hashes the exact persisted node YAML. It is distinct from status.config_sha256,
		// which reports the final per-Agent payload after runtime generation and normalization.
		if nodeYAML := nodeConfigs[code]; strings.TrimSpace(nodeYAML) != "" {
			sum := sha256.Sum256([]byte(nodeYAML))
			info.DesiredConfigSHA256 = fmt.Sprintf("%x", sum[:])
		}
		result[code] = info
	}

	writeJSON(w, 200, result)
}

func (a *App) handleUpdateAgentRemark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MachineCode string `json:"machine_code"`
		Remark string `json:"remark"`
	}
	if err := decodeLimited(r, 8<<10, "8 KiB", &in); err != nil { writeErr(w, decodeErrorStatus(err), "JSON 参数错误"); return }
	in.MachineCode = strings.TrimSpace(in.MachineCode)
	in.Remark = strings.TrimSpace(in.Remark)
	if !regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$").MatchString(in.MachineCode) { writeErr(w, http.StatusBadRequest, "机器码格式无效"); return }
	if utf8.RuneCountInString(in.Remark) > 64 || strings.ContainsAny(in.Remark, "\r\n") { writeErr(w, http.StatusBadRequest, "备注名不能超过 64 个字符或包含换行"); return }
	settings, err := a.store.GetAgentSettingsContext(r.Context())
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取 Agent 设置失败"); return }
	token := strings.TrimSpace(settings["agent_machine_"+in.MachineCode])
	if token == "" || token == strings.TrimSpace(settings["agent_token"]) { writeErr(w, http.StatusNotFound, "目标 Agent 未注册或没有专属 Token"); return }
	if err := a.store.UpdateSettingsContext(r.Context(), map[string]string{"agent_remark_"+in.MachineCode: in.Remark}); err != nil { writeErr(w, http.StatusInternalServerError, "保存设备备注名失败"); return }
	writeJSON(w, http.StatusOK, map[string]string{"message": "设备备注名已保存", "remark": in.Remark})
}

func (a *App) handleGenerateAgentToken(w http.ResponseWriter, r *http.Request) {
	// 额外检查管理员角色，不能只依赖登录认证。
	u := currentUser(r)
	if u == nil || u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "仅管理员可以生成机器 Token")
		return
	}

	var in struct {
		MachineCode string `json:"machine_code"`
	}

	// 限制请求体大小，避免异常大请求占用资源。
	if err := decodeLimited(r, 8<<10, "8 KiB", &in); err != nil {
		writeErr(w, decodeErrorStatus(err), "JSON 参数错误")
		return
	}

	in.MachineCode = strings.TrimSpace(in.MachineCode)

	// 保留旧机器码兼容性，同时禁止将任意内容拼接进 settings 键名。
	// 新节点仍应使用 11 位十六进制机器码。
	if in.MachineCode == "__GLOBAL__" || len(in.MachineCode) < 1 || len(in.MachineCode) > 64 ||
		!regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(in.MachineCode) {
		writeErr(w, http.StatusBadRequest, "机器码格式错误")
		return
	}

	unlockToken, ok := lockRequestContext(w, r, &agentTokenGenerateMu, "等待 Agent Token 锁超时")
	if !ok { return }
	defer unlockToken()

	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取机器码配置失败")
		return
	}

	globalToken := strings.TrimSpace(settings["agent_token"])
	key := "agent_machine_" + in.MachineCode

	// 不允许用生成接口覆盖已有绑定凭证。
	if existing := strings.TrimSpace(settings[key]); existing != "" {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":        "该机器码已经分配专属 Token，未进行覆盖",
			"machine_code": in.MachineCode,
		})
		return
	}

	// 防止生成结果与全局 Token 相同。
	var token string
	for attempt := 0; attempt < 3; attempt++ {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			writeErr(w, http.StatusInternalServerError, "生成随机 Token 失败")
			return
		}
		token = fmt.Sprintf("s5m-%x", buf)
		if token != globalToken {
			break
		}
		token = ""
	}
	if token == "" {
		writeErr(w, http.StatusInternalServerError, "无法生成有效的专属 Token")
		return
	}

	// 原子创建绑定，绝不覆盖已存在的 Token。
	created, err := a.store.CreateSettingIfAbsentContext(r.Context(), key, token)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存 Token 失败")
		return
	}
	if !created {
		writeJSON(w, http.StatusConflict, map[string]string{
			"error":        "该机器码已经分配专属 Token，未进行覆盖",
			"machine_code": in.MachineCode,
		})
		return
	}

	// 回读验证，避免把未成功保存的凭证返回给调用方。
	saved, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Token 已提交保存，但回读验证失败")
		return
	}
	if saved[key] != token {
		writeErr(w, http.StatusInternalServerError, "Token 保存校验失败")
		return
	}

	a.publishBrowserEvent(map[string]any{
		"type": "agent.binding.updated", "machine_code": in.MachineCode,
		"authorized": false, "registered": false, "token_configured": true, "at": time.Now().Unix(),
	})
	writeJSON(w, http.StatusOK, map[string]string{
		"message":      "生成成功",
		"machine_code": in.MachineCode,
		"token":        token,
	})
}
