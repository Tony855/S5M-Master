package app

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestNormalizeAgentProxyConfigRejectsDuplicateMappingKeys(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "duplicate top-level dns",
			yaml: "dns:\n  enable: true\ndns:\n  enable: false\n",
		},
		{
			name: "duplicate nested dns nameserver",
			yaml: "dns:\n  nameserver:\n    - 127.0.0.1:6053\n  nameserver:\n    - 1.1.1.1\n",
		},
		{
			name: "duplicate TUN route key",
			yaml: "tun:\n  route-exclude-address: []\n  route-exclude-address: [0.0.0.0/0]\n",
		},
		{
			name: "quoted and unquoted duplicate key",
			yaml: "dns:\n  enable: true\n  \"enable\": false\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := normalizeAgentProxyConfig(tc.yaml); err == nil {
				t.Fatal("ambiguous duplicate mapping key must be rejected")
			}
		})
	}
}

func TestMergeManagedProxySectionsRejectsDuplicateCustomMappingKeys(t *testing.T) {
	custom := "mode: rule\ndns:\n  enable: true\ndns:\n  enable: false\n"
	generated := "mode: rule\nproxies: []\nproxy-groups: []\nrules: []\n"
	if _, err := mergeManagedProxySections(custom, generated); err == nil {
		t.Fatal("duplicate custom mapping key must be rejected before merging")
	}
}

func TestNormalizeAgentProxyConfigKeepsOnlyMixedProxyListenerOn7890(t *testing.T) {
	input := `secret: test-secret
mixed-port: 7890
port: 8080
socks-port: 8081
redir-port: 8082
tproxy-port: 8083
listeners:
  - name: unsafe-socks
    type: socks
    listen: 0.0.0.0
    port: 7891
allow-lan: true
external-controller: 0.0.0.0:8088
dns:
  fake-ip-filter:
    - '*.lan'
tun:
  enable: true
  route-exclude-address:
    - 10.1.2.0/24
    - 223.5.5.5/32
    - 119.29.29.29/32
proxies:
  - name: upstream
    type: socks5
    server: 203.0.113.10
    port: 1080
  - name: upstream-v6
    type: socks5
    server: 2001:db8::20
    port: 1081
`
	got, err := normalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("normalizeAgentProxyConfig: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil {
		t.Fatalf("decode normalized YAML: %v", err)
	}
	if config["mixed-port"] != 7890 {
		t.Errorf("mixed-port = %#v, want 7890: %s", config["mixed-port"], got)
	}
	for _, key := range []string{"port", "socks-port", "redir-port", "tproxy-port", "listeners"} {
		if _, exists := config[key]; exists {
			t.Errorf("additional proxy listener %q must be removed: %s", key, got)
		}
	}
	if config["allow-lan"] != false {
		t.Fatalf("allow-lan = %#v, want false", config["allow-lan"])
	}
	if config["bind-address"] != "127.0.0.1" {
		t.Fatalf("bind-address = %#v, want 127.0.0.1", config["bind-address"])
	}
	if _, exists := config["authentication"]; exists {
		t.Fatalf("proxy authentication must be opt-in, got %#v", config["authentication"])
	}
	if config["external-controller"] != "127.0.0.1:8088" {
		t.Fatalf("external-controller = %#v", config["external-controller"])
	}
	if config["find-process-mode"] != "strict" {
		t.Fatalf("find-process-mode = %#v, want strict", config["find-process-mode"])
	}
	dns, ok := config["dns"].(map[string]any)
	if !ok {
		t.Fatalf("dns is not a mapping: %#v", config["dns"])
	}
	filters, ok := dns["fake-ip-filter"].([]any)
	if !ok {
		t.Fatalf("fake-ip-filter is not a sequence: %#v", dns["fake-ip-filter"])
	}
	for _, want := range []string{"*.lan", "*.local", "geosite:private", "+.v2net.cc"} {
		found := false
		for _, item := range filters {
			if item == want { found = true; break }
		}
		if !found { t.Errorf("fake-ip-filter missing %q: %#v", want, filters) }
	}
	if config["ipv6"] != true {
		t.Errorf("ipv6 = %#v, want true for dual-stack TUN routing", config["ipv6"])
	}
	if dns["fake-ip-range6"] != "fdfe:dcba:9876::1/64" {
		t.Errorf("dns.fake-ip-range6 = %#v, want fdfe:dcba:9876::1/64", dns["fake-ip-range6"])
	}
	if dns["ipv6"] != true {
		t.Errorf("dns.ipv6 = %#v, want true to preserve AAAA answers", dns["ipv6"])
	}
	tun, ok := config["tun"].(map[string]any)
	if !ok { t.Fatalf("tun is not a mapping: %#v", config["tun"]) }
	if tun["enable"] != true {
		t.Errorf("TUN enable was not preserved: %#v", tun["enable"])
	}
	dnsHijack, ok := tun["dns-hijack"].([]any)
	if !ok { t.Fatalf("tun dns-hijack is not a sequence: %#v", tun["dns-hijack"]) }
	foundDNSHijack := false
	for _, item := range dnsHijack { if item == "any:53" { foundDNSHijack = true; break } }
	if !foundDNSHijack { t.Errorf("tun dns-hijack missing any:53: %#v", dnsHijack) }
	foundTCPDNSHijack := false
	for _, item := range dnsHijack { if item == "tcp://any:53" { foundTCPDNSHijack = true; break } }
	if !foundTCPDNSHijack { t.Errorf("tun dns-hijack missing tcp://any:53: %#v", dnsHijack) }
	addresses, ok := tun["route-exclude-address"].([]any)
	if !ok { t.Fatalf("route-exclude-address is not a sequence: %#v", tun["route-exclude-address"]) }
	for _, want := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "203.0.113.10/32", "2001:db8::20/128", "10.1.2.0/24"} {
		found := false
		for _, item := range addresses { if item == want { found = true; break } }
		if !found { t.Errorf("route-exclude-address missing %q: %#v", want, addresses) }
	}
	for _, item := range addresses {
		if item == "198.18.0.0/16" { t.Fatalf("fake-IP range must remain routed through TUN: %#v", addresses) }
		if item == "223.5.5.5/32" || item == "119.29.29.29/32" {
			t.Fatalf("legacy public DNS bypass %v must be removed from persisted TUN exclusions: %#v", item, addresses)
		}
	}
}

func TestNormalizeAgentProxyConfigPreservesExplicitProxyAuthentication(t *testing.T) {
	input := `secret: api-secret
allow-lan: false
authentication:
  - "operator:custom-password"
`
	got, err := normalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalizeAgentProxyConfig: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil { t.Fatalf("decode YAML: %v", err) }
	auth, ok := config["authentication"].([]any)
	if !ok || len(auth) != 1 || auth[0] != "operator:custom-password" { t.Fatalf("explicit operator authentication was not preserved: %#v", config["authentication"]) }
	if config["allow-lan"] != false { t.Fatalf("allow-lan = %#v, want false", config["allow-lan"]) }
	if config["bind-address"] != "127.0.0.1" { t.Fatalf("bind-address = %#v, want 127.0.0.1", config["bind-address"]) }
}

func TestNormalizeAgentProxyConfigKeepsBootstrapIndependentFromSmartDNSAndTUN(t *testing.T) {
	input := `secret: test-secret
dns:
  default-nameserver:
    - 127.0.0.1:6053
    - bootstrap.example.com
    - 9.9.9.9
  proxy-server-nameserver:
    - 127.0.0.1:6053
    - resolver.example.com
    - 8.8.4.4
tun:
  enable: true
`
	got, err := normalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalize config: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil { t.Fatalf("decode config: %v", err) }
	dns := config["dns"].(map[string]any)
	for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
		servers, ok := dns[key].([]any)
		if !ok { t.Fatalf("%s is not a sequence: %#v", key, dns[key]) }
		seen := map[string]bool{}
		for _, raw := range servers {
			server, ok := raw.(string)
			if !ok || !strings.HasPrefix(server, "tls://") || net.ParseIP(strings.TrimPrefix(server, "tls://")) == nil {
				t.Errorf("%s contains non-encrypted or non-literal bootstrap %v", key, raw); continue
			}
			if strings.TrimPrefix(server, "tls://") == "127.0.0.1" || strings.TrimPrefix(server, "tls://") == "127.0.0.1:6053" {
				t.Errorf("%s must not point to SmartDNS: %q", key, server)
			}
			seen[server] = true
		}
		for _, required := range []string{"tls://223.5.5.5", "tls://223.6.6.6"} {
			if !seen[required] { t.Errorf("%s missing independent bootstrap %s: %#v", key, required, servers) }
		}
	}
	tun := config["tun"].(map[string]any)
	excluded := tun["route-exclude-address"].([]any)
	for _, required := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7", "fe80::/10"} {
		found := false
		for _, raw := range excluded { if raw == required { found = true; break } }
		if !found { t.Errorf("TUN route exclusions missing %s: %#v", required, excluded) }
	}
	for _, forbidden := range []string{"223.5.5.5/32", "119.29.29.29/32"} {
		for _, raw := range excluded {
			if raw == forbidden { t.Errorf("public bootstrap resolver %s must not bypass TUN by default: %#v", forbidden, excluded) }
		}
	}
}

func TestNormalizeAgentProxyConfigRoutesChinaDomainsToDomesticDoT(t *testing.T) {
	input := `secret: test-secret
dns:
  nameserver-policy:
    "geosite:cn": 9.9.9.9
    "+.internal": 10.0.0.1
`
	got, err := normalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalizeAgentProxyConfig: %v", err) }
	var root map[string]any
	if err := yaml.Unmarshal([]byte(got), &root); err != nil { t.Fatal(err) }
	dns := root["dns"].(map[string]any)
	policy := dns["nameserver-policy"].(map[string]any)
	if policy["geosite:cn"] != "127.0.0.1:6054" {
		t.Fatalf("geosite:cn policy = %#v, want domestic SmartDNS listener; YAML:\n%s", policy["geosite:cn"], got)
	}
	if policy["+.internal"] != "10.0.0.1" {
		t.Fatalf("custom nameserver policy was not preserved: %#v", policy)
	}
}
 
func TestNormalizeAgentProxyConfigIsIdempotent(t *testing.T) {
	input := `allow-lan: true
mixed-port: 7890
secret: test-secret
tun:
  enable: true
dns:
  enable: true
`
	first, err := normalizeAgentProxyConfig(input)
	if err != nil {
		t.Fatalf("first normalization: %v", err)
	}
	second, err := normalizeAgentProxyConfig(first)
	if err != nil {
		t.Fatalf("second normalization: %v", err)
	}
	if first != second {
		t.Fatalf("normalization must be idempotent; first and second output differ:\nFIRST:\n%s\nSECOND:\n%s", first, second)
	}
}

func TestBuildConfigForMachineExposesOnlyAgentMixedProxyListener(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "config-ports.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	app := &App{store: store}
	controllerYAML, err := app.BuildConfigForMachine("")
	if err != nil { t.Fatalf("BuildConfigForMachine(controller): %v", err) }
	if !strings.Contains(controllerYAML, "mixed-port: 8080") {
		t.Fatalf("controller config should retain its separate local listener:\n%s", controllerYAML)
	}

	agentYAML, err := app.BuildConfigForMachine("node-a")
	if err != nil { t.Fatalf("BuildConfigForMachine(agent): %v", err) }
	if !strings.Contains(agentYAML, "mixed-port: 7890") {
		t.Errorf("Agent config missing mixed-port 7890:\\n%s", agentYAML)
	}
	var agentConfig map[string]any
	if err := yaml.Unmarshal([]byte(agentYAML), &agentConfig); err != nil {
		t.Fatalf("decode generated Agent config: %v", err)
	}
	if tun, ok := agentConfig["tun"].(map[string]any); !ok || tun["enable"] != true {
		t.Errorf("new Agent config must enable TUN by default, got %#v:\\n%s", agentConfig["tun"], agentYAML)
	}
	for _, forbidden := range []string{"socks-port:", "redir-port:", "tproxy-port:", "listeners:", "allow-lan: true"} {
		if strings.Contains(agentYAML, forbidden) {
			t.Errorf("Agent config must not expose additional proxy listener %q:\\n%s", forbidden, agentYAML)
		}
	}
	for _, want := range []string{"allow-lan: false", "external-controller: 127.0.0.1:8088", "listen: 127.0.0.1:5353", "DOMAIN-SUFFIX,v2net.cc,DIRECT", "enable: true", "127.0.0.1:6053"} {
		if !strings.Contains(agentYAML, want) {
			t.Errorf("Agent initial config missing %q:\\n%s", want, agentYAML)
		}
	}
}

func TestSyncAuthorizedNodeConfigsRejectsNullExistingYAMLWithoutPanicOrWrites(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-null-yaml.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a":       "token-a",
		"agent_machine_node-b":       "token-b",
		"agent_mihomo_secret_node-a": "secret-a",
		"agent_mihomo_secret_node-b": "secret-b",
		"tun_enable":                 "true",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	const nullYAML = "null\n"
	const existingNodeB = "mixed-port: 7888\nsecret: node-b-secret\n"
	if err := store.SaveNodeConfig("node-a", nullYAML); err != nil {
		t.Fatalf("seed null node-a config: %v", err)
	}
	if err := store.SaveNodeConfig("node-b", existingNodeB); err != nil {
		t.Fatalf("seed node-b config: %v", err)
	}

	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err == nil {
		t.Fatal("sync should reject null existing YAML with an error")
	}

	for code, want := range map[string]string{
		"node-a": nullYAML,
		"node-b": existingNodeB,
	} {
		got, err := store.GetNodeConfig(code)
		if err != nil {
			t.Fatalf("GetNodeConfig(%s): %v", code, err)
		}
		if got == nil || got.YAML != want {
			t.Errorf("failed sync changed %s config: got=%+v, want YAML %q", code, got, want)
		}
	}
}

func TestSyncAuthorizedNodeConfigsDoesNotWriteBatchWhenAnyExistingYAMLIsInvalid(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-invalid-yaml.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a":       "token-a",
		"agent_machine_node-b":       "token-b",
		"agent_mihomo_secret_node-a": "secret-a",
		"agent_mihomo_secret_node-b": "secret-b",
		"tun_enable":                 "true",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	const invalidYAML = "proxies: [\n"
	const existingNodeB = "mixed-port: 7888\nsecret: node-b-secret\n"
	if err := store.SaveNodeConfig("node-a", invalidYAML); err != nil {
		t.Fatalf("seed invalid node-a config: %v", err)
	}
	if err := store.SaveNodeConfig("node-b", existingNodeB); err != nil {
		t.Fatalf("seed node-b config: %v", err)
	}
	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err == nil {
		t.Fatal("sync should fail when an authorized node has invalid existing YAML")
	}

	for code, want := range map[string]string{
		"node-a": invalidYAML,
		"node-b": existingNodeB,
	} {
		got, err := store.GetNodeConfig(code)
		if err != nil {
			t.Fatalf("GetNodeConfig(%s): %v", code, err)
		}
		if got == nil || got.YAML != want {
			t.Errorf("failed sync changed %s config: got=%+v, want YAML %q", code, got, want)
		}
	}
}

