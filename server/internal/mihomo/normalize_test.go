package mihomo

import (
    "strings"
    "testing"
)

func TestNormalizeAgentProxyConfigUsesLightweightDefaultsWithoutProcessRules(t *testing.T) {
	input := "find-process-mode: strict\nunified-delay: false\nrules:\n  - DOMAIN-SUFFIX,example.com,DIRECT\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("normalize config without process rules: %v", err)
	}
	if !strings.Contains(got, "find-process-mode: off") {
		t.Fatalf("process lookup should be disabled when no process rules exist:\n%s", got)
	}
	if !strings.Contains(got, "unified-delay: true") {
		t.Fatalf("unified-delay must be enabled:\n%s", got)
	}
}

func TestNormalizeAgentProxyConfigKeepsProcessLookupForProcessRules(t *testing.T) {
	for _, ruleType := range []string{"PROCESS-NAME", "PROCESS-PATH", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX"} {
		t.Run(ruleType, func(t *testing.T) {
			input := "find-process-mode: off\nrules:\n  - " + ruleType + ",example,DIRECT\n"
			got, err := NormalizeAgentProxyConfig(input)
			if err != nil {
				t.Fatalf("normalize process rule config: %v", err)
			}
			if !strings.Contains(got, "find-process-mode: strict") {
				t.Fatalf("%s requires process lookup:\n%s", ruleType, got)
			}
		})
	}
}

