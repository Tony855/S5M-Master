package app

import (
	"net/http"
	"strings"
)

func (a *App) handleGetAgentSourceRouting(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "机器码无效")
		return
	}
	view, err := a.store.GetAgentSourceRoutingContext(r.Context(), code)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "尚未完成注册") {
			status = http.StatusNotFound
		}
		if status == http.StatusInternalServerError {
			writeErr(w, status, "读取节点设备来源地址池和代理分配失败")
			return
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}