func TestSyncAuthorizedNodeConfigsPreservesNodeSettingsAndCanRetry(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-sync.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a":       "agent-token",
		"agent_mihomo_secret_node-a": "node-secret",
		"tun_enable":                 "true",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	customYAML := `mode: global
mixed-port: 7899
secret: keep-this-secret
tun:
  enable: false
dns:
  enable: true
  listen: 127.0.0.1:5353
proxy-groups:
  - name: CUSTOM-MANUAL
    type: select
    proxies:
      - DIRECT
proxies:
  - name: stale-proxy
    type: socks5
rules:
  - DOMAIN-SUFFIX,custom-node.example,DIRECT
  - MATCH,DIRECT
`
	if err := store.SaveNodeConfig("node-a", customYAML); err != nil {
		t.Fatalf("SaveNodeConfig: %v", err)
	}
	proxy := &Proxy{
		Name: "managed-proxy", Mode: "rule", Type: "socks5",
		Server: "192.0.2.50", Port: 1080, MachineCode: "node-a",
		SourceCIDR: "0.0.0.0/0", Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}

	app := &App{store: store}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := app.syncAuthorizedNodeConfigs(); err != nil {
			t.Fatalf("sync attempt %d: %v", attempt, err)
		}
		got, err := store.GetNodeConfig("node-a")
		if err != nil {
			t.Fatalf("GetNodeConfig attempt %d: %v", attempt, err)
		}
		if got == nil {
			t.Fatalf("node config missing after attempt %d", attempt)
		}
		for _, want := range []string{
			"mode: rule",
			"allow-lan: false",
			"secret: keep-this-secret",
			"enable: false",
			"listen: 127.0.0.1:5353",
			"managed-proxy",
			"CUSTOM-MANUAL",
			"PROXY",
			"DOMAIN-SUFFIX,custom-node.example,DIRECT",
			"MATCH,PROXY",
		} {
			if !strings.Contains(got.YAML, want) {
				t.Errorf("attempt %d: synced YAML lost or omitted %q:\n%s", attempt, want, got.YAML)
			}
		}
		if !strings.Contains(got.YAML, "mixed-port: 7890") || strings.Contains(got.YAML, "port: 7899") || strings.Contains(got.YAML, "stale-proxy") || strings.Contains(got.YAML, "MATCH,OLD-DIRECT") || strings.Contains(got.YAML, "MATCH,DIRECT") {
			t.Errorf("attempt %d: managed proxy/rule sections were not refreshed:\n%s", attempt, got.YAML)
		}
	}
}

func TestSyncAuthorizedNodeConfigsSkipsUnauthorizedNodeConfigs(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-authorization.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.UpdateSettings(map[string]string{
		"agent_machine_authorized":       "token-authorized",
		"agent_machine_revoked":          "   ",
		"agent_mihomo_secret_authorized": "authorized-secret",
		"tun_enable":                     "true",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	const authorizedExisting = "mixed-port: 7899\nsecret: preserve-authorized-secret\n"
	const unauthorizedExisting = "mixed-port: 7888\nsecret: preserve-revoked-secret\nproxies: []\nrules: []\n"
	if err := store.SaveNodeConfig("authorized", authorizedExisting); err != nil {
		t.Fatalf("seed authorized config: %v", err)
	}
	if err := store.SaveNodeConfig("revoked", unauthorizedExisting); err != nil {
		t.Fatalf("seed revoked config: %v", err)
	}

	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err != nil {
		t.Fatalf("sync authorized nodes: %v", err)
	}

	authorized, err := store.GetNodeConfig("authorized")
	if err != nil {
		t.Fatalf("read authorized config: %v", err)
	}
	if authorized == nil || !strings.Contains(authorized.YAML, "preserve-authorized-secret") || !strings.Contains(authorized.YAML, "mixed-port: 7890") {
		t.Fatalf("authorized node's custom settings should be preserved while adding the managed 7890 listener: %+v", authorized)
	}

	revoked, err := store.GetNodeConfig("revoked")
	if err != nil {
		t.Fatalf("read revoked config: %v", err)
	}
	if revoked == nil || revoked.YAML != unauthorizedExisting {
		t.Fatalf("unauthorized node config should not be touched by sync: got=%+v, want YAML %q", revoked, unauthorizedExisting)
	}
}

func TestSyncAuthorizedNodeConfigsWithNoAuthorizedNodesLeavesExistingConfigsUntouched(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-no-agents.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.SaveNodeConfig("historical-node", "mode: rule\n"); err != nil {
		t.Fatalf("SaveNodeConfig: %v", err)
	}
	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err != nil {
		t.Fatalf("sync with no authorized nodes should be a no-op: %v", err)
	}
	got, err := store.GetNodeConfig("historical-node")
	if err != nil {
		t.Fatalf("GetNodeConfig: %v", err)
	}
	if got == nil || got.YAML != "mode: rule\n" {
		t.Fatalf("sync with no authorized nodes unexpectedly changed historical config: %+v", got)
	}
}

func TestSaveNodeConfigsRollsBackEntireBatchOnWriteFailure(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-atomic.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.SaveNodeConfig("node-a", "mode: old\n"); err != nil {
		t.Fatalf("seed node-a config: %v", err)
	}
	if _, err := store.db.Exec(`CREATE TRIGGER reject_node_b_config BEFORE INSERT ON node_configs
		WHEN NEW.machine_code = 'node-b'
		BEGIN SELECT RAISE(ABORT, 'simulated node-b write failure'); END`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	err = store.SaveNodeConfigs(map[string]string{
		"node-a": "mode: updated\n",
		"node-b": "mode: new\n",
	})
	if err == nil {
		t.Fatal("SaveNodeConfigs should fail when one batch write fails")
	}

	got, err := store.GetNodeConfig("node-a")
	if err != nil {
		t.Fatalf("read node-a after failed batch: %v", err)
	}
	if got == nil || got.YAML != "mode: old\n" {
		t.Fatalf("failed batch partially changed node-a config: got=%+v", got)
	}
	nodeB, err := store.GetNodeConfig("node-b")
	if err != nil {
		t.Fatalf("read node-b after failed batch: %v", err)
	}
	if nodeB != nil {
		t.Fatalf("failed batch unexpectedly persisted node-b config: %+v", nodeB)
	}
}

func TestSaveNodeConfigsEmptyBatchIsNoOp(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-empty.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.SaveNodeConfigs(map[string]string{}); err != nil {
		t.Fatalf("empty batch should be a no-op: %v", err)
	}
}

func TestBuildConfigMapsDisabledCIDRToEnabledEndpoint(t *testing.T) {
	proxies := []Proxy{
		{
			ID: 5, Name: "S5M-23049", Mode: "proxy",
			Type: "socks5", Server: "151.242.11.70", Port: 23049,
			MachineCode: "__GLOBAL__", SourceCIDR: "192.168.1.250/32", Enabled: false,
		},
		{
			ID: 7, Name: "socks5-151.242.11.70:23049", Mode: "proxy",
			Type: "socks5", Server: "151.242.11.70", Port: 23049,
			MachineCode: "__GLOBAL__", SourceCIDR: "0.0.0.0/0", Enabled: true,
		},
		{
			ID: 8, Name: "socks5-2401:b60:e00e:7244:::23050", Mode: "proxy",
			Type: "socks5", Server: "2401:b60:e00e:7244::", Port: 23050,
			MachineCode: "__GLOBAL__", SourceCIDR: "0.0.0.0/0", Enabled: true,
		},
	}

	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("生成配置失败：%v", err)
	}

	wantRule := "SRC-IP-CIDR,192.168.1.250/32,socks5-151.242.11.70:23049"
	if !strings.Contains(got, wantRule) {
		t.Fatalf("缺少预期分流规则 %q\n生成内容：\n%s", wantRule, got)
	}
	if strings.Contains(got, "NETWORK,UDP,DIRECT") {
		t.Fatal("不应生成全局 UDP 直连规则")
	}
	if !strings.Contains(got, "MATCH,PROXY") {
		t.Fatal("规则模式必须以 MATCH,PROXY 收尾")
	}
	if strings.Contains(got, "MATCH,DIRECT") || strings.Contains(got, "MATCH,REJECT") {
		t.Fatal("存在可用代理时，未命中流量不能直连或拒绝")
	}
	for _, unwanted := range []string{"221111cdn", "^abc.*2222com"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("不应自动生成未配置的拦截规则 %q", unwanted)
		}
	}
	if strings.Contains(got, "name: S5M-23049") {
		t.Fatal("禁用的 ID 5 不应被写入代理出口列表")
	}
}

func TestBuildConfigRejectsDuplicateCIDR(t *testing.T) {
	proxies := []Proxy{
		{
			Name: "proxy-a", Mode: "proxy", Type: "socks5",
			Server: "192.0.2.10", Port: 1080,
			MachineCode: "__GLOBAL__", SourceCIDR: "192.168.1.250/32", Enabled: true,
		},
		{
			Name: "proxy-b", Mode: "proxy", Type: "socks5",
			Server: "192.0.2.11", Port: 1080,
			MachineCode: "__GLOBAL__", SourceCIDR: "192.168.1.250/32", Enabled: true,
		},
	}

	if _, err := buildConfigFromProxies(proxies, "", "test-secret"); err == nil {
		t.Fatal("重复客户端网段应返回错误")
	}
}

func TestBuildConfigRejectsInvalidCIDR(t *testing.T) {
	proxies := []Proxy{
		{
			Name: "proxy-a", Mode: "proxy", Type: "socks5",
			Server: "192.0.2.10", Port: 1080,
			MachineCode: "__GLOBAL__", SourceCIDR: "not-a-cidr", Enabled: true,
		},
	}

	if _, err := buildConfigFromProxies(proxies, "", "test-secret"); err == nil {
		t.Fatal("无效 CIDR 应返回错误")
	}
}

func TestBuildConfigRejectsInvalidPersistedProxy(t *testing.T) {
	tests := []struct {
		name  string
		proxy Proxy
	}{
		{name: "empty name", proxy: Proxy{Mode: "proxy", Type: "socks5", Server: "proxy.example", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true}},
		{name: "unsupported type", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "vmess+ws", Server: "proxy.example", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true}},
		{name: "empty server", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true}},
		{name: "server contains whitespace", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Server: "proxy example", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true}},
		{name: "invalid port", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Server: "proxy.example", Port: 65536, MachineCode: "__GLOBAL__", Enabled: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildConfigFromProxies([]Proxy{tt.proxy}, "", "test-secret"); err == nil {
				t.Fatal("invalid persisted proxy should be rejected")
			}
		})
	}
}

func TestBuildConfigNormalizesPersistedProxyFields(t *testing.T) {
	proxy := Proxy{
		Name: " proxy-a ", Mode: " proxy ", Type: " SOCKS5 ",
		Server: " proxy.example ", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true,
	}
	got, err := buildConfigFromProxies([]Proxy{proxy}, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	for _, want := range []string{"name: proxy-a", "type: socks5", "server: proxy.example"} {
		if !strings.Contains(got, want) {
			t.Errorf("generated config missing normalized field %q:\\n%s", want, got)
		}
	}
}

func TestMergeManagedRuleValuesRequiresOneTerminalMatchAndValidCustomRules(t *testing.T) {
	generated := []any{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"DOMAIN,controller.example.com,DIRECT",
		"MATCH,REJECT",
	}
	for _, tc := range []struct {
		name string
		custom any
	}{
		{name: "scalar rules", custom: "DOMAIN-SUFFIX,custom.example,DIRECT"},
		{name: "object rule", custom: []any{map[string]any{"rule": "DOMAIN-SUFFIX,custom.example,DIRECT"}}},
		{name: "empty rule", custom: []any{" "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mergeManagedRuleValues(tc.custom, generated); err == nil {
				t.Fatal("malformed custom rules must be rejected")
			}
		})
	}
	for _, tc := range []struct {
		name string
		generated []any
	}{
		{name: "missing terminal", generated: []any{"DOMAIN-SUFFIX,v2net.cc,DIRECT"}},
		{name: "multiple terminals", generated: []any{"MATCH,DIRECT", "MATCH,REJECT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mergeManagedRuleValues([]any{"DOMAIN-SUFFIX,custom.example,DIRECT"}, tc.generated); err == nil {
				t.Fatal("generated rules must contain exactly one terminal MATCH")
			}
		})
	}

	merged, err := mergeManagedRuleValues([]any{
		"DOMAIN-SUFFIX,custom.example,DIRECT",
		"MATCH,DIRECT",
		"DOMAIN-SUFFIX,custom.example,DIRECT",
	}, generated)
	if err != nil {
		t.Fatalf("merge valid custom rules: %v", err)
	}
	if len(merged) != 4 || merged[0] != generated[0] || merged[1] != generated[1] ||
		merged[2] != "DOMAIN-SUFFIX,custom.example,DIRECT" || merged[3] != "MATCH,REJECT" {
		t.Fatalf("unexpected merged rule order or terminal policy: %#v", merged)
	}
}

