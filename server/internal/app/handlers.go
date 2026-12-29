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


func (a *App) handleGetNodeConfig(w http.ResponseWriter, r *http.Request) {
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" { writeErr(w, 400, "机器码不能为空"); return }
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil { writeErr(w, 500, "读取授权状态失败"); return }
	mt := settings["agent_machine_"+code]
	if strings.TrimSpace(mt) == "" || mt == settings["agent_token"] { writeErr(w, 404, "节点未授权"); return }

	candidate, existing, err := a.buildNodeConfigCandidateContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "生成节点策略候选失败: "+err.Error()); return }
	initialMissing := existing == nil || strings.TrimSpace(existing.YAML) == ""
	reason, err := a.store.AgentPolicyReviewContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取节点策略复核状态失败"); return }
	if initialMissing && reason == "" {
		reason = "尚无管理员批准的 Agent YAML；当前显示的是初始候选配置，保存前不会下发 Apply"
	}
	if !initialMissing {
		normalizedApproved, normalizeErr := normalizeAgentProxyConfig(existing.YAML)
		if normalizeErr != nil { writeErr(w, http.StatusInternalServerError, "校验已批准节点配置失败: "+normalizeErr.Error()); return }
		if reason == "" && strings.TrimSpace(candidate) != strings.TrimSpace(normalizedApproved) {
			reason = "当前生成候选与已批准配置不一致；请复核候选并显式保存后再 Apply"
			if err := a.store.SetAgentPolicyReviewsContext(r.Context(), map[string]string{code: reason}); err != nil {
				writeErr(w, http.StatusInternalServerError, "建立节点策略复核门禁失败: "+err.Error())
				return
			}
		}
		if reason == "" && normalizedApproved != existing.YAML {
			updated, saveErr := a.store.SaveNodeConfigIfUnchangedContext(r.Context(), code, existing.YAML, normalizedApproved)
			if saveErr != nil { writeErr(w, http.StatusInternalServerError, "保存校正后的节点配置失败"); return }
			if !updated { writeErr(w, http.StatusConflict, "节点配置已被并发修改，请重新加载候选配置"); return }
			candidate = normalizedApproved
		}
	}
	cfg := existing
	if cfg == nil { cfg = &NodeConfig{MachineCode: code} }
	cfg.YAML, cfg.CandidateSHA256 = candidate, hashConfig(candidate)
	cfg.NeedsReview, cfg.ReviewReason = reason != "", reason
	writeJSON(w, http.StatusOK, cfg)
}

func (a *App) handleSaveNodeConfig(w http.ResponseWriter, r *http.Request) {
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }; defer unlockPolicy()
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" { writeErr(w, 400, "机器码不能为空"); return }
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil { writeErr(w, 500, "读取授权状态失败"); return }
	mt := settings["agent_machine_"+code]
	if strings.TrimSpace(mt) == "" || mt == settings["agent_token"] { writeErr(w, 404, "节点未授权"); return }
	var in struct {
		YAML string `json:"config_yaml"`
		CandidateSHA256 string `json:"candidate_sha256"`
	}
	if err := decodeLimited(r, 2<<20, "2 MiB", &in); err != nil {
		if strings.Contains(err.Error(), "2 MiB") { writeErr(w, http.StatusRequestEntityTooLarge, "节点配置请求超过 2 MiB 限制") } else { writeErr(w, http.StatusBadRequest, "请求 JSON 无效") }
		return
	}
	if len(strings.TrimSpace(in.CandidateSHA256)) != 64 { writeErr(w, http.StatusBadRequest, "候选配置版本摘要无效，请重新加载候选配置"); return }
	currentCandidate, _, candidateErr := a.buildNodeConfigCandidateContext(r.Context(), code)
	if candidateErr != nil { writeErr(w, http.StatusInternalServerError, "重新生成当前节点候选失败: "+candidateErr.Error()); return }
	if !strings.EqualFold(strings.TrimSpace(in.CandidateSHA256), hashConfig(currentCandidate)) {
		writeErr(w, http.StatusConflict, "节点策略候选已更新，拒绝保存陈旧配置；请重新加载候选配置后再保存")
		return
	}
	if strings.TrimSpace(in.YAML) == "" { writeErr(w, 400, "YAML 不能为空"); return }
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(in.YAML), &cfg); err != nil { writeErr(w, http.StatusBadRequest, fmt.Sprintf("Mihomo YAML 解析失败：%v", err)); return }
	if len(cfg) == 0 { writeErr(w, http.StatusBadRequest, "Mihomo YAML 配置为空：至少需要一个顶层配置项"); return }
	secret, _ := cfg["secret"].(string)
	if strings.TrimSpace(secret) == "" { writeErr(w, 400, "完整配置必须包含非空 secret"); return }
	if _, ok := cfg["tun"]; !ok { writeErr(w, 400, "完整配置缺少 tun 配置块；关闭 TUN 时也应设置 tun.enable: false"); return }
	if _, ok := cfg["dns"]; !ok { writeErr(w, 400, "完整配置缺少 dns 配置块"); return }
	normalizedYAML, normalizeErr := normalizeAgentProxyConfig(in.YAML)
	if normalizeErr != nil { writeErr(w, http.StatusBadRequest, "透明代理配置校验失败: "+normalizeErr.Error()); return }
	if err := a.store.SaveApprovedNodeConfigContext(r.Context(), code, normalizedYAML, hashConfig(normalizedYAML)); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存已批准节点配置失败: "+err.Error()); return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "完整节点配置已保存为独立草稿；请在节点配置页单独点击“应用配置”创建 Apply 快照"})
}

func (a *App) handleRetryNodeConfigSync(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "节点策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已重新检查所有已授权 Agent 的候选配置；有变化的策略已标记待复核，未自动覆盖或 Apply",
	})
}


// agentIfNoneMatch implements the weak comparison required by If-None-Match
// for GET requests. Commas inside a quoted opaque-tag are not list separators.

