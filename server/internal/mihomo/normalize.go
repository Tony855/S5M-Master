package mihomo

import (
    "fmt"
    "net"
    "net/url"
    "strconv"
    "strings"

    "gopkg.in/yaml.v3"

    "s5m-server/internal/mihomodns"
)

func ValidateUniqueYAMLMappingKeys(node *yaml.Node) error {
	visited := make(map[*yaml.Node]bool)
	var walk func(*yaml.Node) error
	walk = func(current *yaml.Node) error {
		if current == nil || visited[current] {
			return nil
		}
		visited[current] = true
		if current.Kind == yaml.AliasNode {
			return walk(current.Alias)
		}
		if current.Kind == yaml.MappingNode {
			seen := make(map[string]struct{}, len(current.Content)/2)
			for i := 0; i+1 < len(current.Content); i += 2 {
				key := current.Content[i]
				if key.Kind != yaml.ScalarNode {
					return fmt.Errorf("YAML 映射键必须是标量")
				}
				if key.Tag == "!!merge" || key.Value == "<<" {
					return fmt.Errorf("不允许 YAML merge key，避免别名隐藏或覆盖策略配置")
				}
				identity := key.Tag + "\x00" + key.Value
				if _, exists := seen[identity]; exists {
					return fmt.Errorf("YAML 映射包含重复键 %q", key.Value)
				}
				seen[identity] = struct{}{}
				if err := walk(current.Content[i+1]); err != nil {
					return err
				}
			}
			return nil
		}
		for _, child := range current.Content {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(node)
}

// normalizeAgentProxyConfig applies the Agent policy until the serialized YAML reaches a stable fixed point.
// This keeps persisted configuration and its SHA-256 stable across repeated WebSocket requests.
// validateRuleSetProviderReferences rejects RULE-SET rules whose provider
// name is not declared in the same candidate YAML. Mihomo would reject such a
// config during Agent-side validation; catching it here keeps invalid drafts
// out of the Master approval/apply workflow.
func validateRuleSetProviderReferences(root *yaml.Node) error {
	mappingValue := func(mapping *yaml.Node, key string) *yaml.Node {
		if mapping == nil || mapping.Kind != yaml.MappingNode {
			return nil
		}
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Kind == yaml.ScalarNode && mapping.Content[i].Value == key {
				return mapping.Content[i+1]
			}
		}
		return nil
	}
	rules := mappingValue(root, "rules")
	if rules == nil || rules.Kind != yaml.SequenceNode {
		return nil
	}
	providers := mappingValue(root, "rule-providers")
	providerNames := make(map[string]struct{})
	if providers != nil {
		if providers.Kind != yaml.MappingNode {
			return fmt.Errorf("Agent Mihomo rule-providers 必须是映射")
		}
		for i := 0; i+1 < len(providers.Content); i += 2 {
			key := providers.Content[i]
			if key.Kind != yaml.ScalarNode || strings.TrimSpace(key.Value) == "" {
				return fmt.Errorf("Agent Mihomo rule-providers 包含无效名称")
			}
			providerNames[key.Value] = struct{}{}
		}
	}
	for i, item := range rules.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			continue
		}
		parts := strings.Split(item.Value, ",")
		if len(parts) < 2 || !strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			return fmt.Errorf("Agent Mihomo 第 %d 条 RULE-SET 规则缺少规则集名称", i)
		}
		if _, exists := providerNames[name]; !exists {
			return fmt.Errorf("Agent Mihomo 第 %d 条 RULE-SET 规则引用了未声明的规则集 %q", i, name)
		}
	}
	return nil
}

func NormalizeAgentProxyConfig(yml string) (string, error) {
	current := yml
	for attempt := 0; attempt < 8; attempt++ {
		next, err := normalizeAgentProxyConfigOnce(current)
		if err != nil {
			return "", err
		}
		if next == current {
			return next, nil
		}
		current = next
	}
	return "", fmt.Errorf("Agent Mihomo 配置归一化未能在 8 次内收敛")
}

func isV2NetDomainPattern(raw string) bool {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	host = strings.TrimPrefix(host, "+.")
	host = strings.TrimPrefix(host, "*.")
	return host == "v2net.cc" || strings.HasSuffix(host, ".v2net.cc")
}

