package app

import (
	sql "database/sql"
	"errors"
	http "net/http"
	"strings"
)

func (a *App) handleBulkDeleteProxies(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in struct { IDs []int64 `json:"ids"` }
	if err := decode(r, &in); err != nil { writeErr(w, http.StatusBadRequest, "参数错误"); return }
	if err := a.store.ValidateExistingProxyIDsContext(r.Context(), in.IDs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.DeleteProxiesContext(r.Context(), in.IDs); err != nil { writeErr(w, http.StatusBadRequest, "批量删除失败: "+err.Error()); return }
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理已批量删除，但策略复核标记失败: "+err.Error()); return }
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(in.IDs), "message": "批量删除成功"})
}

func (a *App) handleBulkBindProxies(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in struct {
		IDs []int64 `json:"ids"`
		MachineCode string `json:"machine_code"`
		AgentMachineCodes *[]string `json:"agent_machine_codes"`
	}
	if err := decode(r, &in); err != nil { writeErr(w, http.StatusBadRequest, "参数错误"); return }
	if len(in.IDs) == 0 || len(in.IDs) > 500 { writeErr(w, http.StatusBadRequest, "请选择 1-500 个代理"); return }
	codes := in.AgentMachineCodes
	if codes == nil {
		legacy := strings.TrimSpace(in.MachineCode)
		if legacy == "" || legacy == "__GLOBAL__" {
			writeErr(w, http.StatusBadRequest, "必须提供 agent_machine_codes 授权列表")
			return
		}
		values := []string{legacy}
		codes = &values
	}
	if err := a.store.ValidateProxyAgentCodesContext(r.Context(), *codes); err != nil {
		writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
		return
	}
	if err := a.store.ValidateExistingProxyIDsContext(r.Context(), in.IDs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	same, err := a.store.ProxyAgentBindingsMatchContext(r.Context(), in.IDs, *codes)
	if err != nil { writeErr(w, http.StatusInternalServerError, "检查代理授权变更失败: "+err.Error()); return }
	if same {
		writeJSON(w, http.StatusOK, map[string]any{"updated": 0, "agent_machine_codes": *codes, "message": "代理授权关系未变化，无需复核 Agent 策略"})
		return
	}
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.ReplaceProxyAgentBindingsBatchContext(r.Context(), in.IDs, *codes); err != nil { writeErr(w, http.StatusBadRequest, "批量更新代理授权失败: "+err.Error()); return }
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理授权已更新，但策略复核标记失败: "+err.Error()); return }
	writeJSON(w, http.StatusOK, map[string]any{"updated": len(in.IDs), "agent_machine_codes": *codes, "message": "批量更新代理授权成功"})
}
