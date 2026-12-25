package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"s5m-server/internal/hostisolation"
)

const hostIsolationSettingPrefix = "agent_host_isolation_"

var hostIsolationMachineCodePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type hostIsolationUpdateRequest struct {
	ExpectedGeneration uint64 `json:"expected_generation"`
	Enabled            *bool  `json:"enabled"`
	Policy             hostisolation.Policy `json:"policy"`
}

func hostIsolationSettingKey(machineCode string) string {
	return hostIsolationSettingPrefix + machineCode
}

func (a *App) handleGetAgentHostIsolation(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if !hostIsolationMachineCodePattern.MatchString(code) {
		writeErr(w, http.StatusBadRequest, "Agent machine_code 无效")
		return
	}
	machineToken, globalToken, err := a.store.AgentMachineCredential(code)
	if err != nil || machineToken == "" || machineToken == globalToken {
		writeErr(w, http.StatusNotFound, "Agent 不存在或未授权")
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取主机访问白名单失败")
		return
	}
	raw := settings[hostIsolationSettingKey(code)]
	if raw == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"machine_code": code, "version": 1, "enabled": false,
			"generation": uint64(0), "sha256": "",
			"policy": hostisolation.Policy{Version: 1, TrustedSources: hostisolation.TrustedSources{IPv4: []string{}, IPv6: []string{}}},
			"sync_status": "not_configured", "applied_generation": uint64(0),
		})
		return
	}
	var state hostisolation.ManagementState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		writeErr(w, http.StatusInternalServerError, "已保存的主机访问白名单数据损坏")
		return
	}
	state, err = hostisolation.ValidateManagementState(state)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "已保存的主机访问白名单校验失败")
		return
	}
	syncStatus := "pending"
	appliedGeneration := uint64(0)
	appliedSHA256 := ""
	pendingCurrent := false
	if pendingRaw := settings["agent_command_"+code]; pendingRaw != "" {
		var pending struct {
			Type string `json:"type"`
			Generation uint64 `json:"generation"`
			SHA256 string `json:"sha256"`
		}
		if json.Unmarshal([]byte(pendingRaw), &pending) == nil && pending.Type == "host_isolation.apply" &&
			pending.Generation == state.Generation && pending.SHA256 == state.SHA256 {
			pendingCurrent = true
		}
	}
	if !pendingCurrent {
		if resultRaw := settings["agent_command_result_"+code]; resultRaw != "" {
		var result struct {
			Type string `json:"type"`
			Status string `json:"status"`
			Generation uint64 `json:"generation"`
			SHA256 string `json:"sha256"`
			Config string `json:"config"`
		}
		if json.Unmarshal([]byte(resultRaw), &result) == nil && result.Type == "host_isolation.apply" && result.Generation == state.Generation && result.SHA256 == state.SHA256 {
			var evidence struct {
				Generation uint64 `json:"generation"`
				SHA256 string `json:"sha256"`
				Verified bool `json:"verified"`
			}
			if json.Unmarshal([]byte(result.Config), &evidence) == nil && evidence.Verified {
				appliedGeneration, appliedSHA256 = evidence.Generation, evidence.SHA256
			}
			if result.Status == "failed" {
				syncStatus = "failed"
			} else if appliedGeneration == state.Generation && appliedSHA256 == state.SHA256 {
				syncStatus = "applied"
			}
		}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"machine_code": code, "version": state.Version, "enabled": state.Enabled,
		"generation": state.Generation, "sha256": state.SHA256, "policy": state.Policy,
		"sync_status": syncStatus, "applied_generation": appliedGeneration,
		"applied_sha256": appliedSHA256,
	})
}

