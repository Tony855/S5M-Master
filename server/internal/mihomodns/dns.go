package mihomodns

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Apply enforces S5M's native Mihomo DNS policy while preserving the
// administrator-configured resolver pool. Plain IP/UDP/TCP resolvers default to
// DIRECT; encrypted DoH/DoT/DoQ resolvers default to PROXY. Bootstrap resolvers
// stay separate and resolve proxy/controller endpoint hostnames.
var defaultBootstrapResolvers = []string{"tls://223.5.5.5", "tls://223.6.6.6"}
var defaultNameserverResolvers = []string{
	"https://cloudflare-dns.com/dns-query",
	"https://dns.google/dns-query",
	"https://dns.quad9.net/dns-query",
}

// DefaultBootstrapResolvers returns a copy of the built-in literal-IP DoT bootstrap pool.
func DefaultBootstrapResolvers() []string { return append([]string(nil), defaultBootstrapResolvers...) }

// DefaultNameserverResolvers returns a copy of the Master-managed client DNS resolver pool.
func DefaultNameserverResolvers() []string { return append([]string(nil), defaultNameserverResolvers...) }

// ParseDefaultNameserverResolvers validates Master-managed plaintext IP or encrypted DoH/DoT/DoQ endpoints.
// Values are newline/comma/semicolon separated; proxy routing is applied later by ApplyWithDNSSettings.
func ParseDefaultNameserverResolvers(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ';' })
	if len(parts) == 0 && strings.TrimSpace(raw) == "" { return DefaultNameserverResolvers(), nil }
	if len(parts) == 0 || len(parts) > 8 { return nil, fmt.Errorf("普通 DNS 上游必须配置 1 到 8 个地址") }
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for i, part := range parts {
		endpoint := strings.TrimSpace(part)
		if endpoint == "" || strings.ContainsAny(endpoint, " \t") {
			return nil, fmt.Errorf("普通 DNS 上游[%d] 地址无效", i)
		}
		selector := ""
		if hash := strings.LastIndex(endpoint, "#"); hash >= 0 {
			selector = strings.ToUpper(strings.TrimSpace(endpoint[hash+1:]))
			endpoint = strings.TrimSpace(endpoint[:hash])
			if selector != "DIRECT" && selector != "PROXY" {
				return nil, fmt.Errorf("普通 DNS 上游[%d] 只允许使用 #DIRECT 或 #PROXY 出口策略", i)
			}
		}
		canonical := ""
		lower := strings.ToLower(endpoint)
		if strings.HasPrefix(lower, "udp://") || strings.HasPrefix(lower, "tcp://") {
			u, err := url.Parse(endpoint)
			if err != nil || u == nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				return nil, fmt.Errorf("普通 DNS 上游[%d] UDP/TCP 地址无效", i)
			}
			host, err := parseLiteralDNSHostPort(u.Host)
			if err != nil { return nil, fmt.Errorf("普通 DNS 上游[%d] 必须使用 IP 字面地址", i) }
			canonical = strings.ToLower(u.Scheme) + "://" + host
		} else if strings.Contains(endpoint, "://") {
			u, err := url.Parse(endpoint)
			if err != nil || u == nil || (u.Scheme != "https" && u.Scheme != "tls" && u.Scheme != "quic") ||
				u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
				return nil, fmt.Errorf("普通 DNS 上游[%d] 必须是有效的 DoH/DoT/DoQ 地址或普通 IP 地址", i)
			}
			if (u.Scheme == "tls" || u.Scheme == "quic") && (u.Path != "" || u.RawQuery != "") {
				return nil, fmt.Errorf("普通 DNS 上游[%d] 的 DoT/DoQ 地址不能包含路径或查询参数", i)
			}
			if port := u.Port(); port != "" {
				n, err := strconv.Atoi(port)
				if err != nil || n < 1 || n > 65535 { return nil, fmt.Errorf("普通 DNS 上游[%d] 端口无效", i) }
			}
			canonical = u.String()
		} else {
			host, err := parseLiteralDNSHostPort(endpoint)
			if err != nil { return nil, fmt.Errorf("普通 DNS 上游[%d] 必须是 IP 字面地址或 DoH/DoT/DoQ 地址", i) }
			canonical = host
		}
		if selector != "" { canonical += "#" + selector }
		key := strings.ToLower(canonical)
		if _, ok := seen[key]; ok { continue }
		seen[key] = struct{}{}
		out = append(out, canonical)
	}
	if len(out) == 0 { return nil, fmt.Errorf("普通 DNS 上游至少需要一个唯一地址") }
	return out, nil
}