func TestNormalizeAgentProxyConfigKeepsProcessLookupForClassicalRuleProviders(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{
			name: "remote classical provider",
			input: `rule-providers:
  remote:
    type: http
    behavior: classical
    url: https://example.com/rules.yaml
    path: ./rules/remote.yaml
    interval: 3600
rules:
  - RULE-SET,remote,DIRECT
`,
		},
		{
			name: "inline classical provider",
			input: `rule-providers:
  inline:
    type: inline
    behavior: classical
    payload:
      - PROCESS-NAME,example,DIRECT
rules:
  - RULE-SET,inline,DIRECT
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAgentProxyConfig(tc.input)
			if err != nil {
				t.Fatalf("normalize classical rule provider: %v", err)
			}
			if !strings.Contains(got, "find-process-mode: strict") {
				t.Fatalf("classical rule provider may contain process rules:\n%s", got)
			}
		})
	}
}

func TestNormalizeAgentProxyConfigPreservesAlwaysProcessLookup(t *testing.T) {
	got, err := NormalizeAgentProxyConfig("find-process-mode: always\nrules: []\n")
	if err != nil {
		t.Fatalf("normalize always process lookup: %v", err)
	}
	if !strings.Contains(got, "find-process-mode: always") {
		t.Fatalf("explicit always process lookup was not preserved:\n%s", got)
	}
}

func TestNormalizeAgentProxyConfigRespectsDisabledIPv6(t *testing.T) {
	input := "ipv6: false\ndns:\n  enable: true\n  ipv6: true\n  fake-ip-range6: fdfe:dcba:9876::1/64\nproxies: []\nrules: []\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalize disabled IPv6 config: %v", err) }
	if !strings.Contains(got, "ipv6: false") || !strings.Contains(got, "  ipv6: false") {
		t.Fatalf("IPv6 settings were not synchronized:\n%s", got)
	}
	if strings.Contains(got, "fake-ip-range6:") {
		t.Fatalf("IPv6 Fake-IP range must be removed while IPv6 is disabled:\n%s", got)
	}
	twice, err := NormalizeAgentProxyConfig(got)
	if err != nil { t.Fatalf("normalize a second time: %v", err) }
	if got != twice { t.Fatalf("disabled IPv6 normalization is not idempotent:\n%s", twice) }
}

func TestNormalizeAgentProxyConfigCanonicalizesV2NetFakeIPFilter(t *testing.T) {
	input := "dns:\n  enable: true\n  fake-ip-filter:\n    - v2net.cc\n    - '*.v2net.cc'\n    - '+.v2net.cc'\n    - '+.v2net.cc'\n    - bind.v2net.cc\n    - api.v2net.cc\n    - '*.lan'\nproxies: []\nrules: []\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalize v2net Fake-IP filter: %v", err) }
	for _, unwanted := range []string{"    - v2net.cc", "    - '*.v2net.cc'", "    - bind.v2net.cc", "    - api.v2net.cc"} {
		if strings.Contains(got, unwanted) { t.Fatalf("obsolete Fake-IP entry survived (%s):\n%s", unwanted, got) }
	}
	if strings.Count(got, "    - '+.v2net.cc'") != 1 {
		t.Fatalf("canonical +.v2net.cc exception must appear exactly once:\n%s", got)
	}
	twice, err := NormalizeAgentProxyConfig(got)
	if err != nil { t.Fatalf("normalize canonical config again: %v", err) }
	if got != twice { t.Fatalf("v2net Fake-IP normalization is not idempotent:\n%s", twice) }
}

func TestNormalizeAgentProxyConfigCanonicalizesV2NetDirectRoute(t *testing.T) {
	input := "dns:\n  enable: true\n  fake-ip-filter: []\nproxies: []\nrules:\n  - DOMAIN,bind.v2net.cc,DIRECT\n  - DOMAIN-SUFFIX,api.v2net.cc,DIRECT\n  - DOMAIN-SUFFIX,v2net.cc,DIRECT\n  - MATCH,REJECT\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("normalize v2net DIRECT routes: %v", err)
	}
	if strings.Contains(got, "DOMAIN,bind.v2net.cc,DIRECT") || strings.Contains(got, "DOMAIN-SUFFIX,api.v2net.cc,DIRECT") {
		t.Fatalf("redundant v2net DIRECT routes survived normalization:\n%s", got)
	}
	if strings.Count(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") != 1 {
		t.Fatalf("v2net routing must contain exactly one suffix DIRECT rule:\n%s", got)
	}
	if !strings.Contains(got, "rules:\n  - DOMAIN-SUFFIX,v2net.cc,DIRECT") {
		t.Fatalf("v2net suffix DIRECT rule must precede operator rules and catch-all:\n%s", got)
	}
	twice, err := NormalizeAgentProxyConfig(got)
	if err != nil {
		t.Fatalf("normalize canonical v2net routes again: %v", err)
	}
	if got != twice {
		t.Fatalf("v2net route normalization is not idempotent:\n%s", twice)
	}
}

func TestNormalizeAgentProxyConfigRejectsUndeclaredRuleSetProvider(t *testing.T) {
	input := "rule-providers:\n  ads:\n    type: inline\n    behavior: domain\n    payload: []\nrules:\n  - RULE-SET,missing,REJECT\n"
	if got, err := NormalizeAgentProxyConfig(input); err == nil || !strings.Contains(err.Error(), "未声明的规则集") {
		t.Fatalf("expected undeclared RULE-SET provider rejection, got normalized=%q err=%v", got, err)
	}
}

func TestNormalizeAgentProxyConfigAcceptsDeclaredRuleSetProvider(t *testing.T) {
	input := "rule-providers:\n  ads:\n    type: inline\n    behavior: domain\n    payload: []\nrules:\n  - RULE-SET,ads,REJECT\n"
	if got, err := NormalizeAgentProxyConfig(input); err != nil {
		t.Fatalf("declared RULE-SET provider was rejected: %v", err)
	} else if !strings.Contains(got, "RULE-SET,ads,REJECT") {
		t.Fatalf("normalized config lost declared RULE-SET rule:\n%s", got)
	}
}

func TestNormalizeAgentProxyConfigIsIdempotent(t *testing.T) {
    input := "mode: rule\ndns:\n  enable: true\nproxies: []\nrules: []\n"
    once, err := NormalizeAgentProxyConfig(input)
    if err != nil { t.Fatalf("first normalize: %v", err) }
    twice, err := NormalizeAgentProxyConfig(once)
    if err != nil { t.Fatalf("second normalize: %v", err) }
    if once != twice { t.Fatalf("normalization is not stable across calls") }
}

func TestValidateUniqueYAMLMappingKeysRejectsNestedDuplicates(t *testing.T) {
    input := "dns:\n  enable: true\n  enable: false\n"
    normalized, err := NormalizeAgentProxyConfig(input)
    if err == nil || !strings.Contains(err.Error(), "重复键") {
        t.Fatalf("expected duplicate-key rejection, got normalized=%q err=%v", normalized, err)
    }
}


func TestValidateUniqueYAMLMappingKeysRejectsMergeKeys(t *testing.T) {
	input := "defaults: &defaults\n  secret: hidden\n  tun: {}\n  dns: {}\n<<: *defaults\n"
	normalized, err := NormalizeAgentProxyConfig(input)
	if err == nil || !strings.Contains(err.Error(), "merge key") {
		t.Fatalf("expected YAML merge-key rejection, got normalized=%q err=%v", normalized, err)
	}
}

func TestNormalizeAgentProxyConfigDoesNotInjectOrHideFallbackFields(t *testing.T) {
	withoutFallback, err := NormalizeAgentProxyConfig("mode: rule\ndns:\n  enable: true\nproxies: []\nrules: []\n")
	if err != nil {
		t.Fatalf("normalize config without fallback: %v", err)
	}
	if strings.Contains(withoutFallback, "fallback:") || strings.Contains(withoutFallback, "fallback-filter:") {
		t.Fatalf("normalizer injected unsupported fallback settings:\n%s", withoutFallback)
	}

	withFallback, err := NormalizeAgentProxyConfig("mode: rule\ndns:\n  enable: true\n  fallback:\n    - https://legacy.example/dns-query\n  fallback-filter:\n    geoip: true\nproxies: []\nrules: []\n")
	if err != nil {
		t.Fatalf("normalize legacy config with fallback: %v", err)
	}
	if !strings.Contains(withFallback, "fallback:") || !strings.Contains(withFallback, "fallback-filter:") {
		t.Fatalf("normalizer must preserve unsupported input fields for explicit template validation, rather than silently deleting them:\n%s", withFallback)
	}
}

func TestNormalizeAgentProxyConfigPreservesBootstrapIPv6AndPorts(t *testing.T) {
	input := "dns:\n  enable: true\n  default-nameserver:\n    - tls://[2606:4700:4700::1111]:853\n  proxy-server-nameserver:\n    - tls://1.1.1.1:8853\nproxies: []\nrules: []\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("normalize custom bootstrap pool: %v", err)
	}
	for _, want := range []string{
		"tls://[2606:4700:4700::1111]:853",
		"tls://1.1.1.1:8853",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("normalized config lost bootstrap resolver %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"tls://223.5.5.5", "tls://223.6.6.6"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("normalizer appended default resolver %q to an explicit Master pool:\n%s", unwanted, got)
		}
	}
}

func TestNormalizeAgentProxyConfigRejectsInvalidBootstrapResolver(t *testing.T) {
	input := "dns:\n  enable: true\n  default-nameserver:\n    - tls://dns.example:853\nproxies: []\nrules: []\n"
	if got, err := NormalizeAgentProxyConfig(input); err == nil {
		t.Fatalf("expected hostname bootstrap resolver to be rejected, got:\n%s", got)
	}
}

func TestNormalizeAgentProxyConfigUsesDefaultsOnlyForEmptyBootstrapPool(t *testing.T) {
	input := "dns:\n  enable: true\n  default-nameserver: []\n  proxy-server-nameserver: []\nproxies: []\nrules: []\n"
	got, err := NormalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("normalize empty bootstrap pool: %v", err)
	}
	for _, want := range []string{"tls://223.5.5.5", "tls://223.6.6.6"} {
		if !strings.Contains(got, want) {
			t.Fatalf("default bootstrap resolver %q missing:\n%s", want, got)
		}
	}
}
