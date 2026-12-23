package app

import (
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
        - 'v2net.cc'
        - '*.v2net.cc'
        - '+.v2net.cc'
        - 'bind.v2net.cc'
        - 'geosite:private'
    default-nameserver:
        - tls://223.5.5.5
        - tls://223.6.6.6
    proxy-server-nameserver:
        - tls://223.5.5.5
        - tls://223.6.6.6
    nameserver:
    fallback:
        - https://dns.cloudflare.com/dns-query
        - https://dns.google/dns-query
    fallback-filter:
        geoip: true
        geoip-code: CN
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

type proxyOut struct {
	Name   string         `yaml:"name"`
	Type   string         `yaml:"type"`
	Server string         `yaml:"server"`
	Port   int            `yaml:"port"`
	Extra  map[string]any `yaml:",inline"`
}

// validateUniqueYAMLMappingKeys rejects ambiguous YAML mappings before policy
// normalization. yaml.Node intentionally preserves duplicate keys, while later
// decoders may choose a different duplicate value than mappingValue (first-wins).
// That discrepancy is unsafe for policy-controlled keys such as dns, tun and
// proxy-groups, so reject duplicates recursively before mutating the tree.
func validateUniqueYAMLMappingKeys(node *yaml.Node) error {
    return mihomo.ValidateUniqueYAMLMappingKeys(node)
}

func normalizeAgentProxyConfig(yml string) (string, error) {
    return mihomo.NormalizeAgentProxyConfig(yml)
}


func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *App) BuildConfigForMachine(machineCode string)(string,error){
	proxies,err:=a.store.ListProxies();if err!=nil{return "",err}
	if strings.TrimSpace(machineCode)!=""{ids,e:=a.store.ListActiveProxyIDsForAgent(machineCode);if e!=nil{return "",fmt.Errorf("读取 Agent 代理授权失败: %w",e)};proxies=filterProxiesForAgent(proxies,ids,machineCode)}
	secretKey:="mihomo_secret_controller";if machineCode!=""{secretKey="agent_mihomo_secret_"+machineCode};secret,err:=a.getOrCreateMihomoSecret(secretKey);if err!=nil{return "",err}
	settings,err:=a.store.GetSettings();if err!=nil{return "",fmt.Errorf("读取 Mihomo 设置失败: %w",err)}
	mode:="rule";if strings.TrimSpace(machineCode)!=""{mode,err=a.store.GetMachineProxyMode(machineCode);if err!=nil{return "",fmt.Errorf("读取机器代理模式失败: %w",err)}}
	yml,err:=buildConfigFromProxiesWithMode(proxies,machineCode,secret,mode,controllerHostFromSettings(settings));if err!=nil{return "",err}
	if strings.TrimSpace(machineCode)!=""{yml,err=normalizeAgentProxyConfig(yml);if err!=nil{return "",err}}
	hasProxy:=false;for _,p:=range proxies{if p.Enabled{hasProxy=true;break}}
	bootstrapResolvers, bootstrapErr := mihomodns.ParseBootstrapResolvers(settings["bootstrap_dns"])
	if bootstrapErr != nil { return "", fmt.Errorf("主控端 Bootstrap DNS 配置无效: %w", bootstrapErr) }
	yml,err=mihomodns.ApplyWithBootstrap(yml,hasProxy,strings.TrimSpace(machineCode)!="",bootstrapResolvers);if err!=nil{return "",fmt.Errorf("应用 Mihomo 原生 DNS 策略失败: %w",err)}
	return yml,nil
}

// getOrCreateMihomoSecret creates a cryptographically random API secret once per controller/Agent.
func (a *App) getOrCreateMihomoSecret(key string) (string, error) {
	settings, err := a.store.GetSettings()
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
	created, err := a.store.CreateSettingIfAbsent(key, secret)
	if err != nil {
		return "", fmt.Errorf("保存 Mihomo 密钥失败: %w", err)
	}
	if created {
		return secret, nil
	}
	settings, err = a.store.GetSettings()
	if err != nil {
		return "", fmt.Errorf("回读 Mihomo 密钥失败: %w", err)
	}
	if secret = strings.TrimSpace(settings[key]); secret == "" {
		return "", fmt.Errorf("Mihomo 密钥保存后仍不存在")
	}
	return secret, nil
}