// parseLiteralDNSHostPort accepts a literal IPv4/IPv6 address, optionally with a port.
func parseLiteralDNSHostPort(raw string) (string, error) {
	host, port := raw, ""
	if strings.HasPrefix(raw, "[") {
		h, p, err := net.SplitHostPort(raw)
		if err == nil { host, port = h, p
		} else if strings.HasSuffix(raw, "]") { host = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
		} else { return "", err }
	} else if net.ParseIP(raw) == nil {
		h, p, err := net.SplitHostPort(raw)
		if err != nil { return "", fmt.Errorf("不是有效的 IP 地址") }
		host, port = h, p
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() { return "", fmt.Errorf("不是可用的 IP 字面地址") }
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 { return "", fmt.Errorf("端口无效") }
	}
	if port != "" { return net.JoinHostPort(ip.String(), port), nil }
	return ip.String(), nil
}

// ParseBootstrapResolvers validates the Master-managed DoT bootstrap pool.
// Values are newline/comma/semicolon separated literal IP endpoints.
func ParseBootstrapResolvers(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ';' })
	if len(parts) == 0 && strings.TrimSpace(raw) == "" {
		return append([]string(nil), defaultBootstrapResolvers...), nil
	}
	if len(parts) == 0 || len(parts) > 4 { return nil, fmt.Errorf("bootstrap DNS 必须配置 1 到 4 个 DoT IP 上游") }
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for i, part := range parts {
		endpoint := strings.TrimSpace(part)
		u, err := url.Parse(endpoint)
		if err != nil || u == nil || u.Scheme != "tls" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("bootstrap DNS[%d] 必须是 tls:// 字面 IP 地址", i)
		}
		ip := net.ParseIP(u.Hostname())
		if ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			return nil, fmt.Errorf("bootstrap DNS[%d] 必须是可路由的字面 IP，不能使用域名或本地地址", i)
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 { return nil, fmt.Errorf("bootstrap DNS[%d] 端口无效", i) }
		}
		canonical := "tls://" + u.Host
		if _, ok := seen[canonical]; ok { continue }
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	if len(out) == 0 { return nil, fmt.Errorf("bootstrap DNS 至少需要一个唯一上游") }
	return out, nil
}

// Apply retains the default pool for callers without a Master settings snapshot.
func Apply(yml string, proxyAvailable, failClosedWithoutProxy bool) (string, error) {
	return ApplyWithBootstrap(yml, proxyAvailable, failClosedWithoutProxy, defaultBootstrapResolvers)
}

func ensureBootstrapDirectRules(root *yaml.Node, bootstrapResolvers []string) error {
	rules := mappingValue(root, "rules")
	if rules == nil {
		rules = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		setMappingValue(root, "rules", rules)
	}
	if rules.Kind != yaml.SequenceNode {
		return fmt.Errorf("Mihomo 配置 rules 必须是数组")
	}
	desired := make(map[string]struct{}, len(bootstrapResolvers))
	desiredRules := make([]string, 0, len(bootstrapResolvers))
	for _, endpoint := range bootstrapResolvers {
		u, err := url.Parse(endpoint)
		if err != nil || u == nil {
			return fmt.Errorf("Bootstrap DNS 地址无效，无法生成直连路由规则")
		}
		ip := net.ParseIP(u.Hostname())
		if ip == nil {
			return fmt.Errorf("Bootstrap DNS 必须使用字面 IP，无法生成直连路由规则")
		}
		bits := 128
		ruleType := "IP-CIDR6"
		if ipv4 := ip.To4(); ipv4 != nil {
			ip = ipv4
			bits = 32
			ruleType = "IP-CIDR"
		}
		rule := fmt.Sprintf("%s,%s/%d,DIRECT,no-resolve", ruleType, ip.String(), bits)
		if _, exists := desired[rule]; !exists {
			desired[rule] = struct{}{}
			desiredRules = append(desiredRules, rule)
		}
	}
	// The starter template contains the built-in Bootstrap IP exceptions.
	// Drop either default exception when the Master pool no longer contains it.
	retiredDefaults := map[string]struct{}{
		"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve": {},
		"IP-CIDR,223.6.6.6/32,DIRECT,no-resolve": {},
	}
	filtered := make([]*yaml.Node, 0, len(rules.Content))
	for _, item := range rules.Content {
		value := ""
		if item != nil && item.Kind == yaml.ScalarNode {
			value = strings.TrimSpace(item.Value)
		}
		// Rebuild every currently managed Bootstrap rule at the top in the
		// exact Master input order; this also removes stale built-in defaults.
		if _, managed := desired[value]; managed {
			continue
		}
		if _, retired := retiredDefaults[value]; retired {
			continue
		}
		filtered = append(filtered, item)
	}
	prepend := make([]*yaml.Node, 0, len(desiredRules))
	for _, rule := range desiredRules {
		prepend = append(prepend, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: rule})
	}
	// Keep the canonical v2net DIRECT suffix rule first; Bootstrap exceptions
	// follow it and still precede all ordinary routing rules.
	ordered := make([]*yaml.Node, 0, len(prepend)+len(filtered))
	inserted := false
	for _, item := range filtered {
		ordered = append(ordered, item)
		if !inserted && item != nil && item.Kind == yaml.ScalarNode &&
			strings.EqualFold(strings.TrimSpace(item.Value), "DOMAIN-SUFFIX,v2net.cc,DIRECT") {
			ordered = append(ordered, prepend...)
			inserted = true
		}
	}
	if !inserted {
		ordered = append(prepend, ordered...)
	}
	rules.Content = ordered
	return nil
}

