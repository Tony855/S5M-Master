package app

import (
	"fmt"
	"net"
	url "net/url"
	"os"
	filepath "path/filepath"
	"strings"
	yaml "gopkg.in/yaml.v3"
)

type proxyOut struct {
	Name   string         `yaml:"name"`
	Type   string         `yaml:"type"`
	Server string         `yaml:"server"`
	Port   int            `yaml:"port"`
	Extra  map[string]any `yaml:",inline"`
}

func controllerHostFromSettings(settings map[string]string) string {
	candidates := []string{settings["central_url"], settings["public_url"], settings["server_url"], settings["agent_central_url"]}
	candidates = append(candidates, os.Getenv("S5M_CENTRAL_URL"), os.Getenv("S5M_PUBLIC_URL"), os.Getenv("PUBLIC_URL"))
	for _, candidate := range candidates {
		raw := strings.TrimSpace(candidate)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err == nil && u.Hostname() != "" {
			return strings.Trim(strings.ToLower(u.Hostname()), "[]")
		}
	}
	return ""
}

func buildConfigFromProxies(proxies []Proxy, machineCode, secret string) (string, error) {
	return buildConfigFromProxiesWithMode(proxies, machineCode, secret, "rule", "")
}

func buildConfigFromProxiesWithMode(proxies []Proxy, machineCode, secret, routingMode, controllerHost string) (string, error) {
	routingMode = normalizeProxyRoutingMode(routingMode)
	// Normalize persisted rows before generating either proxy entries or routing
	// rules. Older/imported rows may predate API validation.
	proxies = append([]Proxy(nil), proxies...)
	for i := range proxies {
		proxies[i].Name = strings.TrimSpace(proxies[i].Name)
		proxies[i].Type = strings.ToLower(strings.TrimSpace(proxies[i].Type))
		proxies[i].Server = strings.TrimSpace(proxies[i].Server)
		proxies[i].MachineCode = strings.TrimSpace(proxies[i].MachineCode)
	}
	matchesMachine := func(p Proxy) bool {
		// The controller renders the complete proxy catalog. Agent configs are
		// pre-filtered by explicit proxy_agent_bindings and projected with the
		// target machine code; legacy proxies.machine_code is never an implicit grant.
		if machineCode == "" {
			return true
		}
		return p.MachineCode == machineCode
	}
	// Proxy rows describe outbound nodes only. Their legacy mode column is
	// intentionally ignored; machine_proxy_settings is the sole routing policy.
	eligible := func(p Proxy) bool { return p.Enabled && matchesMachine(p) }
	endpointKey := func(p Proxy) string {
		return strings.ToLower(strings.TrimSpace(p.Type)) + "|" +
			strings.Trim(strings.TrimSpace(p.Server), "[]") + "|" +
			fmt.Sprint(p.Port)
	}

	var outs []proxyOut
	emittedNames := map[string]bool{}
	activeByEndpoint := map[string][]Proxy{}

	for _, p := range proxies {
		if !eligible(p) {
			continue
		}
		if p.Name == "" || len(p.Name) > 100 {
			return "", fmt.Errorf("代理名称不能为空且不能超过 100 个字符")
		}
		// Rule targets are comma-delimited, so commas and control characters
		// in a node name could corrupt or inject generated Mihomo rules.
		if strings.IndexFunc(p.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 || strings.Contains(p.Name, ",") {
			return "", fmt.Errorf("代理名称不能包含逗号或控制字符")
		}
		// Mihomo reserves these names for built-in policies and the managed
		// PROXY select group. Allowing a node to shadow one would create an
		// ambiguous or self-referencing proxy-group in the generated YAML.
		switch strings.ToUpper(p.Name) {
		case "PROXY", "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL":
			return "", fmt.Errorf("代理名称 %q 与 Mihomo 内置策略或托管分组名称冲突", p.Name)
		}
		switch p.Type {
		case "socks5", "http", "ss", "vmess", "vless", "trojan":
		default:
			return "", fmt.Errorf("代理 %q 的类型无效：%q", p.Name, p.Type)
		}
		if p.Server == "" || strings.ContainsAny(p.Server, " \t\r\n") {
			return "", fmt.Errorf("代理 %q 的服务器地址为空或包含空白字符", p.Name)
		}
		if p.Port < 1 || p.Port > 65535 {
			return "", fmt.Errorf("代理 %q 的端口必须在 1-65535 之间", p.Name)
		}
		if emittedNames[p.Name] {
			return "", fmt.Errorf("代理名称重复：%q", p.Name)
		}
		emittedNames[p.Name] = true
		key := endpointKey(p)
		activeByEndpoint[key] = append(activeByEndpoint[key], p)

		ex := map[string]any{}
		for k, v := range p.Extra {
			switch k {
			case "name", "type", "server", "port":
				continue
			}
			ex[k] = v
		}
		outs = append(outs, proxyOut{
			Name: p.Name, Type: p.Type, Server: p.Server,
			Port: p.Port, Extra: ex,
		})
	}

	proxiesYAML := " []"
	if len(outs) > 0 {
		b, err := marshalProxiesWithoutAliases(outs)
		if err != nil {
			return "", err
		}
		proxiesYAML = "\n" + indent(string(b), "    ")
	}

	// Expose every eligible node through one selectable group. Do not add
	// DIRECT: the node policy requires outbound traffic to use a real proxy.
	groupProxies := make([]string, 0, len(outs))
	for _, proxy := range outs {
		groupProxies = append(groupProxies, proxy.Name)
	}
	// Mihomo rejects a proxy group whose proxies list is empty. A node with
	// no configured/eligible outbound proxies must therefore have no managed
	// PROXY group at all; rule-mode fallback remains MATCH,REJECT below.
	proxyGroupsYAML := " []"
	if len(groupProxies) > 0 {
		proxyGroups := []map[string]any{{
			"name": "PROXY",
			"type": "select",
			"proxies": groupProxies,
		}}
		groupBytes, err := yaml.Marshal(proxyGroups)
		if err != nil {
			return "", fmt.Errorf("序列化代理分组失败: %w", err)
		}
		proxyGroupsYAML = "\n" + indent(string(groupBytes), "    ")
	}

	// The complete v2net.cc domain family is intentionally routed DIRECT.
	// Its suffix rule already covers bind.v2net.cc, so do not emit a duplicate
	// exact-host rule for controllers inside that domain family.
	rules := []string{}
	if strings.TrimSpace(controllerHost) == "" {
		controllerHost = "bind.v2net.cc"
	}
	if controllerHost != "" {
		if ip := net.ParseIP(controllerHost); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			rules = append(rules, fmt.Sprintf("IP-CIDR,%s/%d,DIRECT,no-resolve", ip.String(), bits))
		} else {
			host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(controllerHost)), ".")
			isV2NetDomain := host == "v2net.cc" || strings.HasSuffix(host, ".v2net.cc")
			if !isV2NetDomain {
				rules = append(rules, fmt.Sprintf("DOMAIN,%s,DIRECT", controllerHost))
			}
		}
	}
	rules = append(rules, "DOMAIN-SUFFIX,v2net.cc,DIRECT")

	// Mihomo's own DoH bootstrap uses independent literal-IP DNS.
	if len(outs) > 0 && routingMode != "global" && routingMode != "return" {
		for _, domain := range []string{"dns.alidns.com", "doh.pub", "dns.cloudflare.com", "cloudflare-dns.com", "dns.google", "dns.quad9.net"} {
			rules = append(rules, fmt.Sprintf("DOMAIN-SUFFIX,%s,PROXY", domain))
		}
	}
	seenCIDR := map[string]string{}

	for _, p := range proxies {
		if !matchesMachine(p) || p.Mode == "direct" || p.Mode == "reject" {
			continue
		}

		target := ""
		if eligible(p) {
			target = p.Name
		} else if !p.Enabled {
			// 禁用记录只能作为映射元数据，不能成为实际出口。
			candidates := activeByEndpoint[endpointKey(p)]
			if len(candidates) == 1 {
				target = candidates[0].Name
			} else {
				continue
			}
		} else {
			continue
		}

		cidr := strings.TrimSpace(p.SourceCIDR)
		if cidr == "" {
			continue
		}

		_, network, parseErr := net.ParseCIDR(cidr)
		if parseErr != nil {
			return "", fmt.Errorf("代理 %q 的 SourceCIDR 无效 %q: %w", p.Name, cidr, parseErr)
		}
		ones, bits := network.Mask.Size()
		if ones == 0 && (bits == 32 || bits == 128) {
			continue
		}

		canonical := network.String()
		if previous, exists := seenCIDR[canonical]; exists {
			return "", fmt.Errorf("客户端网段 %q 重复映射到 %q 和 %q", canonical, previous, target)
		}
		if !emittedNames[target] {
			return "", fmt.Errorf("客户端网段 %q 的目标代理 %q 未生成", canonical, target)
		}

		seenCIDR[canonical] = target
		// Whole-pool mode matches the complete CIDR. The .1 and .255
		// addresses are reserved from allocation; no DIRECT exceptions are
		// emitted because pool mode does not allocate individual host IPs.
		rules = append(rules, fmt.Sprintf("SRC-IP-CIDR,%s,%s", canonical, target))
	}

	firstProxy := ""
	if len(outs) > 0 { firstProxy = outs[0].Name }
	switch routingMode {
	case "global":
		if firstProxy != "" {
			rules = append(rules, "MATCH,PROXY")
		} else {
			// Global mode promises proxy-only egress. Never silently bypass when
			// the node has no eligible proxy configured.
			rules = append(rules, "MATCH,REJECT")
		}
	case "split":
		// Legacy split mode keeps its historical proxy fallback for existing records.
		if firstProxy != "" {
			rules = append(rules, "MATCH,PROXY")
		} else {
			rules = append(rules, "MATCH,DIRECT")
		}
	case "rule":
		// Rule mode sends unmatched traffic through the selectable proxy group.
		// If no eligible node exists, fail closed rather than falling back to DIRECT.
		if firstProxy != "" {
			rules = append(rules, "MATCH,PROXY")
		} else {
			rules = append(rules, "MATCH,REJECT")
		}
	case "return":
		// Return-to-China mode: mainland destinations must use the selected
		// mainland egress proxy; destinations outside CN go direct.
		// Explicit controller and v2net.cc bypasses above remain higher priority.
		if firstProxy != "" {
			rules = append(rules, "GEOIP,CN,PROXY")
		} else {
			// Without a mainland egress, reject CN traffic rather than leak it direct.
			rules = append(rules, "GEOIP,CN,REJECT")
		}
		rules = append(rules, "MATCH,DIRECT")
	case "game":
		gameTarget := "REJECT"
		if firstProxy != "" {
			gameTarget = "PROXY"
		}
		// Keep non-game traffic direct by design, but never leak configured game
		// destinations direct merely because the node currently has no proxy.
		for _, domain := range []string{"steampowered.com", "steamcommunity.com", "steamcontent.com", "epicgames.com", "playstation.net", "playstation.com", "xboxlive.com", "xbox.com", "battle.net", "blizzard.com", "riotgames.com", "leagueoflegends.com", "valorant.com", "ea.com"} {
			rules = append(rules, fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", domain, gameTarget))
		}
		rules = append(rules, "MATCH,DIRECT")
	}
	rb, err := yaml.Marshal(rules)
	if err != nil {
		return "", err
	}
	rulesYAML := "\n" + indent(string(rb), "    ")

	if strings.TrimSpace(secret) == "" {
		return "", fmt.Errorf("Mihomo API 密钥不能为空")
	}
	out := strings.Replace(baseTemplate, "__S5M_MIHOMO_SECRET__", secret, 1)
	out = strings.Replace(out, "__PROXIES__", proxiesYAML, 1)
	out = strings.Replace(out, "__PROXY_GROUPS__", proxyGroupsYAML, 1)
	out = strings.Replace(out, "__RULES__", rulesYAML, 1)
	// Ordinary DNS upstreams are injected from Master settings after the node YAML merge.
	return out, nil
}

func syncConfigDirectory(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
