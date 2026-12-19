package mihomodns

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestApplyNativeMihomoDNSUsesProxyDoHAndDomesticDoT(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - 127.0.0.1:6053
  nameserver-policy:
    geosite:cn: 127.0.0.1:6054
  default-nameserver:
    - 1.1.1.1
  proxy-server-nameserver:
    - 8.8.8.8
  fallback:
    - https://dns.google/dns-query
  fallback-filter:
    geoip: true
proxy-groups:
  - name: PROXY
    type: select
    proxies: []
tun:
  enable: true
`
	got, err := Apply(input, true, true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if strings.Contains(got, "6053") || strings.Contains(got, "6054") {
		t.Fatalf("native DNS retained SmartDNS loopback ports:\n%s", got)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("decode native DNS output: %v", err)
	}
	dns := doc["dns"].(map[string]any)
	nameservers := dns["nameserver"].([]any)
	if len(nameservers) != 2 || nameservers[0] != "https://dns.cloudflare.com/dns-query#PROXY" || nameservers[1] != "https://dns.google/dns-query#PROXY" {
		t.Fatalf("nameserver = %#v", nameservers)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	domestic := policy["geosite:cn"].([]any)
	if len(domestic) != 2 || domestic[0] != "tls://dns.alidns.com" || domestic[1] != "tls://dot.pub" {
		t.Fatalf("domestic DoT policy = %#v", domestic)
	}
	if dns["default-nameserver"].([]any)[0] != "223.5.5.5" {
		t.Fatalf("bootstrap DNS was not normalized to literal-IP DoT: %#v", dns["default-nameserver"])
	}
	if dns["proxy-server-nameserver"].([]any)[0] != "223.5.5.5" {
		t.Fatalf("proxy bootstrap DNS was not normalized: %#v", dns["proxy-server-nameserver"])
	}
	if _, ok := dns["fallback"]; ok {
		t.Fatal("native DNS must not retain a parallel fallback pool")
	}
	if _, ok := dns["fallback-filter"]; ok {
		t.Fatal("native DNS must not retain fallback-filter")
	}
	if _, ok := doc["tun"]; !ok {
		t.Fatal("DNS projection unexpectedly removed TUN config")
	}
}

func TestApplyNativeMihomoDNSFailsClosedWithoutAuthorizedProxy(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - 127.0.0.1:6053
  nameserver-policy:
    geosite:cn: 127.0.0.1:6054
  fallback:
    - https://dns.cloudflare.com/dns-query
`
	got, err := Apply(input, false, true)
	if err != nil {
		t.Fatalf("Apply without proxy: %v", err)
	}
	if strings.Contains(got, "6053") || strings.Contains(got, "6054") || strings.Contains(got, "dns.cloudflare.com") {
		t.Fatalf("no-proxy DNS must not retain loopback or direct public resolvers:\n%s", got)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("decode fail-closed DNS output: %v", err)
	}
	dns := doc["dns"].(map[string]any)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "rcode://refused" {
		t.Fatalf("no-proxy nameserver = %#v, want rcode://refused", got)
	}
	if _, ok := dns["nameserver-policy"]; ok {
		t.Fatal("no-proxy DNS must not retain direct domestic resolver exceptions")
	}
}

func TestApplyNativeMihomoDNSCreatesMissingDNSSection(t *testing.T) {
	got, err := Apply("mixed-port: 7890\n", false, true)
	if err != nil { t.Fatalf("apply native DNS to config without dns section: %v", err) }
	if !strings.Contains(got, "rcode://refused") { t.Fatalf("missing DNS section was not initialized fail-closed:\n%s", got) }
}

func TestApplyRequiresManagedProxyGroupForProxyDNS(t *testing.T) {
	input := "dns:\n  enable: true\nproxy-groups: []\n"
	got, err := Apply(input, true, true)
	if err != nil { t.Fatalf("Apply without PROXY group: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	resolvers := doc["dns"].(map[string]any)["nameserver"].([]any)
	if len(resolvers) != 1 || resolvers[0] != "rcode://refused" {
		t.Fatalf("DNS without a managed PROXY group must fail closed, got %#v", resolvers)
	}
}
