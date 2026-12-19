package mihomodns

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// Apply projects Mihomo's native encrypted resolver policy into a YAML document.
// It edits only dns mapping nodes so custom YAML anchors, aliases, and merge keys
// elsewhere in the operator document remain intact.
func Apply(yml string, proxyAvailable, failClosedWithoutProxy bool) (string, error) {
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

	setMappingValue(dns, "default-nameserver", stringSequence("223.5.5.5", "223.6.6.6"))
	setMappingValue(dns, "proxy-server-nameserver", stringSequence("223.5.5.5", "223.6.6.6"))
	if proxyAvailable {
		setMappingValue(dns, "nameserver", stringSequence(
			"https://dns.cloudflare.com/dns-query#PROXY",
			"https://dns.google/dns-query#PROXY",
		))
		policy := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingValue(policy, "+.v2net.cc", stringSequence("tls://dns.alidns.com", "tls://dot.pub"))
		setMappingValue(policy, "geosite:cn", stringSequence("tls://dns.alidns.com", "tls://dot.pub"))
		setMappingValue(dns, "nameserver-policy", policy)
	} else if failClosedWithoutProxy {
		setMappingValue(dns, "nameserver", stringSequence("rcode://refused"))
		deleteMappingValue(dns, "nameserver-policy")
	} else {
		setMappingValue(dns, "nameserver", stringSequence(
			"https://dns.cloudflare.com/dns-query",
			"https://dns.google/dns-query",
		))
		policy := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingValue(policy, "+.v2net.cc", stringSequence("tls://dns.alidns.com", "tls://dot.pub"))
		setMappingValue(policy, "geosite:cn", stringSequence("tls://dns.alidns.com", "tls://dot.pub"))
		setMappingValue(dns, "nameserver-policy", policy)
	}
	deleteMappingValue(dns, "fallback")
	deleteMappingValue(dns, "fallback-filter")

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return "", fmt.Errorf("序列化 Mihomo 原生 DNS 配置失败: %w", err)
	}
	return strings.TrimSpace(string(out)) + "\n", nil
}

func hasProxyGroup(root *yaml.Node) bool {
	groups := mappingValue(root, "proxy-groups")
	if groups == nil || groups.Kind != yaml.SequenceNode { return false }
	for _, group := range groups.Content {
		if group != nil && group.Kind == yaml.MappingNode {
			name := mappingValue(group, "name")
			if name != nil && name.Value == "PROXY" { return true }
		}
	}
	return false
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode { return nil }
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key { return node.Content[i+1] }
	}
	return nil
}

func setMappingValue(node *yaml.Node, key string, value *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode { return }
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key { node.Content[i+1] = value; return }
	}
	node.Content = append(node.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func deleteMappingValue(node *yaml.Node, key string) {
	if node == nil || node.Kind != yaml.MappingNode { return }
	kept := make([]*yaml.Node, 0, len(node.Content))
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key { continue }
		kept = append(kept, node.Content[i], node.Content[i+1])
	}
	node.Content = kept
}

func stringSequence(values ...string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, value := range values {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	}
	return seq
}
