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





























func decodeProxyBase64(value string) ([]byte,error) { return proxyimport.DecodeBase64(value) }
func proxyPort(value any) (int,error) { return proxyimport.Port(value) }
func normalizeProxyType(value string) string { return proxyimport.NormalizeType(value) }
func parseShadowsocksPlugin(raw string) (string,map[string]any,error) { return proxyimport.ParseShadowsocksPlugin(raw) }
func parseProxyLine(line string) (*Proxy,error) { return proxyimport.ParseProxyLine(line) }
func parseProxyImportContent(content string) ([]*Proxy,[]string) {
 return proxyimport.ParseProxyImportContent(content)
}
func proxyImportFingerprint(p *Proxy) string { return proxyimport.ImportFingerprint(p) }
func filterDuplicateProxyImports(existing []Proxy,incoming []*Proxy) ([]*Proxy,int) {
 return proxyimport.FilterDuplicateImports(existing,incoming)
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

func (a *App) handleImportProxies(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in struct {
		Content string `json:"content"`
		MachineCode string `json:"machine_code"`
		AgentMachineCodes []string `json:"agent_machine_codes"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := decode(r, &in); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, "代理导入请求超过 1 MiB 限制")
		} else {
			writeErr(w, http.StatusBadRequest, "参数错误")
		}
		return
	}
	in.MachineCode = strings.TrimSpace(in.MachineCode)
	if len(in.AgentMachineCodes) == 0 && in.MachineCode != "" && in.MachineCode != "__GLOBAL__" {
		in.AgentMachineCodes = []string{in.MachineCode}
	}
	if in.MachineCode == "__GLOBAL__" {
		writeErr(w, http.StatusBadRequest, "已取消全局代理授权，请明确选择 Agent")
		return
	}
	if err := a.store.ValidateProxyAgentCodesContext(r.Context(), in.AgentMachineCodes); err != nil {
		writeErr(w, http.StatusBadRequest, "导入 Agent 授权列表无效: "+err.Error())
		return
	}
	successCount := 0
	proxies, failReasons := parseProxyImportContent(in.Content)
	for _, p := range proxies { p.MachineCode = "" }
	existing, err := a.store.ListProxiesContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取现有代理列表失败，未执行导入")
		return
	}
	proxies, skippedCount := filterDuplicateProxyImports(existing, proxies)
	if len(proxies) > 0 {
		if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil {
			writeErr(w, http.StatusInternalServerError, "导入前无法建立 Agent 策略复核门禁: "+err.Error())
			return
		}
	}
	for _, p := range proxies {
		if err := a.store.CreateProxyWithAgentBindingsContext(r.Context(), p, in.AgentMachineCodes); err != nil {
			p.Name = p.Name + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
			if err := a.store.CreateProxyWithAgentBindingsContext(r.Context(), p, in.AgentMachineCodes); err != nil {
				failReasons = append(failReasons, fmt.Sprintf("节点 %q 存入失败", p.Name))
				continue
			}
		}
		successCount++
	}
	msg := "导入完成"
	if skippedCount > 0 {
		msg = fmt.Sprintf("已跳过 %d 条已存在的相同节点", skippedCount)
	}
	if len(failReasons) > 0 {
		msg = strings.Join(failReasons, "; ")
	}
	syncFailed := false
	if successCount > 0 {
		if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
			syncFailed = true
			msg = strings.TrimSpace(msg + "; 已导入 " + strconv.Itoa(successCount) + " 条，但策略复核标记失败: " + err.Error())
		}
	}
	writeJSON(w, 200, map[string]any{
		"success":     successCount,
		"fail":        len(failReasons),
		"skipped":     skippedCount,
		"sync_failed": syncFailed,
		"message":     msg,
	})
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

