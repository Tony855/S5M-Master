package main

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// isRouterOSRuntime is intentionally based on the image's explicit build-time
// environment marker, not a heuristic such as CPU architecture.
func isRouterOSRuntime() bool {
	return strings.TrimSpace(os.Getenv("S5M_ROUTEROS")) == "1"
}

// validateAgentYAMLMappingKeys rejects ambiguous mappings, including nested ones.
// The visited set also makes recursive YAML aliases safe to inspect.
func validateAgentYAMLMappingKeys(node *yaml.Node) error {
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
					return fmt.Errorf("YAML mapping key 必须是标量")
				}
				if key.Tag == "!!merge" || key.Value == "<<" {
					return fmt.Errorf("不允许 YAML merge key，避免别名覆盖配置")
				}
				identity := key.Tag + "\x00" + key.Value
				if _, ok := seen[identity]; ok {
					return fmt.Errorf("YAML 存在重复键 %q", key.Value)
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

// normalizeRouterOSRuntimeYAML applies the RouterOS capability boundary to a
// runtime copy of controller YAML. The exact controller payload is retained
// separately for WebSocket SHA-256 acknowledgement.
func normalizeRouterOSRuntimeYAML(data []byte) ([]byte, error) {
	return normalizeRouterOSRuntimeYAMLWithCapability(data, routerOSTUNCreationCapabilityProbe())
}

func validateRouterOSTUNCapability() error {
	if isRouterOSRuntime() && !routerOSTUNCapabilityProbe() {
		return fmt.Errorf("RouterOS managed gVisor TUN interface is not active with the expected 198.18.0.1/30 address")
	}
	return nil
}

// normalizeRouterOSRuntimeYAMLWithCapability is the deterministic policy
// layer. Production callers use normalizeRouterOSRuntimeYAML, which requires the live
// managed gVisor TUN interface before accepting a replacement runtime config.
func normalizeRouterOSRuntimeYAMLWithCapability(data []byte, tunSupported bool) ([]byte, error) {
	if !tunSupported {
		return nil, fmt.Errorf("RouterOS 容器缺少可用的 /dev/net/tun 或 TUNSETIFF 权限，拒绝启用透明代理")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析 YAML 失败: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("配置根节点必须是 YAML mapping")
	}
	if err := validateAgentYAMLMappingKeys(&doc); err != nil {
		return nil, fmt.Errorf("配置包含歧义: %w", err)
	}

	var config map[string]interface{}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("读取 RouterOS 运行配置失败: %w", err)
	}
	if config == nil {
		return nil, fmt.Errorf("RouterOS 运行配置为空")
	}
	ipv6Requested := routerOSConfigRequestsIPv6(config)
	if ipv6Requested && !routerOSManagedIPv6DataplaneProbe() {
		return nil, fmt.Errorf("RouterOS IPv6 双栈数据面尚未就绪（VETH、TUN、策略路由或转发缺失），拒绝降级为 IPv4-only")
	}

	rawTUN, tunExists := config["tun"]
	tun, ok := rawTUN.(map[string]interface{})
	if !ok {
		if tunExists {
			return nil, fmt.Errorf("tun 配置必须是 mapping")
		}
		tun = map[string]interface{}{}
	}
	blockedTUNKeys := map[string]bool{
		"auto-route": true,
		"auto-redirect": true,
		"auto-detect-interface": true,
		"route-exclude-address": true,
	}
	if !ipv6Requested { blockedTUNKeys["route-exclude-address6"] = true }
	for key := range blockedTUNKeys {
		delete(tun, key)
	}
	// RouterOS uses an explicitly managed Linux TUN device. Mihomo must
	// never install routes or redirect rules itself; RouterOS/Agent own steering.
	tun["enable"] = true
	tun["device"] = "mihomo-tun"
	tun["stack"] = "gvisor"
	tun["auto-route"] = false
	tun["auto-redirect"] = false
	tun["auto-detect-interface"] = false
	tun["strict-route"] = false
	if ipv6Requested {
		tun["inet6-address"] = []interface{}{"fdfe:dcba:9876:1::1/126"}
	} else {
		delete(tun, "inet6-address")
	}
	// Redirect external UDP/TCP DNS from forwarded LAN clients into Mihomo.
	// RouterOS clients use the dedicated LAN DNS listener below for ordinary DNS.
	tun["dns-hijack"] = []interface{}{"any:53", "tcp://any:53"}
	config["tun"] = tun

	rawDNS, dnsExists := config["dns"]
	dns, ok := rawDNS.(map[string]interface{})
	if !ok {
		if dnsExists {
			return nil, fmt.Errorf("Mihomo dns 配置必须是 mapping")
		}
		dns = map[string]interface{}{}
	}
	// Expose Mihomo DNS only on the dedicated LAN VETH address. Agent
	// control-plane DNS uses the container system resolver independently, so
	// the Agent can recover while this data-plane service is stopped.
	dns["enable"] = true
	if ipv6Requested {
		dns["ipv6"] = true
		if value, exists := dns["fake-ip-range6"]; !exists || strings.TrimSpace(fmt.Sprint(value)) == "" {
			dns["fake-ip-range6"] = "fdfe:dcba:9876::1/64"
		}
		dns["listen"] = "[::]:53"
		config["ipv6"] = true
	} else {
		dns["ipv6"] = false
		delete(dns, "fake-ip-range6")
		dns["listen"] = "192.168.16.254:53"
		config["ipv6"] = false
	}
	config["dns"] = dns

	if _, err := ensureV2NetDNSBootstrap(config); err != nil {
		return nil, fmt.Errorf("强制启用 RouterOS v2net.cc DNS 引导失败: %w", err)
	}
	ensureV2NetDirectRule(config)

	out, err := yaml.Marshal(config)
	if err != nil {
		return nil, fmt.Errorf("序列化 RouterOS 安全配置失败: %w", err)
	}
	return out, nil
}


func routerOSConfigRequestsIPv6(config map[string]interface{}) bool {
	if enabled, ok := config["ipv6"].(bool); ok && enabled { return true }
	if tun, ok := config["tun"].(map[string]interface{}); ok {
		if value, exists := tun["inet6-address"]; exists && strings.TrimSpace(fmt.Sprint(value)) != "" { return true }
		if value, exists := tun["route-exclude-address6"]; exists && strings.TrimSpace(fmt.Sprint(value)) != "" { return true }
	}
	dns, ok := config["dns"].(map[string]interface{})
	if !ok { return false }
	if enabled, ok := dns["ipv6"].(bool); ok && enabled { return true }
	if value, exists := dns["fake-ip-range6"]; exists && strings.TrimSpace(fmt.Sprint(value)) != "" { return true }
	return false
}