// markAuthorizedNodeConfigsPending persists the Apply gate before a shared
// policy input is changed. Callers may recompute the gate only after a mutation
// transaction has definitively rolled back; uncertain or partially applied
// changes must remain fail-closed until policy review succeeds.
func (a *App) markAuthorizedNodeConfigsPending() error {
	settings, err := a.store.GetSettings()
	if err != nil {
		return fmt.Errorf("读取机器授权失败: %w", err)
	}
	const prefix = "agent_machine_"
	pending := make(map[string]string)
	for key, token := range settings {
		if !strings.HasPrefix(key, prefix) || strings.TrimSpace(token) == "" {
			continue
		}
		code := strings.TrimSpace(strings.TrimPrefix(key, prefix))
		if code == "" {
			continue
		}
		pending[code] = "代理授权或路由输入已变化；候选配置正在复核，复核完成前禁止 Apply"
	}
	if len(pending) == 0 {
		return nil
	}
	if err := a.store.SetAgentPolicyReviews(pending); err != nil {
		return fmt.Errorf("预先设置 Agent 策略 fail-closed 复核标记并失效旧 Apply 失败: %w", err)
	}
	return nil
}

// syncAuthorizedNodeConfigs recomputes per-Agent candidates and marks missing or
// changed policies for administrator review. It never writes node YAML or auto-Applys.
func (a *App) syncAuthorizedNodeConfigs() error {
	settings, err := a.store.GetSettings()
	if err != nil {
		return fmt.Errorf("读取机器授权失败: %w", err)
	}
	const prefix = "agent_machine_"
	reviewUpdates := make(map[string]string)
	// Fail closed before generating any candidate. A single malformed node YAML,
	// missing secret, or proxy-generation error must not leave every Agent's
	// previously approved policy eligible for a new Apply after shared inputs
	// have already changed.
	pendingReview := make(map[string]string)
	machineCodes := make([]string, 0)
	for key, token := range settings {
		if !strings.HasPrefix(key, prefix) || strings.TrimSpace(token) == "" {
			continue
		}
		machineCode := strings.TrimSpace(strings.TrimPrefix(key, prefix))
		if machineCode == "" {
			continue
		}
		machineCodes = append(machineCodes, machineCode)
		pendingReview[machineCode] = "代理授权或路由输入已变化；候选配置正在复核，复核完成前禁止 Apply"
	}
	if len(pendingReview) > 0 {
		if err := a.store.SetAgentPolicyReviews(pendingReview); err != nil {
			return fmt.Errorf("预先设置 Agent 策略 fail-closed 复核标记失败: %w", err)
		}
	}
	sort.Strings(machineCodes)
	for _, machineCode := range machineCodes {
		generated, err := a.BuildConfigForMachine(machineCode)
		if err != nil {
			return fmt.Errorf("为机器 %s 生成配置失败: %w", machineCode, err)
		}
		// Existing complete per-node YAML is authoritative for TUN, DNS, ports and other settings.
		// Proxy edits refresh only generated proxies/rules and preserve the node's secret.
		existing, err := a.store.GetNodeConfig(machineCode)
		if err != nil {
			return fmt.Errorf("读取机器 %s 的独立配置失败: %w", machineCode, err)
		}
		if existing != nil && strings.TrimSpace(existing.YAML) != "" {
			var currentDoc, generatedDoc map[string]any
			if err := yaml.Unmarshal([]byte(existing.YAML), &currentDoc); err != nil {
				return fmt.Errorf("机器 %s 的独立 YAML 无效: %w", machineCode, err)
			}
			if len(currentDoc) == 0 {
				return fmt.Errorf("机器 %s 的独立 YAML 必须是非空映射", machineCode)
			}
			if err := yaml.Unmarshal([]byte(generated), &generatedDoc); err != nil {
				return fmt.Errorf("机器 %s 的生成 YAML 无效: %w", machineCode, err)
			}
			// Mihomo must stay in rule mode for managed routing rules to take
			// effect. A stale/custom "mode: global" would bypass MATCH,REJECT and
			// silently defeat the node's selected routing policy.
			if value, ok := generatedDoc["mode"]; ok {
				currentDoc["mode"] = value
			}
			if value, ok := generatedDoc["proxies"]; ok {
				currentDoc["proxies"] = value
			}
			mergedGroups, mergeErr := mergeManagedProxyGroupValues(currentDoc["proxy-groups"], generatedDoc["proxy-groups"])
			if mergeErr != nil {
				return fmt.Errorf("合并机器 %s 的自定义代理分组失败: %w", machineCode, mergeErr)
			}
			if len(mergedGroups) > 0 {
				currentDoc["proxy-groups"] = mergedGroups
			}
			mergedRules, mergeErr := mergeManagedRuleValues(currentDoc["rules"], generatedDoc["rules"])
			if mergeErr != nil {
				return fmt.Errorf("合并机器 %s 的自定义规则失败: %w", machineCode, mergeErr)
			}
			currentDoc["rules"] = mergedRules
			marshaled, marshalErr := yaml.Marshal(currentDoc)
			if marshalErr != nil {
				return fmt.Errorf("序列化机器 %s 的独立配置失败: %w", machineCode, marshalErr)
			}
			generated = string(marshaled)
		}
		generated, err = normalizeAgentProxyConfig(generated)
		if err != nil {
			return fmt.Errorf("机器 %s 的透明代理配置校正失败: %w", machineCode, err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(generated), &doc); err != nil {
			return fmt.Errorf("机器 %s 的 YAML 校验失败: %w", machineCode, err)
		}
		if len(doc) == 0 {
			return fmt.Errorf("机器 %s 的 YAML 内容为空", machineCode)
		}
		if existing == nil || strings.TrimSpace(existing.YAML) == "" {
			// Bootstrap Direct remains active until an administrator explicitly
			// saves the first managed policy. Never auto-create an approved YAML.
			reviewUpdates[machineCode] = "尚无管理员批准的 Agent YAML；请复核初始策略并显式保存后再 Apply"
		} else if strings.TrimSpace(generated) != strings.TrimSpace(existing.YAML) {
			reviewUpdates[machineCode] = "代理授权或路由输入已变化；请复核并显式保存该 Agent 的完整 YAML 后再 Apply"
		} else {
			reviewUpdates[machineCode] = ""
		}
	}
	// Persist the complete review-marker batch atomically. If one Agent cannot
	// be marked, no subset of Agents may be left with stale approval state.
	if len(reviewUpdates) > 0 {
		if err := a.store.SetAgentPolicyReviews(reviewUpdates); err != nil {
			return fmt.Errorf("原子更新 Agent 策略复核状态失败: %w", err)
		}
	}
	return nil
}

func normalizeProxyRoutingMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "global", "split", "rule", "return", "game":
		return strings.ToLower(strings.TrimSpace(raw))
	case "proxy":
		return "return"
	case "china":
		return "split"
	default:
		return "rule"
	}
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

