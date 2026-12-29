package app

import (
	"strings"

	"gopkg.in/yaml.v3"

	"s5m-server/internal/mihomo"
)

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

func marshalProxiesWithoutAliases(proxies []proxyOut) ([]byte, error) {
	return yaml.Marshal(proxies)
}

func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n") + "\n"
}

func normalizeAgentProxyConfig(yml string) (string, error) {
    return mihomo.NormalizeAgentProxyConfig(yml)
}
