package mihomo

import (
    "strings"
    "testing"
)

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