// ApplyWithDNSSettings makes the Master default resolver pool authoritative after any
// per-node YAML merge. Plain IP/UDP/TCP resolvers use DIRECT by default; encrypted
// resolvers use PROXY. Explicit nameserver-policy entries follow the same routing rules.
func ApplyWithDNSSettings(yml string, proxyAvailable, failClosedWithoutProxy bool, bootstrapResolvers, ordinaryResolvers []string) (string, error) {
	validated, err := ParseDefaultNameserverResolvers(strings.Join(ordinaryResolvers, "\n"))
	if err != nil { return "", err }
	validatedBootstrap, err := ParseBootstrapResolvers(strings.Join(bootstrapResolvers, "\n"))
	if err != nil { return "", err }
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yml), &doc); err != nil { return "", fmt.Errorf("解析 Mihomo DNS 配置失败: %w", err) }
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode { return "", fmt.Errorf("Mihomo 配置根节点必须是对象") }
	root := doc.Content[0]
	dns := mappingValue(root, "dns")
	if dns == nil {
		dns = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingValue(root, "dns", dns)
	}
	if dns.Kind != yaml.MappingNode { return "", fmt.Errorf("Mihomo 配置 dns 必须是对象") }
	setMappingValue(dns, "nameserver", stringSequence(validated...))
	if err := ensureBootstrapDirectRules(root, validatedBootstrap); err != nil { return "", err }
	prepared, err := yaml.Marshal(&doc)
	if err != nil { return "", fmt.Errorf("序列化主控 DNS 默认上游失败: %w", err) }
	return ApplyWithBootstrap(string(prepared), proxyAvailable, failClosedWithoutProxy, validatedBootstrap)
}

func ApplyWithBootstrap(yml string, proxyAvailable, failClosedWithoutProxy bool, bootstrapResolvers []string) (string, error) {
	validated, err := ParseBootstrapResolvers(strings.Join(bootstrapResolvers, "\n"))
	if err != nil { return "", err }
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yml), &doc); err != nil {
		return "", fmt.Errorf("解析 Mihomo DNS 配置失败: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("Mihomo 配置根节点必须是对象")
	}
	root := doc.Content[0]
	proxyAvailable = proxyAvailable && hasProxyGroup(root)
	dns := mappingValue(root, "dns")
	if dns == nil {
		dns = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingValue(root, "dns", dns)
	}
	if dns.Kind != yaml.MappingNode {
		return "", fmt.Errorf("Mihomo 配置 dns 必须是对象")
	}
	// Mihomo DNS is the only supported client resolver path. A saved node
	// document must not disable it when the Master rebuilds a candidate.
	setMappingValue(dns, "enable", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})

	// Bootstrap is deliberately independent of ordinary client DNS. These
	// literal-IP DoT endpoints prevent hostname and proxy-resolution loops.
	setMappingValue(dns, "default-nameserver", directSelectorSequence(validated...))
	setMappingValue(dns, "proxy-server-nameserver", directSelectorSequence(validated...))

	configuredNameservers := mappingValue(dns, "nameserver")
	configuredPolicy := mappingValue(dns, "nameserver-policy")

	// DNS resolution is always outside the proxy tunnel. This applies to
	// plaintext and encrypted resolvers alike, including per-domain policies.
	// Keep the explicit refusal sentinel when the administrator configured it.
	if isRefusedNameserver(configuredNameservers) {
		setMappingValue(dns, "nameserver", stringSequence("rcode://refused"))
	} else {
		servers, err := directRoutedSequence(configuredNameservers, "dns.nameserver")
		if err != nil { return "", err }
		if len(servers.Content) == 0 {
			setMappingValue(dns, "nameserver", stringSequence("rcode://refused"))
		} else {
			setMappingValue(dns, "nameserver", servers)
		}
	}
	policy, err := directRoutedPolicy(configuredPolicy)
	if err != nil { return "", err }
	if policy == nil || len(policy.Content) == 0 {
		deleteMappingValue(dns, "nameserver-policy")
	} else {
		setMappingValue(dns, "nameserver-policy", policy)
	}
	// Mihomo fallback is a second resolver pool and can bypass the managed
	// upstream policy. S5M uses one configured nameserver pool only.
	deleteMappingValue(dns, "fallback")
	deleteMappingValue(dns, "fallback-filter")

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return "", fmt.Errorf("序列化 Mihomo 原生 DNS 配置失败: %w", err)
	}
	return strings.TrimSpace(string(out)) + "\n", nil
}

