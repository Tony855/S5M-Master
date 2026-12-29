package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func (a *App) handleAgentCommand(w http.ResponseWriter, r *http.Request) {
	code, err := a.agentMachineFromRequest(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}

	// Serialize this node's command read with revocation, while allowing other
	// Agents to proceed during credential and settings lookups.
	unlockNode, lockErr := a.lockAgentWSCommandContext(r.Context(), code)
	if lockErr != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusRequestTimeout, "等待 Agent 命令锁超时")
		return
	}
	defer unlockNode()
	currentCode, authErr := a.agentMachineFromRequest(r)
	if authErr != nil || currentCode != code {
		writeErr(w, http.StatusUnauthorized, "Agent 授权已失效")
		return
	}
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取 Agent 命令失败")
		return
	}
	if raw := settings["agent_command_"+code]; raw != "" {
		var command map[string]string
		if err := json.Unmarshal([]byte(raw), &command); err != nil {
			writeErr(w, http.StatusInternalServerError, "待执行命令数据损坏")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"command": command})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"command": nil})
}

func (a *App) handleAgentCommandAck(w http.ResponseWriter, r *http.Request) {
	code, err := a.agentMachineFromRequest(r)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	var in struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := decodeLimited(r, 8<<10, "8 KiB", &in); err != nil {
		writeErr(w, decodeErrorStatus(err), "命令结果 JSON 无效")
		return
	}
	if strings.TrimSpace(in.ID) == "" || (in.Status != "success" && in.Status != "failed") || len(in.Message) > 2048 {
		writeErr(w, http.StatusBadRequest, "命令 ID、状态或结果消息无效")
		return
	}
	// Keep the legacy HTTP ACK path consistent with WebSocket ACK handling:
	// Agent diagnostics are untrusted and must not persist credentials or
	// machine-local filesystem paths in command history or browser events.
	in.Message = sanitizeAgentWebSocketText(in.Message)

	// Serialize ACK persistence with revocation using the per-node lock. Recheck
	// the credential after decoding the body, but keep PostgreSQL I/O outside the
	// process-wide session mutex.
	unlockNode, lockErr := a.lockAgentWSCommandContext(r.Context(), code)
	if lockErr != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusRequestTimeout, "等待 Agent 命令锁超时")
		return
	}
	defer unlockNode()
	currentCode, authErr := a.agentMachineFromRequest(r)
	if authErr != nil || currentCode != code {
		writeErr(w, http.StatusUnauthorized, "Agent 授权已失效")
		return
	}
	duplicate, matched, err := a.store.AckAgentCommandContext(r.Context(), code, in.ID, in.Status, in.Message, time.Now().Unix())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "原子保存命令结果失败")
		return
	}
	if !matched {
		writeErr(w, http.StatusConflict, "命令已被替换或不存在")
		return
	}
	if duplicate {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "duplicate": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
