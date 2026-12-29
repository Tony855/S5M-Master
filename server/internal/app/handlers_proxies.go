package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	proxyimport "s5m-server/internal/proxy"
)

func (a *App) handleListMachineProxyModes(w http.ResponseWriter, r *http.Request) {
	modes, err := a.store.ListMachineProxyModes()
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取机器代理模式列表失败"); return }
	writeJSON(w, http.StatusOK, modes)
}

func (a *App) handleGetMachineProxyMode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" { writeErr(w, http.StatusBadRequest, "机器码无效"); return }
	mode, err := a.store.GetMachineProxyMode(code)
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
	currentMode, err := a.store.GetMachineProxyMode(code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取机器代理模式失败: "+err.Error()); return }
	if currentMode == mode {
		writeJSON(w, http.StatusOK, map[string]string{"machine_code": code, "routing_mode": mode, "message": "机器代理模式未变化，无需复核 Agent 策略"})
		return
	}
	if err := a.markAuthorizedNodeConfigsPending(); err != nil { writeErr(w, http.StatusInternalServerError, "模式变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.SetMachineProxyMode(code, mode); err != nil { writeErr(w, http.StatusBadRequest, err.Error()); return }
	if err := a.syncAuthorizedNodeConfigs(); err != nil { writeErr(w, http.StatusInternalServerError, "机器模式已保存，但策略复核标记失败: "+err.Error()); return }
	writeJSON(w, http.StatusOK, map[string]string{"machine_code": code, "routing_mode": strings.ToLower(strings.TrimSpace(in.RoutingMode)), "message": "机器代理模式已保存；受影响策略需要管理员复核"})
}

func (a *App) handleListProxies(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.ListProxiesWithAgentBindingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取代理列表及 Agent 授权失败")
		return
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
	if err := a.store.ValidateProxyAgentCodes(codes); err != nil {
		writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
		return
	}
	if err := a.markAuthorizedNodeConfigsPending(); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.CreateProxyWithAgentBindingsContext(r.Context(), &p, codes); err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	p.MachineCodes = append([]string(nil), codes...)
	if err := a.syncAuthorizedNodeConfigs(); err != nil {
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
	if err := a.validateExistingProxyIDs([]int64{id}); err != nil {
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
		if err := a.store.ValidateProxyAgentCodes(*codes); err != nil {
			writeErr(w, http.StatusBadRequest, "Agent 授权列表无效: "+err.Error())
			return
		}
	}
	if err := a.markAuthorizedNodeConfigsPending(); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.UpdateProxyWithOptionalAgentBindingsContext(r.Context(), &p, codes); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "代理不存在")
		} else {
			writeErr(w, http.StatusConflict, "更新代理失败: "+err.Error())
		}
		return
	}
	if err := a.syncAuthorizedNodeConfigs(); err != nil {
		writeErr(w, http.StatusInternalServerError, "代理已更新，但策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, 200, p)
}

func (a *App) validateExistingProxyIDs(ids []int64) error {
	return a.validateExistingProxyIDsContext(context.Background(), ids)
}

func (a *App) validateExistingProxyIDsContext(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > 500 {
		return fmt.Errorf("请选择 1-500 个代理")
	}
	seen := make(map[int64]struct{}, len(ids))
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		if id <= 0 {
			return fmt.Errorf("代理 ID 无效")
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("代理 ID %d 重复", id)
		}
		seen[id] = struct{}{}
		placeholders[i] = "?"
		args[i] = id
	}
	query := "SELECT id FROM proxies WHERE id IN (" + strings.Join(placeholders, ",") + ")"
	rows, err := a.store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("批量校验代理 ID 失败: %w", err)
	}
	defer rows.Close()
	found := make(map[int64]struct{}, len(ids))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("读取代理 ID 校验结果失败: %w", err)
		}
		found[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("遍历代理 ID 校验结果失败: %w", err)
	}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			return fmt.Errorf("代理 ID %d 不存在: %w", id, sql.ErrNoRows)
		}
	}
	return nil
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
	if err := a.validateExistingProxyIDsContext(r.Context(), []int64{id}); err != nil {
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

func (a *App) handleBulkDeleteProxies(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in struct { IDs []int64 `json:"ids"` }
	if err := decode(r, &in); err != nil { writeErr(w, http.StatusBadRequest, "参数错误"); return }
	if err := a.validateExistingProxyIDs(in.IDs); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, err.Error())
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	if err := a.markAuthorizedNodeConfigsPending(); err != nil { writeErr(w, http.StatusInternalServerError, "代理变更前无法建立 Agent 策略复核门禁: "+err.Error()); return }
	if err := a.store.DeleteProxies(in.IDs); err != nil { writeErr(w, http.StatusBadRequest, "批量删除失败: "+err.Error()); return }
	if err := a.syncAuthorizedNodeConfigs(); err != nil { writeErr(w, http.StatusInternalServerError, "代理已批量删除，但策略复核标记失败: "+err.Error()); return }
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
	if err := a.validateExistingProxyIDsContext(r.Context(), in.IDs); err != nil {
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
