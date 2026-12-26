package app

import (
	"net/http"
	"strconv"
	"strings"
)

func (a *App) handleCreateAgentSourceCIDRPool(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" || code == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "机器码无效")
		return
	}
	var in struct {
		Name string `json:"name"`
		CIDR string `json:"cidr"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	pool, err := a.store.CreateAgentSourceCIDRPoolContext(r.Context(), code, in.Name, in.CIDR)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pool)
}

func (a *App) handleUpdateAgentSourceCIDRPool(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	poolID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("poolID")), 10, 64)
	if code == "" || code == "__GLOBAL__" || err != nil || poolID <= 0 {
		writeErr(w, http.StatusBadRequest, "机器码或地址池 ID 无效")
		return
	}
	var in struct {
		ExpectedRevision int64  `json:"expected_revision"`
		Name             string `json:"name"`
		CIDR             string `json:"cidr"`
		Enabled          bool   `json:"enabled"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	pool, err := a.store.UpdateAgentSourceCIDRPoolContext(r.Context(), code, poolID, in.ExpectedRevision, in.Name, in.CIDR, in.Enabled)
	if err != nil {
		status := http.StatusConflict
		if strings.Contains(err.Error(), "无效") || strings.Contains(err.Error(), "必须") || strings.Contains(err.Error(), "不能为空") {
			status = http.StatusBadRequest
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pool)
}

func (a *App) handleDeleteAgentSourceCIDRPool(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	poolID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("poolID")), 10, 64)
	if code == "" || code == "__GLOBAL__" || err != nil || poolID <= 0 {
		writeErr(w, http.StatusBadRequest, "机器码或地址池 ID 无效")
		return
	}
	var in struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := a.store.DeleteAgentSourceCIDRPoolContext(r.Context(), code, poolID, in.ExpectedRevision); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pool_id": poolID, "enabled": false, "message": "地址池已停用，历史记录予以保留"})
}
