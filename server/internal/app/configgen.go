package app

import (
	"context"
	"fmt"
	"strings"

	"s5m-server/internal/mihomodns"
)

const baseTemplate = `mode: rule
mixed-port: 8080
allow-lan: false
log-level: info
unified-delay: true
find-process-mode: off
ipv6: true
external-controller: 127.0.0.1:8088
secret: "__S5M_MIHOMO_SECRET__"
profile:
    store-selected: true
    store-fake-ip: true
dns:
    enable: true
    ipv6: true
    listen: 127.0.0.1:5353
    enhanced-mode: fake-ip
    fake-ip-range: 198.18.0.1/16
    fake-ip-range6: fdfe:dcba:9876::1/64
    fake-ip-filter-mode: blacklist
    fake-ip-filter:
        - '*.lan'
        - '*.local'
        - '+.v2net.cc'
        - 'geosite:private'
    default-nameserver: []
    proxy-server-nameserver: []
    nameserver:
        - rcode://refused
    nameserver-policy:
        'geosite:cn':
            - https://dns.alidns.com/dns-query
            - https://doh.pub/dns-query
tun:
    enable: true
    stack: system
    auto-route: true
    auto-detect-interface: true
    dns-hijack:
        - 'any:53'
        - 'tcp://any:53'
proxies:__PROXIES__
proxy-groups:__PROXY_GROUPS__
rules:__RULES__`

func (a *App) BuildConfigForMachine(machineCode string) (string, error) {
	return a.BuildConfigForMachineContext(context.Background(), machineCode)
}

// BuildConfigForMachineContext propagates request cancellation through every
// database read and the one-time secret lookup used to build a node candidate.
func (a *App) BuildConfigForMachineContext(ctx context.Context, machineCode string) (string, error) {
	proxies, err := a.store.ListProxiesContext(ctx)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(machineCode) != "" {
		ids, err := a.store.ListActiveProxyIDsForAgentContext(ctx, machineCode)
		if err != nil {
			return "", fmt.Errorf("读取 Agent 代理授权失败: %w", err)
		}
		proxies = filterProxiesForAgent(proxies, ids, machineCode)
		// Proxy-level source_cidr is legacy metadata. Agent routing must use
		// only the allocation attached to this Agent/proxy authorization edge.
		for i := range proxies {
			proxies[i].SourceCIDR = ""
		}
		allocations, err := a.store.ListActiveSourceCIDRAllocationsForAgentContext(ctx, machineCode)
		if err != nil {
			return "", fmt.Errorf("读取并校验 Agent 来源地址分配失败: %w", err)
		}
		proxyIndex := make(map[int64]int, len(proxies))
		for i := range proxies {
			proxyIndex[proxies[i].ID] = i
		}
		for _, allocation := range allocations {
			index, ok := proxyIndex[allocation.ProxyID]
			if !ok {
				return "", fmt.Errorf("Agent 来源地址分配引用了未授权代理 %d", allocation.ProxyID)
			}
			proxies[index].SourceCIDR = allocation.CIDR
		}
	}
	secretKey := "mihomo_secret_controller"
	if machineCode != "" {
		secretKey = "agent_mihomo_secret_" + machineCode
	}
	secret, err := a.getOrCreateMihomoSecretContext(ctx, secretKey)
	if err != nil {
		return "", err
	}
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("读取 Mihomo 设置失败: %w", err)
	}
	mode := "rule"
	if strings.TrimSpace(machineCode) != "" {
		mode, err = a.store.GetMachineProxyModeContext(ctx, machineCode)
		if err != nil {
			return "", fmt.Errorf("读取机器代理模式失败: %w", err)
		}
	}
	yml, err := buildConfigFromProxiesWithMode(proxies, machineCode, secret, mode, controllerHostFromSettings(settings))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(machineCode) != "" {
		yml, err = normalizeAgentProxyConfig(yml)
		if err != nil {
			return "", err
		}
	}
	hasProxy := false
	for _, p := range proxies {
		if p.Enabled {
			hasProxy = true
			break
		}
	}
	bootstrapResolvers, err := mihomodns.ParseBootstrapResolvers(settings["bootstrap_dns"])
	if err != nil {
		return "", fmt.Errorf("主控端 Bootstrap DNS 配置无效: %w", err)
	}
	ordinaryResolvers, err := mihomodns.ParseDefaultNameserverResolvers(settings["mihomo_dns_nameservers"])
	if err != nil {
		return "", fmt.Errorf("主控端普通 DNS 上游配置无效: %w", err)
	}
	dnsViaProxy := strings.EqualFold(strings.TrimSpace(settings["mihomo_dns_proxy_enabled"]), "true")
	yml, err = mihomodns.ApplyWithDNSSettingsMode(yml, hasProxy, strings.TrimSpace(machineCode) != "", dnsViaProxy, bootstrapResolvers, ordinaryResolvers)
	if err != nil {
		return "", fmt.Errorf("应用主控端 Mihomo DNS 策略失败: %w", err)
	}
	return yml, nil
}

// getOrCreateMihomoSecret creates a cryptographically random API secret once per controller/Agent.
