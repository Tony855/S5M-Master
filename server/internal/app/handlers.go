package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"

	"s5m-server/internal/agent"
	"s5m-server/internal/httpapi"
	"s5m-server/internal/mihomodns"
	"s5m-server/internal/monitoring"
	"s5m-server/internal/platform"
	proxyimport "s5m-server/internal/proxy"
)













func (a *App) handleCreateBrowserEventsTicket(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u == nil || u.Role != "admin" {
		writeErr(w, http.StatusForbidden, "需要管理员权限")
		return
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		writeErr(w, http.StatusInternalServerError, "生成实时通道授权失败")
		return
	}
	ticket := hex.EncodeToString(buf)
	now := time.Now()
	a.browserTicketMu.Lock()
	if a.browserTickets == nil {
		a.browserTickets = make(map[string]browserWSTicket)
	}
	for key, value := range a.browserTickets {
		if !value.ExpiresAt.After(now) {
			delete(a.browserTickets, key)
		}
	}
	a.browserTickets[ticket] = browserWSTicket{Username: u.Username, AuthVersion: u.AuthVersion, ExpiresAt: now.Add(30 * time.Second)}
	a.browserTicketMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ticket": ticket, "expires_in": 30})
}
























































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













// agentMachineFromRequest validates the per-machine JWT and confirms its dedicated token is still active.












// handleAgentHeartbeat stores authenticated per-Agent runtime telemetry.


// 删除指定的机器码


// dedicatedAgentConfigCodes returns only machine codes that pass the
// same dedicated-token visibility rule as handleGetAgents. This avoids loading
// and hashing stored YAML for stale heartbeat-only or global-token records.


// 返回所有已注册的机器码 -> Token 映射
// 依赖 store 里 settings 表的 agent_machine_<code> 键


// handleUpdateAgentRemark stores an administrator-only display label for one Agent.
// The remark is metadata only: it never changes the Agent identity or policy.

// agentTokenGenerateMu 防止同一进程内并发请求重复分配同一机器码。


// 为指定机器码分配专属 Token。
// 已存在的 Token 不会被覆盖；需要更换时应走单独、明确授权的轮换流程。









// agentIfNoneMatch implements the weak comparison required by If-None-Match
// for GET requests. Commas inside a quoted opaque-tag are not list separators.