func TestMergeManagedProxySectionsPreservesCustomSettings(t *testing.T) {
	custom := `mode: global
mixed-port: 7890
dns:
  enable: true
proxies:
  - name: stale-proxy
    type: socks5
rules:
  - DOMAIN-SUFFIX,custom.example,DIRECT
  - MATCH,DIRECT
`
	generated := `mode: rule
mixed-port: 8080
proxies:
  - name: managed-proxy
    type: http
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - DOMAIN,controller.example.com,DIRECT
  - MATCH,REJECT
`

	got, err := mergeManagedProxySections(custom, generated)
	if err != nil {
		t.Fatalf("合并全局配置失败: %v", err)
	}
	for _, want := range []string{"mode: rule", "mixed-port: 7890", "enable: true", "managed-proxy", "DOMAIN-SUFFIX,v2net.cc,DIRECT", "DOMAIN,controller.example.com,DIRECT", "DOMAIN-SUFFIX,custom.example,DIRECT", "MATCH,REJECT"} {
		if !strings.Contains(got, want) {
			t.Errorf("合并配置缺少 %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "stale-proxy") || strings.Contains(got, "MATCH,DIRECT") || strings.Contains(got, "GEOIP,CN,DIRECT") {
		t.Fatalf("严格规则模式必须移除旧终结 MATCH/DIRECT 和大陆自动直连:\n%s", got)
	}
	if strings.Index(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") > strings.Index(got, "DOMAIN-SUFFIX,custom.example,DIRECT") ||
		strings.Index(got, "DOMAIN-SUFFIX,custom.example,DIRECT") > strings.Index(got, "MATCH,REJECT") {
		t.Fatalf("系统直连规则、自定义规则、最终 MATCH 顺序错误:\n%s", got)
	}
}

func TestMergeManagedProxySectionsRejectsInvalidOrEmptyYAML(t *testing.T) {
	generated := "mode: rule\nproxies: []\nrules: []\n"
	for _, custom := range []string{"not: [valid", "[]", ""} {
		if _, err := mergeManagedProxySections(custom, generated); err == nil {
			t.Errorf("全局配置 %q 应返回错误", custom)
		}
	}
}

func TestGetOrCreateMihomoSecretReusesConfiguredSecret(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "mihomo-secret-test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	app := &App{cfg: Config{MihomoSecret: "configured-secret"}, store: store}
	got, err := app.getOrCreateMihomoSecret("mihomo_secret_controller")
	if err != nil {
		t.Fatalf("getOrCreateMihomoSecret(): %v", err)
	}
	if got != "configured-secret" {
		t.Fatalf("secret = %q, want configured secret", got)
	}
	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings(): %v", err)
	}
	if settings["mihomo_secret_controller"] != "configured-secret" {
		t.Fatalf("persisted secret = %q, want configured secret", settings["mihomo_secret_controller"])
	}
}

func TestBuildConfigForMachineExcludesUnboundProxy(t *testing.T) {
	proxies := []Proxy{
		{Name: "bound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "node-a", Enabled: true},
		{Name: "unbound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.11", Port: 1081, Enabled: true},
	}
	got, err := buildConfigFromProxies(proxies, "node-a", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	if !strings.Contains(got, "bound-proxy") {
		t.Fatal("node-specific config should include its bound proxy")
	}
	if strings.Contains(got, "unbound-proxy") {
		t.Fatal("node-specific config must exclude unbound proxies")
	}
}

func TestBuildConfigSupportsExplicitGlobalAndUnboundProxies(t *testing.T) {
	proxies := []Proxy{
		{Name: "global-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "bound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.11", Port: 1081, MachineCode: "node-a", Enabled: true},
		{Name: "unbound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.12", Port: 1082, Enabled: true},
	}
	nodeConfig, err := buildConfigFromProxies(proxies, "node-a", "test-secret")
	if err != nil {
		t.Fatalf("node config error = %v", err)
	}
	for _, want := range []string{"global-proxy", "bound-proxy"} {
		if !strings.Contains(nodeConfig, want) {
			t.Errorf("node config missing %q", want)
		}
	}
	if strings.Contains(nodeConfig, "unbound-proxy") {
		t.Fatal("node config must exclude unbound proxy")
	}
	globalConfig, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("global config error = %v", err)
	}
	if !strings.Contains(globalConfig, "global-proxy") {
		t.Fatal("global config must include explicitly global proxy")
	}
	if strings.Contains(globalConfig, "bound-proxy") || strings.Contains(globalConfig, "unbound-proxy") {
		t.Fatal("global/default config must exclude machine-bound and unbound proxies")
	}
}

func TestBuildConfigRoutingModesAndControllerBypass(t *testing.T) {
	proxies := []Proxy{
		{Name: "proxy-a", Mode: "proxy", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "game-a", Mode: "game", Type: "socks5", Server: "192.0.2.11", Port: 1081, MachineCode: "__GLOBAL__", Enabled: true},
	}
	tests := []struct {
		mode string
		want []string
	}{
		{mode: "global", want: []string{"MATCH,PROXY", "DOMAIN,controller.example.com,DIRECT"}},
		{mode: "split", want: []string{"MATCH,PROXY"}},
		{mode: "rule", want: []string{"DOMAIN-SUFFIX,v2net.cc,DIRECT", "DOMAIN,controller.example.com,DIRECT", "PROCESS-NAME,smartdns,proxy-a", "MATCH,PROXY"}},
		{mode: "return", want: []string{"DOMAIN-SUFFIX,v2net.cc,DIRECT", "DOMAIN,controller.example.com,DIRECT", "GEOIP,CN,PROXY", "MATCH,DIRECT"}},
		{mode: "game", want: []string{"DOMAIN-SUFFIX,steampowered.com,PROXY", "MATCH,DIRECT"}},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			got, err := buildConfigFromProxiesWithMode(proxies, "", "test-secret", tt.mode, "controller.example.com")
			if err != nil {
				t.Fatalf("build config: %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("mode %s missing %q:\\n%s", tt.mode, want, got)
				}
			}
			if tt.mode == "split" && strings.Contains(got, "GEOIP,CN,") {
				t.Errorf("split mode must not add a forced mainland route:\\n%s", got)
			}
			if tt.mode == "return" {
				if strings.Contains(got, "GEOIP,CN,DIRECT") || strings.Contains(got, "MATCH,proxy-a") {
					t.Errorf("return mode must proxy CN and send non-CN traffic direct:\\n%s", got)
				}
				if strings.Index(got, "DOMAIN,controller.example.com,DIRECT") > strings.Index(got, "GEOIP,CN,PROXY") ||
					strings.Index(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") > strings.Index(got, "GEOIP,CN,PROXY") {
					t.Errorf("controller/domain bypasses must precede the CN proxy rule:\\n%s", got)
				}
			}
			if tt.mode == "rule" {
				if !strings.Contains(got, "MATCH,PROXY") || strings.Contains(got, "MATCH,DIRECT") || strings.Contains(got, "MATCH,REJECT") {
					t.Errorf("rule mode must route unmatched traffic through PROXY:\\n%s", got)
				}
				if strings.Index(got, "DOMAIN,controller.example.com,DIRECT") > strings.Index(got, "MATCH,PROXY") {
					t.Errorf("controller bypass must appear before terminal proxy rule:\\n%s", got)
				}
				if strings.Index(got, "PROCESS-NAME,smartdns,proxy-a") > strings.Index(got, "MATCH,PROXY") {
					t.Errorf("SmartDNS encrypted upstream traffic must use the proxy before terminal proxy rule:\\n%s", got)
				}
			}
		})
	}
	ipConfig, err := buildConfigFromProxiesWithMode(proxies, "", "test-secret", "global", "203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ipConfig, "IP-CIDR,203.0.113.10/32,DIRECT,no-resolve") {
		t.Fatal("controller IPv4 must be explicitly routed direct")
	}
}

func TestReturnModeWithoutProxyRejectsMainlandAndKeepsOverseasDirect(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-a", "test-secret", "return", "")
	if err != nil { t.Fatalf("build return config: %v", err) }
	if !strings.Contains(got, "GEOIP,CN,REJECT") || !strings.Contains(got, "MATCH,DIRECT") ||
		strings.Contains(got, "GEOIP,CN,DIRECT") || strings.Contains(got, "GEOIP,CN,proxy") {
		t.Fatalf("without a mainland egress, CN traffic must fail closed while overseas traffic stays direct:\\n%s", got)
	}
}

func TestProxyLegacyModeFieldDoesNotAffectOutboundGeneration(t *testing.T) {
	proxies := []Proxy{
		{Name:"legacy-direct", Mode:"direct", Type:"socks5", Server:"192.0.2.31", Port:1080, MachineCode:"node-a", Enabled:true},
		{Name:"legacy-reject", Mode:"reject", Type:"socks5", Server:"192.0.2.32", Port:1081, MachineCode:"node-a", Enabled:true},
		{Name:"legacy-unknown", Mode:"obsolete", Type:"socks5", Server:"192.0.2.33", Port:1082, MachineCode:"node-a", Enabled:true},
	}
	got, err := buildConfigFromProxiesWithMode(proxies, "node-a", "test-secret", "rule", "")
	if err != nil { t.Fatalf("legacy mode values must not invalidate outbound records: %v", err) }
	for _, name := range []string{"legacy-direct", "legacy-reject", "legacy-unknown"} {
		if !strings.Contains(got, name) { t.Errorf("proxy outbound %q omitted because of legacy mode field", name) }
	}
}

func TestLegacySplitModeKeepsHistoricalFallback(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-legacy", "test-secret", "split", "")
	if err != nil {
		t.Fatalf("build legacy split config: %v", err)
	}
	if !strings.Contains(got, "MATCH,DIRECT") {
		t.Fatalf("legacy split mode without a proxy must preserve its historical MATCH,DIRECT fallback:\\n%s", got)
	}
	if strings.Contains(got, "MATCH,REJECT") {
		t.Fatalf("legacy split mode must not be silently upgraded to strict rule mode:\\n%s", got)
	}
}

func TestStrictRuleModeIsDefault(t *testing.T) {
	if got := normalizeProxyRoutingMode(""); got != "rule" {
		t.Fatalf("empty routing mode = %q, want rule", got)
	}
	if got := normalizeProxyRoutingMode("unknown"); got != "rule" {
		t.Fatalf("unknown routing mode = %q, want rule", got)
	}
	generated, err := buildConfigFromProxies(nil, "node-without-proxy", "test-secret")
	if err != nil {
		t.Fatalf("build default config: %v", err)
	}
	if !strings.Contains(generated, "MATCH,REJECT") || strings.Contains(generated, "MATCH,DIRECT") {
		t.Fatalf("default config must reject unmatched traffic:\\n%s", generated)
	}
}

func TestMachineRoutingModeIsIndependentFromProxyCRUDAndMigratesLegacyMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "machine-routing.db")
	store, err := OpenStore(path)
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	// Simulate a pre-migration database containing an old per-proxy mode.
	_, err = store.db.Exec(`INSERT INTO proxies(name,mode,type,server,port,machine_code,enabled) VALUES(?,?,?,?,?,?,1)`, "legacy-first", "split", "socks5", "192.0.2.1", 1080, "node-a")
	if err != nil { t.Fatalf("insert legacy proxy: %v", err) }
	if err := store.db.Close(); err != nil { t.Fatalf("close store: %v", err) }

	store, err = OpenStore(path)
	if err != nil { t.Fatalf("reopen/migrate store: %v", err) }
	defer store.db.Close()
	mode, err := store.GetMachineProxyMode("node-a")
	if err != nil || mode != "split" { t.Fatalf("migrated mode = %q, err=%v; want split", mode, err) }
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatalf("SetMachineProxyMode: %v", err) }

	proxy := &Proxy{Name: "new-proxy", Mode: "global", Type: "socks5", Server: "192.0.2.2", Port: 1080, MachineCode: "node-a", SourceCIDR: "0.0.0.0/0", Enabled: true}
	if err := store.CreateProxy(proxy); err != nil { t.Fatalf("CreateProxy: %v", err) }
	proxy.Name = "renamed-proxy"
	proxy.Server = "192.0.2.3"
	if err := store.UpdateProxy(proxy); err != nil { t.Fatalf("UpdateProxy: %v", err) }
	if err := store.DeleteProxy(proxy.ID); err != nil { t.Fatalf("DeleteProxy: %v", err) }
	mode, err = store.GetMachineProxyMode("node-a")
	if err != nil || mode != "return" { t.Fatalf("proxy CRUD changed machine mode to %q, err=%v; want return", mode, err) }
	if err := store.SetMachineProxyMode("node-b", "game"); err != nil { t.Fatalf("set node-b mode: %v", err) }
	modeA, _ := store.GetMachineProxyMode("node-a")
	modeB, _ := store.GetMachineProxyMode("node-b")
	if modeA != "return" || modeB != "game" { t.Fatalf("machine modes not isolated: node-a=%q node-b=%q", modeA, modeB) }
}