// requiresProcessMatchingRules reports whether custom Mihomo rules need OS process lookup.
// When no process rule is present, process discovery adds work without affecting
// any S5M-generated routing rule, so the normalizer can safely disable it.
func requiresProcessMatchingRules(root *yaml.Node) bool {
	if root == nil || root.Kind != yaml.MappingNode {
		return false
	}
	mappingValue := func(mapping *yaml.Node, key string) *yaml.Node {
		if mapping == nil || mapping.Kind != yaml.MappingNode {
			return nil
		}
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Kind == yaml.ScalarNode && mapping.Content[i].Value == key {
				return mapping.Content[i+1]
			}
		}
		return nil
	}
	processRuleTypes := map[string]struct{}{
		"PROCESS-NAME": {},
		"PROCESS-PATH": {},
		"PROCESS-NAME-REGEX": {},
		"PROCESS-PATH-REGEX": {},
	}
	hasProcessRule := func(rules *yaml.Node) bool {
		if rules == nil || rules.Kind != yaml.SequenceNode {
			return false
		}
		for _, rule := range rules.Content {
			if rule == nil || rule.Kind != yaml.ScalarNode {
				continue
			}
			parts := strings.SplitN(rule.Value, ",", 2)
			if len(parts) == 0 {
				continue
			}
			if _, ok := processRuleTypes[strings.ToUpper(strings.TrimSpace(parts[0]))]; ok {
				return true
			}
		}
		return false
	}
	if hasProcessRule(mappingValue(root, "rules")) {
		return true
	}
	// A remote classical provider can contain process rules that are not
	// available during local YAML normalization. Keep lookup enabled whenever
	// such a provider is declared; inspect inline payloads as well.
	providers := mappingValue(root, "rule-providers")
	if providers == nil || providers.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(providers.Content); i += 2 {
		provider := providers.Content[i+1]
		if provider == nil || provider.Kind != yaml.MappingNode {
			continue
		}
		behavior := mappingValue(provider, "behavior")
		if behavior != nil && behavior.Kind == yaml.ScalarNode && strings.EqualFold(strings.TrimSpace(behavior.Value), "classical") {
			return true
		}
		if hasProcessRule(mappingValue(provider, "payload")) {
			return true
		}
	}
	return false
}

