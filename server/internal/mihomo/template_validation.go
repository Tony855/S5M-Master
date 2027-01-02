package mihomo

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"

	"s5m-server/internal/mihomodns"
)

func ValidateTemplateYAML(yml string) error {
	if strings.TrimSpace(yml) == "" {
		return fmt.Errorf("模板 YAML 不能为空")
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(yml), &document); err != nil {
		return fmt.Errorf("YAML 语法错误: %w", err)
	}
	if err := ValidateUniqueYAMLMappingKeys(&document); err != nil {
		return fmt.Errorf("YAML 配置存在重复或歧义键: %w", err)
	}
	var cfg map[string]any
	if err := document.Decode(&cfg); err != nil {
		return fmt.Errorf("YAML 配置结构无效: %w", err)
	}
	if len(cfg) == 0 {
		return fmt.Errorf("模板配置不能为空")
	}
	if secret, ok := cfg["secret"]; ok {
		if value, ok := secret.(string); !ok || strings.TrimSpace(value) == "" {
			return fmt.Errorf("secret 必须是非空字符串")
		}
	}
	if tun, ok := cfg["tun"]; ok {
		if _, ok := tun.(map[string]any); !ok {
			return fmt.Errorf("tun 必须是 YAML 配置块")
		}
	}
	if dns, ok := cfg["dns"]; ok {
		if _, ok := dns.(map[string]any); !ok {
			return fmt.Errorf("dns 必须是 YAML 配置块")
		}
	}
	if err := ValidateTemplateSecurity(cfg); err != nil {
		return err
	}
	return nil
}

// ValidateTemplateSecurity enforces the template's DNS and catch-all
// egress contract. It intentionally rejects implicit DIRECT fallback: a
// template may allow only the v2net suffix route and configured plaintext bootstrap IP exceptions.
// Runtime packet-level egress enforcement remains a separate requirement.