func TestMachineProxyModeMigrationIsDeterministicAndExcludesGlobalOrDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "machine-routing-conflicts.db")
	store, err := OpenStore(path)
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	_, err = store.db.Exec(`INSERT INTO proxies(name,mode,type,server,port,machine_code,enabled) VALUES
		('disabled-old','global','socks5','192.0.2.1',1080,'node-a',0),
		('first-valid','split','socks5','192.0.2.2',1081,'node-a',1),
		('second-valid','return','socks5','192.0.2.3',1082,'node-a',1),
		('shared-global','return','socks5','192.0.2.4',1083,'__GLOBAL__',1)`)
	if err != nil { t.Fatalf("insert legacy rows: %v", err) }
	if err := store.db.Close(); err != nil { t.Fatalf("close store: %v", err) }

	store, err = OpenStore(path)
	if err != nil { t.Fatalf("reopen/migrate: %v", err) }
	defer store.db.Close()
	mode, err := store.GetMachineProxyMode("node-a")
	if err != nil || mode != "split" { t.Fatalf("migrated conflict mode=%q err=%v, want earliest enabled split", mode, err) }
	var globalRows int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM machine_proxy_settings WHERE machine_code='__GLOBAL__'`).Scan(&globalRows); err != nil { t.Fatal(err) }
	if globalRows != 0 { t.Fatalf("global proxy unexpectedly created a machine routing setting") }
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatal(err) }
	if err := store.db.Close(); err != nil { t.Fatalf("close migrated store: %v", err) }
	store, err = OpenStore(path)
	if err != nil { t.Fatalf("reopen after explicit mode: %v", err) }
	defer store.db.Close()
	mode, err = store.GetMachineProxyMode("node-a")
	if err != nil || mode != "return" { t.Fatalf("repeat migration overwrote explicit mode: mode=%q err=%v", mode, err) }
}

func TestStoreCreateProxyDefaultsToStrictRuleMode(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-default-mode.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	proxy := &Proxy{
		Name: "default-mode-proxy", Type: "socks5",
		Server: "192.0.2.20", Port: 1080, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	if proxy.Mode != "rule" {
		t.Fatalf("stored proxy mode = %q, want rule", proxy.Mode)
	}
}

func TestNormalizeProxyRoutingModePreservesHistoricalAliases(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{input: "proxy", want: "return"},
		{input: "china", want: "split"},
		{input: "split", want: "split"},
		{input: "rule", want: "rule"},
		{input: "unknown", want: "rule"},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			if got := normalizeProxyRoutingMode(tc.input); got != tc.want {
				t.Fatalf("normalizeProxyRoutingMode(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestBuildConfigRoutesConfiguredDoHThroughProxy(t *testing.T) {
	proxies := []Proxy{{
		Name: "proxy-a", Mode: "proxy", Type: "socks5",
		Server: "192.0.2.10", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true,
	}}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	for _, want := range []string{
		"listen: 127.0.0.1:5353",
		"fake-ip-range: 198.18.0.1/16",
		"fake-ip-range6: fdfe:dcba:9876::1/64",
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"DOMAIN-SUFFIX,dns.alidns.com,PROXY",
		"DOMAIN-SUFFIX,doh.pub,PROXY",
		"DOMAIN-SUFFIX,dns.cloudflare.com,PROXY",
		"DOMAIN-SUFFIX,dns.google,PROXY",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated config missing %q:\\n%s", want, got)
		}
	}
}

func TestBuildConfigWithoutProxyKeepsDNSBootstrapValid(t *testing.T) {
	got, err := buildConfigFromProxies(nil, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	for _, want := range []string{"listen: 127.0.0.1:5353", "nameserver:", "tls://223.5.5.5", "tls://223.6.6.6", "DOMAIN-SUFFIX,v2net.cc,DIRECT"} {
		if !strings.Contains(got, want) {
			t.Fatalf("default DNS configuration missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "DOMAIN-SUFFIX,doh.pub,") {
		t.Fatalf("must not generate DNS proxy rules without an enabled proxy:\n%s", got)
	}
}

func TestBuildConfigIncludesTUNDNSDefaults(t *testing.T) {
	got, err := buildConfigFromProxies(nil, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	for _, want := range []string{
		"enable: true",
		"stack: system",
		"auto-route: true",
		"auto-detect-interface: true",
		"enhanced-mode: fake-ip",
		"listen: 127.0.0.1:5353",
		"fake-ip-filter:",
		"'*.local'",
		"'geosite:private'",
		"'+.v2net.cc'",
		"default-nameserver:",
		"proxy-server-nameserver:",
		"fallback:",
		"dns-hijack:",
		"ipv6: true",
		"https://dns.cloudflare.com/dns-query",
		"https://dns.google/dns-query",
		"fallback-filter:",
		"geoip-code: CN",
		"tls://223.5.5.5",
		"tls://223.6.6.6",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated TUN/DNS config missing %q:\n%s", want, got)
		}
	}
}

func TestBuildConfigUsesSharedYAMLAnchorForSameProtocolAndServer(t *testing.T) {
	proxies := []Proxy{
		{Name: "node-443", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 443, MachineCode: "__GLOBAL__", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
		{Name: "node-8443", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 8443, MachineCode: "__GLOBAL__", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
		{Name: "node-2053", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 2053, MachineCode: "__GLOBAL__", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
	}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("build config: %v", err)
	}
	if !strings.Contains(got, "&s5m_shared_proxy") || !strings.Contains(got, "<<: *s5m_shared_proxy") {
		t.Fatalf("expected YAML merge anchor for equivalent proxies:\\n%s", got)
	}
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("generated anchor YAML did not parse: %v\\n%s", err, got)
	}
	items, ok := decoded["proxies"].([]any)
	if !ok || len(items) != 3 {
		t.Fatalf("decoded proxies = %#v, want 3 entries", decoded["proxies"])
	}
	wantPorts := []int{443, 8443, 2053}
	wantNames := []string{"node-443", "node-8443", "node-2053"}
	for i, item := range items {
		p, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("proxy %d has type %T", i, item)
		}
		if p["name"] != wantNames[i] {
			t.Errorf("proxy %d name = %#v, want %q", i, p["name"], wantNames[i])
		}
		if p["port"] != wantPorts[i] {
			t.Errorf("proxy %d port = %#v, want %d", i, p["port"], wantPorts[i])
		}
		for key, want := range map[string]any{"type": "vless", "server": "1.2.3.4", "uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"} {
			if p[key] != want {
				t.Errorf("proxy %d field %s = %#v, want %#v", i, key, p[key], want)
			}
		}
	}
}

func TestBuildConfigPreservesVMessTransportOptions(t *testing.T) {
	proxies := []Proxy{{
		Name: "vmess-http", Type: "vmess", Server: "vmess.example.test", Port: 443,
		Enabled: true, MachineCode: "__GLOBAL__",
		Extra: map[string]any{
			"uuid": "vmess-uuid", "network": "tcp", "tls": true,
			"servername": "sni.example.test", "client-fingerprint": "chrome",
			"alpn": []string{"h2", "http/1.1"},
			"http-opts": map[string]any{
				"method": "GET", "path": []string{"/edge"},
				"headers": map[string]any{"Host": []string{"cdn.example.test"}},
			},
		},
	}}
	got, err := buildConfigFromProxiesWithMode(proxies, "", "test-secret", "global", "")
	if err != nil { t.Fatalf("build config: %v", err) }
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(got), &decoded); err != nil { t.Fatalf("decode config: %v", err) }
	outbounds, ok := decoded["proxies"].([]any)
	if !ok || len(outbounds) != 1 { t.Fatalf("unexpected proxies section: %#v", decoded["proxies"]) }
	outbound, ok := outbounds[0].(map[string]any)
	if !ok { t.Fatalf("unexpected proxy entry: %#v", outbounds[0]) }
	httpOpts, ok := outbound["http-opts"].(map[string]any)
	if !ok || httpOpts["method"] != "GET" { t.Fatalf("VMess HTTP options missing from generated YAML: %#v", outbound) }
	if outbound["client-fingerprint"] != "chrome" || outbound["servername"] != "sni.example.test" {
		t.Fatalf("VMess TLS metadata missing from generated YAML: %#v", outbound)
	}
	alpn, ok := outbound["alpn"].([]any)
	if !ok || len(alpn) != 2 || alpn[0] != "h2" { t.Fatalf("VMess ALPN missing from generated YAML: %#v", outbound["alpn"]) }
}

func TestMarshalProxiesWithSharedAnchorFallsBackForDifferentProtocolOptions(t *testing.T) {
	proxies := []proxyOut{
		{Name: "vless-a", Type: "vless", Server: "1.2.3.4", Port: 443, Extra: map[string]any{"uuid": "uuid-a"}},
		{Name: "vless-b", Type: "vless", Server: "1.2.3.4", Port: 8443, Extra: map[string]any{"uuid": "uuid-b"}},
	}
	got, err := marshalProxiesWithSharedAnchor(proxies)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(got), "&s5m_shared_proxy") || strings.Contains(string(got), "<<:") {
		t.Fatalf("different credentials must not be merged through an anchor:\\n%s", got)
	}
	var decoded []map[string]any
	if err := yaml.Unmarshal(got, &decoded); err != nil {
		t.Fatalf("fallback YAML invalid: %v", err)
	}
	if len(decoded) != 2 || decoded[0]["uuid"] != "uuid-a" || decoded[1]["uuid"] != "uuid-b" {
		t.Fatalf("fallback changed protocol options: %#v", decoded)
	}
}

func TestSyncAuthorizedNodeConfigsExpandsSharedProxyAnchors(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-config-anchor-expansion.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a":       "agent-token",
		"agent_mihomo_secret_node-a": "node-secret",
		"tun_enable":                 "true",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	const existingYAML = "mixed-port: 7899\nsecret: keep-this-secret\ntun:\n  enable: false\n"
	if err := store.SaveNodeConfig("node-a", existingYAML); err != nil {
		t.Fatalf("SaveNodeConfig: %v", err)
	}

	for _, p := range []Proxy{
		{Name: "same-vless-443", Mode: "proxy", Type: "vless", Server: "192.0.2.10", Port: 443, MachineCode: "__GLOBAL__", Enabled: true,
			Extra: map[string]any{"uuid": "123e4567-e89b-12d3-a456-426614174000", "network": "tcp", "tls": true, "servername": "example.com"}},
		{Name: "same-vless-8443", Mode: "proxy", Type: "vless", Server: "192.0.2.10", Port: 8443, MachineCode: "__GLOBAL__", Enabled: true,
			Extra: map[string]any{"uuid": "123e4567-e89b-12d3-a456-426614174000", "network": "tcp", "tls": true, "servername": "example.com"}},
	} {
		proxy := p
		if err := store.CreateProxy(&proxy); err != nil {
			t.Fatalf("CreateProxy(%s): %v", proxy.Name, err)
		}
	}

	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err != nil {
		t.Fatalf("syncAuthorizedNodeConfigs: %v", err)
	}
	got, err := store.GetNodeConfig("node-a")
	if err != nil {
		t.Fatalf("GetNodeConfig: %v", err)
	}
	if got == nil {
		t.Fatal("node config missing after sync")
	}
	if !strings.Contains(got.YAML, "mixed-port: 7890") || strings.Contains(got.YAML, "&s5m_shared_proxy") || strings.Contains(got.YAML, "<<:") {
		t.Fatalf("saved per-node YAML should contain expanded proxy fields, not merge aliases:\n%s", got.YAML)
	}
	for _, want := range []string{
		"allow-lan: false",
		"secret: keep-this-secret",
		"same-vless-443",
		"same-vless-8443",
		"port: 443",
		"port: 8443",
		"uuid: 123e4567-e89b-12d3-a456-426614174000",
		"servername: example.com",
	} {
		if !strings.Contains(got.YAML, want) {
			t.Errorf("synced config lost %q:\n%s", want, got.YAML)
		}
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got.YAML), &doc); err != nil {
		t.Fatalf("synced YAML invalid: %v", err)
	}
	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 2 {
		t.Fatalf("synced proxies = %#v, want 2 entries", doc["proxies"])
	}
	wantPorts := []int{443, 8443}
	wantNames := []string{"same-vless-443", "same-vless-8443"}
	if output := os.Getenv("S5M_MIHOMO_TEST_CONFIG"); output != "" {
		if err := os.WriteFile(output, []byte(got.YAML), 0o600); err != nil {
			t.Fatalf("write Mihomo integration config: %v", err)
		}
	}
	for i, raw := range proxies {
		proxy, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("proxy %d has type %T", i, raw)
		}
		if proxy["name"] != wantNames[i] || proxy["port"] != wantPorts[i] || proxy["uuid"] != "123e4567-e89b-12d3-a456-426614174000" {
			t.Errorf("proxy %d fields = %#v; want name=%q port=%d uuid=123e4567-e89b-12d3-a456-426614174000", i, proxy, wantNames[i], wantPorts[i])
		}
	}
}

func TestOpenStoreDoesNotCreateGlobalTUNSetting(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "tun-default.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if _, err := store.GetSetting("tun_enable"); err == nil {
		t.Fatal("TUN must not be initialized as a controller-wide setting")
	}
}

func TestBuildConfigForMachineIgnoresLegacyGlobalTUNSetting(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "tun-opt-in.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	// A legacy global value must not override the per-node config baseline.
	if err := store.UpdateSettings(map[string]string{"tun_enable": "false"}); err != nil {
		t.Fatalf("seed legacy global TUN setting: %v", err)
	}
	got, err := (&App{store: store}).BuildConfigForMachine("node-opt-in")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	var generated map[string]any
	if err := yaml.Unmarshal([]byte(got), &generated); err != nil { t.Fatalf("decode generated config: %v", err) }
	if tun, ok := generated["tun"].(map[string]any); !ok || tun["enable"] != true {
		t.Fatalf("legacy global TUN setting must not override node configuration, got %#v:\\n%s", generated["tun"], got)
	}
}

func TestRouteAgentDNSViaSmartDNSRemovesParallelFallback(t *testing.T) {
	input := `dns:
  enable: true
  default-nameserver:
    - 223.5.5.5
  proxy-server-nameserver:
    - 119.29.29.29
  nameserver:
    - 1.1.1.1
    - 8.8.8.8
  fallback:
    - https://dns.cloudflare.com/dns-query
    - https://dns.google/dns-query
  fallback-filter:
    geoip: true
    geoip-code: CN
tun:
  enable: false
`
	got, err := routeAgentDNSViaSmartDNS(input)
	if err != nil { t.Fatalf("routeAgentDNSViaSmartDNS: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil { t.Fatalf("decode result: %v", err) }
	dns := config["dns"].(map[string]any)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "127.0.0.1:6053" {
		t.Fatalf("nameserver = %#v, want only local SmartDNS", got)
	}
	if got := dns["default-nameserver"].([]any); len(got) != 1 || got[0] != "223.5.5.5" {
		t.Fatalf("default-nameserver unexpectedly changed: %#v", got)
	}
	if got := dns["proxy-server-nameserver"].([]any); len(got) != 1 || got[0] != "119.29.29.29" {
		t.Fatalf("proxy-server-nameserver unexpectedly changed: %#v", got)
	}
	if _, exists := dns["fallback"]; exists {
		t.Fatalf("healthy SmartDNS mode must not retain a parallel Mihomo fallback pool: %#v", dns["fallback"])
	}
	if _, exists := dns["fallback-filter"]; exists {
		t.Fatalf("healthy SmartDNS mode must not retain fallback-filter: %#v", dns["fallback-filter"])
	}
}

func TestAgentHasHealthySmartDNSRequiresFreshProcessAndDNSProbe(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-capability.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	app := &App{store: store}
	now := time.Now().Unix()
	healthy := map[string]any{
		"smartdns_available": true, "smartdns_domestic_listener": true, "smartdns_running": true,
		"smartdns_dns_healthy": true, "received_at": now,
	}
	stale := map[string]any{
		"smartdns_available": true, "smartdns_domestic_listener": true, "smartdns_running": true,
		"smartdns_dns_healthy": true, "received_at": now - int64(agentWSHeartbeatTTL.Seconds()) - 1,
	}
	future := map[string]any{
		"smartdns_available": true, "smartdns_domestic_listener": true, "smartdns_running": true,
		"smartdns_dns_healthy": true, "received_at": now + 120,
	}
	cases := []struct{name string; status map[string]any; want bool}{
		{"missing", nil, false},
		{"binary only", map[string]any{"smartdns_available": true, "received_at": now}, false},
		{"running without probe", map[string]any{"smartdns_available": true, "smartdns_running": true, "received_at": now}, false},
		{"healthy and fresh", healthy, true},
		{"legacy healthy without domestic telemetry", map[string]any{"smartdns_available": true, "smartdns_running": true, "smartdns_dns_healthy": true, "received_at": now}, true},
		{"primary-only healthy with domestic disabled", map[string]any{"smartdns_available": true, "smartdns_domestic_listener": false, "smartdns_running": true, "smartdns_dns_healthy": true, "received_at": now}, true},
		{"healthy but stale", stale, false},
		{"future timestamp", future, false},
		{"missing heartbeat timestamp", map[string]any{"smartdns_available": true, "smartdns_running": true, "smartdns_dns_healthy": true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := ""
			if tc.status != nil {
				data, marshalErr := json.Marshal(tc.status)
				if marshalErr != nil { t.Fatal(marshalErr) }
				raw = string(data)
			}
			if err := store.UpdateSettings(map[string]string{"agent_status_node-a": raw}); err != nil { t.Fatal(err) }
			if got := app.agentHasHealthySmartDNS("node-a"); got != tc.want {
				t.Fatalf("agentHasHealthySmartDNS() = %v, want %v", got, tc.want)
			}
		})
	}
}


func TestApplyAgentRuntimeDNSDoesNotMutateSourceAndFallsBack(t *testing.T) {
	source := "dns:\n  enable: true\n  nameserver:\n    - 1.1.1.1\n    - 8.8.8.8\n  default-nameserver:\n    - 223.5.5.5\n  fallback:\n    - https://dns.cloudflare.com/dns-query\n    - https://dns.google/dns-query\n  fallback-filter:\n    geoip: true\n    geoip-code: CN\n"
	healthy, err := applyAgentRuntimeDNS(source, true)
	if err != nil {
		t.Fatalf("apply healthy SmartDNS runtime DNS: %v", err)
	}
	if !strings.Contains(healthy, "127.0.0.1:6053") {
		t.Fatalf("healthy runtime config did not use local SmartDNS:\n%s", healthy)
	}
	if strings.Contains(source, "127.0.0.1:6053") {
		t.Fatal("runtime transformation mutated the persisted source string")
	}
	var healthyConfig map[string]any
	if err := yaml.Unmarshal([]byte(healthy), &healthyConfig); err != nil {
		t.Fatalf("decode healthy SmartDNS config: %v", err)
	}
	healthyDNS := healthyConfig["dns"].(map[string]any)
	if _, exists := healthyDNS["fallback"]; exists {
		t.Fatalf("healthy SmartDNS must not retain Mihomo fallback: %#v", healthyDNS["fallback"])
	}
	if _, exists := healthyDNS["fallback-filter"]; exists {
		t.Fatalf("healthy SmartDNS must not retain Mihomo fallback-filter: %#v", healthyDNS["fallback-filter"])
	}
	fallback, err := applyAgentRuntimeDNS(source, false)
	if err != nil {
		t.Fatalf("apply unhealthy SmartDNS fallback: %v", err)
	}
	if !strings.Contains(fallback, "1.1.1.1") || !strings.Contains(fallback, "8.8.8.8") {
		t.Fatalf("unhealthy SmartDNS must preserve operator DNS upstreams:\n%s", fallback)
	}
	var unhealthyConfig map[string]any
	if err := yaml.Unmarshal([]byte(fallback), &unhealthyConfig); err != nil {
		t.Fatalf("decode unhealthy SmartDNS config: %v", err)
	}
	unhealthyDNS := unhealthyConfig["dns"].(map[string]any)
	if got, ok := unhealthyDNS["fallback"].([]any); !ok || len(got) != 2 {
		t.Fatalf("unhealthy SmartDNS must retain configured Mihomo fallback: %#v", unhealthyDNS["fallback"])
	}
	if _, exists := unhealthyDNS["fallback-filter"]; !exists {
		t.Fatal("unhealthy SmartDNS must retain fallback-filter")
	}
	generated := "dns:\n  enable: true\n  nameserver:\n    - 127.0.0.1:6053\n  default-nameserver:\n    - 223.5.5.5\n"
	safeFallback, err := applyAgentRuntimeDNS(generated, false)
	if err != nil { t.Fatalf("fallback generated SmartDNS DNS: %v", err) }
	var fallbackConfig map[string]any
	if err := yaml.Unmarshal([]byte(safeFallback), &fallbackConfig); err != nil {
		t.Fatalf("decode unhealthy SmartDNS fallback: %v\\n%s", err, safeFallback)
	}
	fallbackDNS, ok := fallbackConfig["dns"].(map[string]any)
	if !ok {
		t.Fatalf("fallback dns section missing or invalid:\\n%s", safeFallback)
	}
	fallbackServers, ok := fallbackDNS["nameserver"].([]any)
	if !ok {
		t.Fatalf("fallback dns.nameserver missing or invalid:\\n%s", safeFallback)
	}
	wantFallback := map[string]bool{
		"https://dns.cloudflare.com/dns-query": false,
		"https://dns.google/dns-query": false,
	}
	for _, raw := range fallbackServers {
		server, ok := raw.(string)
		if !ok {
			t.Errorf("fallback nameserver has unexpected type %T", raw)
			continue
		}
		if _, exists := wantFallback[server]; exists {
			wantFallback[server] = true
		}
		if server == "127.0.0.1:6053" || server == "223.5.5.5" || server == "119.29.29.29" {
			t.Errorf("fallback dns.nameserver must not contain SmartDNS or plaintext public DNS %q", server)
		}
	}
	for server, found := range wantFallback {
		if !found {
			t.Errorf("encrypted fallback nameserver %q missing: %#v", server, fallbackServers)
		}
	}
}

func TestApplyAgentRuntimeDNSRemovesFallbackForBothSmartDNSListenerModes(t *testing.T) {
	input := `dns:
  enable: true
  nameserver:
    - https://dns.cloudflare.com/dns-query
  nameserver-policy:
    geosite:cn:
      - https://dns.alidns.com/dns-query
  fallback:
    - https://dns.google/dns-query
  fallback-filter:
    geoip: true
    geoip-code: CN