// marshalProxiesWithSharedAnchor emits a YAML merge anchor only when every
// generated proxy has identical protocol, server and protocol-specific options.
// Name and port are intentionally excluded: aliases override those per node.
// Mixed endpoints/protocols fall back to ordinary YAML serialization.
func marshalProxiesWithSharedAnchor(proxies []proxyOut) ([]byte, error) {
	if len(proxies) < 2 {
		return yaml.Marshal(proxies)
	}
	options := func(p proxyOut) (string, error) {
		b, err := yaml.Marshal(p.Extra)
		return string(b), err
	}
	firstOptions, err := options(proxies[0])
	if err != nil {
		return nil, err
	}
	for _, p := range proxies[1:] {
		currentOptions, err := options(p)
		if err != nil {
			return nil, err
		}
		if p.Type != proxies[0].Type || p.Server != proxies[0].Server || currentOptions != firstOptions {
			return yaml.Marshal(proxies)
		}
	}
	root := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for i, p := range proxies {
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		add := func(k string, v *yaml.Node) {
			m.Content = append(m.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
				v,
			)
		}
		if i == 0 {
			m.Anchor = "s5m_shared_proxy"
			add("name", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.Name})
			add("type", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.Type})
			add("server", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.Server})
			add("port", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(p.Port)})
			keys := make([]string, 0, len(p.Extra))
			for k := range p.Extra {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				var value yaml.Node
				if err := value.Encode(p.Extra[k]); err != nil {
					return nil, err
				}
				add(k, &value)
			}
		} else {
			alias := &yaml.Node{Kind: yaml.AliasNode, Alias: root.Content[0], Value: "s5m_shared_proxy"}
			add("<<", alias)
			m.Content[len(m.Content)-2].Tag = "!!merge"
			add("name", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p.Name})
			add("port", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(p.Port)})
		}
		root.Content = append(root.Content, m)
	}
	return yaml.Marshal(root)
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
		b, err := marshalProxiesWithSharedAnchor(outs)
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

	rules := []string{"DOMAIN-SUFFIX,v2net.cc,DIRECT"}
	// Keep Agent-to-controller HTTPS/WebSocket traffic direct under TUN strict-route.
	if controllerHost != "" {
		if ip := net.ParseIP(controllerHost); ip != nil {
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			rules = append(rules, fmt.Sprintf("IP-CIDR,%s/%d,DIRECT,no-resolve", ip.String(), bits))
		} else {
			rules = append(rules, fmt.Sprintf("DOMAIN,%s,DIRECT", controllerHost))
		}
	}

	// Mihomo's own DoH bootstrap uses independent literal-IP DNS.
	if len(outs) > 0 && routingMode != "global" && routingMode != "return" {
		for _, domain := range []string{"dns.alidns.com", "doh.pub", "dns.cloudflare.com", "dns.google"} {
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
	return out, nil
}

// mergeManagedProxySections keeps the Agent's per-node YAML settings but refreshes
// proxies/rules from the authoritative proxy database before node Apply.
// mergeManagedRuleValues keeps operator rules ahead of the generated terminal MATCH.
// System bypasses (v2net.cc/controller) and generated safety rules remain first.
// Operator-provided MATCH rules are ignored so they cannot shadow the final policy.
func mergeManagedRuleValues(customValue, generatedValue any) ([]any, error) {
	generated, ok := generatedValue.([]any)
	if !ok {
		return nil, fmt.Errorf("生成的 rules 必须是数组")
	}
	var custom []any
	if customValue != nil {
		var valid bool
		custom, valid = customValue.([]any)
		if !valid {
			return nil, fmt.Errorf("自定义 rules 必须是数组")
		}
	}
	merged := make([]any, 0, len(generated)+len(custom))
	var terminal any
	terminalCount := 0
	for _, raw := range generated {
		rule, valid := raw.(string)
		if !valid || strings.TrimSpace(rule) == "" {
			return nil, fmt.Errorf("生成的规则必须是非空字符串")
		}
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(rule)), "MATCH,") {
			terminal = strings.TrimSpace(rule)
			terminalCount++
			continue
		}
		merged = append(merged, rule)
	}
	seen := make(map[string]bool, len(merged)+len(custom))
	for _, raw := range merged {
		seen[strings.TrimSpace(raw.(string))] = true
	}
	for _, raw := range custom {
		rule, valid := raw.(string)
		if !valid || strings.TrimSpace(rule) == "" {
			return nil, fmt.Errorf("自定义规则必须是非空字符串")
		}
		rule = strings.TrimSpace(rule)
		upper := strings.ToUpper(rule)
		if strings.HasPrefix(upper, "MATCH,") || seen[rule] {
			continue
		}
		merged = append(merged, rule)
		seen[rule] = true
	}
	if terminalCount != 1 {
		return nil, fmt.Errorf("生成的 rules 必须且只能包含一条最终 MATCH 规则，实际为 %d 条", terminalCount)
	}
	merged = append(merged, terminal)
	return merged, nil
}

