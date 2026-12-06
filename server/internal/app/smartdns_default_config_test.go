package app

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func readAgentDNSDefault(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read default Agent config %s: %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse default Agent config %s: %v", path, err)
	}
	return doc
}

func asStringList(value any) []string {
	switch values := value.(type) {
	case []any:
		result := make([]string, 0, len(values))
		for _, item := range values {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	case string:
		return []string{values}
	default:
		return nil
	}
}

func hasString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func TestAgentSmartDNSDefaultUsesLocal6053AndDomestic6054(t *testing.T) {
	doc := readAgentDNSDefault(t, "../../../s5m-agent/smartdns/default-config-smartdns.yaml")
	dns, ok := doc["dns"].(map[string]any)
	if !ok {
		t.Fatal("SmartDNS-enabled default has no dns object")
	}
	if got := asStringList(dns["nameserver"]); !hasString(got, "127.0.0.1:6053") {
		t.Fatalf("primary nameserver must be local SmartDNS 6053, got %#v", got)
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatal("SmartDNS-enabled default has no nameserver-policy")
	}
	if got := asStringList(policy["geosite:cn"]); !hasString(got, "127.0.0.1:6054") {
		t.Fatalf("geosite:cn must use the independent domestic SmartDNS resolver 6054, got %#v", got)
	}
	if got := asStringList(dns["default-nameserver"]); len(got) == 0 {
		t.Fatal("bootstrap default-nameserver must not be empty")
	} else {
		for _, resolver := range got {
			if !strings.HasPrefix(resolver, "tls://") {
				t.Errorf("bootstrap resolver must use DoT, got %q", resolver)
			}
		}
	}
	if got := asStringList(dns["proxy-server-nameserver"]); len(got) == 0 {
		t.Fatal("proxy-server-nameserver must not be empty")
	} else {
		for _, resolver := range got {
			if !strings.HasPrefix(resolver, "tls://") {
				t.Errorf("proxy bootstrap resolver must use DoT, got %q", resolver)
			}
		}
	}
	if got := asStringList(dns["nameserver"]); len(got) != 1 || got[0] != "127.0.0.1:6053" {
		t.Fatalf("SmartDNS-enabled default must not silently add an alternate primary resolver: %#v", got)
	}
}

func TestAgentWithoutSmartDNSDefaultUsesEncryptedRoutedResolvers(t *testing.T) {
	doc := readAgentDNSDefault(t, "../../../s5m-agent/default-config.yaml")
	dns, ok := doc["dns"].(map[string]any)
	if !ok {
		t.Fatal("standalone default has no dns object")
	}
	if dns["respect-rules"] != true {
		t.Fatalf("standalone DNS upstreams must respect Mihomo routing rules, got %#v", dns["respect-rules"])
	}
	for _, field := range []string{"nameserver", "fallback"} {
		resolvers := asStringList(dns[field])
		if len(resolvers) == 0 {
			t.Errorf("standalone DNS %s must not be empty", field)
			continue
		}
		for _, resolver := range resolvers {
			if !strings.HasPrefix(resolver, "https://") {
				t.Errorf("standalone DNS %s must use DoH, got %q", field, resolver)
			}
		}
	}
	for _, field := range []string{"nameserver", "fallback"} {
		for _, resolver := range asStringList(dns[field]) {
			if strings.Contains(resolver, "6053") || strings.Contains(resolver, "6054") {
				t.Errorf("standalone image must not depend on SmartDNS port: %q", resolver)
			}
		}
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatal("standalone default has no nameserver-policy")
	}
	if got := asStringList(policy["geosite:cn"]); len(got) == 0 {
		t.Fatal("standalone geosite:cn policy must have encrypted resolvers")
	} else {
		for _, resolver := range got {
			if !strings.HasPrefix(resolver, "tls://") {
				t.Errorf("standalone domestic policy must use DoT, got %q", resolver)
			}
		}
	}
}

func TestAgentDNSDefaultsKeepSystemDNSHijackAndFailClosedRules(t *testing.T) {
	for _, path := range []string{
		"../../../s5m-agent/smartdns/default-config-smartdns.yaml",
		"../../../s5m-agent/default-config.yaml",
	} {
		doc := readAgentDNSDefault(t, path)
		tun, ok := doc["tun"].(map[string]any)
		if !ok || tun["enable"] != true {
			t.Errorf("%s must enable TUN", path)
			continue
		}
		hijack := asStringList(tun["dns-hijack"])
		if !hasString(hijack, "any:53") || !hasString(hijack, "tcp://any:53") {
			t.Errorf("%s must hijack both UDP and TCP port 53, got %#v", path, hijack)
		}
		rules := asStringList(doc["rules"])
		if !hasString(rules, "MATCH,REJECT") {
			t.Errorf("%s must keep a fail-closed terminal rule, got %#v", path, rules)
		}
	}
}

func TestAgentSmartDNSSharedModeSeparatesDomesticInternationalAndControllerDNS(t *testing.T) {
	doc := readAgentDNSDefault(t, "../../../s5m-agent/smartdns/default-config-smartdns.yaml")
	dns, ok := doc["dns"].(map[string]any)
	if !ok {
		t.Fatal("SmartDNS-enabled default has no dns object")
	}
	// Shared-mode contract: international/default answers go through 6053,
	// while the domestic geosite policy uses the separate shared 6054 resolver.
	if got := asStringList(dns["nameserver"]); len(got) != 1 || got[0] != "127.0.0.1:6053" {
		t.Fatalf("international/default DNS must use only 6053, got %#v", got)
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatal("SmartDNS-enabled default has no nameserver-policy")
	}
	if got := asStringList(policy["geosite:cn"]); len(got) != 1 || got[0] != "127.0.0.1:6054" {
		t.Fatalf("domestic geosite:cn must use only shared 6054, got %#v", got)
	}
	// Controller-domain resolution must bypass local SmartDNS listeners so
	// the control plane can recover independently and avoid a resolver loop.
	controller := asStringList(policy["+.v2net.cc"])
	if len(controller) != 2 || !hasString(controller, "tls://223.5.5.5") || !hasString(controller, "tls://223.6.6.6") {
		t.Fatalf("controller domains must use the two encrypted literal-IP bootstrap resolvers, got %#v", controller)
	}
	for _, resolver := range controller {
		if strings.Contains(resolver, "6053") || strings.Contains(resolver, "6054") || strings.HasPrefix(resolver, "udp://") || strings.HasPrefix(resolver, "https://") {
			t.Errorf("controller resolver must not recurse through local SmartDNS or use unexpected transport: %q", resolver)
		}
	}
	for _, field := range []string{"default-nameserver", "proxy-server-nameserver"} {
		resolvers := asStringList(dns[field])
		if len(resolvers) != 2 || !hasString(resolvers, "tls://223.5.5.5") || !hasString(resolvers, "tls://223.6.6.6") {
			t.Errorf("%s must use the independent encrypted bootstrap resolvers, got %#v", field, resolvers)
		}
	}
	rules := asStringList(doc["rules"])
	if !hasString(rules, "DOMAIN,bind.v2net.cc,DIRECT") {
		t.Errorf("only the exact controller bind host must retain a direct control-plane route, got %#v", rules)
	}
	if hasString(rules, "DOMAIN-SUFFIX,v2net.cc,DIRECT") {
		t.Errorf("the whole parent domain must not bypass proxy routing: %#v", rules)
	}
	if !hasString(rules, "MATCH,REJECT") {
		t.Errorf("shared-mode configuration must remain fail-closed when no explicit route matches, got %#v", rules)
	}
}