`
	for _, tc := range []struct {
		name string
		domestic bool
	}{
		{name: "primary and domestic listeners", domestic: true},
		{name: "primary listener only", domestic: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := applyAgentRuntimeDNS(input, true, tc.domestic)
			if err != nil { t.Fatalf("apply healthy SmartDNS: %v", err) }
			var config map[string]any
			if err := yaml.Unmarshal([]byte(got), &config); err != nil { t.Fatalf("decode config: %v", err) }
			dns := config["dns"].(map[string]any)
			if _, exists := dns["fallback"]; exists { t.Fatalf("parallel fallback remained: %#v", dns["fallback"]) }
			if _, exists := dns["fallback-filter"]; exists { t.Fatalf("fallback-filter remained: %#v", dns["fallback-filter"]) }
			servers := dns["nameserver"].([]any)
			if len(servers) != 1 || servers[0] != "127.0.0.1:6053" { t.Fatalf("primary resolver = %#v", servers) }
		})
	}
}

func TestRestoreAgentDNSNameserverOnlyMigratesLegacySmartDNSValue(t *testing.T) {
	current := `dns:
  enable: true
  nameserver:
    - 127.0.0.1:6053
  default-nameserver:
    - 223.5.5.5
  proxy-server-nameserver:
    - 119.29.29.29
tun:
  enable: true
`
	baseline := `dns:
  enable: true
  nameserver:
    - 1.1.1.1
    - 8.8.8.8
  default-nameserver:
    - 9.9.9.9
`
	got, changed, err := restoreAgentDNSNameserver(current, baseline)
	if err != nil || !changed { t.Fatalf("restore legacy DNS: changed=%v err=%v", changed, err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	dns := doc["dns"].(map[string]any)
	if got := dns["nameserver"].([]any); len(got) != 2 || got[0] != "1.1.1.1" || got[1] != "8.8.8.8" { t.Fatalf("restored nameserver = %#v", got) }
	if got := dns["default-nameserver"].([]any); len(got) != 1 || got[0] != "223.5.5.5" { t.Fatalf("default-nameserver was overwritten: %#v", got) }
	if got := dns["proxy-server-nameserver"].([]any); len(got) != 1 || got[0] != "119.29.29.29" { t.Fatalf("proxy-server-nameserver was overwritten: %#v", got) }
	if tun, ok := doc["tun"].(map[string]any); !ok || tun["enable"] != true { t.Fatalf("unrelated TUN setting was not retained: %#v", doc["tun"]) }
}
func TestRestoreAgentDNSNameserverSkipsNonLegacyAndRejectsMissingFallback(t *testing.T) {
	ordinary := "dns:\n  nameserver:\n    - 8.8.8.8\n"
	got, changed, err := restoreAgentDNSNameserver(ordinary, "dns:\n  nameserver:\n    - 1.1.1.1\n")
	if err != nil || changed || got != ordinary { t.Fatalf("ordinary config changed: changed=%v err=%v got=%q", changed, err, got) }
	legacy := `dns:
  nameserver:
    - 127.0.0.1:6053
  enable: true
`
	if _, _, err := restoreAgentDNSNameserver(legacy, "dns:\n  enable: true\n"); err == nil { t.Fatal("missing fallback nameserver must fail safely") }
}


func TestRestoreAgentDNSNameserverIsIdempotentAndRejectsMalformedYAML(t *testing.T) {
	legacy := `dns:
  nameserver:
    - 127.0.0.1:6053
  enable: true
`
	baseline := `dns:
  nameserver:
    - 1.1.1.1
`
	first, changed, err := restoreAgentDNSNameserver(legacy, baseline)
	if err != nil || !changed { t.Fatalf("first migration: changed=%v err=%v", changed, err) }
	second, changed, err := restoreAgentDNSNameserver(first, baseline)
	if err != nil || changed || second != first { t.Fatalf("second migration must be stable: changed=%v err=%v", changed, err) }
	if _, _, err := restoreAgentDNSNameserver("dns: [unterminated", baseline); err == nil { t.Fatal("malformed current YAML must fail") }
	if _, _, err := restoreAgentDNSNameserver(legacy, "dns: [unterminated"); err == nil { t.Fatal("malformed baseline YAML must fail") }
}

func TestSmartDNSProcessRoutingRulePrecedesAllTerminalPolicies(t *testing.T) {
	proxies := []Proxy{{
		Name: "dns-egress", Type: "socks5", Server: "192.0.2.53",
		Port: 1080, MachineCode: "__GLOBAL__", Enabled: true,
	}}
	for _, mode := range []string{"global", "split", "rule", "return", "game"} {
		t.Run(mode, func(t *testing.T) {
			got, err := buildConfigFromProxiesWithMode(proxies, "", "test-secret", mode, "")
			if err != nil {
				t.Fatalf("build config: %v", err)
			}
			var config map[string]any
			if err := yaml.Unmarshal([]byte(got), &config); err != nil {
				t.Fatalf("decode generated config: %v", err)
			}
			rules, ok := config["rules"].([]any)
			if !ok {
				t.Fatalf("rules is not a sequence: %#v", config["rules"])
			}
			processIndex, terminalIndex := -1, -1
			processCount, terminalCount := 0, 0
			for i, raw := range rules {
				rule, ok := raw.(string)
				if !ok {
					t.Fatalf("rule %d is not a string: %#v", i, raw)
				}
				if strings.HasPrefix(rule, "PROCESS-NAME,smartdns,") {
					processCount++
					processIndex = i
					if rule != "PROCESS-NAME,smartdns,dns-egress" {
						t.Errorf("unexpected SmartDNS route target %q", rule)
					}
				}
				if strings.HasPrefix(rule, "MATCH,") {
					terminalCount++
					terminalIndex = i
				}
			}
			if mode == "return" {
				if processCount != 0 {
					t.Fatalf("return mode must route SmartDNS upstreams by destination geography, not force all DNS overseas traffic through proxy: %#v", rules)
				}
				for _, raw := range rules {
					if strings.Contains(raw.(string), "dns.cloudflare.com,") || strings.Contains(raw.(string), "dns.google,") {
						t.Fatalf("return mode must not force overseas DNS endpoints through proxy: %#v", rules)
					}
				}
			} else {
				if processCount != 1 {
					t.Fatalf("expected exactly one SmartDNS process route, got %d: %#v", processCount, rules)
				}
				if terminalCount != 1 || terminalIndex <= processIndex {
					t.Fatalf("SmartDNS process route must precede the sole terminal MATCH: process=%d terminal=%d rules=%#v", processIndex, terminalIndex, rules)
				}
			}
			if terminalCount != 1 {
				t.Fatalf("expected exactly one terminal MATCH, got %d: %#v", terminalCount, rules)
			}
		})
	}
}

func TestGeneratedAgentConfigKeepsControllerDNSBootstrapPolicy(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-without-proxy", "test-secret", "rule", "bind.v2net.cc")
	if err != nil {
		t.Fatalf("build config: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil {
		t.Fatalf("decode generated config: %v", err)
	}
	dns, ok := config["dns"].(map[string]any)
	if !ok {
		t.Fatalf("generated DNS config missing: %#v", config["dns"])
	}
	policy, ok := dns["nameserver-policy"].(map[string]any)
	if !ok {
		t.Fatalf("generated nameserver-policy missing: %#v", dns["nameserver-policy"])
	}
	resolvers, ok := policy["+.v2net.cc"].([]any)
	if !ok || len(resolvers) != 2 || resolvers[0] != "tls://223.5.5.5" || resolvers[1] != "tls://223.6.6.6" {
		t.Fatalf("controller domain must use independent DoT bootstrap resolvers: %#v", policy["+.v2net.cc"])
	}
	if policy["geosite:cn"] != "127.0.0.1:6054" {
		t.Fatalf("controller bootstrap must preserve the domestic SmartDNS policy: %#v", policy["geosite:cn"])
	}
	if dns["fake-ip-filter-mode"] != "blacklist" {
		t.Fatalf("generated controller config must exclude v2net hosts from Fake-IP: %#v", dns["fake-ip-filter-mode"])
	}
	filters, ok := dns["fake-ip-filter"].([]any)
	if !ok {
		t.Fatalf("generated Fake-IP filter missing: %#v", dns["fake-ip-filter"])
	}
	for _, required := range []string{"v2net.cc", "*.v2net.cc", "+.v2net.cc", "bind.v2net.cc"} {
		found := false
		for _, raw := range filters {
			if raw == required { found = true; break }
		}
		if !found { t.Errorf("generated Fake-IP filter missing %q: %#v", required, filters) }
	}
}

func TestSmartDNSProcessRoutingRuleOmittedWithoutUsableProxy(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-without-proxy", "test-secret", "rule", "")
	if err != nil {
		t.Fatalf("build config without proxy: %v", err)
	}
	if strings.Contains(got, "PROCESS-NAME,smartdns,") {
		t.Fatalf("must not generate SmartDNS process rule with no usable proxy:\n%s", got)
	}
}



func TestSmartDNSSharedFallbackPipelineKeepsMachineProxyScopeAndClientRules(t *testing.T) {
	proxies := []Proxy{
		{Name: "global-egress", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "node-a-egress", Type: "socks5", Server: "192.0.2.11", Port: 1081, MachineCode: "node-a", Enabled: true, SourceCIDR: "192.168.18.23/32"},
		{Name: "node-b-private", Type: "socks5", Server: "192.0.2.12", Port: 1082, MachineCode: "node-b", Enabled: true},
		{Name: "disabled-node-a", Type: "socks5", Server: "192.0.2.13", Port: 1083, MachineCode: "node-a", Enabled: false},
	}
	const machine = "node-a"
	generated, err := buildConfigFromProxiesWithMode(proxies, machine, "test-secret", "rule", "controller.example.com")
	if err != nil { t.Fatalf("generate machine config: %v", err) }

	refs := make([]SmartDNSProxyRef, 0, len(proxies))
	for _, p := range proxies {
		if p.MachineCode == "__GLOBAL__" || p.MachineCode == machine {
			refs = append(refs, SmartDNSProxyRef{Name: p.Name, Enabled: p.Enabled})
		}
	}
	plan, err := BuildSmartDNSRoutingPlan(SmartDNSRoutingConfig{Mode: SmartDNSProxyModeShared, Strategy: SmartDNSDefaultStrategy}, refs)
	if err != nil { t.Fatalf("build routing plan: %v", err) }
	withSmartDNS, err := applySmartDNSSharedFallback(generated, plan)
	if err != nil { t.Fatalf("apply shared fallback: %v", err) }

	custom := `mixed-port: 7890
dns:
  enable: true
rules:
  - DOMAIN,custom.example.com,DIRECT
`
	merged, err := mergeManagedProxySections(custom, withSmartDNS)
	if err != nil { t.Fatalf("merge managed sections: %v", err) }

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(merged), &doc); err != nil { t.Fatalf("decode merged config: %v", err) }
	rawGroups, ok := doc["proxy-groups"].([]any)
	if !ok { t.Fatalf("proxy-groups missing after merge: %#v", doc["proxy-groups"]) }
	var smartGroup map[string]any
	for _, raw := range rawGroups {
		group, ok := raw.(map[string]any)
		if ok && group["name"] == SmartDNSGroupName { smartGroup = group }
	}
	if smartGroup == nil { t.Fatalf("SmartDNS fallback group missing after custom YAML merge: %#v", rawGroups) }
	groupNames := smartGroup["proxies"].([]any)
	if len(groupNames) != 2 || groupNames[0] != "global-egress" || groupNames[1] != "node-a-egress" {
		t.Fatalf("fallback group must contain only enabled global + node-a proxies in deterministic order: %#v", groupNames)
	}
	proxyNames := map[string]bool{}
	for _, raw := range doc["proxies"].([]any) {
		proxy := raw.(map[string]any)
		proxyNames[proxy["name"].(string)] = true
	}
	for _, name := range groupNames {
		if !proxyNames[name.(string)] { t.Errorf("fallback references proxy absent from generated proxies: %v", name) }
	}
	if proxyNames["node-b-private"] || proxyNames["disabled-node-a"] { t.Fatalf("machine config leaked foreign or disabled proxy: %#v", proxyNames) }

	rules := doc["rules"].([]any)
	smartIndex, sourceIndex, customIndex, terminalIndex := -1, -1, -1, -1
	for i, raw := range rules {
		rule := raw.(string)
		if rule == "PROCESS-NAME,smartdns,"+SmartDNSGroupName { smartIndex = i }
		if rule == "SRC-IP-CIDR,192.168.18.23/32,node-a-egress" { sourceIndex = i }
		if rule == "DOMAIN,custom.example.com,DIRECT" { customIndex = i }
		if strings.HasPrefix(rule, "MATCH,") { terminalIndex = i }
	}
	if smartIndex < 0 || sourceIndex < 0 || customIndex < 0 || terminalIndex < 0 {
		t.Fatalf("expected SmartDNS, client, custom and terminal rules: %#v", rules)
	}
	if smartIndex >= sourceIndex || sourceIndex >= customIndex || customIndex >= terminalIndex {
		t.Fatalf("rule priority/order changed: smart=%d source=%d custom=%d terminal=%d rules=%#v", smartIndex, sourceIndex, customIndex, terminalIndex, rules)
	}
}

func TestSmartDNSSharedFallbackPipelineFailsClosedWithoutMachineProxy(t *testing.T) {
	proxies := []Proxy{
		{Name: "node-b-only", Type: "socks5", Server: "192.0.2.20", Port: 1080, MachineCode: "node-b", Enabled: true},
	}
	// Match BuildConfigForMachine's exact eligibility filter: only global and
	// current-machine rows may be used to populate this Agent's fallback group.
	refs := make([]SmartDNSProxyRef, 0, len(proxies))
	for _, p := range proxies {
		if p.MachineCode == "__GLOBAL__" || p.MachineCode == "node-a" {
			refs = append(refs, SmartDNSProxyRef{Name: p.Name, Enabled: p.Enabled})
		}
	}
	_, err := BuildSmartDNSRoutingPlan(
		SmartDNSRoutingConfig{Mode: SmartDNSProxyModeShared, Strategy: SmartDNSDefaultStrategy},
		refs,
	)
	if err == nil { t.Fatal("shared SmartDNS must fail closed when the target machine has no enabled proxy") }
}


func TestMergeManagedProxySectionsPreservesCustomGroupsAndAddsSmartDNSFallback(t *testing.T) {
	custom := `proxy-groups:
  - name: MANUAL-SELECT
    type: select
    proxies:
      - DIRECT
  - name: SMARTDNS-PROXY
    type: fallback
    proxies:
      - old-node
    url: https://www.gstatic.com/generate_204
    interval: 60
