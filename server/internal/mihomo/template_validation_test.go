package mihomo

import (
	"strings"
	"testing"
)

const validTemplateForTest = `allow-lan: false
external-controller: 127.0.0.1:8088
dns:
  enable: true
  respect-rules: true
  fake-ip-filter:
    - +.v2net.cc
  listen: 127.0.0.1:5353
  default-nameserver:
    - tls://223.5.5.5
  proxy-server-nameserver:
    - tls://223.5.5.5
  nameserver:
    - https://dns.example/dns-query
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - IP-CIDR,223.5.5.5/32,DIRECT,no-resolve
  - MATCH,REJECT
proxies: []
proxy-groups: []
`

func TestValidateTemplateYAMLAcceptsEncryptedFailClosedTemplate(t *testing.T) {
	if err := ValidateTemplateYAML(validTemplateForTest); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
}

func TestValidateTemplateYAMLRejectsNonCanonicalV2NetFakeIPEntries(t *testing.T) {
	for _, entry := range []string{"v2net.cc", "*.v2net.cc", "bind.v2net.cc", "api.v2net.cc"} {
		t.Run(entry, func(t *testing.T) {
			yamlValue := entry
			if strings.HasPrefix(entry, "*.") {
				yamlValue = "'" + entry + "'"
			}
			input := strings.Replace(validTemplateForTest, "    - +.v2net.cc", "    - "+yamlValue, 1)
			if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), "v2net.cc") {
				t.Fatalf("expected non-canonical Fake-IP entry %q to be rejected, got %v", entry, err)
			}
		})
	}
}

func TestValidateTemplateYAMLRejectsDuplicateCanonicalV2NetFakeIPEntry(t *testing.T) {
	input := strings.Replace(validTemplateForTest, "    - +.v2net.cc", "    - +.v2net.cc\n    - +.v2net.cc", 1)
	if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), "只能保留一个") {
		t.Fatalf("expected duplicate canonical Fake-IP entry rejection, got %v", err)
	}
}

func TestValidateTemplateYAMLRejectsDuplicateExactControllerDirectRule(t *testing.T) {
	input := strings.Replace(validTemplateForTest, "  - DOMAIN-SUFFIX,v2net.cc,DIRECT\n", "  - DOMAIN,bind.v2net.cc,DIRECT\n  - DOMAIN-SUFFIX,v2net.cc,DIRECT\n", 1)
	if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), "未授权 DIRECT") {
		t.Fatalf("expected redundant exact controller DIRECT rule rejection, got %v", err)
	}
}

func TestValidateTemplateYAMLRejectsImplicitDirectFallback(t *testing.T) {
	input := strings.Replace(validTemplateForTest, "  - MATCH,REJECT", "  - MATCH,DIRECT", 1)
	if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), "MATCH,REJECT") {
		t.Fatalf("expected fail-closed catch-all rejection, got %v", err)
	}
}

func TestValidateTemplateYAMLRejectsUnencryptedDNS(t *testing.T) {
	input := strings.Replace(validTemplateForTest, "https://dns.example/dns-query", "udp://1.1.1.1", 1)
	if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), "加密 DNS") {
		t.Fatalf("expected encrypted DNS rejection, got %v", err)
	}
}

func TestValidateProxyGroupsRejectsNestedDirectMember(t *testing.T) {
	cfg := map[string]any{"proxy-groups": []any{
		map[string]any{"name": "select", "proxies": []any{"proxy-a", "DIRECT"}},
	}}
	if err := ValidateProxyGroups(cfg); err == nil || !strings.Contains(err.Error(), "DIRECT") {
		t.Fatalf("expected DIRECT group member rejection, got %v", err)
	}
}

func TestValidateTemplateYAMLRejectsUnsupportedFallbackFields(t *testing.T) {
	for _, field := range []string{"fallback", "fallback-filter"} {
		t.Run(field, func(t *testing.T) {
			addition := "  fallback:\n    - tls://1.1.1.1\n"
			if field == "fallback-filter" {
				addition = "  fallback-filter:\n    geoip: true\n"
			}
			input := strings.Replace(validTemplateForTest, "rules:\n", addition+"rules:\n", 1)
			if err := ValidateTemplateYAML(input); err == nil || !strings.Contains(err.Error(), field) {
				t.Fatalf("expected explicit %s rejection, got %v", field, err)
			}
		})
	}
}