func ValidateTemplateSecurity(cfg map[string]any) error {
	if _, exists := cfg["secret"]; exists {
		return fmt.Errorf("公共模板不允许包含设备 Secret；Secret 由 Master 按设备独立注入")
	}
	if allowLAN, exists := cfg["allow-lan"]; !exists || allowLAN != false {
		return fmt.Errorf("安全模板必须设置 allow-lan: false")
	}
	controller, ok := cfg["external-controller"].(string)
	if !ok || !(strings.HasPrefix(controller, "127.0.0.1:") || strings.HasPrefix(controller, "[::1]:")) {
		return fmt.Errorf("external-controller 必须只绑定 loopback")
	}
	dns, ok := cfg["dns"].(map[string]any)
	if !ok {
		return fmt.Errorf("安全模板必须包含 dns 配置块")
	}
	if enabled, ok := dns["enable"].(bool); !ok || !enabled {
		return fmt.Errorf("安全模板必须启用 Mihomo DNS")
	}
	if respect, ok := dns["respect-rules"].(bool); !ok || !respect {
		return fmt.Errorf("dns.respect-rules 必须为 true，防止 DNS 上游绕过代理规则")
	}
	rawFakeIPFilter, ok := dns["fake-ip-filter"].([]any)
	if !ok {
		return fmt.Errorf("dns.fake-ip-filter 必须是数组，并包含唯一的 +.v2net.cc 例外")
	}
	hasCanonicalV2NetFilter := false
	for i, raw := range rawFakeIPFilter {
		pattern, ok := raw.(string)
		if !ok {
			return fmt.Errorf("dns.fake-ip-filter[%d] 必须是字符串", i)
		}
		if isV2NetDomainPattern(pattern) {
			if strings.TrimSpace(pattern) != "+.v2net.cc" || hasCanonicalV2NetFilter {
				return fmt.Errorf("dns.fake-ip-filter 中 v2net.cc 域名族只能保留一个 +.v2net.cc")
			}
			hasCanonicalV2NetFilter = true
		}
	}
	if !hasCanonicalV2NetFilter {
		return fmt.Errorf("dns.fake-ip-filter 必须包含 +.v2net.cc 控制端域名例外")
	}
	listen, ok := dns["listen"].(string)
	if !ok {
		return fmt.Errorf("dns.listen 必须显式设置为 loopback 地址")
	}
	listenHost, _, err := net.SplitHostPort(listen)
	if err != nil || net.ParseIP(strings.Trim(listenHost, "[]")) == nil || !net.ParseIP(strings.Trim(listenHost, "[]")).IsLoopback() {
		return fmt.Errorf("dns.listen 必须只绑定 127.0.0.1 或 ::1")
	}
	if _, exists := dns["fallback"]; exists {
		return fmt.Errorf("dns.fallback 不受 S5M DNS 策略支持；请将解析器配置在 dns.nameserver")
	}
	if _, exists := dns["fallback-filter"]; exists {
		return fmt.Errorf("dns.fallback-filter 不受 S5M DNS 策略支持；请移除该字段")
	}
	for _, key := range []string{"nameserver", "default-nameserver", "proxy-server-nameserver"} {
		if raw, exists := dns[key]; exists {
			items, ok := raw.([]any)
			if !ok {
				return fmt.Errorf("dns.%s 必须是数组", key)
			}
			for i, item := range items {
				endpoint, ok := item.(string)
				if !ok {
					return fmt.Errorf("dns.%s[%d] 必须是字符串", key, i)
				}
				if key == "nameserver" && strings.EqualFold(strings.TrimSpace(endpoint), "rcode://refused") {
					if len(items) != 1 {
						return fmt.Errorf("dns.nameserver 的 rcode://refused 必须单独作为唯一默认项")
					}
					continue
				}
				if key == "default-nameserver" || key == "proxy-server-nameserver" {
					parsed, err := mihomodns.ParseBootstrapResolvers(endpoint)
					if err != nil || len(parsed) != 1 {
						return fmt.Errorf("dns.%s[%d] 必须是明文字面 IP bootstrap resolver", key, i)
					}
				 } else {
					if isLocalDNSEndpoint(endpoint) {
						return fmt.Errorf("dns.%s[%d] 不允许使用 loopback 或 link-local DNS 上游", key, i)
					}
					parsed, err := mihomodns.ParseDefaultNameserverResolvers(endpoint)
					if err != nil || len(parsed) != 1 {
						return fmt.Errorf("dns.%s[%d] 必须使用明文 IP、UDP 或 TCP DNS", key, i)
					}
				}
			}
		}
	}
	if raw, exists := dns["nameserver-policy"]; exists {
		policies, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("dns.nameserver-policy 必须是对象")
		}
		for policy, rawEndpoints := range policies {
			items, ok := rawEndpoints.([]any)
			if !ok {
				if endpoint, scalarOK := rawEndpoints.(string); scalarOK {
					items = []any{endpoint}
				} else {
					return fmt.Errorf("dns.nameserver-policy[%s] 必须是明文 DNS 地址或数组", policy)
				}
			}
			for i, item := range items {
				endpoint, ok := item.(string)
				if !ok {
					return fmt.Errorf("dns.nameserver-policy[%s][%d] 必须是字符串", policy, i)
				}
				if isLocalDNSEndpoint(endpoint) {
					return fmt.Errorf("dns.nameserver-policy[%s][%d] 不允许使用 loopback 或 link-local DNS 上游", policy, i)
				}
				if parsed, err := mihomodns.ParseDefaultNameserverResolvers(endpoint); err != nil || len(parsed) != 1 {
					return fmt.Errorf("dns.nameserver-policy[%s][%d] 必须使用明文 IP、UDP 或 TCP DNS", policy, i)
				}
			}
		}
	}
	if err := ValidateProxyGroups(cfg); err != nil {
		return err
	}
	rules, ok := cfg["rules"].([]any)
	if !ok || len(rules) == 0 {
		return fmt.Errorf("安全模板必须包含非空 rules 数组")
	}
	last, ok := rules[len(rules)-1].(string)
	if !ok || strings.TrimSpace(last) != "MATCH,REJECT" {
		return fmt.Errorf("安全模板最后一条规则必须是 MATCH,REJECT，禁止隐式直连兜底")
	}
	for i, raw := range rules {
		rule, ok := raw.(string)
		if !ok {
			return fmt.Errorf("rules[%d] 必须是字符串", i)
		}
		if strings.EqualFold(strings.TrimSpace(rule), "MATCH,REJECT") {
			continue
		}
		parts := strings.Split(rule, ",")
		if len(parts) < 3 {
			return fmt.Errorf("rules[%d] 格式无效", i)
		}
		target := strings.TrimSpace(parts[2])
		if strings.EqualFold(target, "DIRECT") {
			allowedBootstrap := len(parts) == 4 && strings.EqualFold(strings.TrimSpace(parts[0]), "IP-CIDR") &&
				(strings.TrimSpace(parts[1]) == "223.5.5.5/32" || strings.TrimSpace(parts[1]) == "223.6.6.6/32") &&
				strings.EqualFold(strings.TrimSpace(parts[3]), "no-resolve")
			allowedControllerDomainFamily := len(parts) == 3 &&
				strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN-SUFFIX") &&
				strings.EqualFold(strings.TrimSpace(parts[1]), "v2net.cc")
			if !allowedBootstrap && !allowedControllerDomainFamily {
				return fmt.Errorf("rules[%d] 存在未授权 DIRECT；仅允许 v2net.cc 域名后缀和指定明文 bootstrap IP 例外", i)
			}
		}
	}
	return nil
}