rules:
  - DOMAIN,custom.example.com,DIRECT
`
	generated := `proxies:
  - name: node-a
    type: socks5
    server: 192.0.2.10
    port: 1080
proxy-groups:
  - name: SMARTDNS-PROXY
    type: fallback
    proxies:
      - node-a
    url: https://www.gstatic.com/generate_204
    interval: 60
rules:
  - PROCESS-NAME,smartdns,SMARTDNS-PROXY
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil { t.Fatalf("merge proxy groups: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	groups := doc["proxy-groups"].([]any)
	if len(groups) != 2 { t.Fatalf("expected custom + migrated managed groups, got %#v", groups) }
	names := map[string]bool{}
	for _, raw := range groups { names[raw.(map[string]any)["name"].(string)] = true }
	if !names["MANUAL-SELECT"] || !names[SmartDNSGroupName] { t.Fatalf("custom or SmartDNS group lost: %#v", names) }
	for _, raw := range groups {
		group := raw.(map[string]any)
		if group["name"] == SmartDNSGroupName && group["url"] != "https://www.gstatic.com/generate_204" {
			t.Fatalf("legacy SmartDNS group was not upgraded to dual-stack health check: %#v", group)
		}
	}
}

func TestMergeManagedProxySectionsRejectsReservedSmartDNSGroupCollision(t *testing.T) {
	custom := `proxy-groups:
  - name: SMARTDNS-PROXY
    type: select
    proxies:
      - DIRECT
rules:
  - MATCH,DIRECT
`
	generated := `proxies: []
proxy-groups:
  - name: SMARTDNS-PROXY
    type: fallback
    proxies:
      - node-a
rules:
  - MATCH,REJECT
`
	if _, err := mergeManagedProxySections(custom, generated); err == nil || !strings.Contains(err.Error(), "名称冲突") {
		t.Fatalf("expected reserved proxy-group collision error, got %v", err)
	}
}


func TestPerClientListenerMustBeAppliedAfterAgentNormalization(t *testing.T) {
	input := `mixed-port: 7890
proxies:
  - name: node-a-egress
    type: socks5
    server: 192.0.2.10
    port: 1080
listeners:
  - name: stale-listener
    type: socks
    listen: 0.0.0.0
    port: 19080
`
	normalized, err := normalizeAgentProxyConfig(input)
	if err != nil { t.Fatalf("normalize Agent config: %v", err) }
	var before map[string]any
	if err := yaml.Unmarshal([]byte(normalized), &before); err != nil { t.Fatalf("decode normalized YAML: %v", err) }
	if _, exists := before["listeners"]; exists { t.Fatal("normalizer must remove untrusted/pre-existing listeners before managed listeners are generated") }

	plan, err := BuildSmartDNSRoutingPlan(
		SmartDNSRoutingConfig{Mode: SmartDNSProxyModePerClient, Clients: []SmartDNSClientRoute{{ClientCIDR: "192.168.50.10/32", ProxyName: "node-a-egress", ListenPort: 19081}}},
		[]SmartDNSProxyRef{{Name: "node-a-egress", Enabled: true}},
	)
	if err != nil { t.Fatalf("build per-client plan: %v", err) }
	final, err := applySmartDNSPerClientListeners(normalized, plan)
	if err != nil { t.Fatalf("apply managed per-client listener after normalization: %v", err) }
	var after map[string]any
	if err := yaml.Unmarshal([]byte(final), &after); err != nil { t.Fatalf("decode final YAML: %v", err) }
	listeners, ok := after["listeners"].([]any)
	if !ok || len(listeners) != 1 { t.Fatalf("managed listener missing after normalization: %#v", after["listeners"]) }
	listener, ok := listeners[0].(map[string]any)
	if !ok { t.Fatalf("listener has unexpected type: %#v", listeners[0]) }
	if listener["listen"] != "127.0.0.1" || listener["port"] != 19081 || listener["proxy"] != "node-a-egress" || listener["udp"] != true {
		t.Fatalf("per-client listener is not isolated/pinned: %#v", listener)
	}
}

func TestBuildConfigForMachineFailsClosedForPerClientRouting(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-per-client-fail-closed.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	routing, err := json.Marshal(SmartDNSRoutingConfig{
		Mode: SmartDNSProxyModePerClient,
		Clients: []SmartDNSClientRoute{{
			ClientCIDR: "192.168.50.10/32",
			ProxyName:  "node-a-egress",
		}},
	})
	if err != nil {
		t.Fatalf("marshal routing config: %v", err)
	}
	if err := store.UpdateSettings(map[string]string{
		"smartdns_routing_config_node-a": string(routing),
		"agent_machine_node-a":    "token-a",
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	app := &App{store: store}
	controller, err := app.BuildConfigForMachine("")
	if err != nil { t.Fatalf("controller config must ignore node-scoped policy: %v", err) }
	if strings.Contains(controller, SmartDNSGroupName) { t.Fatal("node-scoped per-client policy leaked into controller config") }
	if _, err := app.BuildConfigForMachine("node-a"); err == nil || !strings.Contains(err.Error(), "尚未接入隔离 DNS 运行时") {
		t.Fatalf("node-a must fail closed for per-client routing, got %v", err)
	}
}

func TestBuildConfigGeneratesSelectableProxyGroup(t *testing.T) {
	proxies := []Proxy{
		{Name: "Mihomo-IPv6-24587", Type: "vmess", Server: "192.0.2.10", Port: 24587, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "Mihomo-IPv6-24588", Type: "vmess", Server: "192.0.2.10", Port: 24588, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "disabled-node", Type: "vmess", Server: "192.0.2.10", Port: 24589, MachineCode: "__GLOBAL__", Enabled: false},
	}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil {
		t.Fatalf("decode generated config: %v", err)
	}
	groups, ok := config["proxy-groups"].([]any)
	if !ok || len(groups) != 1 {
		t.Fatalf("proxy-groups = %#v, want one generated group", config["proxy-groups"])
	}
	group, ok := groups[0].(map[string]any)
	if !ok || group["name"] != "PROXY" || group["type"] != "select" {
		t.Fatalf("generated group = %#v, want PROXY select group", groups[0])
	}
	members, ok := group["proxies"].([]any)
	if !ok {
		t.Fatalf("PROXY members = %#v, want sequence", group["proxies"])
	}
	want := []string{"Mihomo-IPv6-24587", "Mihomo-IPv6-24588"}
	if len(members) != len(want) {
		t.Fatalf("PROXY members = %#v, want %#v", members, want)
	}
	for i, name := range want {
		if members[i] != name {
			t.Errorf("PROXY member[%d] = %#v, want %q", i, members[i], name)
		}
	}
	if strings.Contains(got, "disabled-node") {
		t.Fatal("disabled proxy must not be included in generated group")
	}
	if !strings.Contains(got, "MATCH,PROXY") || strings.Contains(got, "MATCH,REJECT") {
		t.Fatal("rule mode with enabled nodes must route unmatched traffic through PROXY")
	}
}

func TestBuildConfigRejectsMihomoReservedProxyNames(t *testing.T) {
	reserved := []string{"PROXY", "proxy", "DIRECT", "direct", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL"}
	for _, name := range reserved {
		t.Run(name, func(t *testing.T) {
			_, err := buildConfigFromProxies([]Proxy{{
				Name: name, Type: "socks5", Server: "192.0.2.10", Port: 1080,
				MachineCode: "__GLOBAL__", Enabled: true,
			}}, "", "test-secret")
			if err == nil || !strings.Contains(err.Error(), "内置策略或托管分组名称冲突") {
				t.Fatalf("reserved proxy name %q should be rejected, got %v", name, err)
			}
		})
	}
}

func TestBuildConfigRejectsUnsafeProxyNames(t *testing.T) {
	unsafe := []string{"node,other", "node\nMATCH,PROXY", "node\x00name", "node\tname"}
	for _, name := range unsafe {
		_, err := buildConfigFromProxies([]Proxy{{
			Name: name, Type: "socks5", Server: "192.0.2.10", Port: 1080,
			MachineCode: "__GLOBAL__", Enabled: true,
		}}, "", "test-secret")
		if err == nil || !strings.Contains(err.Error(), "代理名称不能包含逗号或控制字符") {
			t.Errorf("unsafe proxy name %q should be rejected, got %v", name, err)
		}
	}
}


// TestBuildConfigForMachineExplicitlyEnablesScopedSmartDNSURLTest verifies
// that the opt-in policy contains only enabled global and machine-bound nodes.
func TestBuildConfigForMachineExplicitlyEnablesScopedSmartDNSURLTest(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-default-fallback.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{"smartdns_routing_config_node-a": `{"mode":"shared","strategy":"url-test"}`}); err != nil { t.Fatal(err) }
	proxies := []Proxy{
		{Name: "24587", Type: "vmess", Server: "192.0.2.10", Port: 24587, MachineCode: "__GLOBAL__", Enabled: true},
		{Name: "24588", Type: "vmess", Server: "192.0.2.11", Port: 24588, MachineCode: "node-a", Enabled: true},
		{Name: "foreign-node", Type: "vmess", Server: "192.0.2.12", Port: 24589, MachineCode: "node-b", Enabled: true},
		{Name: "disabled-node", Type: "vmess", Server: "192.0.2.13", Port: 24590, MachineCode: "node-a", Enabled: false},
	}
	for i := range proxies {
		p := proxies[i]
		if err := store.CreateProxy(&p); err != nil { t.Fatalf("CreateProxy(%s): %v", p.Name, err) }
	}
	got, err := (&App{store: store}).BuildConfigForMachine("node-a")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatalf("decode config: %v", err) }
	groups := doc["proxy-groups"].([]any)
	var smart map[string]any
	for _, raw := range groups {
		group := raw.(map[string]any)
		if group["name"] == SmartDNSGroupName { smart = group }
	}
	if smart == nil { t.Fatalf("explicitly enabled SmartDNS url-test group missing: %#v", groups) }
	if smart["type"] != "url-test" || smart["url"] != "https://www.gstatic.com/generate_204" ||
		smart["interval"] != 30 || smart["timeout"] != 5000 || smart["lazy"] != false || smart["expected-status"] != 204 || smart["tolerance"] != 50 {
		t.Fatalf("unexpected automatic latency-test settings: %#v", smart)
	}
	members := smart["proxies"].([]any)
	if len(members) != 2 || members[0] != "24587" || members[1] != "24588" {
		t.Fatalf("fallback must contain only sorted enabled global + node-a proxies: %#v", members)
	}
	for _, forbidden := range []string{"DIRECT", "foreign-node", "disabled-node"} {
		for _, member := range members { if member == forbidden { t.Fatalf("fallback contains forbidden member %q: %#v", forbidden, members) } }
	}
	found := false
	for _, raw := range doc["rules"].([]any) {
		if raw == "PROCESS-NAME,smartdns,"+SmartDNSGroupName { found = true }
	}
	if !found { t.Fatalf("return mode must also route SmartDNS through the dedicated fallback group: %#v", doc["rules"]) }
	manual := false
	for _, raw := range groups {
		group := raw.(map[string]any)
		if group["name"] == "PROXY" && group["type"] == "select" { manual = true }
	}
	if !manual { t.Fatalf("ordinary manual PROXY select group was changed or removed: %#v", groups) }
}

// A missing setting is the upgrade path for existing nodes: do not inject
// SmartDNS process rules or a dedicated proxy group unless an administrator opts in.
func TestBuildConfigForMachinePreservesLegacySmartDNSRoutingWhenUnset(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-unset-legacy.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatal(err) }
	got, err := (&App{store: store}).BuildConfigForMachine("node-a")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	if strings.Contains(got, SmartDNSGroupName) || strings.Contains(got, "PROCESS-NAME,smartdns,") {
		t.Fatalf("unset SmartDNS routing setting changed legacy node behavior:\\n%s", got)
	}
	if !strings.Contains(got, "MATCH,DIRECT") {
		t.Fatalf("legacy return-mode fallback was unexpectedly changed:\\n%s", got)
	}
}

// A missing setting preserves legacy routing; an explicitly empty setting also remains an opt-out.
func TestBuildConfigForMachineExplicitlyDisablesSmartDNSRouting(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-fallback-optout.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatal(err) }
	p := Proxy{Name: "24587", Type: "vmess", Server: "192.0.2.10", Port: 24587, MachineCode: "__GLOBAL__", Enabled: true}
	if err := store.CreateProxy(&p); err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{"smartdns_routing_config_node-a": ""}); err != nil { t.Fatal(err) }
	got, err := (&App{store: store}).BuildConfigForMachine("node-a")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	if strings.Contains(got, SmartDNSGroupName) { t.Fatalf("explicit opt-out unexpectedly generated fallback group:\n%s", got) }
	if strings.Contains(got, "PROCESS-NAME,smartdns,") { t.Fatalf("explicit opt-out changed legacy return-mode process routing:\n%s", got) }
}

// With SmartDNS routing explicitly enabled but no eligible proxy, reject SmartDNS
// rather than allowing return-mode MATCH,DIRECT to leak overseas DNS upstreams.
func TestBuildConfigForMachineRejectsSmartDNSWhenNoEligibleProxy(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-no-proxy.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.SetMachineProxyMode("node-a", "return"); err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{"smartdns_routing_config_node-a": `{"mode":"shared","strategy":"url-test"}`}); err != nil { t.Fatal(err) }
	p := Proxy{Name: "foreign-only", Type: "vmess", Server: "192.0.2.20", Port: 24587, MachineCode: "node-b", Enabled: true}
	if err := store.CreateProxy(&p); err != nil { t.Fatal(err) }
	got, err := (&App{store: store}).BuildConfigForMachine("node-a")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	if !strings.Contains(got, "PROCESS-NAME,smartdns,REJECT") {
		t.Fatalf("SmartDNS must fail closed when no eligible proxy exists:\n%s", got)
	}
	if strings.Contains(got, "SMARTDNS-PROXY") { t.Fatalf("empty fallback group must not be generated:\n%s", got) }
}


