package app

import (
	"log/slog"
	"net/http"
	"strings"

	"s5m-server/internal/platform"
)

func (a *App) handleGetLogs(w http.ResponseWriter, r *http.Request) {
	output, err := platform.ReadServiceLogs(r.Context(), platform.ExecCommandRunner{})
	if err != nil {
		slog.Warn("读取 S5M systemd 日志失败", "error", err, "output", strings.TrimSpace(string(output)))
		writeJSON(w, http.StatusOK, map[string]string{
			"logs": "无法读取 S5M 服务日志。请确认服务账号具有 systemd-journal 组权限，并检查 s5m-server / s5m-next 服务是否存在。\n" + strings.TrimSpace(string(output)),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": platform.NormalizeServiceLogOutput(output)})
}