// ValidateProxyGroups rejects DIRECT as a proxy-group member. A rule can
// target a named group rather than DIRECT while that group (or a nested group)
// still selects DIRECT, bypassing the explicit rule-target check above. Reject
// the primitive at every group depth so no rule can indirectly select it.

func ValidateProxyGroups(cfg map[string]any) error {
	raw, exists := cfg["proxy-groups"]
	if !exists {
		return nil
	}
	groups, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("proxy-groups 必须是数组")
	}
	seenNames := make(map[string]struct{}, len(groups))
	for i, rawGroup := range groups {
		group, ok := rawGroup.(map[string]any)
		if !ok {
			return fmt.Errorf("proxy-groups[%d] 必须是对象", i)
		}
		name, ok := group["name"].(string)
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("proxy-groups[%d].name 必须是非空字符串", i)
		}
		name = strings.TrimSpace(name)
		if _, exists := seenNames[name]; exists {
			return fmt.Errorf("proxy-groups 存在重复名称 %q", name)
		}
		seenNames[name] = struct{}{}
		membersRaw, exists := group["proxies"]
		if !exists {
			continue
		}
		members, ok := membersRaw.([]any)
		if !ok {
			return fmt.Errorf("proxy-groups[%d].proxies 必须是数组", i)
		}
		for j, rawMember := range members {
			member, ok := rawMember.(string)
			if !ok || strings.TrimSpace(member) == "" {
				return fmt.Errorf("proxy-groups[%d].proxies[%d] 必须是非空字符串", i, j)
			}
			if strings.EqualFold(strings.TrimSpace(member), "DIRECT") {
				return fmt.Errorf("proxy-groups[%d] (%s) 包含 DIRECT 成员，可能通过规则间接绕过出口限制", i, name)
			}
		}
	}
	return nil
}


func isLocalDNSEndpoint(endpoint string) bool {
	value := strings.TrimSpace(endpoint)
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || u == nil { return false }
		value = u.Host
	}
	host := value
	if parsed, port, err := net.SplitHostPort(value); err == nil {
		host = parsed
		if port == "6053" || port == "6054" { return true }
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
}

func IsEncryptedDNSEndpoint(endpoint string) bool {
	value := strings.TrimSpace(strings.ToLower(endpoint))
	return strings.HasPrefix(value, "tls://") ||
		strings.HasPrefix(value, "https://") ||
		strings.HasPrefix(value, "quic://")
}


func IsLiteralEncryptedBootstrapDNSEndpoint(endpoint string) bool {
	value := strings.TrimSpace(endpoint)
	if !strings.HasPrefix(strings.ToLower(value), "tls://") {
		return false
	}
	host := strings.TrimPrefix(value, "tls://")
	if parsedHost, _, err := net.SplitHostPort(host); err == nil {
		host = parsedHost
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast()
}

