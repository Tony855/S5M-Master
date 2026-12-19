package app

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// applyNativeMihomoDNS projects the native encrypted resolver policy into a
// Mihomo config. Overseas DoH uses the managed PROXY group; domestic DoT and
// bootstrap resolution use literal IPs. Agent DNS fails closed without a proxy.
func applyNativeMihomoDNS(yml string, proxyAvailable, failClosedWithoutProxy bool) (string, error) {
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(yml), &doc); err != nil {
		return "", fmt.Errorf("解析 Mihomo DNS 配置失败: %w", err)
	}
	dns, ok := doc["dns"].(map[string]any)
	if !ok {
		dns = map[string]any{"enable": true, "ipv6": true}
		doc["dns"] = dns
	}

	// Keep bootstrap resolvers independent from ordinary DNS. They resolve
	// literal-IP DoT/DoH endpoints and proxy endpoints before the proxy tunnel
	// is available, so never point them at a hostname or a local resolver port.
	dns["default-nameserver"] = []any{"tls://223.5.5.5", "tls://223.6.6.6"}
	dns["proxy-server-nameserver"] = []any{"tls://223.5.5.5", "tls://223.6.6.6"}

	if proxyAvailable {
		dns["nameserver"] = []any{
			"https://dns.cloudflare.com/dns-query#PROXY",
			"https://dns.google/dns-query#PROXY",
		}
		dns["nameserver-policy"] = map[string]any{
			"+.v2net.cc": []any{"tls://223.5.5.5", "tls://223.6.6.6"},
			"geosite:cn": []any{"tls://223.5.5.5", "tls://223.6.6.6"},
		}
	} else if failClosedWithoutProxy {
		// Never silently fall back to direct public DNS when an Agent has no
		// authorized proxy. This preserves the existing fail-closed policy.
		dns["nameserver"] = []any{"rcode://refused"}
		delete(dns, "nameserver-policy")
	} else {
		// The controller's own local Mihomo instance is not an Agent policy
		// endpoint; retain encrypted direct DNS when it has no proxy group.
		dns["nameserver"] = []any{
			"https://dns.cloudflare.com/dns-query",
			"https://dns.google/dns-query",
		}
		dns["nameserver-policy"] = map[string]any{
			"+.v2net.cc": []any{"tls://223.5.5.5", "tls://223.6.6.6"},
			"geosite:cn": []any{"tls://223.5.5.5", "tls://223.6.6.6"},
		}
	}
	// Mihomo owns answer selection; remove the legacy parallel fallback pool
	// so it cannot bypass the selected DNS egress policy.
	delete(dns, "fallback")
	delete(dns, "fallback-filter")

	out, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("序列化 Mihomo 原生 DNS 配置失败: %w", err)
	}
	return strings.TrimSpace(string(out)) + "\n", nil
}