// directSelectorSequence pins every bootstrap resolver to DIRECT.
func directSelectorSequence(values ...string) *yaml.Node {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" { continue }
		if hash := strings.LastIndex(value, "#"); hash >= 0 { value = strings.TrimSpace(value[:hash]) }
		out = append(out, value+"#DIRECT")
	}
	return stringSequence(out...)
}

// directRoutedSequence validates resolver endpoints and overrides any legacy
// #PROXY selector so no DNS query can enter a proxy tunnel.
func directRoutedSequence(node *yaml.Node, field string) (*yaml.Node, error) {
	out, err := proxyRoutedSequence(node, field)
	if err != nil { return nil, err }
	for _, item := range out.Content {
		value := strings.TrimSpace(item.Value)
		if hash := strings.LastIndex(value, "#"); hash >= 0 { value = strings.TrimSpace(value[:hash]) }
		item.Value = value + "#DIRECT"
	}
	return out, nil
}

func directRoutedPolicy(node *yaml.Node) (*yaml.Node, error) {
	if node == nil { return nil, nil }
	if node.Kind != yaml.MappingNode { return nil, fmt.Errorf("dns.nameserver-policy 必须是对象") }
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key == nil || key.Kind != yaml.ScalarNode { return nil, fmt.Errorf("dns.nameserver-policy 的键必须是字符串") }
		if isV2NetDNSPolicyKey(key.Value) { continue }
		seq, err := directRoutedSequence(value, "dns.nameserver-policy."+key.Value)
		if err != nil { return nil, err }
		if len(seq.Content) == 0 { continue }
		out.Content = append(out.Content, key, seq)
	}
	return out, nil
}

// isRefusedNameserver reports the exact single-entry catch-all refusal sentinel.
func isRefusedNameserver(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.ScalarNode {
		return strings.EqualFold(strings.TrimSpace(node.Value), "rcode://refused")
	}
	return node.Kind == yaml.SequenceNode && len(node.Content) == 1 &&
		node.Content[0] != nil && node.Content[0].Kind == yaml.ScalarNode &&
		strings.EqualFold(strings.TrimSpace(node.Content[0].Value), "rcode://refused")
}