// Repeated sync must refresh a previously generated SmartDNS group rather
// than treating the managed group as an operator-owned name collision.
func TestMergeManagedProxySectionsRefreshesSmartDNSFallbackMembership(t *testing.T) {
	custom := `proxies:
  - name: old-node
    type: socks5
    server: 192.0.2.1
    port: 1080
proxy-groups:
  - name: SMARTDNS-PROXY
    type: fallback
    proxies: [old-node]
    url: https://www.gstatic.com/generate_204
    interval: 30
rules:
  - PROCESS-NAME,smartdns,SMARTDNS-PROXY
  - MATCH,REJECT
`
	generated := `proxies:
  - name: current-node
    type: socks5
    server: 192.0.2.2
    port: 1080
proxy-groups:
  - name: SMARTDNS-PROXY
    type: fallback
    proxies: [current-node]
    url: https://www.gstatic.com/generate_204
    interval: 30
    timeout: 5000
    lazy: false
    expected-status: 204
rules:
  - PROCESS-NAME,smartdns,SMARTDNS-PROXY
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil { t.Fatalf("refresh managed SmartDNS group: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	groups := doc["proxy-groups"].([]any)
	if len(groups) != 1 { t.Fatalf("expected one refreshed group, got %#v", groups) }
	group := groups[0].(map[string]any)
	members := group["proxies"].([]any)
	if len(members) != 1 || members[0] != "current-node" {
		t.Fatalf("stale fallback membership was not refreshed: %#v", members)
	}
	if group["expected-status"] != 204 || group["lazy"] != false {
		t.Fatalf("new health-check options were not refreshed: %#v", group)
	}
}


func TestMergeManagedProxySectionsInjectsGeneratedNodesIntoCustomPROXYGroup(t *testing.T) {
	custom := `mode: rule
proxies:
  - name: stale-custom-node
    type: socks5
    server: 192.0.2.10
    port: 1080
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - DIRECT
rules:
  - DOMAIN-SUFFIX,example.com,PROXY
  - MATCH,REJECT
`
	generated := `mode: rule
proxies:
  - name: Mihomo-IPv6-24587
    type: vmess
    server: 192.0.2.20
    port: 24587
  - name: Mihomo-IPv6-24588
    type: vmess
    server: 192.0.2.20
    port: 24588
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - Mihomo-IPv6-24587
      - Mihomo-IPv6-24588
rules:
  - DOMAIN-SUFFIX,example.com,PROXY
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil {
		t.Fatalf("merge generated proxy group members: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("decode merged config: %v", err)
	}
	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) != 1 {
		t.Fatalf("expected one PROXY group, got %#v", doc["proxy-groups"])
	}
	group, ok := groups[0].(map[string]any)
	if !ok || group["name"] != "PROXY" || group["type"] != "select" {
		t.Fatalf("operator PROXY group options were not preserved: %#v", groups[0])
	}
	members, ok := group["proxies"].([]any)
	if !ok {
		t.Fatalf("PROXY members are not a sequence: %#v", group["proxies"])
	}
	want := []string{"Mihomo-IPv6-24587", "Mihomo-IPv6-24588"}
	if len(members) != len(want) {
		t.Fatalf("PROXY members = %#v, want %#v", members, want)
	}
	for i, name := range want {
		if members[i] != name {
			t.Errorf("PROXY member[%d] = %#v, want %q", i, members[i], name)
		}
	}
	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 2 {
		t.Fatalf("stale custom proxy inventory was not replaced by generated nodes: %#v", doc["proxies"])
	}
}


func TestMergeManagedRuleValuesDropsStaleSmartDNSRejectRule(t *testing.T) {
	generated := []any{"PROCESS-NAME,smartdns,SMARTDNS-PROXY", "MATCH,PROXY"}
	custom := []any{"PROCESS-NAME,smartdns,REJECT", "DOMAIN,custom.example,DIRECT", "MATCH,REJECT"}
	got, err := mergeManagedRuleValues(custom, generated)
	if err != nil { t.Fatalf("merge managed SmartDNS rules: %v", err) }
	count := 0
	for _, raw := range got {
		if strings.HasPrefix(raw.(string), "PROCESS-NAME,smartdns,") {
			count++
			if raw != "PROCESS-NAME,smartdns,SMARTDNS-PROXY" { t.Fatalf("stale SmartDNS route survived: %#v", raw) }
		}
	}
	if count != 1 { t.Fatalf("expected one managed SmartDNS process rule, got %#v", got) }
	if got[len(got)-1] != "MATCH,PROXY" { t.Fatalf("generated terminal policy was not retained: %#v", got) }
}

func TestMergeManagedProxySectionsRejectsDuplicateTopLevelRulesKey(t *testing.T) {
	custom := `rules:
  - DOMAIN,first.example,DIRECT
rules:
  - DOMAIN,second.example,DIRECT
`
	generated := `proxies: []
proxy-groups: []
rules:
  - MATCH,PROXY
`
	if _, err := mergeManagedProxySections(custom, generated); err == nil {
		t.Fatal("duplicate top-level rules keys must be rejected instead of silently selecting one")
	}
}

