package mihomodns

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeDNS(t *testing.T, input string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(input), &doc); err != nil {
		t.Fatalf("decode DNS output: %v", err)
	}
	return doc["dns"].(map[string]any)
}

func TestApplyPreservesCustomEncryptedUpstreamsAndRoutesThroughProxy(t *testing.T) {
	input := `dns:
  enable: false
  nameserver:
    - https://resolver.example/dns-query
    - tls://dot.example:853
  nameserver-policy:
    geosite:cn:
      - https://cn-resolver.example/dns-query
    "+.internal.example": tls://internal-dot.example
    "+.v2net.cc": https://wrong-v2net.example/dns-query
    "bind.v2net.cc": tls://wrong-controller.example
  fallback:
    - https://fallback.example/dns-query
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
tun:
  enable: true
`
	got, err := Apply(input, true, true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	dns := decodeDNS(t, got)
	if dns["enable"] != true { t.Fatalf("Mihomo DNS must remain enabled: %#v", dns["enable"]) }
	servers := dns["nameserver"].([]any)
	if len(servers) != 2 || servers[0] != "https://resolver.example/dns-query#DIRECT" || servers[1] != "tls://dot.example:853#DIRECT" {
		t.Fatalf("custom upstreams not preserved/routed: %#v", servers)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "https://cn-resolver.example/dns-query#DIRECT" {
		t.Fatalf("custom policy not preserved/routed: %#v", got)
	}
	if got := policy["+.internal.example"].([]any); len(got) != 1 || got[0] != "tls://internal-dot.example#DIRECT" {
		t.Fatalf("scalar policy not normalized: %#v", got)
	}
	for key := range policy {
		if isV2NetDNSPolicyKey(key) { t.Fatalf("v2net.cc/controller must not have a dedicated DNS policy: %#v", policy) }
	}
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		values := dns[key].([]any)
		if len(values) != 2 || values[0] != "tls://223.5.5.5#DIRECT" || values[1] != "tls://223.6.6.6#DIRECT" {
			t.Fatalf("%s bootstrap = %#v", key, values)
		}
	}
	if _, ok := dns["fallback"]; ok {
		t.Fatal("parallel fallback pool must be removed")
	}
	if strings.Contains(got, "fallback.example") {
		t.Fatalf("fallback resolver leaked into output:\n%s", got)
	}
}

func TestApplyPreservesRefusedDefaultAndRoutesExplicitPolicies(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - rcode://refused
  nameserver-policy:
    geosite:cn:
      - https://dns.alidns.com/dns-query
      - https://doh.pub/dns-query
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(input, true, true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	dns := decodeDNS(t, got)
	if servers := dns["nameserver"].([]any); len(servers) != 1 || servers[0] != "rcode://refused" {
		t.Fatalf("default DNS must remain fail-closed: %#v", servers)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 2 ||
		got[0] != "https://dns.alidns.com/dns-query#DIRECT" ||
		got[1] != "https://doh.pub/dns-query#DIRECT" {
		t.Fatalf("CN policy must use encrypted PROXY-routed resolvers: %#v", got)
	}
	if _, exists := policy["+.v2net.cc"]; exists {
		t.Fatalf("v2net.cc must not have a dedicated DNS policy: %#v", policy["+.v2net.cc"])
	}
}

func TestApplyKeepsDNSDirectWithoutProxy(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - https://resolver.example/dns-query
  nameserver-policy:
    geosite:cn: tls://cn.example
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(input, false, true)
	if err != nil {
		t.Fatalf("Apply without proxy: %v", err)
	}
	dns := decodeDNS(t, got)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "https://resolver.example/dns-query#DIRECT" {
		t.Fatalf("DNS without proxy must remain DIRECT: %#v", got)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "tls://cn.example#DIRECT" {
		t.Fatalf("DNS policy without proxy must remain DIRECT: %#v", got)
	}
}

func TestApplyRemovesRetiredSmartDNSAndRefusesWhenNoUpstreamConfigured(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - 127.0.0.1:6053
    - 127.0.0.1:6054
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(input, true, true)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	dns := decodeDNS(t, got)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "rcode://refused" {
		t.Fatalf("empty managed upstream pool must refuse, got %#v", got)
	}
	if strings.Contains(got, "6053") || strings.Contains(got, "6054") {
		t.Fatalf("retired SmartDNS listener retained:\n%s", got)
	}
}

func TestApplyRoutesPlaintextUpstreamDirect(t *testing.T) {
	input := `dns:
  nameserver: [223.5.5.5, "udp://119.29.29.29:53", "tcp://[2606:4700:4700::1111]:53"]
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(input, true, true)
	if err != nil { t.Fatalf("Apply plaintext upstream: %v", err) }
	servers := decodeDNS(t, got)["nameserver"].([]any)
	want := []any{"223.5.5.5#DIRECT", "udp://119.29.29.29:53#DIRECT", "tcp://[2606:4700:4700::1111]:53#DIRECT"}
	if len(servers) != len(want) { t.Fatalf("nameservers = %#v", servers) }
	for i := range want { if servers[i] != want[i] { t.Fatalf("nameserver[%d] = %#v, want %#v", i, servers[i], want[i]) } }
}

func TestApplyRequiresManagedProxyGroup(t *testing.T) {
	input := "dns:\n  enable: true\n  nameserver: [https://resolver.example/dns-query]\nproxy-groups: []\n"
	got, err := Apply(input, true, true)
	if err != nil {
		t.Fatalf("Apply without PROXY group: %v", err)
	}
	dns := decodeDNS(t, got)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "https://resolver.example/dns-query#DIRECT" {
		t.Fatalf("DNS without managed PROXY group must remain DIRECT, got %#v", got)
	}
}

func TestApplyCreatesMissingDNSSectionFailClosed(t *testing.T) {
	got, err := Apply("mixed-port: 7890\n", false, true)
	if err != nil {
		t.Fatalf("Apply without dns section: %v", err)
	}
	if !strings.Contains(got, "rcode://refused") {
		t.Fatalf("missing DNS section was not initialized fail-closed:\n%s", got)
	}
}

func TestApplyAcceptsScalarNameserverAndEmptyLegacyValue(t *testing.T) {
	scalar := `dns:
  nameserver: https://resolver.example/dns-query
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(scalar, true, true)
	if err != nil {
		t.Fatalf("Apply scalar nameserver: %v", err)
	}
	servers := decodeDNS(t, got)["nameserver"].([]any)
	if len(servers) != 1 || servers[0] != "https://resolver.example/dns-query#DIRECT" {
		t.Fatalf("scalar nameserver not normalized: %#v", servers)
	}

	empty := "dns:\n  nameserver:\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies: [node-a]\n"
	got, err = Apply(empty, true, true)
	if err != nil {
		t.Fatalf("Apply empty legacy nameserver: %v", err)
	}
	servers = decodeDNS(t, got)["nameserver"].([]any)
	if len(servers) != 1 || servers[0] != "rcode://refused" {
		t.Fatalf("empty legacy nameserver must fail closed: %#v", servers)
	}
}


func TestParseBootstrapResolversDefaultsAndCanonicalizes(t *testing.T) {
	got, err := ParseBootstrapResolvers("")
	if err != nil { t.Fatal(err) }
	if strings.Join(got, ",") != "tls://223.5.5.5,tls://223.6.6.6" { t.Fatalf("defaults = %#v", got) }
	got, err = ParseBootstrapResolvers("tls://1.1.1.1\n tls://[2606:4700:4700::1111]:853\ntls://1.1.1.1")
	if err != nil { t.Fatal(err) }
	if len(got) != 2 || got[0] != "tls://1.1.1.1" || got[1] != "tls://[2606:4700:4700::1111]:853" { t.Fatalf("canonical pool = %#v", got) }
}

func TestParseBootstrapResolversRejectsUnsafeOrInvalidEndpoints(t *testing.T) {
	for _, raw := range []string{"https://dns.example/dns-query","tls://dns.example","8.8.8.8","tls://127.0.0.1","tls://0.0.0.0","tls://169.254.1.1","tls://1.1.1.1:99999","tls://1.1.1.1\ntls://8.8.8.8\ntls://9.9.9.9\ntls://4.2.2.2\ntls://208.67.222.222"} {
		if _, err := ParseBootstrapResolvers(raw); err == nil { t.Errorf("unsafe bootstrap pool accepted: %q", raw) }
	}
}

func TestApplyWithBootstrapUsesOneMasterManagedPool(t *testing.T) {
	input := `dns:
  enable: true
  nameserver: [https://resolver.example/dns-query]
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	pool, err := ParseBootstrapResolvers("tls://1.1.1.1\ntls://[2606:4700:4700::1111]")
	if err != nil { t.Fatal(err) }
	got, err := ApplyWithBootstrap(input, true, true, pool)
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		values := dns[key].([]any)
		if len(values) != 2 || values[0] != "tls://1.1.1.1#DIRECT" || values[1] != "tls://[2606:4700:4700::1111]#DIRECT" { t.Fatalf("%s did not use Master-managed pool: %#v", key, values) }
	}
}


func TestParseDefaultNameserverResolversDefaultsAndValidatesEncryptedEndpoints(t *testing.T) {
	got, err := ParseDefaultNameserverResolvers("")
	if err != nil { t.Fatal(err) }
	if strings.Join(got, ",") != strings.Join(DefaultNameserverResolvers(), ",") {
		t.Fatalf("default ordinary resolver pool = %#v", got)
	}
	got, err = ParseDefaultNameserverResolvers("https://resolver.example/dns-query\ntls://dot.example:853\nquic://doq.example:853\nhttps://resolver.example/dns-query")
	if err != nil { t.Fatal(err) }
	if len(got) != 3 || got[0] != "https://resolver.example/dns-query" || got[1] != "tls://dot.example:853" || got[2] != "quic://doq.example:853" {
		t.Fatalf("canonical ordinary resolver pool = %#v", got)
	}
}

func TestParseDefaultNameserverResolversRejectsUnsafeEndpoints(t *testing.T) {
	cases := []string{
		"udp://resolver.example",
		"223.5.5.5#INVALID",
		"https://",
		"https://user:pass@resolver.example/dns-query",
		"tls://dot.example/path",
		"quic://doq.example?mode=fast",
		"https://resolver.example:99999/dns-query",
		strings.Join([]string{
			"https://a.example/dns-query", "https://b.example/dns-query",
			"https://c.example/dns-query", "https://d.example/dns-query",
			"https://e.example/dns-query", "https://f.example/dns-query",
			"https://g.example/dns-query", "https://h.example/dns-query",
			"https://i.example/dns-query",
		}, "\n"),
	}
	for _, raw := range cases {
		if _, err := ParseDefaultNameserverResolvers(raw); err == nil {
			t.Errorf("unsafe or invalid ordinary resolver pool accepted: %q", raw)
		}
	}
}

func TestApplyWithDNSSettingsOverridesSavedDefaultAndKeepsExplicitPolicy(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - rcode://refused
  nameserver-policy:
    geosite:cn:
      - https://cn-resolver.example/dns-query
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	bootstrap, err := ParseBootstrapResolvers("tls://1.1.1.1\ntls://9.9.9.9")
	if err != nil { t.Fatal(err) }
	ordinary, err := ParseDefaultNameserverResolvers("https://new-resolver.example/dns-query\ntls://new-dot.example:853")
	if err != nil { t.Fatal(err) }
	got, err := ApplyWithDNSSettings(input, true, true, bootstrap, ordinary)
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	servers := dns["nameserver"].([]any)
	want := []any{
		"https://new-resolver.example/dns-query#DIRECT",
		"tls://new-dot.example:853#DIRECT",
	}
	if len(servers) != len(want) || servers[0] != want[0] || servers[1] != want[1] {
		t.Fatalf("Master defaults did not replace saved refusal sentinel: got=%#v want=%#v", servers, want)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	cn := policy["geosite:cn"].([]any)
	if len(cn) != 1 || cn[0] != "https://cn-resolver.example/dns-query#DIRECT" {
		t.Fatalf("explicit nameserver-policy was not preserved and routed: %#v", cn)
	}
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		values := dns[key].([]any)
		if len(values) != 2 || values[0] != "tls://1.1.1.1#DIRECT" || values[1] != "tls://9.9.9.9#DIRECT" {
			t.Fatalf("%s did not use Master Bootstrap pool: %#v", key, values)
		}
	}
}

func TestApplyWithDNSSettingsKeepsDNSDirectWithoutProxy(t *testing.T) {
	input := `dns:
  nameserver: [https://old-resolver.example/dns-query]
  nameserver-policy:
    geosite:cn: [https://cn-resolver.example/dns-query]
proxy-groups: []
`
	bootstrap := DefaultBootstrapResolvers()
	ordinary := DefaultNameserverResolvers()
	got, err := ApplyWithDNSSettings(input, false, true, bootstrap, ordinary)
	if err != nil { t.Fatal(err) }
	dns := decodeDNS(t, got)
	servers := dns["nameserver"].([]any)
	if len(servers) != len(DefaultNameserverResolvers()) {
		t.Fatalf("no-proxy DNS must retain the managed DIRECT resolver pool: %#v", servers)
	}
	for i, server := range servers {
		if server != DefaultNameserverResolvers()[i]+"#DIRECT" { t.Fatalf("no-proxy resolver[%d]=%#v", i, server) }
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "https://cn-resolver.example/dns-query#DIRECT" {
		t.Fatalf("no-proxy policy resolver must be DIRECT: %#v", got)
	}
}


func TestApplyWithDNSSettingsAddsDirectRulesForConfiguredBootstrapIPs(t *testing.T) {
	input := `dns:
  nameserver: [rcode://refused]
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - IP-CIDR,223.5.5.5/32,DIRECT,no-resolve
  - IP-CIDR,223.6.6.6/32,DIRECT,no-resolve
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - MATCH,PROXY
`
	bootstrap, err := ParseBootstrapResolvers("tls://223.5.5.5\ntls://1.1.1.1\ntls://[2606:4700:4700::1111]:853")
	if err != nil { t.Fatal(err) }
	got, err := ApplyWithDNSSettings(input, true, true, bootstrap, DefaultNameserverResolvers())
	if err != nil { t.Fatal(err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	rules, ok := doc["rules"].([]any)
	if !ok || len(rules) != 6 {
		t.Fatalf("Bootstrap DNS direct rules missing: %#v", doc["rules"])
	}
	if rules[0] != "DOMAIN-SUFFIX,v2net.cc,DIRECT" ||
		rules[1] != "IP-CIDR,223.5.5.5/32,DIRECT,no-resolve" ||
		rules[2] != "IP-CIDR,1.1.1.1/32,DIRECT,no-resolve" ||
		rules[3] != "IP-CIDR6,2606:4700:4700::1111/128,DIRECT,no-resolve" ||
		rules[4] != "DOMAIN-SUFFIX,v2net.cc,DIRECT" ||
		rules[5] != "MATCH,PROXY" {
		t.Fatalf("Bootstrap DNS route rules = %#v", rules)
	}
}

func TestApplyWithDNSSettingsDoesNotDuplicateExistingBootstrapDirectRules(t *testing.T) {
	input := `dns:
  nameserver: [rcode://refused]
rules:
  - IP-CIDR,223.5.5.5/32,DIRECT,no-resolve
  - IP-CIDR,223.6.6.6/32,DIRECT,no-resolve
  - MATCH,PROXY
`
	got, err := ApplyWithDNSSettings(input, true, true, DefaultBootstrapResolvers(), DefaultNameserverResolvers())
	if err != nil { t.Fatal(err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	rules := doc["rules"].([]any)
	if len(rules) != 3 {
		t.Fatalf("existing Bootstrap DNS rules were duplicated: %#v", rules)
	}
}

func TestParseDefaultNameserverResolversAcceptsPlaintextIPv4AndIPv6(t *testing.T) {
	got, err := ParseDefaultNameserverResolvers("223.5.5.5\n119.29.29.29:53\nudp://8.8.8.8:53\ntcp://[2606:4700:4700::1111]:53\n2606:4700:4700::1001")
	if err != nil { t.Fatalf("plaintext DNS should be accepted: %v", err) }
	want := []string{"223.5.5.5", "119.29.29.29:53", "udp://8.8.8.8:53", "tcp://[2606:4700:4700::1111]:53", "2606:4700:4700::1001"}
	if len(got) != len(want) { t.Fatalf("got %#v want %#v", got, want) }
	for i := range want { if got[i] != want[i] { t.Fatalf("got[%d]=%q want %q", i, got[i], want[i]) } }
}

func TestParseDefaultNameserverResolversRejectsPlaintextHostnamesAndUnsafeValues(t *testing.T) {
	for _, raw := range []string{"dns.example", "dns.example#DIRECT", "udp://dns.example:53", "tcp://127.0.0.1/path", "0.0.0.0", "224.0.0.1", "223.5.5.5#GLOBAL"} {
		if _, err := ParseDefaultNameserverResolvers(raw); err == nil { t.Errorf("unsafe plaintext resolver accepted: %q", raw) }
	}
}

func TestApplyRoutesPlaintextPolicyDirectAndEncryptedPolicyProxy(t *testing.T) {
	input := `dns:
  nameserver: [223.5.5.5]
  nameserver-policy:
    geosite:cn: [119.29.29.29, https://doh.example/dns-query]
proxy-groups:
  - name: PROXY
    type: select
    proxies: [node-a]
`
	got, err := Apply(input, true, true)
	if err != nil { t.Fatal(err) }
	policy := decodeDNS(t, got)["nameserver-policy"].(map[string]any)
	servers := policy["geosite:cn"].([]any)
	want := []any{"119.29.29.29#DIRECT", "https://doh.example/dns-query#DIRECT"}
	if len(servers) != len(want) { t.Fatalf("policy = %#v", servers) }
	for i := range want { if servers[i] != want[i] { t.Fatalf("policy[%d]=%#v want %#v", i, servers[i], want[i]) } }
}

func TestParseDefaultNameserverResolversPreservesExplicitRouting(t *testing.T) {
	got, err := ParseDefaultNameserverResolvers("223.5.5.5#DIRECT\n119.29.29.29#DIRECT\nhttps://dns.example/query#DIRECT")
	if err != nil { t.Fatalf("explicit routing selectors should be accepted: %v", err) }
	want := []string{"223.5.5.5#DIRECT", "119.29.29.29#PROXY", "https://dns.example/query#DIRECT"}
	if len(got) != len(want) { t.Fatalf("got %#v want %#v", got, want) }
	for i := range want { if got[i] != want[i] { t.Fatalf("got[%d]=%q want %q", i, got[i], want[i]) } }
}