func mergeManagedProxyGroupValues(customValue, generatedValue any) ([]any, error) {
	var custom, generated []any
	if customValue != nil {
		var ok bool
		custom, ok = customValue.([]any)
		if !ok { return nil, fmt.Errorf("自定义 proxy-groups 必须是数组") }
	}
	if generatedValue != nil {
		var ok bool
		generated, ok = generatedValue.([]any)
		if !ok { return nil, fmt.Errorf("生成的 proxy-groups 必须是数组") }
	}
	merged := make([]any, 0, len(custom)+len(generated))
	seen := make(map[string]bool, len(custom)+len(generated))
	customGroupNames := make(map[string]bool, len(custom))
	for _, raw := range custom {
		if group, ok := raw.(map[string]any); ok {
			if name, ok := group["name"].(string); ok {
				customGroupNames[strings.TrimSpace(name)] = true
			}
		}
	}
	generatedProxyNames := make(map[string]bool)
	generatedHasProxyGroup := false
	for _, raw := range generated {
		group, ok := raw.(map[string]any)
		if !ok { continue }
		if group["name"] == "PROXY" { generatedHasProxyGroup = true }
		if members, ok := group["proxies"].([]any); ok {
			for _, member := range members {
				if name, ok := member.(string); ok && strings.TrimSpace(name) != "" {
					generatedProxyNames[name] = true
				}
			}
		}
	}
	for _, raw := range custom {
		group, ok := raw.(map[string]any)
		if !ok { return nil, fmt.Errorf("自定义 proxy-groups 项必须是对象") }
		name, ok := group["name"].(string)
		if !ok || strings.TrimSpace(name) == "" { return nil, fmt.Errorf("自定义 proxy-group 名称不能为空") }
		name = strings.TrimSpace(name)
		if seen[name] { return nil, fmt.Errorf("自定义 proxy-group 名称重复: %q", name) }
		// PROXY is database-managed. If this machine has no eligible
		// outbound proxies, discard a stale custom copy as well, or Mihomo
		// will still reject an empty group after the managed sections merge.
		if name == "PROXY" && !generatedHasProxyGroup {
			continue
		}
		seen[name] = true
		merged = append(merged, raw)
	}
	for _, raw := range generated {
		group, ok := raw.(map[string]any)
		if !ok { return nil, fmt.Errorf("生成的 proxy-groups 项必须是对象") }
		name, ok := group["name"].(string)
		if !ok || strings.TrimSpace(name) == "" { return nil, fmt.Errorf("生成的 proxy-group 名称不能为空") }
		name = strings.TrimSpace(name)
		if seen[name] {
			// Preserve operator-selected PROXY group options, but always inject the
			// current database-managed proxy nodes. Previously a custom group such
			// as "proxies: [DIRECT]" shadowed the generated group entirely, leaving
			// ordinary proxy selection with no real outbound nodes.
			if name == "PROXY" {
				for i, existing := range merged {
					current, ok := existing.(map[string]any)
					if !ok || current["name"] != "PROXY" {
						continue
					}
					generatedMembers, ok := group["proxies"].([]any)
					if !ok {
						return nil, fmt.Errorf("生成的 PROXY 分组缺少有效节点列表")
					}
					customMembers, ok := current["proxies"].([]any)
					if current["proxies"] != nil && !ok {
						return nil, fmt.Errorf("自定义 PROXY 分组的 proxies 必须是数组")
					}
					members := make([]any, 0, len(generatedMembers)+len(customMembers))
					memberSeen := make(map[string]bool, len(generatedMembers)+len(customMembers))
					// Generated proxy inventory is authoritative. Retain custom members
					// only when they still resolve to a generated proxy or a declared
					// custom group; otherwise deleted node names survive the merge and
					// Mihomo rejects the complete Agent configuration.
					for _, member := range generatedMembers {
						value, ok := member.(string)
						if !ok || strings.TrimSpace(value) == "" {
							return nil, fmt.Errorf("生成的 PROXY 分组成员必须是非空字符串")
						}
						if !memberSeen[value] {
							memberSeen[value] = true
							members = append(members, value)
						}
					}
					for _, member := range customMembers {
						value, ok := member.(string)
						if !ok || strings.TrimSpace(value) == "" {
							return nil, fmt.Errorf("PROXY 分组成员必须是非空字符串")
						}
						if strings.EqualFold(strings.TrimSpace(value), "DIRECT") {
							continue
						}
						if !generatedProxyNames[value] && !customGroupNames[value] {
							continue
						}
						if !memberSeen[value] {
							memberSeen[value] = true
							members = append(members, value)
						}
					}
					current["proxies"] = members
				merged[i] = current
				break
				}
				continue
			}

			return nil, fmt.Errorf("proxy-group 名称冲突: %q", name)
		}
		seen[name] = true
		merged = append(merged, raw)
	}
	return merged, nil
}

