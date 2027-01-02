package app

import (
	"net/http"
	"strings"

	"s5m-server/internal/mihomodns"
)

func isInternalSettingKey(key string) bool {
	for _, prefix := range []string{
		"agent_machine_", "agent_mihomo_secret_", "agent_secret_", "agent_command_",
		"agent_command_result_", "agent_host_isolation_", "agent_remark_", "agent_lastseen_", "agent_config_requested_at_", "agent_status_", "agent_policy_review_", "agent_subscription_token_hash_", "mihomo_secret_",
	} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return key == "agent_token" || key == "sub_token" || key == "tun_enable"
}

func (a *App) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取设置失败")
		return
	}
	// Do not return credentials, queued commands, or runtime telemetry through the
	// generic settings endpoint. Dedicated Agent endpoints expose only necessary fields.
	publicSettings := make(map[string]string, len(settings))
	for key, value := range settings {
		if !isInternalSettingKey(key) {
			publicSettings[key] = value
		}
	}
	// Expose effective defaults so the admin UI never duplicates DNS provider constants.
	if strings.TrimSpace(publicSettings["bootstrap_dns"]) == "" {
		publicSettings["bootstrap_dns"] = strings.Join(mihomodns.DefaultBootstrapResolvers(), "\n")
	}
	if strings.TrimSpace(publicSettings["mihomo_dns_nameservers"]) == "" {
		publicSettings["mihomo_dns_nameservers"] = strings.Join(mihomodns.DefaultNameserverResolvers(), "\n")
	}
	if strings.TrimSpace(publicSettings["mihomo_dns_proxy_enabled"]) == "" {
		publicSettings["mihomo_dns_proxy_enabled"] = "false"
	}
	writeJSON(w, http.StatusOK, publicSettings)
}

func (a *App) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	var in map[string]string
	if err := decode(r, &in); err != nil || in == nil {
		writeErr(w, http.StatusBadRequest, "参数错误")
		return
	}
	for key := range in {
		if isInternalSettingKey(key) {
			writeErr(w, http.StatusBadRequest, "禁止通过通用设置接口修改内部授权、密钥或 Agent 命令字段")
			return
		}
	}
	if len(in) == 0 {
		writeErr(w, http.StatusBadRequest, "没有可更新的设置")
		return
	}
	if raw, ok := in["bootstrap_dns"]; ok {
		resolvers, err := mihomodns.ParseBootstrapResolvers(raw)
		if err != nil { writeErr(w, http.StatusBadRequest, err.Error()); return }
		in["bootstrap_dns"] = strings.Join(resolvers, "\n")
	}
	if raw, ok := in["mihomo_dns_nameservers"]; ok {
		resolvers, err := mihomodns.ParseDefaultNameserverResolvers(raw)
		if err != nil { writeErr(w, http.StatusBadRequest, err.Error()); return }
		in["mihomo_dns_nameservers"] = strings.Join(resolvers, "\n")
	}
	if value, ok := in["mihomo_dns_proxy_enabled"]; ok {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "false": in["mihomo_dns_proxy_enabled"] = strings.ToLower(strings.TrimSpace(value))
		default: writeErr(w, http.StatusBadRequest, "DNS 代理出口开关必须是 true 或 false"); return
		}
	}
	if mode, ok := in["proxy_routing_mode"]; ok {
		switch strings.TrimSpace(mode) {
		case "global", "split", "rule", "return", "game":
		default:
			writeErr(w, http.StatusBadRequest, "代理模式必须是 global、split、rule、return 或 game")
			return
		}
	}
	current, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取当前设置失败")
		return
	}
	changed := make(map[string]string, len(in))
	for key, value := range in {
		if current[key] != value {
			changed[key] = value
		}
	}
	if len(changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]string{"message": "设置未变化，无需复核 Agent 策略"})
		return
	}
	in = changed
	if err := a.markAuthorizedNodeConfigsPendingContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "设置变更前无法建立 Agent 策略复核门禁: "+err.Error())
		return
	}
	if err := a.store.UpdateSettingsContext(r.Context(), in); err != nil {
		writeErr(w, http.StatusInternalServerError, "设置保存失败")
		return
	}
	// Shared settings may change each Agent's generated candidate. Mark affected
	// approved policies for administrator review; never overwrite or auto-Apply them.
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "设置已保存，但 Agent 策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "设置已保存；受影响的 Agent 策略已标记为待复核，不会自动覆盖或 Apply"})
}