// normalizeAgentProxyConfigOnce performs one policy-normalization pass.
func normalizeAgentProxyConfigOnce(yml string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yml), &doc); err != nil {
		return "", fmt.Errorf("解析 Agent Mihomo 配置失败: %w", err)
	}
	if err := ValidateUniqueYAMLMappingKeys(&doc); err != nil {
		return "", fmt.Errorf("Agent Mihomo 配置存在歧义: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("Agent Mihomo 配置必须是 YAML 对象")
	}
	root := doc.Content[0]
	if err := validateRuleSetProviderReferences(root); err != nil {
		return "", err
	}
	setScalar := func(mapping *yaml.Node, key, value, tag string) {
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == key {
				mapping.Content[i+1].Kind = yaml.ScalarNode
				mapping.Content[i+1].Tag = tag
				mapping.Content[i+1].Value = value
				mapping.Content[i+1].Content = nil
				return
			}
		}
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value},
		)
	}
	mappingValue := func(mapping *yaml.Node, key string) *yaml.Node {
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == key {
				return mapping.Content[i+1]
			}
		}
		return nil
	}
	deleteKeys := map[string]bool{"mixed-port": true, "port": true, "socks-port": true, "redir-port": true, "tproxy-port": true, "listeners": true, "allow-lan": true, "bind-address": true, "external-controller": true}
	filtered := make([]*yaml.Node, 0, len(root.Content))
	for i := 0; i+1 < len(root.Content); i += 2 {
		if !deleteKeys[root.Content[i].Value] {
			filtered = append(filtered, root.Content[i], root.Content[i+1])
		}
	}
	root.Content = filtered
	// Keep the Agent proxy listener private to the container itself. Publishing
	// port 7890 on the host is a separate, explicit deployment decision.
	// Never expose an unauthenticated mixed proxy to the LAN by default.
	setScalar(root, "mixed-port", "7890", "!!int")
	setScalar(root, "allow-lan", "false", "!!bool")
	setScalar(root, "bind-address", "127.0.0.1", "!!str")
	setScalar(root, "external-controller", "127.0.0.1:8088", "!!str")
	processMode := "off"
	if requiresProcessMatchingRules(root) {
		processMode = "strict"
	} else if modeNode := mappingValue(root, "find-process-mode"); modeNode != nil && modeNode.Kind == yaml.ScalarNode && strings.EqualFold(strings.TrimSpace(modeNode.Value), "always") {
		// Preserve an explicit operator request for always-on process discovery.
		processMode = "always"
	}
	setScalar(root, "find-process-mode", processMode, "!!str")
	setScalar(root, "unified-delay", "true", "!!bool")
	// The root ipv6 switch is authoritative. Existing configs default to enabled,
	// while an explicit false from the administrator must survive normalization.
	ipv6Enabled := true
	if ipv6Node := mappingValue(root, "ipv6"); ipv6Node != nil {
		if ipv6Node.Kind != yaml.ScalarNode {
			return "", fmt.Errorf("Agent Mihomo ipv6 必须是布尔值")
		}
		switch strings.ToLower(strings.TrimSpace(ipv6Node.Value)) {
		case "true":
			ipv6Enabled = true
		case "false":
			ipv6Enabled = false
		default:
			return "", fmt.Errorf("Agent Mihomo ipv6 必须是 true 或 false")
		}
	}
	setScalar(root, "ipv6", strconv.FormatBool(ipv6Enabled), "!!bool")

	// Keep the controller's own hostname out of fake-IP answers to avoid breaking
	// Agent registration/heartbeats when strict-route TUN is enabled.
	dns := mappingValue(root, "dns")
	if dns == nil || dns.Kind != yaml.MappingNode {
		dns = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "dns"}
		root.Content = append(root.Content, setNode, dns)
	}
	filter := mappingValue(dns, "fake-ip-filter")
	if filter == nil || filter.Kind != yaml.SequenceNode {
		filter = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for i := 0; i+1 < len(dns.Content); i += 2 {
			if dns.Content[i].Value == "fake-ip-filter" {
				dns.Content[i+1] = filter
				break
			}
		}
		if mappingValue(dns, "fake-ip-filter") == nil {
			dns.Content = append(dns.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fake-ip-filter"}, filter)
		}
	}
	// Keep DNS AAAA and IPv6 Fake-IP behavior aligned with the root IPv6 switch.
	setScalar(dns, "ipv6", strconv.FormatBool(ipv6Enabled), "!!bool")
	if ipv6Enabled {
		setScalar(dns, "fake-ip-range6", "fdfe:dcba:9876::1/64", "!!str")
	} else {
		for i := 0; i+1 < len(dns.Content); i += 2 {
			if dns.Content[i].Value == "fake-ip-range6" {
				dns.Content = append(dns.Content[:i], dns.Content[i+2:]...)
				break
			}
		}
	}
	setScalar(dns, "fake-ip-filter-mode", "blacklist", "!!str")
	// Canonicalize the entire v2net.cc Fake-IP exception family. Keep only
	// the Mihomo wildcard form required by the control-plane hostname.
	normalizedFilter := make([]*yaml.Node, 0, len(filter.Content)+1)
	hasV2NetException := false
	for _, item := range filter.Content {
		if item.Kind == yaml.ScalarNode && isV2NetDomainPattern(item.Value) {
			if strings.EqualFold(strings.TrimSpace(item.Value), "+.v2net.cc") && !hasV2NetException {
				normalizedFilter = append(normalizedFilter, item)
				hasV2NetException = true
			}
			continue
		}
		normalizedFilter = append(normalizedFilter, item)
	}
	if !hasV2NetException {
		normalizedFilter = append(normalizedFilter, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "+.v2net.cc"})
	}
	filter.Content = normalizedFilter
	for _, pattern := range []string{"*.lan", "*.local", "geosite:private"} {
		found := false
		for _, item := range filter.Content {
			if item.Value == pattern {
				found = true
				break
			}
		}
		if !found {
			filter.Content = append(filter.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: pattern})
		}
	}

	// Canonicalize the v2net controller bypass rule as one suffix rule. The
	// suffix covers bind.v2net.cc and every other controller subdomain.
	rules := mappingValue(root, "rules")
	if rules != nil && rules.Kind != yaml.SequenceNode {
		return "", fmt.Errorf("Agent Mihomo rules 必须是数组")
	}
	if rules == nil {
		rules = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "rules"}, rules)
	}
	normalizedRules := make([]*yaml.Node, 0, len(rules.Content)+1)
	for _, item := range rules.Content {
		if item != nil && item.Kind == yaml.ScalarNode && item.Tag == "!!str" {
			parts := strings.Split(item.Value, ",")
			if len(parts) >= 3 &&
				(strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN") || strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN-SUFFIX")) &&
				strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") &&
				isV2NetDomainPattern(parts[1]) {
				continue
			}
		}
		normalizedRules = append(normalizedRules, item)
	}
	suffixRule := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "DOMAIN-SUFFIX,v2net.cc,DIRECT"}
	rules.Content = append([]*yaml.Node{suffixRule}, normalizedRules...)

	// Resolve DoH endpoint hostnames through explicit bootstrap DNS servers.
	defaultDNS := mappingValue(dns, "default-nameserver")
	if defaultDNS == nil || defaultDNS.Kind != yaml.SequenceNode {
		defaultDNS = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		found := false
		for i := 0; i+1 < len(dns.Content); i += 2 {
			if dns.Content[i].Value == "default-nameserver" {
				dns.Content[i+1] = defaultDNS
				found = true
				break
			}
		}
		if !found {
			dns.Content = append(dns.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "default-nameserver"}, defaultDNS)
		}
	}
	// Bootstrap resolvers must use encrypted DNS with literal IP endpoints.
	// This avoids plaintext bootstrap queries and hostname-resolution loops.
	filterLiteralBootstrap := func(sequence *yaml.Node, field string) error {
		kept := make([]*yaml.Node, 0, len(sequence.Content))
		for i, item := range sequence.Content {
			if item == nil || item.Kind != yaml.ScalarNode {
				return fmt.Errorf("%s[%d] 必须是 DoT 字符串", field, i)
			}
			value := strings.TrimSpace(item.Value)
			if value == "" {
				return fmt.Errorf("%s[%d] 不能为空", field, i)
			}
			endpoint := value
			if !strings.Contains(endpoint, "://") {
				if net.ParseIP(strings.Trim(endpoint, "[]")) != nil {
					if strings.Contains(endpoint, ":") && !strings.HasPrefix(endpoint, "[") {
						endpoint = "[" + endpoint + "]"
					}
					endpoint = "tls://" + endpoint
				} else {
					endpoint = "tls://" + endpoint
				}
			}
			u, err := url.Parse(endpoint)
			if err != nil || u == nil || u.Scheme != "tls" || u.Host == "" || u.User != nil ||
				u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("%s[%d] 必须是 tls:// 字面 IP 地址", field, i)
			}
			ip := net.ParseIP(u.Hostname())
			if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
				ip.IsLinkLocalMulticast() || ip.IsMulticast() {
				return fmt.Errorf("%s[%d] 必须是可路由的字面 IP，不能使用域名或本地地址", field, i)
			}
			if port := u.Port(); port != "" {
				n, err := strconv.Atoi(port)
				if err != nil || n < 1 || n > 65535 {
					return fmt.Errorf("%s[%d] 端口无效", field, i)
				}
			}
			item.Value = "tls://" + u.Host
			kept = append(kept, item)
		}
		sequence.Content = kept
		return nil
	}
	if err := filterLiteralBootstrap(defaultDNS, "dns.default-nameserver"); err != nil {
		return "", err
	}
	// Preserve an explicitly configured Master resolver pool. Defaults are
	// used only when no bootstrap resolver was supplied.
	if len(defaultDNS.Content) == 0 {
		for _, server := range mihomodns.DefaultBootstrapResolvers() {
			defaultDNS.Content = append(defaultDNS.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: server})
		}
	}

	// Resolve proxy endpoint hostnames through explicit bootstrap DNS servers rather
	// than fake-IP answers. Preserve existing entries and append missing defaults.
	proxyDNS := mappingValue(dns, "proxy-server-nameserver")
	if proxyDNS == nil || proxyDNS.Kind != yaml.SequenceNode {
		proxyDNS = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		found := false
		for i := 0; i+1 < len(dns.Content); i += 2 {
			if dns.Content[i].Value == "proxy-server-nameserver" {
				dns.Content[i+1] = proxyDNS
				found = true
				break
			}
		}
		if !found {
			dns.Content = append(dns.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "proxy-server-nameserver"}, proxyDNS)
		}
	}
	// Proxy endpoint bootstrap follows the same literal-IP-only policy.
	if err := filterLiteralBootstrap(proxyDNS, "dns.proxy-server-nameserver"); err != nil {
		return "", err
	}
	if len(proxyDNS.Content) == 0 {
		for _, server := range mihomodns.DefaultBootstrapResolvers() {
			proxyDNS.Content = append(proxyDNS.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: server})
		}
	}

	// Exclude private/local ranges from TUN route capture and also exclude literal
	// proxy endpoint IPs so TUN cannot recursively route its own upstream transport.
	excluded := []string{
		"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12",
		"192.168.0.0/16", "::1/128", "fc00::/7", "fe80::/10",
	}
	seen := make(map[string]bool, len(excluded))
	for _, cidr := range excluded {
		seen[cidr] = true
	}
	if proxies := mappingValue(root, "proxies"); proxies != nil && proxies.Kind == yaml.SequenceNode {
		for _, proxy := range proxies.Content {
			if proxy.Kind != yaml.MappingNode {
				continue
			}
			server := mappingValue(proxy, "server")
			if server == nil || server.Kind != yaml.ScalarNode {
				continue
			}
			ip := net.ParseIP(strings.Trim(server.Value, "[]"))
			if ip == nil {
				continue
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			cidr := fmt.Sprintf("%s/%d", ip.String(), bits)
			if !seen[cidr] {
				excluded = append(excluded, cidr)
				seen[cidr] = true
			}
		}
	}
	tun := mappingValue(root, "tun")
	if tun == nil || tun.Kind != yaml.MappingNode {
		tun = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "tun"}, tun)
	}
	dnsHijack := mappingValue(tun, "dns-hijack")
	if dnsHijack == nil || dnsHijack.Kind != yaml.SequenceNode {
		dnsHijack = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		found := false
		for i := 0; i+1 < len(tun.Content); i += 2 {
			if tun.Content[i].Value == "dns-hijack" {
				tun.Content[i+1] = dnsHijack
				found = true
				break
			}
		}
		if !found {
			tun.Content = append(tun.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "dns-hijack"}, dnsHijack)
		}
	}
	foundDNSHijack := false
	for _, item := range dnsHijack.Content {
		if item.Value == "any:53" {
			foundDNSHijack = true
			break
		}
	}
	if !foundDNSHijack {
		dnsHijack.Content = append(dnsHijack.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "any:53"})
	}
	// TCP DNS must be intercepted as well as UDP; otherwise clients can bypass
	// the local resolver by switching transports while TUN is enabled.
	foundTCPDNSHijack := false
	for _, item := range dnsHijack.Content {
		if item.Value == "tcp://any:53" {
			foundTCPDNSHijack = true
			break
		}
	}
	if !foundTCPDNSHijack {
		dnsHijack.Content = append(dnsHijack.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "tcp://any:53"})
	}

	routeExclude := mappingValue(tun, "route-exclude-address")
	if routeExclude == nil || routeExclude.Kind != yaml.SequenceNode {
		routeExclude = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		found := false
		for i := 0; i+1 < len(tun.Content); i += 2 {
			if tun.Content[i].Value == "route-exclude-address" {
				tun.Content[i+1] = routeExclude
				found = true
				break
			}
		}
		if !found {
			tun.Content = append(tun.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "route-exclude-address"}, routeExclude)
		}
	}
	// Remove legacy public DNS bypasses from persisted/custom TUN exclusions.
	// These addresses were previously excluded to reach bootstrap resolvers, but
	// doing so lets plaintext DNS escape the TUN. Proxy endpoint exclusions are
	// added separately above and remain intact.
	legacyDNSBypasses := map[string]bool{
		"223.5.5.5/32": true,
		"119.29.29.29/32": true,
	}
	filteredRouteExcludes := routeExclude.Content[:0]
	for _, item := range routeExclude.Content {
		// Drop malformed nil YAML nodes instead of carrying them into the
		// subsequent CIDR merge loop, which expects every entry to be non-nil.
		if item == nil {
			continue
		}
		if !legacyDNSBypasses[item.Value] {
			filteredRouteExcludes = append(filteredRouteExcludes, item)
		}
	}
	routeExclude.Content = filteredRouteExcludes
	for _, cidr := range excluded {
		found := false
		for _, item := range routeExclude.Content {
			if item.Value == cidr {
				found = true
				break
			}
		}
		if !found {
			routeExclude.Content = append(routeExclude.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: cidr})
		}
	}

	var out strings.Builder
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", fmt.Errorf("序列化 Agent Mihomo 配置失败: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("关闭 Agent YAML 编码器失败: %w", err)
	}
	return out.String(), nil
}