// pruneDanglingProxyReferences removes references to nodes that are no longer
// present in the generated database inventory. Unknown group members are
// removed, empty static groups become REJECT-only, and rule targets fail closed.
func pruneDanglingProxyReferences(proxiesValue, groupsValue, rulesValue any) ([]any, []any, error) {
	proxies, ok := proxiesValue.([]any)
	if !ok && proxiesValue != nil { return nil, nil, fmt.Errorf("生成的 proxies 必须是数组") }
	groups, ok := groupsValue.([]any)
	if !ok && groupsValue != nil { return nil, nil, fmt.Errorf("合并后的 proxy-groups 必须是数组") }
	rules, ok := rulesValue.([]any)
	if !ok && rulesValue != nil { return nil, nil, fmt.Errorf("合并后的 rules 必须是数组") }
	valid := map[string]bool{
		"DIRECT": true, "REJECT": true, "REJECT-DROP": true,
		"PASS": true, "COMPATIBLE": true, "GLOBAL": true,
	}
	for _, raw := range proxies {
		proxy, ok := raw.(map[string]any)
		if !ok { return nil, nil, fmt.Errorf("生成的 proxy 项必须是对象") }
		name, ok := proxy["name"].(string)
		if !ok || strings.TrimSpace(name) == "" { return nil, nil, fmt.Errorf("生成的 proxy 名称无效") }
		valid[name] = true
	}
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok { return nil, nil, fmt.Errorf("合并后的 proxy-group 项必须是对象") }
		name, ok := group["name"].(string)
		if !ok || strings.TrimSpace(name) == "" { return nil, nil, fmt.Errorf("合并后的 proxy-group 名称无效") }
		valid[name] = true
	}
	for _, raw := range groups {
		group := raw.(map[string]any)
		membersValue, exists := group["proxies"]
		if !exists { continue }
		members, ok := membersValue.([]any)
		if !ok { return nil, nil, fmt.Errorf("proxy-group %q 的 proxies 必须是数组", group["name"]) }
		kept := make([]any, 0, len(members))
		seen := make(map[string]bool, len(members))
		for _, member := range members {
			name, ok := member.(string)
			if !ok || strings.TrimSpace(name) == "" { return nil, nil, fmt.Errorf("proxy-group %q 包含无效成员", group["name"]) }
			name = strings.TrimSpace(name)
			if valid[name] && !seen[name] {
				seen[name] = true
				kept = append(kept, name)
			}
		}
		if len(kept) == 0 {
			// Provider-backed and include-all groups can obtain members dynamically.
			dynamic := false
			if use, ok := group["use"].([]any); ok && len(use) > 0 { dynamic = true }
			for _, key := range []string{"include-all", "include-all-proxies", "include-all-proxy-providers"} {
				if enabled, ok := group[key].(bool); ok && enabled { dynamic = true }
			}
			if !dynamic { kept = []any{"REJECT"} }
		}
		group["proxies"] = kept
	}
	for i, raw := range rules {
		rule, ok := raw.(string)
		if !ok || strings.TrimSpace(rule) == "" { return nil, nil, fmt.Errorf("合并后的规则必须是非空字符串") }
		parts := strings.Split(rule, ",")
		targetIndex := 2
		if len(parts) > 0 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") { targetIndex = 1 }
		if len(parts) <= targetIndex { continue }
		target := strings.TrimSpace(parts[targetIndex])
		if !valid[target] {
			parts[targetIndex] = "REJECT"
			rules[i] = strings.Join(parts, ",")
		}
	}
	return groups, rules, nil
}