func (a *App) handleSaveAgentHostIsolation(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if !hostIsolationMachineCodePattern.MatchString(code) {
		writeErr(w, http.StatusBadRequest, "Agent machine_code 无效")
		return
	}
	var in hostIsolationUpdateRequest
	if err := decodeLimited(r, 64<<10, "64 KiB", &in); err != nil {
		writeErr(w, decodeErrorStatus(err), "参数错误")
		return
	}
	if in.Enabled == nil {
		writeErr(w, http.StatusBadRequest, "必须明确指定 enabled=true 或 enabled=false")
		return
	}
	enabled := *in.Enabled
	policy, err := hostisolation.NormalizePolicy(in.Policy)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if enabled && len(policy.TrustedSources.IPv4) == 0 && len(policy.TrustedSources.IPv6) == 0 {
		writeErr(w, http.StatusBadRequest, "白名单为空时不能启用主机网络隔离；请至少添加一个 IPv4 或 IPv6 地址/CIDR")
		return
	}
	a.hostIsolationMu.Lock()
	defer a.hostIsolationMu.Unlock()

	machineToken, globalToken, err := a.store.AgentMachineCredential(code)
	if err != nil || machineToken == "" || machineToken == globalToken {
		writeErr(w, http.StatusNotFound, "Agent 不存在或未授权")
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取当前白名单失败")
		return
	}
	var runtimeStatus map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &runtimeStatus); err != nil ||
		runtimeStatus["runtime_platform"] != "linux_container" {
		writeErr(w, http.StatusConflict, "该 Agent 尚未报告受支持的 Linux Docker 运行环境；RouterOS 和未知平台不支持主机隔离")
		return
	}
	lastSeen, _ := strconv.ParseInt(settings["agent_lastseen_"+code], 10, 64)
	if lastSeen <= 0 || time.Since(time.Unix(lastSeen, 0)) > 90*time.Second || lastSeen > time.Now().Add(30*time.Second).Unix() {
		writeErr(w, http.StatusConflict, "Agent 运行环境报告已过期或离线；请等待新心跳后重试")
		return
	}
	key := hostIsolationSettingKey(code)
	var previous hostisolation.ManagementState
	if raw := settings[key]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &previous); err != nil {
			writeErr(w, http.StatusInternalServerError, "当前白名单数据损坏，拒绝覆盖")
			return
		}
		previous, err = hostisolation.ValidateManagementState(previous)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "当前白名单校验失败，拒绝覆盖")
			return
		}
	}
	if previous.Generation != in.ExpectedGeneration {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "白名单已被其他管理员修改，请刷新后重试",
			"current_generation": previous.Generation,
		})
		return
	}
	if !enabled && !previous.Enabled {
		writeErr(w, http.StatusConflict, "该 Agent 当前没有已启用的主机隔离策略")
		return
	}
	next := hostisolation.ManagementState{
		Version: 1, Enabled: enabled, Generation: previous.Generation + 1, Policy: policy,
	}
	next, err = hostisolation.ValidateManagementState(next)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	raw, err := json.Marshal(next)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "序列化白名单失败")
		return
	}
	commandID, err := newAgentCommandID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 Agent 白名单命令 ID 失败")
		return
	}
	commandPayload, err := json.Marshal(map[string]any{
		"id": commandID, "type": "host_isolation.apply", "generation": next.Generation,
		"sha256": next.SHA256, "enabled": next.Enabled, "policy": next.Policy,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 Agent 白名单命令失败")
		return
	}
	user := currentUser(r)
	actor := "unknown"
	if user != nil { actor = user.Username }
	if err := a.store.SaveAgentHostIsolationDesiredStateContext(r.Context(), code, key, string(raw), string(commandPayload), actor, int64(next.Generation), next.SHA256); err != nil {
		if errors.Is(err, ErrAgentCommandPending) {
			writeErr(w, http.StatusConflict, "该 Agent 已有待执行命令，请等待完成后再修改白名单")
			return
		}
		writeErr(w, http.StatusInternalServerError, "原子保存白名单、命令和审计记录失败")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"machine_code": code, "version": next.Version, "enabled": next.Enabled,
		"generation": next.Generation, "sha256": next.SHA256, "policy": next.Policy,
		"sync_status": "pending", "applied_generation": uint64(0), "command_id": commandID,
		"message": "命令已排队；等待 Agent 宿主机执行器验证实际防火墙状态",
	})
}


func (a *App) handleGetAgentHostIsolationAudit(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if !hostIsolationMachineCodePattern.MatchString(code) {
		writeErr(w, http.StatusBadRequest, "Agent machine_code 无效")
		return
	}
	machineToken, globalToken, err := a.store.AgentMachineCredential(code)
	if err != nil || machineToken == "" || machineToken == globalToken {
		writeErr(w, http.StatusNotFound, "Agent 不存在或未授权")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > 100 {
			writeErr(w, http.StatusBadRequest, "limit 必须为 1 到 100")
			return
		}
		limit = parsed
	}
	entries, err := a.store.ListAgentHostIsolationAudit(code, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取主机隔离审计记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"machine_code": code, "items": entries})
}

func (a *App) handleRetryAgentHostIsolation(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if !hostIsolationMachineCodePattern.MatchString(code) {
		writeErr(w, http.StatusBadRequest, "Agent machine_code 无效")
		return
	}
	a.hostIsolationMu.Lock()
	defer a.hostIsolationMu.Unlock()
	machineToken, globalToken, err := a.store.AgentMachineCredential(code)
	if err != nil || machineToken == "" || machineToken == globalToken {
		writeErr(w, http.StatusNotFound, "Agent 不存在或未授权")
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取主机隔离状态失败")
		return
	}
	var state hostisolation.ManagementState
	if err := json.Unmarshal([]byte(settings[hostIsolationSettingKey(code)]), &state); err != nil {
		writeErr(w, http.StatusConflict, "Agent 尚未配置有效的主机隔离策略")
		return
	}
	state, err = hostisolation.ValidateManagementState(state)
	if err != nil {
		writeErr(w, http.StatusConflict, "当前主机隔离策略无效，不能重试")
		return
	}
	var previousResult struct { Type string `json:"type"`; Status string `json:"status"` }
	if err := json.Unmarshal([]byte(settings["agent_command_result_"+code]), &previousResult); err != nil ||
		previousResult.Type != "host_isolation.apply" || previousResult.Status != "failed" {
		writeErr(w, http.StatusConflict, "只有最近一次主机隔离应用明确失败时才能重试")
		return
	}
	commandID, err := newAgentCommandID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成重试命令 ID 失败")
		return
	}
	commandPayload, err := json.Marshal(map[string]any{
		"id": commandID, "type": "host_isolation.apply", "generation": state.Generation,
		"sha256": state.SHA256, "enabled": state.Enabled, "policy": state.Policy,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成重试命令失败")
		return
	}
	user := currentUser(r)
	actor := "unknown"
	if user != nil { actor = user.Username }
	if err := a.store.QueueAgentHostIsolationRetryContext(r.Context(), code, string(commandPayload), actor, int64(state.Generation), state.SHA256, settings[hostIsolationSettingKey(code)]); err != nil {
		if errors.Is(err, ErrAgentCommandPending) {
			writeErr(w, http.StatusConflict, "该 Agent 已有待执行命令")
			return
		}
		writeErr(w, http.StatusInternalServerError, "保存重试命令和审计记录失败")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"machine_code": code, "generation": state.Generation, "sha256": state.SHA256,
		"command_id": commandID, "sync_status": "pending",
		"message": "重试命令已排队，等待 Agent 返回宿主机验证结果",
	})
}
