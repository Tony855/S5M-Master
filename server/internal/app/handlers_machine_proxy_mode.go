package app

import (
	http "net/http"
	"strings"
)

func (a *App) handleListMachineProxyModes(w http.ResponseWriter, r *http.Request) {
	modes, err := a.store.ListMachineProxyModesContext(r.Context())
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取机器代理模式列表失败"); return }
	writeJSON(w, http.StatusOK, modes)
}

func (a *App) handleGetMachineProxyMode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" { writeErr(w, http.StatusBadRequest, "机器码无效"); return }
	mode, err := a.store.GetMachineProxyModeContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取机器代理模式失败"); return }
	writeJSON(w, http.StatusOK, map[string]string{"machine_code": code, "routing_mode": mode})
}

func (a *App) handleSetMachineProxyMode(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" { writeErr(w, http.StatusBadRequest, "机器码无效"); return }
	var in struct { RoutingMode string `json:"routing_mode"` }
	if err := decode(r, &in); err != nil { writeErr(w, http.StatusBadRequest, "参数错误"); return }
	switch strings.ToLower(strings.TrimSpace(in.RoutingMode)) {
	case "global", "split", "rule", "return", "game":
	default:
		writeErr(w, http.StatusBadRequest, "代理模式必须是 global、split、rule、return 或 game")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.RoutingMode))
	currentMode, err := a.store.GetMachineProxyModeContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取机器代理模式失败: "+err.Error()); return }
	if currentMode == mode {
		writeJSON(w, http.StatusOK, map[string]string{"machine_code": code, "routing_mode": mode, "message": "机器代理模式未变化，无需复核 Agent 策略"})
		return
	}
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "模式变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.SetMachineProxyModeContext(r.Context(), code, mode); err != nil { writeErr(w, http.StatusBadRequest, err.Error()); return }
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "机器模式已保存，但策略复核标记失败: "+err.Error()); return }
	writeJSON(w, http.StatusOK, map[string]string{"machine_code": code, "routing_mode": strings.ToLower(strings.TrimSpace(in.RoutingMode)), "message": "机器代理模式已保存；受影响策略需要管理员复核"})
}
