package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestApplyAgentRuntimeCapabilitiesEnablesManagedTUNOnlyForRouterOS(t *testing.T) {
	input := `mode: rule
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
dns:
  enable: true
rules:
  - MATCH,DIRECT
`
	got, err := applyAgentRuntimeCapabilities(input, map[string]any{
		"runtime_platform": "routeros_container",
		"tun_supported": true,
	})
	if err != nil {
		t.Fatalf("apply capability policy: %v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(got), &cfg); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	tun, ok := cfg["tun"].(map[string]any)
	if !ok || tun["enable"] != true || tun["device"] != "mihomo-tun" || tun["stack"] != "gvisor" || tun["auto-route"] != false || tun["auto-redirect"] != false || tun["auto-detect-interface"] != false || tun["strict-route"] != false {
		t.Fatalf("RouterOS must receive managed gVisor TUN without automatic host routing: %#v", cfg["tun"])
	}
	if got := fmt.Sprint(tun["dns-hijack"]); got != "[any:53 tcp://any:53]" {
		t.Errorf("RouterOS DNS hijack = %s, want UDP and TCP port 53", got)
	}
	for _, key := range []string{"route-exclude-address", "route-exclude-address6"} {
		if _, exists := tun[key]; exists {
			t.Errorf("unsupported RouterOS TUN route-exclusion option %q remains", key)
		}
	}
	dns, ok := cfg["dns"].(map[string]any)
	if !ok {
		t.Fatalf("RouterOS DNS runtime policy must be a mapping, got %T: %#v", cfg["dns"], cfg["dns"])
	}
	rootIPv6, rootIPv6OK := cfg["ipv6"].(bool)
	dnsEnabled, dnsEnabledOK := dns["enable"].(bool)
	dnsIPv6, dnsIPv6OK := dns["ipv6"].(bool)
	dnsListen, dnsListenOK := dns["listen"].(string)
	if !rootIPv6OK || rootIPv6 {
		t.Errorf("RouterOS root IPv6 must be boolean false, got %T(%#v)", cfg["ipv6"], cfg["ipv6"])
	}
	if !dnsEnabledOK || !dnsEnabled {
		t.Errorf("RouterOS DNS enable must be boolean true, got %T(%#v)", dns["enable"], dns["enable"])
	}
	if !dnsIPv6OK || dnsIPv6 {
		t.Errorf("RouterOS DNS IPv6 must be boolean false, got %T(%#v)", dns["ipv6"], dns["ipv6"])
	}
	if !dnsListenOK || dnsListen != "192.168.16.254:53" {
		t.Errorf("RouterOS DNS listener must be 192.168.16.254:53, got %T(%#v)", dns["listen"], dns["listen"])
	}
	if _, exists := dns["fake-ip-range6"]; exists {
		t.Errorf("RouterOS IPv4-only DNS projection retained fake-ip-range6: %#v", dns)
	}
	if !strings.Contains(got, "MATCH,DIRECT") {
		t.Fatalf("unrelated routing rules were lost: %s", got)
	}
	if !strings.Contains(input, "enable: true") {
		t.Fatal("test input unexpectedly mutated")
	}
}

func TestApplyAgentRuntimeCapabilitiesLeavesLinuxYAMLUntouched(t *testing.T) {
	input := "tun:\n  enable: true\n  auto-route: true\n"
	got, err := applyAgentRuntimeCapabilities(input, map[string]any{
		"runtime_platform": "linux_container",
		"tun_supported": true,
	})
	if err != nil {
		t.Fatalf("apply Linux capability policy: %v", err)
	}
	if got != input {
		t.Fatalf("Linux YAML changed: got %q want %q", got, input)
	}
}

func TestApplyAgentRuntimeCapabilitiesFailsClosedOnInconsistentRouterOSReport(t *testing.T) {
	input := "tun:\n  enable: true\n"
	cases := []map[string]any{
		{"runtime_platform": "routeros_container"},
		{"runtime_platform": "routeros_container", "tun_supported": false},
	}
	for _, status := range cases {
		if _, err := applyAgentRuntimeCapabilities(input, status); err == nil {
			t.Errorf("expected inconsistent RouterOS capability report to fail: %#v", status)
		}
	}
}

func TestApplyAgentRuntimeCapabilitiesRejectsMalformedTUN(t *testing.T) {
	for _, input := range []string{"tun: true\n",
		"defaults: &defaults\n  enable: true\ntun:\n  <<: *defaults\n", "tun:\n  enable: false\n  enable: true\n"} {
		_, err := applyAgentRuntimeCapabilities(input, map[string]any{
			"runtime_platform": "routeros_container",
			"tun_supported": true,
		})
		if err == nil {
			t.Errorf("expected malformed/ambiguous TUN YAML to fail: %q", input)
		}
	}
}

func TestDecodeAgentRuntimeCapabilitySnapshotPreservesLegacyLinuxStatus(t *testing.T) {
	if status, err := decodeAgentRuntimeCapabilitySnapshot(""); err != nil || status != nil {
		t.Fatalf("empty legacy status should remain compatible: status=%#v err=%v", status, err)
	}
	raw := fmt.Sprintf(`{"received_at":%d,"mihomo_healthy":true}`, time.Now().Unix())
	status, err := decodeAgentRuntimeCapabilitySnapshot(raw)
	if err != nil {
		t.Fatalf("legacy Linux status without capability fields was rejected: %v", err)
	}
	if status["mihomo_healthy"] != true {
		t.Fatalf("legacy status was not preserved: %#v", status)
	}
}
func TestDecodeAgentRuntimeCapabilitySnapshotRejectsAmbiguousAndStaleJSON(t *testing.T) {
	now := time.Now().Unix()
	valid := fmt.Sprintf(`{"runtime_platform":"routeros_container","tun_supported":true,"received_at":%d}`, now)
	if _, err := decodeAgentRuntimeCapabilitySnapshot(valid); err != nil {
		t.Fatalf("valid fresh RouterOS capability snapshot rejected: %v", err)
	}
	invalid := []string{
		fmt.Sprintf(`{"runtime_platform":"routeros_container","runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`, now),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","Runtime_Platform":"linux_container","tun_supported":true,"received_at":%d}`, now),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","tun_supported":true,"received_at":%d} {}`, now),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","tun_supported":true,"received_at":%d}`, now-120),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","tun_supported":true,"received_at":%d}`, now+60),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","tun_supported":false,"received_at":%d}`, now),
		fmt.Sprintf(`{"runtime_platform":"routeros_container","received_at":%d}`, now),
		fmt.Sprintf(`{"runtime_platform":"unknown","tun_supported":false,"received_at":%d}`, now),
	}
	for _, raw := range invalid {
		if _, err := decodeAgentRuntimeCapabilitySnapshot(raw); err == nil {
			t.Errorf("unsafe capability snapshot unexpectedly accepted: %s", raw)
		}
	}
}




func TestApplyAgentRuntimeCapabilitiesRejectsIPv6UntilRouterOSDualStackIsImplemented(t *testing.T) {
	cases := []string{
		"ipv6: true\ntun:\n  enable: true\n",
		"dns:\n  ipv6: true\ntun:\n  enable: true\n",
		"dns:\n  fake-ip-range6: fdfe:dcba:9876::1/64\ntun:\n  enable: true\n",
		"tun:\n  route-exclude-address6:\n    - ::/0\n",
	}
	for _, input := range cases {
		_, err := applyAgentRuntimeCapabilities(input, map[string]any{"runtime_platform": "routeros_container", "tun_supported": true})
		if err == nil || !strings.Contains(err.Error(), "IPv6 dual-stack dataplane is not ready") {
			t.Errorf("IPv6 policy must be rejected with explicit fail-closed error; input=%q err=%v", input, err)
		}
	}
}

func TestApplyAgentRuntimeCapabilitiesPreservesIPv6WhenDataplaneIsReady(t *testing.T) {
	input := "ipv6: true\ndns:\n  ipv6: true\n  fake-ip-range6: fdfe:dcba:9876::1/64\ntun:\n  enable: true\n  route-exclude-address6:\n    - ::/0\n"
	got, err := applyAgentRuntimeCapabilities(input, map[string]any{
		"runtime_platform": "routeros_container",
		"tun_supported": true,
		"ipv6_supported": true,
		"capability_schema_version": float64(2),
		"tun_backend": "gvisor",
		"tun_runtime_state": "active",
		"ipv6_tun_address_present": true,
	})
	if err != nil { t.Fatalf("apply verified RouterOS dual-stack capability: %v", err) }
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(got), &cfg); err != nil { t.Fatalf("decode projected YAML: %v", err) }
	if cfg["ipv6"] != true { t.Fatalf("root IPv6 not preserved: %#v", cfg["ipv6"]) }
	dns := cfg["dns"].(map[string]any)
	if dns["ipv6"] != true || dns["listen"] != "[::]:53" || dns["fake-ip-range6"] != "fdfe:dcba:9876::1/64" { t.Fatalf("dual-stack DNS projection incorrect: %#v", dns) }
	tun := cfg["tun"].(map[string]any)
	addresses, ok := tun["inet6-address"].([]any)
	if !ok || len(addresses) != 1 || addresses[0] != "fdfe:dcba:9876:1::1/126" { t.Fatalf("TUN IPv6 address missing: %#v", tun["inet6-address"]) }
	if _, exists := tun["route-exclude-address6"]; !exists { t.Fatalf("verified IPv6 route exclusion was removed: %#v", tun) }
}

func TestDecodeAgentRuntimeCapabilitySnapshotAcceptsVerifiedDualStackSchemaV2(t *testing.T) {
	now := time.Now().Unix()
	raw := fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"gvisor\",\"tun_runtime_state\":\"active\",\"ipv6_supported\":true,\"ipv6_tun_address_present\":true}", now)
	status, err := decodeAgentRuntimeCapabilitySnapshot(raw)
	if err != nil { t.Fatalf("verified dual-stack schema v2 snapshot rejected: %v", err) }
	if _, err := applyAgentRuntimeCapabilities("ipv6: true\ndns:\n  ipv6: true\ntun:\n  enable: true\n", status); err != nil { t.Fatalf("verified schema v2 snapshot must authorize IPv6 projection: %v", err) }
	legacy := map[string]any{"runtime_platform":"routeros_container","tun_supported":true,"ipv6_supported":true,"ipv6_tun_address_present":true}
	if _, err := applyAgentRuntimeCapabilities("ipv6: true\ndns:\n  ipv6: true\ntun:\n  enable: true\n", legacy); err == nil { t.Fatal("legacy snapshot must not authorize IPv6 projection") }
}

func TestApplyAgentRuntimeCapabilitiesDoesNotEnableUnrequestedIPv6(t *testing.T) {
	input := "ipv6: false\ndns:\n  ipv6: false\ntun:\n  enable: true\n"
	got, err := applyAgentRuntimeCapabilities(input, map[string]any{
		"runtime_platform":"routeros_container",
		"tun_supported":true,
		"ipv6_supported":true,
		"capability_schema_version":float64(2),
		"tun_backend":"gvisor",
		"tun_runtime_state":"active",
		"ipv6_tun_address_present":true,
	})
	if err != nil { t.Fatalf("apply IPv4-only policy with dual-stack-capable Agent: %v", err) }
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(got), &cfg); err != nil { t.Fatal(err) }
	if cfg["ipv6"] != false { t.Fatalf("operator IPv6 opt-out was overridden: %#v", cfg["ipv6"]) }
	dns := cfg["dns"].(map[string]any)
	if dns["ipv6"] != false { t.Fatalf("DNS IPv6 opt-out was overridden: %#v", dns["ipv6"]) }
}

func TestDecodeAgentRuntimeCapabilitySnapshotValidatesSchemaV2Consistency(t *testing.T) {
	now := time.Now().Unix()
	valid := fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"gvisor\",\"tun_runtime_state\":\"active\",\"ipv6_supported\":false,\"ipv6_tun_address_present\":false}", now)
	if _, err := decodeAgentRuntimeCapabilitySnapshot(valid); err != nil { t.Fatalf("valid schema v2 snapshot rejected: %v", err) }
	invalid := []string{
		fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":false,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"gvisor\",\"tun_runtime_state\":\"active\",\"ipv6_supported\":false,\"ipv6_tun_address_present\":false}", now),
		fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"kernel\",\"tun_runtime_state\":\"active\",\"ipv6_supported\":false,\"ipv6_tun_address_present\":false}", now),
		fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"gvisor\",\"tun_runtime_state\":\"unknown\",\"ipv6_supported\":false,\"ipv6_tun_address_present\":false}", now),
		fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d,\"capability_schema_version\":2,\"tun_backend\":\"gvisor\",\"tun_runtime_state\":\"active\",\"ipv6_supported\":true,\"ipv6_tun_address_present\":false}", now),
	}
	for _, raw := range invalid { if _, err := decodeAgentRuntimeCapabilitySnapshot(raw); err == nil { t.Errorf("inconsistent schema v2 snapshot unexpectedly accepted: %s", raw) } }
}