func TestGeneratedNodeConfigDefaultsTUNEnabled(t *testing.T) {
	got, err := buildConfigFromProxies([]Proxy{{
		Name: "node-a", Type: "socks5", Server: "192.0.2.10", Port: 1080,
		MachineCode: "__GLOBAL__", Enabled: true,
	}}, "", "test-secret")
	if err != nil { t.Fatalf("build node config: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatal(err) }
	tun := doc["tun"].(map[string]any)
	if tun["enable"] != true { t.Fatalf("generated TUN default = %#v, want true", tun["enable"]) }
}


func TestBuildConfigWithoutEligibleProxiesOmitsEmptyPROXYGroup(t *testing.T) {
	tests := []struct {
		name string
		proxies []Proxy
		machineCode string
	}{
		{name: "no proxy records"},
		{name: "only disabled proxies", proxies: []Proxy{{
			Name: "disabled-node", Type: "socks5", Server: "192.0.2.10",
			Port: 1080, MachineCode: "__GLOBAL__", Enabled: false,
		}}},
		{name: "proxy belongs to another machine", machineCode: "node-a", proxies: []Proxy{{
			Name: "foreign-node", Type: "socks5", Server: "192.0.2.11",
			Port: 1080, MachineCode: "node-b", Enabled: true,
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildConfigFromProxies(tt.proxies, tt.machineCode, "test-secret")
			if err != nil { t.Fatalf("buildConfigFromProxies: %v", err) }
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatalf("decode generated YAML: %v", err) }
			groups, ok := doc["proxy-groups"].([]any)
			if !ok || len(groups) != 0 {
				t.Fatalf("proxy-groups = %#v, want an empty top-level list and no invalid PROXY group", doc["proxy-groups"])
			}
			if strings.Contains(got, "name: PROXY") {
				t.Fatalf("generated config contains an empty PROXY group:\n%s", got)
			}
			rules, ok := doc["rules"].([]any)
			if !ok || len(rules) == 0 || rules[len(rules)-1] != "MATCH,REJECT" {
				t.Fatalf("no-proxy rule mode must fail closed with MATCH,REJECT; got %#v", doc["rules"])
			}
			for _, raw := range rules {
				rule, ok := raw.(string)
				if !ok { t.Fatalf("invalid generated rule: %#v", raw) }
				parts := strings.Split(rule, ",")
				if len(parts) >= 3 && parts[len(parts)-1] == "PROXY" {
					t.Fatalf("rule references absent PROXY group: %q", rule)
				}
			}
		})
	}
}


func TestMergeManagedProxySectionsRewritesStalePROXYReferencesWhenNoNodes(t *testing.T) {
	custom := `mode: rule
proxy-groups:
  - name: CUSTOM-CHAIN
    type: select
    proxies: [PROXY, DIRECT]
rules:
  - DOMAIN-SUFFIX,blocked.example,PROXY
  - DOMAIN-SUFFIX,allowed.example,DIRECT
  - MATCH,PROXY
`
	generated := `mode: rule
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil { t.Fatalf("merge config without proxies: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatalf("decode merged YAML: %v", err) }
	groups := doc["proxy-groups"].([]any)
	members := groups[0].(map[string]any)["proxies"].([]any)
	if len(members) != 2 || members[0] != "REJECT" || members[1] != "DIRECT" {
		t.Fatalf("stale group reference must become REJECT and preserve unrelated members: %#v", members)
	}
	rules := doc["rules"].([]any)
	if len(rules) != 3 || rules[0] != "DOMAIN-SUFFIX,blocked.example,REJECT" || rules[1] != "DOMAIN-SUFFIX,allowed.example,DIRECT" || rules[2] != "MATCH,REJECT" {
		t.Fatalf("stale policy references must fail closed without changing unrelated rules: %#v", rules)
	}
}

func TestMergeManagedProxySectionsRemovesStaleCustomPROXYWhenNoNodes(t *testing.T) {
	custom := `mode: rule
proxy-groups:
  - name: PROXY
    type: select
    proxies: []
  - name: CUSTOM-MANUAL
    type: select
    proxies:
      - DIRECT
rules:
  - MATCH,PROXY
`
	generated := `mode: rule
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil { t.Fatalf("merge config without proxies: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(got), &doc); err != nil { t.Fatalf("decode merged YAML: %v", err) }
	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) != 1 {
		t.Fatalf("stale PROXY group should be removed while custom groups remain: %#v", doc["proxy-groups"])
	}
	group := groups[0].(map[string]any)
	if group["name"] != "CUSTOM-MANUAL" {
		t.Fatalf("unexpected remaining group: %#v", group)
	}
	rules := doc["rules"].([]any)
	if len(rules) == 0 || rules[len(rules)-1] != "MATCH,REJECT" {
		t.Fatalf("no-proxy policy must remain fail-closed: %#v", rules)
	}
}


func TestBuildConfigFromSocks5HImportGeneratesCanonicalMihomoProxy(t *testing.T) {
	proxy, err := parseProxyLine("socks5h://user%40name:p%3A%40ss@proxy.example:1080#remote-dns")
	if err != nil {
		t.Fatalf("parseProxyLine: %v", err)
	}
	proxy.MachineCode = "__GLOBAL__"
	configYAML, err := buildConfigFromProxies([]Proxy{*proxy}, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(configYAML), &config); err != nil {
		t.Fatalf("decode generated Mihomo YAML: %v", err)
	}
	proxies, ok := config["proxies"].([]any)
	if !ok || len(proxies) != 1 {
		t.Fatalf("generated proxies = %#v, want one proxy", config["proxies"])
	}
	generated, ok := proxies[0].(map[string]any)
	if !ok {
		t.Fatalf("generated proxy has unexpected type: %#v", proxies[0])
	}
	if generated["type"] != "socks5" || generated["server"] != "proxy.example" || generated["port"] != 1080 {
		t.Fatalf("generated proxy endpoint/protocol incorrect: %#v", generated)
	}
	if generated["username"] != "user@name" || generated["password"] != "p:@ss" {
		t.Fatalf("generated proxy credentials incorrect: %#v", generated)
	}
	if _, exists := generated["remote_dns"]; exists {
		t.Fatalf("non-standard remote_dns field must not leak into Mihomo YAML: %#v", generated)
	}
}

func TestApplyAgentRuntimeDNSFallbackRemovesPrimaryAndDomesticSmartDNS(t *testing.T) {
	source := `dns:
  enable: true
  nameserver:
    - 127.0.0.1:6053
  nameserver-policy:
    "geosite:cn": 127.0.0.1:6054
    "geosite:private": 192.0.2.53
  default-nameserver:
    - tls://223.5.5.5
`
	got, err := applyAgentRuntimeDNS(source, false)
	if err != nil {
		t.Fatalf("apply SmartDNS fallback: %v", err)
	}
	var root map[string]any
	if err := yaml.Unmarshal([]byte(got), &root); err != nil {
		t.Fatalf("decode fallback YAML: %v", err)
	}
	dns := root["dns"].(map[string]any)
	for _, raw := range dns["nameserver"].([]any) {
		if strings.Contains(raw.(string), "127.0.0.1:6053") || strings.Contains(raw.(string), "127.0.0.1:6054") {
			t.Fatalf("primary nameserver still points to SmartDNS: %#v", dns["nameserver"])
		}
	}
	wantPrimary := map[string]bool{
		"https://dns.cloudflare.com/dns-query": false,
		"https://dns.google/dns-query": false,
	}
	for _, raw := range dns["nameserver"].([]any) {
		if _, ok := wantPrimary[raw.(string)]; ok {
			wantPrimary[raw.(string)] = true
		}
	}
	for server, found := range wantPrimary {
		if !found { t.Errorf("missing encrypted fallback %q", server) }
	}
	policy := dns["nameserver-policy"].(map[string]any)
	cnFallback, ok := policy["geosite:cn"].([]any)
	if !ok { t.Fatalf("China policy was not converted to fallback list: %#v", policy["geosite:cn"]) }
	wantCN := map[string]bool{
		"https://dns.alidns.com/dns-query": false,
		"https://doh.pub/dns-query": false,
	}
	for _, raw := range cnFallback {
		server := raw.(string)
		if strings.Contains(server, "127.0.0.1:6054") { t.Fatalf("China policy still points to SmartDNS: %#v", cnFallback) }
		if _, ok := wantCN[server]; ok { wantCN[server] = true }
	}
	for server, found := range wantCN {
		if !found { t.Errorf("missing domestic encrypted fallback %q", server) }
	}
	if policy["geosite:private"] != "192.0.2.53" {
		t.Fatalf("unrelated operator nameserver policy changed: %#v", policy["geosite:private"])
	}
	if !strings.Contains(got, "tls://223.5.5.5") {
		t.Fatal("bootstrap DNS was unexpectedly changed")
	}
}

func TestApplyAgentRuntimeDNSFallbackFiltersOnlySmartDNSFromMixedLists(t *testing.T) {
	source := `dns:
  nameserver:
    - 127.0.0.1:6053
    - 1.1.1.1
  nameserver-policy:
    "geosite:cn":
      - 127.0.0.1:6054
      - 223.5.5.5
`
	got, err := applyAgentRuntimeDNS(source, false)
	if err != nil { t.Fatal(err) }
	var root map[string]any
	if err := yaml.Unmarshal([]byte(got), &root); err != nil { t.Fatal(err) }
	dns := root["dns"].(map[string]any)
	if got := dns["nameserver"].([]any); len(got) != 1 || got[0] != "1.1.1.1" {
		t.Fatalf("mixed nameserver list not safely filtered: %#v", got)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"].([]any); len(got) != 1 || got[0] != "223.5.5.5" {
		t.Fatalf("mixed nameserver-policy list not safely filtered: %#v", got)
	}
}

func TestMergeManagedProxyGroupValuesRefreshesExistingURLTestGroup(t *testing.T) {
	custom := []any{map[string]any{
		"name": SmartDNSGroupName, "type": "url-test",
		"proxies": []any{"old-node"}, "url": "https://www.gstatic.com/generate_204", "interval": 30,
	}}
	generated := []any{map[string]any{
		"name": SmartDNSGroupName, "type": "url-test",
		"proxies": []any{"new-node"}, "url": "https://www.gstatic.com/generate_204",
		"interval": 30, "tolerance": 50,
	}}
	got, err := mergeManagedProxyGroupValues(custom, generated)
	if err != nil { t.Fatal(err) }
	if len(got) != 1 { t.Fatalf("expected one managed group, got %#v", got) }
	group := got[0].(map[string]any)
	members := group["proxies"].([]any)
	if len(members) != 1 || members[0] != "new-node" || group["tolerance"] != 50 || group["url"] != "https://www.gstatic.com/generate_204" {
		t.Fatalf("url-test group was not refreshed atomically: %#v", group)
	}
}


func TestRouteAgentDNSViaSmartDNSRestoresDomesticPolicyAfterFallback(t *testing.T) {
	input := `dns:
  ipv6: true
  nameserver:
    - https://dns.cloudflare.com/dns-query
  nameserver-policy:
    geosite:cn:
      - https://dns.alidns.com/dns-query
    geosite:geolocation-!cn:
      - https://dns.google/dns-query
`
	fallback, err := routeAgentDNSFallbackIfSmartDNS(input)
	if err != nil { t.Fatalf("route fallback: %v", err) }
	got, err := routeAgentDNSViaSmartDNSWithDomestic(fallback)
	if err != nil { t.Fatalf("restore SmartDNS route: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil { t.Fatalf("decode: %v", err) }
	dns := config["dns"].(map[string]any)
	if values := dns["nameserver"].([]any); len(values) != 1 || values[0] != "127.0.0.1:6053" {
		t.Fatalf("primary nameserver = %#v, want SmartDNS 6053", values)
	}
	policy := dns["nameserver-policy"].(map[string]any)
	if got := policy["geosite:cn"]; got != "127.0.0.1:6054" {
		t.Fatalf("domestic nameserver-policy = %#v, want SmartDNS 6054", got)
	}
	if values := policy["geosite:geolocation-!cn"].([]any); len(values) != 1 || values[0] != "https://dns.google/dns-query" {
		t.Fatalf("unrelated nameserver policy changed: %#v", values)
	}
}


func TestAgentHasHealthySmartDNSHonorsDesiredStateAndFreshEnableAck(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-desired-state.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	app := &App{store: store}
	now := time.Now().Unix()
	staleDisabled := map[string]any{
		"smartdns_available": true, "smartdns_enabled": false,
		"smartdns_running": false, "smartdns_dns_healthy": false,
		"received_at": now - 10,
	}
	statusJSON, _ := json.Marshal(staleDisabled)
	resultJSON, _ := json.Marshal(map[string]any{
		"type": "set_smartdns_enabled", "status": "success",
		"enabled": true, "updated_at": now,
	})
	if err := store.UpdateSettings(map[string]string{
		"agent_status_node-a": string(statusJSON),
		"smartdns_enabled_node-a": "true",
		"agent_command_result_node-a": string(resultJSON),
	}); err != nil { t.Fatal(err) }
	if !app.agentHasHealthySmartDNS("node-a") {
		t.Fatal("fresh successful enable ACK should bridge the stale pre-enable heartbeat")
	}
	if err := store.UpdateSettings(map[string]string{"smartdns_enabled_node-a": "false"}); err != nil { t.Fatal(err) }
	if app.agentHasHealthySmartDNS("node-a") {
		t.Fatal("explicitly disabled node must never use stale healthy SmartDNS telemetry")
	}
}


func TestApplyAgentRuntimeDNSPreservesLegacySmartDNSPolicy(t *testing.T) {
	input := `dns:
  nameserver:
    - https://dns.cloudflare.com/dns-query
`
	got, err := applyAgentRuntimeDNS(input, true)
	if err != nil { t.Fatal(err) }
	if !strings.Contains(got, "127.0.0.1:6053") { t.Fatalf("legacy primary SmartDNS listener was not applied: %s", got) }
	if strings.Contains(got, "127.0.0.1:6054") { t.Fatalf("legacy config without a domestic policy must not gain a new 6054 dependency: %s", got) }
}


func TestAgentHasDomesticSmartDNSRequiresCapabilityOrFreshEnableAck(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-domestic-capability.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	app := &App{store: store}
	now := time.Now().Unix()
	legacyStatus, _ := json.Marshal(map[string]any{"received_at": now, "smartdns_available": true, "smartdns_running": true, "smartdns_dns_healthy": true})
	if err := store.UpdateSettings(map[string]string{"agent_status_node-a": string(legacyStatus)}); err != nil { t.Fatal(err) }
	if domestic, reported := app.agentSmartDNSDomesticListenerStatus("node-a"); reported || domestic { t.Fatal("legacy Agent without domestic capability must retain primary-only SmartDNS routing") }
	result, _ := json.Marshal(map[string]any{"type":"set_smartdns_enabled","status":"success","enabled":true,"updated_at":now})
	if err := store.UpdateSettings(map[string]string{"smartdns_enabled_node-a":"true","agent_command_result_node-a":string(result)}); err != nil { t.Fatal(err) }
	if domestic, reported := app.agentSmartDNSDomesticListenerStatus("node-a"); !reported || !domestic { t.Fatal("fresh verified enable ACK should activate domestic SmartDNS policy") }
}


func TestApplyAgentRuntimeDNSFallsBackDomesticWhenListenerExplicitlyUnavailable(t *testing.T) {
	input := `dns:
  nameserver:
    - https://dns.cloudflare.com/dns-query
  nameserver-policy:
    geosite:cn:
      - https://dns.alidns.com/dns-query
`
	got, err := applyAgentRuntimeDNS(input, true, false)
	if err != nil { t.Fatal(err) }
	if !strings.Contains(got, "127.0.0.1:6053") { t.Fatalf("primary SmartDNS listener should remain active: %s", got) }
	if strings.Contains(got, "127.0.0.1:6054") { t.Fatalf("missing domestic listener must not remain referenced: %s", got) }
	if !strings.Contains(got, "dns.alidns.com/dns-query") { t.Fatalf("domestic fallback resolver was not restored: %s", got) }
}


func TestGlobalModeWithoutEligibleProxyRejectsInsteadOfDirect(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-a", "test-secret", "global", "")
	if err != nil { t.Fatalf("build global config: %v", err) }
	if !strings.Contains(got, "MATCH,REJECT") || strings.Contains(got, "MATCH,DIRECT") {
		t.Fatalf("global mode without an eligible proxy must fail closed, not bypass direct:\\n%s", got)
	}
}

func TestGameModeWithoutEligibleProxyRejectsGameDestinations(t *testing.T) {
	got, err := buildConfigFromProxiesWithMode(nil, "node-a", "test-secret", "game", "")
	if err != nil { t.Fatalf("build game config: %v", err) }
	for _, want := range []string{
		"DOMAIN-SUFFIX,steampowered.com,REJECT",
		"DOMAIN-SUFFIX,epicgames.com,REJECT",
		"DOMAIN-SUFFIX,valorant.com,REJECT",
		"MATCH,DIRECT",
	} {
		if !strings.Contains(got, want) { t.Errorf("game mode without proxy missing %q:\\n%s", want, got) }
	}
	if strings.Contains(got, "DOMAIN-SUFFIX,steampowered.com,DIRECT") {
		t.Fatal("game traffic must never fall back to DIRECT when no proxy exists")
	}
}

func TestWriteConfigFileAtomicDurable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("old: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeConfigFileAtomic(path, []byte("new: true\n"), 0o640); err != nil {
		t.Fatalf("writeConfigFileAtomic() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new: true\n" {
		t.Fatalf("config = %q, want new content", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("config mode = %o, want 640", info.Mode().Perm())
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".s5m-config-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary config files were left behind: %v", matches)
	}
}

func TestRemoveConfigFileDurable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("old: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeConfigFileDurable(path); err != nil {
		t.Fatalf("removeConfigFileDurable() error = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("config should be removed, stat error = %v", err)
	}
	// Removing an already absent file is intentionally idempotent.
	if err := removeConfigFileDurable(path); err != nil {
		t.Fatalf("second removeConfigFileDurable() error = %v", err)
	}
}

func TestBuildConfigForNoSmartDNSAgentOmitsSmartDNSRoutingAndResolvers(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "no-smartdns-config.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	status, err := json.Marshal(map[string]any{
		"smartdns_available": false,
		"smartdns_control_supported": false,
		"smartdns_enabled": false,
	})
	if err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{
		"agent_status_node-no-smartdns": string(status),
		"smartdns_enabled_node-no-smartdns": "true",
	}); err != nil { t.Fatalf("UpdateSettings: %v", err) }
	app := &App{store: store}
	got, err := app.BuildConfigForMachine("node-no-smartdns")
	if err != nil { t.Fatalf("BuildConfigForMachine: %v", err) }
	for _, forbidden := range []string{"127.0.0.1:6053", "127.0.0.1:6054", "SMARTDNS-PROXY", "PROCESS-NAME,smartdns"} {
		if strings.Contains(got, forbidden) { t.Fatalf("no-SmartDNS Agent config contains %q:\n%s", forbidden, got) }
	}
	for _, required := range []string{"https://dns.cloudflare.com/dns-query", "https://dns.google/dns-query", "default-nameserver:", "proxy-server-nameserver:", "respect-rules: true", "fake-ip-range6:", "ipv6: true"} {
		if !strings.Contains(got, required) { t.Fatalf("no-SmartDNS Agent config lost required DNS/network setting %q:\n%s", required, got) }
	}
}


func TestRouteAgentDNSFallbackIfSmartDNSSupportsScalarNameserver(t *testing.T) {
	input := `dns:
  enable: true
  nameserver: 127.0.0.1:6053
  nameserver-policy:
    geosite:cn: 127.0.0.1:6054
`
	got, err := routeAgentDNSFallbackIfSmartDNS(input)
	if err != nil { t.Fatalf("routeAgentDNSFallbackIfSmartDNS: %v", err) }
	for _, stale := range []string{"127.0.0.1:6053", "127.0.0.1:6054"} {
		if strings.Contains(got, stale) { t.Fatalf("scalar DNS fallback retained %q:\\n%s", stale, got) }
	}
	for _, want := range []string{"https://dns.cloudflare.com/dns-query", "https://dns.google/dns-query", "https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"} {
		if !strings.Contains(got, want) { t.Fatalf("scalar DNS fallback missing %q:\\n%s", want, got) }
	}
}


func TestBuildConfigForMachineSmartDNSStateOverride(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "smartdns-state-override.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.SetMachineProxyMode("node-a", "rule"); err != nil { t.Fatal(err) }
	proxy := Proxy{Name: "node-proxy", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "node-a", Enabled: true}
	if err := store.CreateProxy(&proxy); err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{"smartdns_enabled_node-a": "false"}); err != nil { t.Fatal(err) }
	app := &App{store: store}

	enabled := true
	got, err := app.buildConfigForMachineWithSmartDNSOverride("node-a", &enabled)
	if err != nil { t.Fatalf("build enabled target config: %v", err) }
	if !strings.Contains(got, "PROCESS-NAME,smartdns,"+SmartDNSGroupName) || !strings.Contains(got, "name: "+SmartDNSGroupName) {
		t.Fatalf("enable target config must include the managed SmartDNS proxy group and process route:\\n%s", got)
	}
	persisted, err := store.GetSetting("smartdns_enabled_node-a")
	if err != nil || persisted != "false" {
		t.Fatalf("building target config must not mutate persisted desired state: value=%q err=%v", persisted, err)
	}

	disabled := false
	got, err = app.buildConfigForMachineWithSmartDNSOverride("node-a", &disabled)
	if err != nil { t.Fatalf("build disabled target config: %v", err) }
	if strings.Contains(got, "PROCESS-NAME,smartdns,"+SmartDNSGroupName) {
		t.Fatalf("disable target config must not route SmartDNS process through proxy group:\\n%s", got)
	}
}

func TestMergeManagedProxyGroupValuesPrunesDeletedProxyFromExistingPROXYGroup(t *testing.T) {
	custom := []any{
		map[string]any{
			"name": "PROXY", "type": "select",
			"proxies": []any{"deleted-node", "current-node", "CUSTOM-CHAIN", "DIRECT"},
			"disable-udp": true,
		},
		map[string]any{
			"name": "CUSTOM-CHAIN", "type": "select",
			"proxies": []any{"PROXY"},
		},
	}
	generated := []any{
		map[string]any{
			"name": "PROXY", "type": "select",
			"proxies": []any{"current-node", "new-node"},
		},
	}
	got, err := mergeManagedProxyGroupValues(custom, generated)
	if err != nil { t.Fatalf("mergeManagedProxyGroupValues: %v", err) }
	if len(got) != 2 { t.Fatalf("groups = %#v, want PROXY and CUSTOM-CHAIN", got) }
	proxyGroup := got[0].(map[string]any)
	members, ok := proxyGroup["proxies"].([]any)
	if !ok { t.Fatalf("PROXY members = %#v", proxyGroup["proxies"]) }
	want := []any{"current-node", "new-node", "CUSTOM-CHAIN"}
	if len(members) != len(want) {
		t.Fatalf("PROXY members = %#v, want %#v", members, want)
	}
	for i := range want {
		if members[i] != want[i] {
			t.Fatalf("PROXY members = %#v, want %#v", members, want)
		}
	}
	if proxyGroup["disable-udp"] != true {
		t.Fatalf("custom PROXY options should be preserved: %#v", proxyGroup)
	}
}



func TestPruneDanglingProxyReferencesCleansNestedGroupsAndRules(t *testing.T) {
	proxies := []any{
		map[string]any{"name": "current-node"},
	}
	groups := []any{
		map[string]any{"name": "PROXY", "proxies": []any{"current-node", "deleted-node"}},
		map[string]any{"name": "CUSTOM-CHAIN", "proxies": []any{"deleted-node", "PROXY", "DIRECT"}},
		map[string]any{"name": "EMPTY-CHAIN", "proxies": []any{"deleted-node"}},
		map[string]any{"name": "PROVIDER-CHAIN", "proxies": []any{}, "use": []any{"remote-provider"}},
	}
	rules := []any{
		"DOMAIN-SUFFIX,current.example,current-node",
		"DOMAIN-SUFFIX,deleted.example,deleted-node",
		"DOMAIN-SUFFIX,chain.example,CUSTOM-CHAIN",
		"MATCH,PROXY",
	}
	gotGroups, gotRules, err := pruneDanglingProxyReferences(proxies, groups, rules)
	if err != nil { t.Fatalf("pruneDanglingProxyReferences: %v", err) }
	members := gotGroups[1].(map[string]any)["proxies"].([]any)
	if len(members) != 2 || members[0] != "PROXY" || members[1] != "DIRECT" {
		t.Fatalf("nested group retained invalid members: %#v", members)
	}
	emptyMembers := gotGroups[2].(map[string]any)["proxies"].([]any)
	if len(emptyMembers) != 1 || emptyMembers[0] != "REJECT" {
		t.Fatalf("empty static group must fail closed: %#v", emptyMembers)
	}
	providerMembers := gotGroups[3].(map[string]any)["proxies"].([]any)
	if len(providerMembers) != 0 {
		t.Fatalf("provider-backed group should retain dynamic membership: %#v", providerMembers)
	}
	if gotRules[0] != "DOMAIN-SUFFIX,current.example,current-node" || gotRules[1] != "DOMAIN-SUFFIX,deleted.example,REJECT" || gotRules[2] != "DOMAIN-SUFFIX,chain.example,CUSTOM-CHAIN" || gotRules[3] != "MATCH,PROXY" {
		t.Fatalf("rule targets were not safely pruned: %#v", gotRules)
	}
}

func TestSyncAuthorizedNodeConfigsKeepsTUNDNSSettingsPerNode(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "node-tun-dns-isolation.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a": "token-a",
		"agent_machine_node-b": "token-b",
		"agent_mihomo_secret_node-a": "secret-a",
		"agent_mihomo_secret_node-b": "secret-b",
	}); err != nil { t.Fatalf("UpdateSettings: %v", err) }
	configs := map[string]string{
		"node-a": "secret: secret-a\ntun:\n  enable: false\ndns:\n  enable: true\n",
		"node-b": "secret: secret-b\ntun:\n  enable: true\ndns:\n  enable: false\n",
	}
	for code, yamlText := range configs {
		if err := store.SaveNodeConfig(code, yamlText); err != nil { t.Fatalf("SaveNodeConfig(%s): %v", code, err) }
	}
	app := &App{store: store}
	if err := app.syncAuthorizedNodeConfigs(); err != nil { t.Fatalf("syncAuthorizedNodeConfigs: %v", err) }
	for code, want := range map[string]struct{ tun, dns bool }{
		"node-a": {tun: false, dns: true},
		"node-b": {tun: true, dns: false},
	} {
		saved, err := store.GetNodeConfig(code)
		if err != nil || saved == nil { t.Fatalf("GetNodeConfig(%s): saved=%+v err=%v", code, saved, err) }
		var root map[string]any
		if err := yaml.Unmarshal([]byte(saved.YAML), &root); err != nil { t.Fatalf("decode %s YAML: %v", code, err) }
		tun, tunOK := root["tun"].(map[string]any)
		var gotTUN any
		if tunOK { gotTUN = tun["enable"] }
		if !tunOK || gotTUN != want.tun { t.Errorf("%s TUN enable=%#v, want %v", code, gotTUN, want.tun) }
		dns, dnsOK := root["dns"].(map[string]any)
		var gotDNS any
		if dnsOK { gotDNS = dns["enable"] }
		if !dnsOK || gotDNS != want.dns { t.Errorf("%s DNS enable=%#v, want %v", code, gotDNS, want.dns) }
	}
}
