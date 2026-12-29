package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"s5m-server/internal/mihomo"
	"s5m-server/internal/mihomodns"
)

const baseTemplate = `mode: rule
mixed-port: 8080
allow-lan: false
log-level: info
find-process-mode: strict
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



// validateUniqueYAMLMappingKeys rejects ambiguous YAML mappings before policy
// normalization. yaml.Node intentionally preserves duplicate keys, while later
// decoders may choose a different duplicate value than mappingValue (first-wins).
// That discrepancy is unsafe for policy-controlled keys such as dns, tun and
// proxy-groups, so reject duplicates recursively before mutating the tree.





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
		return "", fmt.Errorf("主控端普通 DNS 加密上游配置无效: %w", err)
	}
	yml, err = mihomodns.ApplyWithDNSSettings(yml, hasProxy, strings.TrimSpace(machineCode) != "", bootstrapResolvers, ordinaryResolvers)
	if err != nil {
		return "", fmt.Errorf("应用主控端 Mihomo DNS 策略失败: %w", err)
	}
	return yml, nil
}

// getOrCreateMihomoSecret creates a cryptographically random API secret once per controller/Agent.
func (a *App) getOrCreateMihomoSecret(key string) (string, error) {
	return a.getOrCreateMihomoSecretContext(context.Background(), key)
}

// getOrCreateMihomoSecretContext keeps setting reads and creation cancellable.
func (a *App) getOrCreateMihomoSecretContext(ctx context.Context, key string) (string, error) {
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("读取 Mihomo 密钥失败: %w", err)
	}
	if secret := strings.TrimSpace(settings[key]); secret != "" {
		return secret, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成 Mihomo 随机密钥失败: %w", err)
	}
	secret := hex.EncodeToString(buf)
	created, err := a.store.CreateSettingIfAbsentContext(ctx, key, secret)
	if err != nil {
		return "", fmt.Errorf("保存 Mihomo 密钥失败: %w", err)
	}
	if created {
		return secret, nil
	}
	settings, err = a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("回读 Mihomo 密钥失败: %w", err)
	}
	if secret = strings.TrimSpace(settings[key]); secret == "" {
		return "", fmt.Errorf("Mihomo 密钥保存后仍不存在")
	}
	return secret, nil
}


// markAuthorizedNodeConfigsPending persists the Apply gate before a shared
// policy input is changed. If the subsequent mutation fails, the gate remains
// closed until an administrator retries policy review.


// markAuthorizedNodeConfigsPendingContext persists the fail-closed Apply gate
// while honoring cancellation from the initiating request.


// syncAuthorizedNodeConfigs recomputes per-Agent candidates and marks missing or
// changed policies for administrator review. It never writes node YAML or auto-Applys.


// buildNodeConfigCandidateContext builds the current complete managed candidate without changing approval state or persisting YAML.


// buildMihomoTemplateCandidateContext builds a Profile candidate without
// persisting it. The immutable Profile YAML is the public base layer; Master
// generated device policy, credentials, routing and DNS remain authoritative.


// buildMihomoTemplateCandidateForRuntimeContext builds a Profile candidate
// only for an explicitly reported, fresh platform capability snapshot. It
// requires the per-device Secret to exist already, keeping candidate preview
// from creating or mutating device credentials.


// buildNodeConfigCandidateFromBaseContext merges a caller-provided public
// configuration layer with Master-owned per-device policy and reapplies the
// managed DNS/fail-closed contract. It performs no database writes.


// syncAuthorizedNodeConfigsContext recomputes candidates and updates review gates atomically.







// marshalProxiesWithoutAliases emits complete proxy mappings. Agent policy
// validators reject YAML merge keys because they can hide policy overrides;
// repeating identical transport fields keeps generated YAML portable to both
// Linux and RouterOS without changing the effective proxy configuration.






// mergeManagedProxySections keeps the Agent's per-node YAML settings but refreshes
// proxies/rules from the authoritative proxy database before node Apply.
// mergeManagedRuleValues keeps operator rules ahead of the generated terminal MATCH.
// Generated controller bypasses and safety rules remain ahead of operator rules.
// Operator-provided MATCH rules are ignored so they cannot shadow the final policy.
// pruneDanglingProxyReferences removes references to nodes that are no longer
// present in the generated database inventory. Unknown group members are
// removed, empty static groups become REJECT-only, and rule targets fail closed.
// validateDatabaseManagedProxyInventory prevents saved node YAML from adding
// proxy-provider sources that are outside the Master database authorization
// inventory. Dynamic group membership is allowed only when it enumerates the
// generated proxies list; provider-backed membership is not.
// syncConfigDirectory persists directory-entry changes made by rename/remove.


