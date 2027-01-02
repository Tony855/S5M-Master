package main

import (
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNormalizeRouterOSRuntimeYAMLEnablesManagedTUNWithoutHostRouting(t *testing.T) {
	input := []byte(`mode: rule
tun:
  enable: true
  stack: system
  auto-route: true
  auto-redirect: true
  auto-detect-interface: true
  dns-hijack:
    - any:53
  route-exclude-address:
    - 192.168.0.0/16
rules:
  - MATCH,DIRECT
`)
	got, err := normalizeRouterOSRuntimeYAMLWithCapability(input, true)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(got, &config); err != nil {
		t.Fatalf("decode: %v", err)
	}
	tun, ok := config["tun"].(map[string]any)
	if !ok {
		t.Fatalf("tun is not a mapping: %#v", config["tun"])
	}
	if tun["enable"] != true {
		t.Fatalf("tun.enable = %#v, want true; YAML: %s", tun["enable"], got)
	}
	for key, want := range map[string]any{"device": "mihomo-tun", "stack": "gvisor", "auto-route": false, "auto-redirect": false, "auto-detect-interface": false, "strict-route": false} {
		if tun[key] != want { t.Errorf("tun.%s = %#v, want %#v", key, tun[key], want) }
	}
	for _, key := range []string{"route-exclude-address", "route-exclude-address6"} {
		if _, exists := tun[key]; exists {
			t.Errorf("unsafe RouterOS TUN option %q remains: %s", key, got)
		}
	}
	
	if gotDNSHijack, ok := tun["dns-hijack"].([]interface{}); !ok || fmt.Sprint(gotDNSHijack) != "[any:53 tcp://any:53]" {
		t.Fatalf("RouterOS must hijack UDP/TCP DNS: %#v", tun["dns-hijack"])
	}
	if !strings.Contains(string(got), "MATCH,DIRECT") {
		t.Fatalf("unrelated rules were not preserved: %s", got)
	}
}

func TestNormalizeRouterOSRuntimeYAMLDisablesIPv6ForThisPhase(t *testing.T) {
	input := []byte("ipv6: false\ndns:\n  ipv6: false\ntun:\n  enable: false\n")
	got, err := normalizeRouterOSRuntimeYAMLWithCapability(input, true)
	if err != nil { t.Fatalf("normalize: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal(got, &config); err != nil { t.Fatalf("decode: %v", err) }
	if config["ipv6"] != false { t.Fatalf("root ipv6 = %#v, want false: %s", config["ipv6"], got) }
	dns, ok := config["dns"].(map[string]any)
	if !ok || dns["ipv6"] != false { t.Fatalf("DNS IPv6 must remain disabled in this phase: %#v", config["dns"]) }
	if _, exists := dns["fake-ip-range6"]; exists { t.Fatalf("IPv6 Fake-IP range must be removed in this phase: %#v", dns) }
}

func TestNormalizeRouterOSRuntimeYAMLRejectsIPv6UntilDualStackDataplaneExists(t *testing.T) {
	cases := []string{
		"ipv6: true\ntun:\n  enable: true\n",
		"dns:\n  ipv6: true\ntun:\n  enable: true\n",
		"dns:\n  fake-ip-range6: fdfe:dcba:9876::1/64\ntun:\n  enable: true\n",
		"tun:\n  inet6-address:\n    - fdfe:dcba:9876:1::1/126\n",
		"tun:\n  route-exclude-address6:\n    - ::/0\n",
	}
	for _, input := range cases {
		if _, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte(input), true); err == nil || !strings.Contains(err.Error(), "IPv6 双栈数据面尚未就绪") {
			t.Errorf("IPv6 policy must be rejected explicitly; input=%q err=%v", input, err)
		}
	}
}

func TestNormalizeRouterOSRuntimeYAMLKeepsIPv6WhenLiveDualStackIsReady(t *testing.T) {
	original := routerOSManagedIPv6DataplaneProbe
	routerOSManagedIPv6DataplaneProbe = func() bool { return true }
	t.Cleanup(func() { routerOSManagedIPv6DataplaneProbe = original })
	input := "ipv6: true\ndns:\n  ipv6: true\n  fake-ip-range6: fdfe:dcba:9876::1/64\ntun:\n  enable: true\n  route-exclude-address6:\n    - ::/0\n"
	got, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte(input), true)
	if err != nil { t.Fatalf("normalize dual-stack YAML: %v", err) }
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(got, &cfg); err != nil { t.Fatalf("decode normalized YAML: %v", err) }
	if cfg["ipv6"] != true { t.Fatalf("root IPv6 disabled: %#v", cfg["ipv6"]) }
	dns := cfg["dns"].(map[string]interface{})
	if dns["ipv6"] != true || dns["listen"] != "[::]:53" { t.Fatalf("DNS IPv6 policy not preserved: %#v", dns) }
	tun := cfg["tun"].(map[string]interface{})
	addresses, ok := tun["inet6-address"].([]interface{})
	if !ok || len(addresses) != 1 || addresses[0] != "fdfe:dcba:9876:1::1/126" { t.Fatalf("managed TUN IPv6 address missing: %#v", tun["inet6-address"]) }
	if _, exists := tun["route-exclude-address6"]; !exists { t.Fatalf("verified IPv6 route exclusion was removed: %#v", tun) }
}

func TestNormalizeRouterOSRuntimeYAMLAddsManagedTUNWhenMissing(t *testing.T) {
	got, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte("mode: rule\nrules:\n  - MATCH,DIRECT\n"), true)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(got, &config); err != nil {
		t.Fatalf("decode: %v", err)
	}
	tun, ok := config["tun"].(map[string]any)
	if !ok || tun["enable"] != true || tun["stack"] != "gvisor" || tun["auto-route"] != false {
		t.Fatalf("missing tun must become managed gVisor TUN mapping, got %#v", config["tun"])
	}
}