func mergeManagedProxySections(customYAML, generatedYAML string) (string, error) {
	var customNode, generatedNode yaml.Node
	if err := yaml.Unmarshal([]byte(customYAML), &customNode); err != nil {
		return "", fmt.Errorf("节点 YAML 语法错误: %w", err)
	}
	if err := validateUniqueYAMLMappingKeys(&customNode); err != nil {
		return "", fmt.Errorf("节点 YAML 存在歧义: %w", err)
	}
	if err := yaml.Unmarshal([]byte(generatedYAML), &generatedNode); err != nil {
		return "", fmt.Errorf("生成的 YAML 无效: %w", err)
	}
	if err := validateUniqueYAMLMappingKeys(&generatedNode); err != nil {
		return "", fmt.Errorf("生成的 YAML 存在歧义: %w", err)
	}
	var customDoc map[string]any
	if err := yaml.Unmarshal([]byte(customYAML), &customDoc); err != nil {
		return "", fmt.Errorf("节点 YAML 语法错误: %w", err)
	}
	if len(customDoc) == 0 {
		return "", fmt.Errorf("节点 YAML 必须是非空映射")
	}

	var generatedDoc map[string]any
	if err := yaml.Unmarshal([]byte(generatedYAML), &generatedDoc); err != nil {
		return "", fmt.Errorf("生成的 YAML 无效: %w", err)
	}
	// The top-level Mihomo mode is managed: generated rules (including the
	// terminal MATCH policy) are only authoritative when Mihomo evaluates rules.
	if value, ok := generatedDoc["mode"]; ok {
		customDoc["mode"] = value
	}
	if value, ok := generatedDoc["proxies"]; ok {
		customDoc["proxies"] = value
	}
	mergedGroups, err := mergeManagedProxyGroupValues(customDoc["proxy-groups"], generatedDoc["proxy-groups"])
	if err != nil {
		return "", fmt.Errorf("合并代理组失败: %w", err)
	}
	if len(mergedGroups) > 0 {
		customDoc["proxy-groups"] = mergedGroups
	}
	mergedRules, err := mergeManagedRuleValues(customDoc["rules"], generatedDoc["rules"])
	if err != nil {
		return "", fmt.Errorf("合并自定义规则失败: %w", err)
	}
	// When no database-managed outbound group exists, custom YAML must not
	// retain references to the missing PROXY policy. Rewrite only policy targets
	// and group members to REJECT; never turn these routes into DIRECT.
	generatedGroups, _ := generatedDoc["proxy-groups"].([]any)
	generatedHasProxy := false
	for _, raw := range generatedGroups {
		if group, ok := raw.(map[string]any); ok && strings.EqualFold(strings.TrimSpace(fmt.Sprint(group["name"])), "PROXY") {
			generatedHasProxy = true
			break
		}
	}
	if !generatedHasProxy {
		for _, raw := range mergedGroups {
			group, ok := raw.(map[string]any)
			if !ok { continue }
			members, ok := group["proxies"].([]any)
			if !ok { continue }
			for i, member := range members {
				if name, ok := member.(string); ok && strings.EqualFold(strings.TrimSpace(name), "PROXY") {
					members[i] = "REJECT"
				}
			}
			group["proxies"] = members
		}
		for i, raw := range mergedRules {
			rule, ok := raw.(string)
			if !ok { continue }
			parts := strings.Split(rule, ",")
			if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[2]), "PROXY") {
				parts[2] = "REJECT"
				mergedRules[i] = strings.Join(parts, ",")
			}
		}
	}
	mergedGroups, mergedRules, err = pruneDanglingProxyReferences(customDoc["proxies"], mergedGroups, mergedRules)
	if err != nil {
		return "", fmt.Errorf("清理失效代理引用失败: %w", err)
	}
	if len(mergedGroups) > 0 { customDoc["proxy-groups"] = mergedGroups }
	customDoc["rules"] = mergedRules
	merged, err := yaml.Marshal(customDoc)
	if err != nil {
		return "", fmt.Errorf("序列化节点 YAML 失败: %w", err)
	}
	return string(merged), nil
}

// syncConfigDirectory persists directory-entry changes made by rename/remove.
func syncConfigDirectory(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

