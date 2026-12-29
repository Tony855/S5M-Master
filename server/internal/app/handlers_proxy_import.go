package app

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	proxyimport "s5m-server/internal/proxy"
)

func decodeProxyBase64(value string) ([]byte,error) { return proxyimport.DecodeBase64(value) }


func proxyPort(value any) (int,error) { return proxyimport.Port(value) }


func normalizeProxyType(value string) string { return proxyimport.NormalizeType(value) }


func parseShadowsocksPlugin(raw string) (string,map[string]any,error) { return proxyimport.ParseShadowsocksPlugin(raw) }


func parseProxyLine(line string) (*Proxy,error) { return proxyimport.ParseProxyLine(line) }


func proxyImportFingerprint(p *Proxy) string { return proxyimport.ImportFingerprint(p) }


func parseProxyImportContent(content string) ([]*Proxy,[]string) {
 return proxyimport.ParseProxyImportContent(content)
}

func filterDuplicateProxyImports(existing []Proxy,incoming []*Proxy) ([]*Proxy,int) {
 return proxyimport.FilterDuplicateImports(existing,incoming)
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