func TestNormalizeRouterOSRuntimeYAMLForcesAgentControlPlaneDNS(t *testing.T) {
	input := []byte(`dns:
  enable: false
  listen: 0.0.0.0:53
  nameserver-policy:
    bind.v2net.cc:
      - tls://223.5.5.5
      - tls://223.6.6.6
    geosite:cn:
      - https://dns.alidns.com/dns-query
      - https://doh.pub/dns-query
  fake-ip-filter-mode: whitelist
  fake-ip-filter: []
rules:
  - MATCH,PROXY
tun:
  enable: true
`)
	got, err := normalizeRouterOSRuntimeYAMLWithCapability(input, true)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(got, &config); err != nil {
		t.Fatalf("decode: %v", err)
	}

	dns, ok := config["dns"].(map[string]any)
	if !ok {
		t.Fatalf("dns is not a mapping: %#v", config["dns"])
	}
	if dns["enable"] != true {
		t.Fatalf("dns.enable = %#v, want true", dns["enable"])
	}
	if dns["listen"] != "192.168.16.254:53" {
		t.Fatalf("dns.listen = %#v, want 192.168.16.254:53", dns["listen"])
	}
	if dns["fake-ip-filter-mode"] != "blacklist" {
		t.Fatalf("dns.fake-ip-filter-mode = %#v, want blacklist", dns["fake-ip-filter-mode"])
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatalf("dns.nameserver-policy is not a mapping: %#v", dns["nameserver-policy"])
	}
	if _, exists := policy["bind.v2net.cc"]; exists {
		t.Fatalf("controller hostname must not have a dedicated DNS policy: %#v", policy)
	}
	if got := fmt.Sprint(policy["geosite:cn"]); got != "[https://dns.alidns.com/dns-query https://doh.pub/dns-query]" {
		t.Fatalf("geosite:cn DNS policy was not preserved: %s", got)
	}

	rules, ok := config["rules"].([]any)
	if !ok {
		t.Fatalf("rules is not an array: %#v", config["rules"])
	}
	rulePositions := map[string]int{}
	for i, raw := range rules {
		if rule, ok := raw.(string); ok {
			rulePositions[rule] = i
		}
	}
	for _, rule := range []string{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve",
		"IP-CIDR,223.6.6.6/32,DIRECT,no-resolve",
	} {
		if _, exists := rulePositions[rule]; !exists {
			t.Errorf("required bootstrap rule %q missing: %s", rule, got)
		}
	}
	if _, exists := rulePositions["DOMAIN,bind.v2net.cc,DIRECT"]; exists {
		t.Fatalf("redundant exact controller DIRECT rule survived normalization: %s", got)
	}
	if rulePositions["DOMAIN-SUFFIX,v2net.cc,DIRECT"] >= rulePositions["MATCH,PROXY"] {
		t.Fatalf("v2net suffix DIRECT rule must precede MATCH: %s", got)
	}
	filter, ok := dns["fake-ip-filter"].([]any)
	if !ok {
		t.Fatalf("fake-ip-filter is not an array: %#v", dns["fake-ip-filter"])
	}
	if fmt.Sprint(filter) != fmt.Sprint([]any{"+.v2net.cc"}) {
		t.Fatalf("RouterOS v2net Fake-IP exception must be only +.v2net.cc: %#v", filter)
	}
}

