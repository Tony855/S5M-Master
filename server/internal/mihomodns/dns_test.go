package mihomodns

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeDNS(t *testing.T, input string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(input), &doc); err != nil { t.Fatalf("decode DNS output: %v", err) }
	return doc["dns"].(map[string]any)
}

func TestPlaintextResolverDefaultsAndValidation(t *testing.T) {
	want := []string{"223.5.5.5", "223.6.6.6"}
	got, err := ParseDefaultNameserverResolvers("")
	if err != nil { t.Fatal(err) }
	if strings.Join(got, ",") != strings.Join(want, ",") { t.Fatalf("defaults=%#v", got) }
	for _, raw := range []string{"223.5.5.5\nudp://119.29.29.29:53\ntcp://[2606:4700:4700::1111]:53", "1.1.1.1"} {
		if _, err := ParseDefaultNameserverResolvers(raw); err != nil { t.Errorf("plaintext resolver rejected %q: %v", raw, err) }
	}
	for _, raw := range []string{"https://dns.example/dns-query", "tls://1.1.1.1", "quic://1.1.1.1", "dns.example", "223.5.5.5#PROXY"} {
		if _, err := ParseDefaultNameserverResolvers(raw); err == nil { t.Errorf("unsupported resolver accepted %q", raw) }
	}
}

func TestBootstrapResolversArePlaintextLiteralIPs(t *testing.T) {
	got, err := ParseBootstrapResolvers("")
	if err != nil { t.Fatal(err) }
	if strings.Join(got, ",") != "223.5.5.5,223.6.6.6" { t.Fatalf("bootstrap defaults=%#v", got) }
	if _, err := ParseBootstrapResolvers("tls://1.1.1.1"); err == nil { t.Fatal("DoT bootstrap must be rejected") }
	if _, err := ParseBootstrapResolvers("1.1.1.1\n[2606:4700:4700::1111]"); err == nil { t.Fatal("bracketed IPv6 without port must be rejected as a raw IP literal") }
	if _, err := ParseBootstrapResolvers("1.1.1.1\n2606:4700:4700::1111"); err != nil { t.Fatalf("plain IPv4/IPv6 bootstrap rejected: %v", err) }
}

func TestApplyDNSDefaultsToDirectAndEnablesMihomoDNS(t *testing.T) {
	input := `dns:
  enable: false
  nameserver: [1.1.1.1]
  nameserver-policy:
    geosite:cn: [119.29.29.29#PROXY]
  fallback: [8.8.8.8]
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := ApplyWithDNSSettings(input, true, true, DefaultBootstrapResolvers(), DefaultNameserverResolvers())
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	if dns["enable"] != true { t.Fatalf("Mihomo DNS disabled: %#v", dns["enable"]) }
	servers := dns["nameserver"].([]any)
	if len(servers) != 2 || servers[0] != "223.5.5.5#DIRECT" || servers[1] != "223.6.6.6#DIRECT" { t.Fatalf("direct nameservers=%#v", servers) }
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "119.29.29.29#DIRECT" { t.Fatalf("direct policy=%#v", got) }
	if _, ok := dns["fallback"]; ok { t.Fatal("fallback pool must be removed") }
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		values := dns[key].([]any)
		if len(values) != 2 || values[0] != "223.5.5.5" || values[1] != "223.6.6.6" { t.Fatalf("%s=%#v", key, values) }
	}
	if !strings.Contains(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") { t.Fatal("controller domain direct exception missing") }
}

func TestApplyDNSProxyModeRoutesAllOrdinaryResolversThroughProxy(t *testing.T) {
	input := `dns:
  nameserver: [1.1.1.1]
  nameserver-policy:
    geosite:cn: [119.29.29.29#DIRECT]
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := ApplyWithDNSSettingsMode(input, true, true, true, DefaultBootstrapResolvers(), DefaultNameserverResolvers())
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	servers := dns["nameserver"].([]any)
	if len(servers) != 2 || servers[0] != "223.5.5.5#PROXY" || servers[1] != "223.6.6.6#PROXY" { t.Fatalf("proxy nameservers=%#v", servers) }
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "119.29.29.29#PROXY" { t.Fatalf("proxy policy=%#v", got) }
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		if got := dns[key].([]any); got[0] != "223.5.5.5" { t.Fatalf("bootstrap must stay direct: %s=%#v", key, got) }
	}
}

func TestProxyDNSFailsClosedWithoutProxy(t *testing.T) {
	input := "dns:\n  nameserver: [1.1.1.1]\nproxy-groups: []\n"
	got, err := ApplyWithDNSSettingsMode(input, false, true, true, DefaultBootstrapResolvers(), DefaultNameserverResolvers())
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	if servers := dns["nameserver"].([]any); len(servers) != 1 || servers[0] != "rcode://refused" { t.Fatalf("proxy DNS without proxy must fail closed: %#v", servers) }
}

func TestApplyDropsLegacyEncryptedNodePolicyWithoutFailingCandidate(t *testing.T) {
	input := `dns:
  nameserver: [1.1.1.1]
  nameserver-policy:
    geosite:cn: [https://dns.example/dns-query]
    geosite:private: [119.29.29.29]
`
	got, err := Apply(input, true, true)
	if err != nil { t.Fatalf("legacy encrypted policy must not block candidate generation: %v", err) }
	policy := decodeDNS(t, got)["nameserver-policy"].(map[string]any)
	if _, ok := policy["geosite:cn"]; ok { t.Fatal("legacy encrypted policy entry must be dropped") }
	if values := policy["geosite:private"].([]any); len(values) != 1 || values[0] != "119.29.29.29#DIRECT" {
		t.Fatalf("valid policy entry should be retained and routed: %#v", values)
	}
}

func TestApplyRemovesRetiredSmartDNSAndRefusesWhenNoUpstreamConfigured(t *testing.T) {
	input := "dns:\n  nameserver: [127.0.0.1:6053, 127.0.0.1:6054]\n"
	got, err := Apply(input, true, true)
	if err != nil { t.Fatal(err) }
	servers := decodeDNS(t, got)["nameserver"].([]any)
	if len(servers) != 1 || servers[0] != "rcode://refused" { t.Fatalf("retired SmartDNS listeners not removed: %#v", servers) }
}
