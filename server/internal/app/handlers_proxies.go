package app

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	proxyimport "s5m-server/internal/proxy"
)







func (a *App) handleListProxies(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListProxiesWithAgentBindingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取代理列表及 Agent 授权失败")
		return
	}
	// Keep the collection response contract stable: an empty proxy inventory
	// is JSON [] rather than null, so browser clients can always treat data as
	// an array without special-casing an empty database.
	if list == nil {
		list = make([]Proxy, 0)
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *App) validateProxy(p *Proxy) string { return proxyimport.Validate(p) }


func (a *App) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in struct {
		Proxy
		AgentMachineCodes []string `json:"agent_machine_codes"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "参数错误")
		return
	}
	p := in.Proxy
	codes := in.AgentMachineCodes
	if codes == nil && strings.TrimSpace(p.MachineCode) != "" && p.MachineCode != "__GLOBAL__" {
		codes = []string{strings.TrimSpace(p.MachineCode)}
	}
	if p.MachineCode == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "已取消全局代理授权，请明确选择一个或多个 Agent")
		return
	}
	codes, err := normalizeProxyAgentCodes(codes)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
		return
	}
	p.MachineCode = ""
	if msg := a.validateProxy(&p); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if p.Extra == nil {
		p.Extra = map[string]any{}
	}
	if err := a.store.ValidateProxyAgentCodesContext(r.Context(), codes); err != nil {
		writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
		return
	}
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.CreateProxyWithAgentBindingsContext(r.Context(), &p, codes); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	p.MachineCodes = append([]string(nil), codes...)
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "代理已保存，但策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (a *App) handleUpdateProxy(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	rawID := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "代理 ID 无效")
		return
	}
	var in struct {
		Proxy
		AgentMachineCodes *[]string `json:"agent_machine_codes"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "参数错误")
		return
	}
	p := in.Proxy
	codes := in.AgentMachineCodes
	if codes == nil && strings.TrimSpace(p.MachineCode) != "" && p.MachineCode != "__GLOBAL__" {
		legacy := []string{strings.TrimSpace(p.MachineCode)}
		codes = &legacy
	}
	if p.MachineCode == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "已取消全局代理授权，请明确选择一个或多个 Agent")
		return
	}
	if codes != nil {
		normalized, normalizeErr := normalizeProxyAgentCodes(*codes)
		if normalizeErr != nil {
			writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+normalizeErr.Error())
			return
		}
		codes = &normalized
	}
	p.MachineCode = ""
	p.ID = id
	if msg := a.validateProxy(&p); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if err := a.store.ValidateExistingProxyIDsContext(r.Context(), []int64{id}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err.Error())
		} else {
			writeErr(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if p.Extra == nil {
		p.Extra = map[string]any{}
	}
	if codes != nil {
		if err := a.store.ValidateProxyAgentCodesContext(r.Context(), *codes); err != nil {
			writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
			return
		}
	}
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.UpdateProxyWithOptionalAgentBindingsContext(r.Context(), &p, codes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "代理不存在")
		} else {
			writeErr(w, http.StatusConflict, "更新代理失败: "+err.Error())
		}
		return
	}
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "代理已更新，但策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, 200, p)
}





func (a *App) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	rawID := strings.TrimSpace(r.PathValue("id"))
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "代理 ID 无效")
		return
	}
	if err := a.store.ValidateExistingProxyIDsContext(r.Context(), []int64{id}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.DeleteProxyContext(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "代理不存在")
		} else {
			writeErr(w, http.StatusInternalServerError, "删除代理失败: "+err.Error())
		}
		return
	}
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "代理已删除，但策略复核标记失败: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "已删除"})
}