func TestNormalizeRouterOSRuntimeYAMLRejectsMalformedDNS(t *testing.T) {
	if _, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte("dns: true\ntun:\n  enable: false\n"), true); err == nil {
		t.Fatal("expected non-mapping DNS config to be rejected")
	}
}

func TestNormalizeRouterOSRuntimeYAMLRejectsAmbiguousAndMalformedTUN(t *testing.T) {
	cases := []string{
		"tun:\n  enable: false\ntun:\n  enable: true\n",
		"tun:\n  enable: false\n  enable: true\n",
		"defaults: &defaults\n  enable: true\ntun:\n  <<: *defaults\n",
		"tun: true\n",
		"- not-a-root-mapping\n",
	}
	for _, input := range cases {
		if _, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte(input), true); err == nil {
			t.Errorf("expected unsafe YAML to be rejected: %q", input)
		}
	}
}

func TestIsRouterOSRuntimeUsesExplicitImageMarker(t *testing.T) {
	t.Setenv("S5M_ROUTEROS", "1")
	if !isRouterOSRuntime() {
		t.Fatal("RouterOS marker should enable capability guard")
	}
	t.Setenv("S5M_ROUTEROS", "0")
	if isRouterOSRuntime() {
		t.Fatal("non-RouterOS image must not enable RouterOS guard")
	}
}


func TestAgentRuntimeCapabilities(t *testing.T) {
	originalProbe := routerOSManagedTUNRuntimeProbe
	routerOSManagedTUNRuntimeProbe = func() bool { return true }
	t.Cleanup(func() { routerOSManagedTUNRuntimeProbe = originalProbe })

	t.Setenv("S5M_ROUTEROS", "1")
	platform, tun := agentRuntimeCapabilities()
	if platform != "routeros_container" || !tun {
		t.Fatalf("RouterOS capabilities = (%q, %v), want (routeros_container, true)", platform, tun)
	}
	routerOSManagedTUNRuntimeProbe = func() bool { return false }
	platform, tun = agentRuntimeCapabilities()
	if platform != "routeros_container" || tun {
		t.Fatalf("RouterOS without an active managed TUN must report false, got (%q, %v)", platform, tun)
	}
	t.Setenv("S5M_ROUTEROS", "0")
	platform, tun = agentRuntimeCapabilities()
	if platform != "linux_container" || !tun {
		t.Fatalf("Linux capabilities = (%q, %v), want (linux_container, true)", platform, tun)
	}
}

func TestNormalizeRouterOSRuntimeYAMLRejectsUnavailableTUN(t *testing.T) {
	if _, err := normalizeRouterOSRuntimeYAMLWithCapability([]byte("mode: rule\n"), false); err == nil {
		t.Fatal("RouterOS must fail closed when TUN device/capability is unavailable")
	}
}

func TestValidateRouterOSTUNCapabilityFailClosed(t *testing.T) {
	original := routerOSTUNCapabilityProbe
	routerOSTUNCapabilityProbe = func() bool { return false }
	t.Cleanup(func() { routerOSTUNCapabilityProbe = original })

	t.Setenv("S5M_ROUTEROS", "1")
	if err := validateRouterOSTUNCapability(); err == nil {
		t.Fatal("RouterOS data-plane startup must reject unavailable TUN capability")
	}
	t.Setenv("S5M_ROUTEROS", "0")
	if err := validateRouterOSTUNCapability(); err != nil {
		t.Fatalf("standard Linux runtime must not use the RouterOS-specific capability gate: %v", err)
	}
}

func TestNormalizeRouterOSRuntimeYAMLUsesTUNCreationCapabilityNotLiveInterface(t *testing.T) {
	originalCreation := routerOSTUNCreationCapabilityProbe
	originalLive := routerOSTUNCapabilityProbe
	routerOSTUNCreationCapabilityProbe = func() bool { return true }
	routerOSTUNCapabilityProbe = func() bool { return false }
	t.Cleanup(func() {
		routerOSTUNCreationCapabilityProbe = originalCreation
		routerOSTUNCapabilityProbe = originalLive
	})
	input := []byte("ipv6: false\ndns:\n  ipv6: false\ntun:\n  enable: true\n")
	if _, err := normalizeRouterOSRuntimeYAML(input); err != nil {
		t.Fatalf("config normalization must work before Mihomo creates its managed TUN: %v", err)
	}
}