// proxyRoutedSequence validates configured DNS upstreams and adds an explicit
// #DIRECT selector for plaintext IP/UDP/TCP or #PROXY for encrypted DNS. Obsolete
// SmartDNS loopback listeners are discarded rather than treated as usable upstreams.
func proxyRoutedSequence(node *yaml.Node, field string) (*yaml.Node, error) {
	out := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if node == nil || node.Tag == "!!null" {
		return out, nil
	}
	// Existing node configurations may encode one resolver as a scalar, while
	// newer UI-generated configurations use a sequence. Normalize both forms.
	if node.Kind == yaml.ScalarNode {
		value := strings.TrimSpace(node.Value)
		if value == "" {
			return out, nil
		}
		node = stringSequence(value)
	}
	if node.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("%s 必须是字符串或数组", field)
	}
	for i, item := range node.Content {
		if item == nil || item.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("%s[%d] 必须是字符串", field, i)
		}
		value := strings.TrimSpace(item.Value)
		if value == "" {
			return nil, fmt.Errorf("%s[%d] 不能为空", field, i)
		}
		// Remove the retired SmartDNS local listener. It is not a fallback.
		if strings.HasPrefix(value, "127.0.0.1:6053") ||
			strings.HasPrefix(value, "127.0.0.1:6054") ||
			strings.HasPrefix(value, "localhost:6053") ||
			strings.HasPrefix(value, "localhost:6054") {
			continue
		}
		selector := ""
		if hash := strings.LastIndex(value, "#"); hash >= 0 {
			selector = strings.ToUpper(strings.TrimSpace(value[hash+1:]))
			value = strings.TrimSpace(value[:hash])
			if selector != "DIRECT" && selector != "PROXY" {
				return nil, fmt.Errorf("%s[%d] 只允许使用 #DIRECT 或 #PROXY 出口策略", field, i)
			}
		}
		if isPlaintextMihomoDNSEndpoint(value) {
			if selector == "" { selector = "DIRECT" }
		} else if isEncryptedMihomoDNSEndpoint(value) {
			if selector == "" { selector = "PROXY" }
		} else {
			return nil, fmt.Errorf("%s[%d] 必须使用 IP 字面地址或 DoH/DoT/DoQ 上游", field, i)
		}
		value += "#" + selector
		out.Content = append(out.Content, &yaml.Node{
			Kind: yaml.ScalarNode, Tag: "!!str", Value: value,
		})
	}
	return out, nil
}

func proxyRoutedPolicy(node *yaml.Node) (*yaml.Node, error) {
	if node == nil {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("dns.nameserver-policy 必须是对象")
	}
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key == nil || key.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("dns.nameserver-policy 的键必须是字符串")
		}
		// v2net.cc and the controller hostname use the ordinary routing
		// table's DIRECT exception, never a dedicated DNS resolver policy.
		if isV2NetDNSPolicyKey(key.Value) { continue }
		seq, err := policyValueSequence(value, "dns.nameserver-policy."+key.Value)
		if err != nil {
			return nil, err
		}
		if len(seq.Content) == 0 {
			continue
		}
		out.Content = append(out.Content, key, seq)
	}
	return out, nil
}

func isV2NetDNSPolicyKey(raw string) bool {
	key := strings.ToLower(strings.TrimSpace(raw))
	key = strings.TrimPrefix(key, "+.")
	key = strings.TrimPrefix(key, "*.")
	key = strings.TrimPrefix(key, ".")
	return key == "v2net.cc" || strings.HasSuffix(key, ".v2net.cc")
}

func policyValueSequence(node *yaml.Node, field string) (*yaml.Node, error) {
	if node == nil {
		return nil, fmt.Errorf("%s 不能为空", field)
	}
	if node.Kind == yaml.ScalarNode {
		node = stringSequence(node.Value)
	}
	return proxyRoutedSequence(node, field)
}

func hasProxyGroup(root *yaml.Node) bool {
	groups := mappingValue(root, "proxy-groups")
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return false
	}
	for _, group := range groups.Content {
		if group != nil && group.Kind == yaml.MappingNode {
			name := mappingValue(group, "name")
			if name != nil && name.Value == "PROXY" {
				return true
			}
		}
	}
	return false
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func setMappingValue(node *yaml.Node, key string, value *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content[i+1] = value
			return
		}
	}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func deleteMappingValue(node *yaml.Node, key string) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	kept := make([]*yaml.Node, 0, len(node.Content))
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			continue
		}
		kept = append(kept, node.Content[i], node.Content[i+1])
	}
	node.Content = kept
}

func stringSequence(values ...string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, value := range values {
		seq.Content = append(seq.Content, &yaml.Node{
			Kind: yaml.ScalarNode, Tag: "!!str", Value: value,
		})
	}
	return seq
}

func isPlaintextMihomoDNSEndpoint(endpoint string) bool {
	value := strings.TrimSpace(endpoint)
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "udp://") || strings.HasPrefix(lower, "tcp://") {
		u, err := url.Parse(value)
		if err != nil || u == nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" { return false }
		_, err = parseLiteralDNSHostPort(u.Host)
		return err == nil
	}
	_, err := parseLiteralDNSHostPort(value)
	return err == nil
}

func isEncryptedMihomoDNSEndpoint(endpoint string) bool {
	value := strings.TrimSpace(strings.ToLower(endpoint))
	return strings.HasPrefix(value, "tls://") ||
		strings.HasPrefix(value, "https://") ||
		strings.HasPrefix(value, "quic://")
}
