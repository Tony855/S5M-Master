package app

import (
	"net/http"
	"strings"
)

type agentSourceRoutingRequest struct {
	ExpectedRevision int64                         `json:"expected_revision"`
	Assignments      []SourceCIDRAssignmentRequest `json:"assignments"`
}

func (a *App) handlePreviewAgentSourceRouting(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "机器码无效")
		return
	}
	var in agentSourceRoutingRequest
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	plan, err := a.store.PreviewAgentSourceRoutingContext(r.Context(), code, in.Assignments)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.ExpectedRevision > 0 && in.ExpectedRevision != plan.Revision {
		writeErr(w, http.StatusConflict, "设备来源路由版本已变化，请刷新后重新预览")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *App) handleSaveAgentSourceRouting(w http.ResponseWriter, r *http.Request) {
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok {
		return
	}
	defer unlockPolicy()

	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "机器码无效")
		return
	}
	var in agentSourceRoutingRequest
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if in.ExpectedRevision <= 0 {
		writeErr(w, http.StatusBadRequest, "缺少设备来源路由版本")
		return
	}
	preview, err := a.store.PreviewAgentSourceRoutingContext(r.Context(), code, in.Assignments)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if preview.Revision != in.ExpectedRevision {
		writeErr(w, http.StatusConflict, "设备来源路由版本已变化，请刷新并重新预览")
		return
	}
	if len(preview.Added)+len(preview.Removed)+len(preview.Changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"revision": preview.Revision, "changed": false, "message": "设备代理关联和来源地址分配未变化"})
		return
	}
	if err := a.markAuthorizedNodeConfigsPending(); err != nil {
		writeErr(w, http.StatusInternalServerError, "来源路由变更前无法建立 Agent 策略复核门禁: "+err.Error())
		return
	}
	revision, err := a.store.ReplaceAgentSourceRoutingContext(r.Context(), code, in.ExpectedRevision, in.Assignments)
	if err != nil {
		status := http.StatusConflict
		if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "必须") || strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "禁用") {
			status = http.StatusBadRequest
		}
		writeErr(w, status, err.Error())
		return
	}
	if err := a.syncAuthorizedNodeConfigs(); err != nil {
		writeErr(w, http.StatusInternalServerError, "设备来源路由已保存，但 Agent 策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revision": revision,
		"changed": true,
		"message": "设备代理关联和来源地址分配已保存；受影响的 Agent 配置需要管理员复核，尚未自动 Apply",
	})
}
