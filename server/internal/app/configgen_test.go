package app

import (
	"context"
	"encoding/json"
	"encoding/hex"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"s5m-server/internal/mihomodns"
)


func TestMergeManagedProxySectionsKeepsGeneratedPerDeviceSecret(t *testing.T) {
	custom := `secret: shared-template-secret
mode: rule
`
	generated := `secret: device-specific-secret
mode: rule
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil {
		t.Fatalf("mergeManagedProxySections: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil {
		t.Fatalf("decode merged YAML: %v", err)
	}
	if config["secret"] != "device-specific-secret" {
		t.Fatalf("merged Secret = %#v, want the generated per-device Secret", config["secret"])
	}
}

func TestMergeManagedProxySectionsRejectsUnmanagedProxyProviderInventory(t *testing.T) {
	generated := `mode: rule
proxies:
  - name: managed-node
    type: socks5
    server: 192.0.2.10
    port: 1080
proxy-groups:
  - name: PROXY
    type: select
    proxies: [managed-node]
rules: ["MATCH,PROXY"]
`
	cases := []struct {
		name string
		custom string
	}{
		{
			name: "top-level proxy-providers",
			custom: `proxy-providers:
  external:
    type: http
    url: https://example.invalid/proxies.yaml
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
`,
		},
		{
			name: "group use",
			custom: `proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
    use: [external]
`,
		},
		{
			name: "include-all providers",
			custom: `proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
    include-all-proxy-providers: true
`,
		},
		{
			name: "include-all mixed inventory",
			custom: `proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
    include-all: true
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mergeManagedProxySections(tc.custom, generated); err == nil {
				t.Fatal("unmanaged proxy-provider inventory must be rejected")
			}
		})
	}
}

func TestMergeManagedProxySectionsAllowsDatabaseOnlyIncludeAllProxies(t *testing.T) {
	custom := `proxy-groups:
  - name: PROXY
    type: select
    include-all-proxies: true
    proxies: [DIRECT]
`
	generated := `mode: rule
proxies:
  - name: managed-node
    type: socks5
    server: 192.0.2.10
    port: 1080
proxy-groups:
  - name: PROXY
    type: select
    proxies: [managed-node]
rules: ["MATCH,PROXY"]
`
	got, err := mergeManagedProxySections(custom, generated)
	if err != nil {
		t.Fatalf("database-only include-all-proxies should be allowed: %v", err)
	}
	if !strings.Contains(got, "include-all-proxies: true") {
		t.Fatalf("safe database-only include-all-proxies option was not preserved: %s", got)
	}
}

func TestBuildAgentApplyYAMLUsesDatabaseAuthorizedProxyInventory(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	managed := &Proxy{
		Name: "database-authorized-proxy", Type: "socks5",
		Server: "192.0.2.10", Port: 1080, SourceCIDR: "0.0.0.0/0",
		MachineCode: machineCode, Enabled: true, Extra: map[string]any{},
	}
	if err := app.store.CreateProxy(managed); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	grantProxyToAgentForTest(t, app.store, machineCode, managed.ID)

	// A saved draft can be edited independently of the preview freshness hash.
	// Apply must still rebuild its proxy inventory from the current DB grants.
	custom := `secret: node-secret
mode: rule
tun:
  enable: false
dns:
  enable: true
proxies:
  - name: unapproved-static-proxy
    type: socks5
    server: 198.51.100.99
    port: 1099
proxy-groups:
  - name: PROXY
    type: select
    proxies: [unapproved-static-proxy]
rules:
  - MATCH,PROXY
`
	if err := app.store.SaveNodeConfig(machineCode, custom); err != nil {
		t.Fatalf("SaveNodeConfig: %v", err)
	}

	got, _, err := app.buildAgentApplyYAML(context.Background(), machineCode)
	if err != nil {
		t.Fatalf("buildAgentApplyYAML: %v", err)
	}
	var config map[string]any
	if err := yaml.Unmarshal([]byte(got), &config); err != nil {
		t.Fatalf("decode Apply YAML: %v", err)
	}
	deviceSecret, err := app.getOrCreateMihomoSecret("agent_mihomo_secret_" + machineCode)
	if err != nil {
		t.Fatalf("read generated device Secret: %v", err)
	}
	if config["secret"] != deviceSecret {
		t.Fatalf("Apply Secret = %#v, want per-device Secret", config["secret"])
	}
	proxies, ok := config["proxies"].([]any)
	if !ok || len(proxies) != 1 {
		t.Fatalf("Apply proxy inventory = %#v, want exactly one DB-authorized proxy", config["proxies"])
	}
	proxy, ok := proxies[0].(map[string]any)
	if !ok || proxy["name"] != "database-authorized-proxy" {
		t.Fatalf("Apply included a proxy outside the DB authorization inventory: %#v", proxies)
	}
	groups, ok := config["proxy-groups"].([]any)
	if !ok {
		t.Fatalf("Apply proxy-groups missing: %#v", config["proxy-groups"])
	}
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok || group["name"] != "PROXY" {
			continue
		}
		members, _ := group["proxies"].([]any)
		for _, member := range members {
			if member == "unapproved-static-proxy" {
				t.Fatalf("Apply PROXY group retained an unapproved static proxy: %#v", members)
			}
		}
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
	if config["find-process-mode"] != "off" {
		t.Fatalf("find-process-mode = %#v, want off when no process rules are configured", config["find-process-mode"])
	}
	if config["unified-delay"] != true {
		t.Fatalf("unified-delay = %#v, want true", config["unified-delay"])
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
	for _, unwanted := range []string{"v2net.cc", "*.v2net.cc", "bind.v2net.cc"} {
		for _, item := range filters {
			if item == unwanted { t.Fatalf("generated fake-ip-filter retained obsolete entry %q: %#v", unwanted, filters) }
		}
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

func TestSyncAuthorizedNodeConfigsRejectsNullExistingYAMLWithoutPanicOrWrites(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-null-yaml.db"))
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

	// Config generation now requires a completed stable Agent registration;
	// legacy machine-code credentials alone are not an authorization grant.
	for _, code := range []string{"node-a", "node-b"} {
		if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
			t.Fatalf("EnsureAgentIdentity(%s): %v", code, err)
		}
		if _, err := store.db.Exec(
			"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?",
			code,
		); err != nil {
			t.Fatalf("complete test registration for %s: %v", code, err)
		}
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
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-invalid-yaml.db"))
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
	// The whole authorized fleet is marked before candidate generation starts.
	// A failure on one node must not leave any previously approved node eligible
	// for Apply against newly changed shared inputs.
	for _, code := range []string{"node-a", "node-b"} {
		reason, err := store.AgentPolicyReview(code)
		if err != nil || reason == "" {
			t.Fatalf("failed candidate generation left %s without a review gate: reason=%q err=%v", code, reason, err)
		}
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

func TestSyncAuthorizedNodeConfigsPreservesApprovedYAMLAndRequiresReview(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-sync.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_node-a":"agent-token",
		"agent_mihomo_secret_node-a":"node-secret",
		"tun_enable":"true",
	}); err != nil { t.Fatalf("UpdateSettings: %v",err) }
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
	if err:=store.SaveNodeConfig("node-a",customYAML);err!=nil{t.Fatal(err)}
	proxy:=&Proxy{Name:"managed-proxy",Mode:"rule",Type:"socks5",Server:"192.0.2.50",Port:1080,MachineCode:"node-a",SourceCIDR:"0.0.0.0/0",Enabled:true}
	if err:=store.CreateProxy(proxy);err!=nil{t.Fatal(err)}
	grantProxyToAgentForTest(t, store, "node-a", proxy.ID)
	app:=&App{store:store}
	for attempt:=1;attempt<=2;attempt++{
		if err:=app.syncAuthorizedNodeConfigs();err!=nil{t.Fatalf("review attempt %d: %v",attempt,err)}
		got,err:=store.GetNodeConfig("node-a");if err!=nil{t.Fatal(err)}
		if got==nil||got.YAML!=customYAML{t.Fatalf("approved YAML was overwritten on attempt %d: %+v",attempt,got)}
		reason,err:=store.AgentPolicyReview("node-a");if err!=nil{t.Fatal(err)}
		if reason==""{t.Fatalf("attempt %d did not mark changed policy for review",attempt)}
	}
	candidate,err:=app.BuildConfigForMachine("node-a");if err!=nil{t.Fatal(err)}
	if !strings.Contains(candidate,"managed-proxy"){t.Fatal("generated candidate should include newly authorized proxy")}
	if err:=store.SetAgentPolicyReview("node-a","");err!=nil{t.Fatal(err)}
	reason,err:=store.AgentPolicyReview("node-a");if err!=nil||reason!=""{t.Fatalf("explicit policy save should clear review marker: reason=%q err=%v",reason,err)}
}
func TestSyncAuthorizedNodeConfigsSkipsUnauthorizedNodeConfigs(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-authorization.db"))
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
	if authorized == nil || authorized.YAML != authorizedExisting {
		t.Fatalf("authorized node's approved YAML must remain unchanged: %+v", authorized)
	}
	reason, err := store.AgentPolicyReview("authorized")
	if err != nil || reason == "" {
		t.Fatalf("authorized node with changed candidate must require review: reason=%q err=%v", reason, err)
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
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-no-agents.db"))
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
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-atomic.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.SaveNodeConfig("node-a", "mode: old\n"); err != nil {
		t.Fatalf("seed node-a config: %v", err)
	}
	if _, err := store.db.Exec(`ALTER TABLE node_configs ADD CONSTRAINT test_reject_node_b CHECK (machine_code <> 'node-b' OR yaml_text NOT LIKE 'mode: new%')`); err != nil {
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
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-empty.db"))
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
			MachineCode: "", SourceCIDR: "192.168.1.250/32", Enabled: false,
		},
		{
			ID: 7, Name: "socks5-151.242.11.70:23049", Mode: "proxy",
			Type: "socks5", Server: "151.242.11.70", Port: 23049,
			MachineCode: "", SourceCIDR: "0.0.0.0/0", Enabled: true,
		},
		{
			ID: 8, Name: "socks5-2401:b60:e00e:7244:::23050", Mode: "proxy",
			Type: "socks5", Server: "2401:b60:e00e:7244::", Port: 23050,
			MachineCode: "", SourceCIDR: "0.0.0.0/0", Enabled: true,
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
			MachineCode: "", SourceCIDR: "192.168.1.250/32", Enabled: true,
		},
		{
			Name: "proxy-b", Mode: "proxy", Type: "socks5",
			Server: "192.0.2.11", Port: 1080,
			MachineCode: "", SourceCIDR: "192.168.1.250/32", Enabled: true,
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
			MachineCode: "", SourceCIDR: "not-a-cidr", Enabled: true,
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
		{name: "empty name", proxy: Proxy{Mode: "proxy", Type: "socks5", Server: "proxy.example", Port: 1080, MachineCode: "", Enabled: true}},
		{name: "unsupported type", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "vmess+ws", Server: "proxy.example", Port: 1080, MachineCode: "", Enabled: true}},
		{name: "empty server", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Port: 1080, MachineCode: "", Enabled: true}},
		{name: "server contains whitespace", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Server: "proxy example", Port: 1080, MachineCode: "", Enabled: true}},
		{name: "invalid port", proxy: Proxy{Name: "proxy-a", Mode: "proxy", Type: "socks5", Server: "proxy.example", Port: 65536, MachineCode: "", Enabled: true}},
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
		Server: " proxy.example ", Port: 1080, MachineCode: "", Enabled: true,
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
		"DOMAIN,controller.example.com,DIRECT",
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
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
		{name: "missing terminal", generated: []any{"DOMAIN,controller.example.com,DIRECT", "DOMAIN-SUFFIX,v2net.cc,DIRECT"}},
		{name: "multiple terminals", generated: []any{"MATCH,DIRECT", "MATCH,REJECT"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mergeManagedRuleValues([]any{"DOMAIN-SUFFIX,custom.example,DIRECT"}, tc.generated); err == nil {
				t.Fatal("generated rules must contain exactly one terminal MATCH")
			}
		})
	}

	merged, err := mergeManagedRuleValues([]any{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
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
  - DOMAIN,controller.example.com,DIRECT
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - MATCH,REJECT
`

	got, err := mergeManagedProxySections(custom, generated)
	if err != nil {
		t.Fatalf("合并全局配置失败: %v", err)
	}
	for _, want := range []string{"mode: rule", "mixed-port: 7890", "enable: true", "managed-proxy", "DOMAIN,controller.example.com,DIRECT", "DOMAIN-SUFFIX,v2net.cc,DIRECT", "DOMAIN-SUFFIX,custom.example,DIRECT", "MATCH,REJECT"} {
		if !strings.Contains(got, want) {
			t.Errorf("合并配置缺少 %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "stale-proxy") || strings.Contains(got, "MATCH,DIRECT") || strings.Contains(got, "GEOIP,CN,DIRECT") {
		t.Fatalf("严格规则模式必须移除旧终结 MATCH/DIRECT 和大陆自动直连:\n%s", got)
	}
	if strings.Index(got, "DOMAIN,controller.example.com,DIRECT") > strings.Index(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") ||
		strings.Index(got, "DOMAIN-SUFFIX,v2net.cc,DIRECT") > strings.Index(got, "DOMAIN-SUFFIX,custom.example,DIRECT") ||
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

func TestGetOrCreateMihomoSecretGeneratesAndReusesSecret(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "mihomo-secret-test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	app := &App{store: store}
	got, err := app.getOrCreateMihomoSecret("agent_mihomo_secret_node-a")
	if err != nil {
		t.Fatalf("getOrCreateMihomoSecret(): %v", err)
	}
	if len(got) != 64 {
		t.Fatalf("generated secret length = %d, want 64 hex characters", len(got))
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatalf("generated secret is not hexadecimal: %v", err)
	}
	again, err := app.getOrCreateMihomoSecret("agent_mihomo_secret_node-a")
	if err != nil || again != got {
		t.Fatalf("secret was not stable across reads: first=%q second=%q err=%v", got, again, err)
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

func TestControllerCatalogIncludesAllProxiesAndAgentConfigUsesExplicitProjection(t *testing.T) {
	proxies := []Proxy{
		{Name: "global-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.10", Port: 1080, MachineCode: "", Enabled: true},
		{Name: "bound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.11", Port: 1081, MachineCode: "node-a", Enabled: true},
		{Name: "unbound-proxy", Mode: "proxy", Type: "socks5", Server: "192.0.2.12", Port: 1082, Enabled: true},
	}
	nodeConfig, err := buildConfigFromProxies(proxies, "node-a", "test-secret")
	if err != nil {
		t.Fatalf("node config error = %v", err)
	}
	if !strings.Contains(nodeConfig, "bound-proxy") {
		t.Fatal("Agent config must include its explicitly authorized proxy")
	}
	if strings.Contains(nodeConfig, "global-proxy") || strings.Contains(nodeConfig, "unbound-proxy") {
		t.Fatal("Agent config must not infer grants from empty or legacy machine_code fields")
	}
	controllerConfig, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("controller catalog config error = %v", err)
	}
	for _, want := range []string{"global-proxy", "bound-proxy", "unbound-proxy"} {
		if !strings.Contains(controllerConfig, want) {
			t.Errorf("controller catalog missing %q", want)
		}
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

func TestMachineRoutingModeIsIndependentFromProxyCRUD(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "machine-routing.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	if err := store.SetMachineProxyMode("node-a", "split"); err != nil {
		t.Fatalf("SetMachineProxyMode node-a: %v", err)
	}
	proxy := &Proxy{Name: "new-proxy", Mode: "global", Type: "socks5", Server: "192.0.2.2", Port: 1080, MachineCode: "node-a", SourceCIDR: "0.0.0.0/0", Enabled: true}
	if err := store.CreateProxy(proxy); err != nil { t.Fatalf("CreateProxy: %v", err) }
	proxy.Name = "renamed-proxy"
	proxy.Server = "192.0.2.3"
	if err := store.UpdateProxy(proxy); err != nil { t.Fatalf("UpdateProxy: %v", err) }
	if err := store.DeleteProxy(proxy.ID); err != nil { t.Fatalf("DeleteProxy: %v", err) }
	mode, err := store.GetMachineProxyMode("node-a")
	if err != nil || mode != "split" { t.Fatalf("proxy CRUD changed machine mode to %q, err=%v; want split", mode, err) }
	if err := store.SetMachineProxyMode("node-b", "game"); err != nil { t.Fatalf("set node-b mode: %v", err) }
	modeA, _ := store.GetMachineProxyMode("node-a")
	modeB, _ := store.GetMachineProxyMode("node-b")
	if modeA != "split" || modeB != "game" { t.Fatalf("machine modes not isolated: node-a=%q node-b=%q", modeA, modeB) }
}

func TestStoreCreateProxyDefaultsToStrictRuleMode(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-default-mode.db"))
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
		Server: "192.0.2.10", Port: 1080, MachineCode: "", Enabled: true,
	}}
	generated, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	got, err := mihomodns.ApplyWithDNSSettings(generated, true, true, mihomodns.DefaultBootstrapResolvers(), mihomodns.DefaultNameserverResolvers())
	if err != nil { t.Fatalf("ApplyWithDNSSettings: %v", err) }
	for _, want := range []string{
		"listen: 127.0.0.1:5353",
		"fake-ip-range: 198.18.0.1/16",
		"fake-ip-range6: fdfe:dcba:9876::1/64",
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"DOMAIN-SUFFIX,dns.alidns.com,PROXY",
		"DOMAIN-SUFFIX,doh.pub,PROXY",
		"DOMAIN-SUFFIX,dns.cloudflare.com,PROXY",
		"DOMAIN-SUFFIX,cloudflare-dns.com,PROXY",
		"DOMAIN-SUFFIX,dns.google,PROXY",
		"DOMAIN-SUFFIX,dns.quad9.net,PROXY",
		"https://cloudflare-dns.com/dns-query",
		"https://dns.google/dns-query",
		"https://dns.quad9.net/dns-query",
		"https://dns.alidns.com/dns-query",
		"https://doh.pub/dns-query",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated config missing %q:\\n%s", want, got)
		}
	}
	if strings.Contains(got, "DOMAIN,bind.v2net.cc,DIRECT") {
		t.Fatalf("v2net.cc suffix DIRECT rule must not be duplicated by an exact controller rule:\\n%s", got)
	}
}

func TestBuildConfigWithoutProxyKeepsDNSBootstrapValid(t *testing.T) {
	generated, err := buildConfigFromProxies(nil, "", "test-secret")
	if err != nil {
		t.Fatalf("buildConfigFromProxies() error = %v", err)
	}
	got, err := mihomodns.ApplyWithDNSSettings(generated, false, true, mihomodns.DefaultBootstrapResolvers(), mihomodns.DefaultNameserverResolvers())
	if err != nil { t.Fatalf("ApplyWithDNSSettings without proxy: %v", err) }
	for _, want := range []string{"listen: 127.0.0.1:5353", "nameserver:", "rcode://refused", "tls://223.5.5.5", "tls://223.6.6.6", "DOMAIN-SUFFIX,v2net.cc,DIRECT"} {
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
		"default-nameserver: []",
		"proxy-server-nameserver: []",
		"dns-hijack:",
		"ipv6: true",
		"rcode://refused",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated TUN/DNS config missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "fallback:") || strings.Contains(got, "fallback-filter:") ||
		strings.Contains(got, "tls://223.5.5.5") || strings.Contains(got, "tls://223.6.6.6") ||
		strings.Contains(got, "dns.cloudflare.com/dns-query") || strings.Contains(got, "dns.google/dns-query") {
		t.Fatalf("generated DNS config must not advertise unsupported fallback resolvers:\n%s", got)
	}
}

func TestBuildConfigSerializesEquivalentProxiesWithoutYAMLMergeKeys(t *testing.T) {
	proxies := []Proxy{
		{Name: "node-443", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 443, MachineCode: "", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
		{Name: "node-8443", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 8443, MachineCode: "", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
		{Name: "node-2053", Mode: "proxy", Type: "vless", Server: "1.2.3.4", Port: 2053, MachineCode: "", Enabled: true,
			Extra: map[string]any{"uuid": "test-uuid", "network": "tcp", "tls": true, "servername": "example.com"}},
	}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("build config: %v", err)
	}
	if strings.Contains(got, "&s5m_shared_proxy") || strings.Contains(got, "<<:") {
		t.Fatalf("generated proxy config must not contain YAML merge keys:\\n%s", got)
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
		Enabled: true, MachineCode: "",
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

func TestMarshalProxiesWithoutAliasesPreservesDifferentProtocolOptions(t *testing.T) {
	proxies := []proxyOut{
		{Name: "vless-a", Type: "vless", Server: "1.2.3.4", Port: 443, Extra: map[string]any{"uuid": "uuid-a"}},
		{Name: "vless-b", Type: "vless", Server: "1.2.3.4", Port: 8443, Extra: map[string]any{"uuid": "uuid-b"}},
	}
	got, err := marshalProxiesWithoutAliases(proxies)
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

func TestSyncAuthorizedNodeConfigsDoesNotOverwriteSharedProxyCandidate(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "node-config-anchor-expansion.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err:=store.UpdateSettings(map[string]string{"agent_machine_node-a":"agent-token","agent_mihomo_secret_node-a":"node-secret","tun_enable":"true"});err!=nil{t.Fatal(err)}
	const existingYAML="mixed-port: 7899\nsecret: keep-this-secret\ntun:\n  enable: false\n"
	if err:=store.SaveNodeConfig("node-a",existingYAML);err!=nil{t.Fatal(err)}
	var sharedProxyIDs []int64
	for _,p:=range []Proxy{
		{Name:"same-vless-443",Mode:"proxy",Type:"vless",Server:"192.0.2.10",Port:443,MachineCode:"",Enabled:true,Extra:map[string]any{"uuid":"123e4567-e89b-12d3-a456-426614174000","network":"tcp","tls":true,"servername":"example.com"}},
		{Name:"same-vless-8443",Mode:"proxy",Type:"vless",Server:"192.0.2.10",Port:8443,MachineCode:"",Enabled:true,Extra:map[string]any{"uuid":"123e4567-e89b-12d3-a456-426614174000","network":"tcp","tls":true,"servername":"example.com"}},
	}{proxy:=p;if err:=store.CreateProxy(&proxy);err!=nil{t.Fatal(err)};sharedProxyIDs=append(sharedProxyIDs,proxy.ID)}
	for _, proxyID := range sharedProxyIDs { grantProxyToAgentForTest(t, store, "node-a", proxyID) }
	app:=&App{store:store}
	if err:=app.syncAuthorizedNodeConfigs();err!=nil{t.Fatal(err)}
	got,err:=store.GetNodeConfig("node-a");if err!=nil{t.Fatal(err)}
	if got==nil||got.YAML!=existingYAML{t.Fatalf("approved YAML must remain untouched: %+v",got)}
	reason,err:=store.AgentPolicyReview("node-a");if err!=nil||reason==""{t.Fatalf("changed shared-proxy policy should require review: %q %v",reason,err)}
	candidate,err:=app.BuildConfigForMachine("node-a");if err!=nil{t.Fatal(err)}
	candidate,err=normalizeAgentProxyConfig(candidate);if err!=nil{t.Fatal(err)}
	if strings.Contains(candidate,"&s5m_shared_proxy")||strings.Contains(candidate,"<<:"){t.Fatalf("candidate must remain compatible with strict Agent YAML validation:\n%s",candidate)}
	for _,want:=range []string{"same-vless-443","same-vless-8443","port: 443","port: 8443","uuid: 123e4567-e89b-12d3-a456-426614174000"}{if !strings.Contains(candidate,want){t.Errorf("candidate missing %q:\n%s",want,candidate)}}
}
func TestOpenStoreDoesNotCreateGlobalTUNSetting(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "tun-default.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if _, err := store.GetSetting("tun_enable"); err == nil {
		t.Fatal("TUN must not be initialized as a controller-wide setting")
	}
}

func TestBuildConfigForMachineIgnoresLegacyGlobalTUNSetting(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "tun-opt-in.db"))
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

func TestBuildConfigGeneratesSelectableProxyGroup(t *testing.T) {
	proxies := []Proxy{
		{Name: "Mihomo-IPv6-24587", Type: "vmess", Server: "192.0.2.10", Port: 24587, MachineCode: "", Enabled: true},
		{Name: "Mihomo-IPv6-24588", Type: "vmess", Server: "192.0.2.10", Port: 24588, MachineCode: "", Enabled: true},
		{Name: "disabled-node", Type: "vmess", Server: "192.0.2.10", Port: 24589, MachineCode: "", Enabled: false},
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
				MachineCode: "", Enabled: true,
			}}, "", "test-secret")
			if err == nil || !strings.Contains(err.Error(), "内置策略或托管分组名称冲突") {
				t.Fatalf("reserved proxy name %q should be rejected, got %v", name, err)
			}
		})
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
		MachineCode: "", Enabled: true,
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
			Port: 1080, MachineCode: "", Enabled: false,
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
	store,err:=openTestStore(t, filepath.Join(t.TempDir(),"node-tun-dns-isolation.db"));if err!=nil{t.Fatal(err)}
	defer store.db.Close()
	if err:=store.UpdateSettings(map[string]string{"agent_machine_node-a":"token-a","agent_machine_node-b":"token-b","agent_mihomo_secret_node-a":"secret-a","agent_mihomo_secret_node-b":"secret-b"});err!=nil{t.Fatal(err)}
	configs:=map[string]string{
		"node-a":"secret: secret-a\ntun:\n  enable: false\ndns:\n  enable: true\n",
		"node-b":"secret: secret-b\ntun:\n  enable: true\ndns:\n  enable: false\n",
	}
	for code,yamlText:=range configs{if err:=store.SaveNodeConfig(code,yamlText);err!=nil{t.Fatal(err)}}
	app:=&App{store:store}
	if err:=app.syncAuthorizedNodeConfigs();err!=nil{t.Fatal(err)}
	for code,want:=range map[string]struct{tun,dns bool}{"node-a":{false,true},"node-b":{true,false}}{
		saved,err:=store.GetNodeConfig(code);if err!=nil||saved==nil{t.Fatalf("GetNodeConfig(%s): %+v %v",code,saved,err)}
		if saved.YAML!=configs[code]{t.Errorf("%s approved YAML was overwritten",code)}
		var root map[string]any;if err:=yaml.Unmarshal([]byte(saved.YAML),&root);err!=nil{t.Fatal(err)}
		tun:=root["tun"].(map[string]any);dns:=root["dns"].(map[string]any)
		if tun["enable"]!=want.tun||dns["enable"]!=want.dns{t.Errorf("%s TUN/DNS settings changed: %#v %#v",code,tun,dns)}
	}
}


func TestSyncAuthorizedNodeConfigsDoesNotCreateUnapprovedInitialPolicy(t *testing.T) {
	store,err:=openTestStore(t, filepath.Join(t.TempDir(),"node-config-initial-review.db"));if err!=nil{t.Fatal(err)}
	defer store.db.Close()
	if err:=store.UpdateSettings(map[string]string{"agent_machine_new-agent":"token","agent_mihomo_secret_new-agent":"secret"});err!=nil{t.Fatal(err)}
	app:=&App{store:store}
	if err:=app.syncAuthorizedNodeConfigs();err!=nil{t.Fatal(err)}
	cfg,err:=store.GetNodeConfig("new-agent");if err!=nil{t.Fatal(err)}
	if cfg!=nil{t.Fatalf("first managed policy must not be auto-created or approved: %+v",cfg)}
	reason,err:=store.AgentPolicyReview("new-agent")
	if err!=nil||reason==""{t.Fatalf("new Agent must require explicit initial policy review: %q %v",reason,err)}
}


func TestBuildNodeConfigCandidateReappliesManagedDNSAfterNodeYAMLMerge(t *testing.T) {
	t.Run("authorized proxy routes managed upstreams through PROXY", func(t *testing.T) {
		store, err := openTestStore(t, filepath.Join(t.TempDir(), "candidate-dns-proxy.db"))
		if err != nil { t.Fatalf("OpenStore: %v", err) }
		defer store.db.Close()
		if err := store.UpdateSettings(map[string]string{
			"agent_machine_node-dns": "agent-token",
			"agent_mihomo_secret_node-dns": "node-secret",
			"bootstrap_dns": "tls://1.1.1.1\ntls://9.9.9.9",
			"mihomo_dns_nameservers": "https://master-dns.example/dns-query\ntls://master-dot.example:853",
		}); err != nil { t.Fatalf("UpdateSettings: %v", err) }
		custom := `mode: rule
secret: keep-node-secret
tun:
  enable: true
dns:
  enable: false
  nameserver: [rcode://refused]
  nameserver-policy:
    geosite:cn:
      - https://cn-resolver.example/dns-query
proxies: []
proxy-groups:
  - name: CUSTOM-MANUAL
    type: select
    proxies: [DIRECT]
rules:
  - MATCH,REJECT
`
		if err := store.SaveNodeConfig("node-dns", custom); err != nil { t.Fatalf("SaveNodeConfig: %v", err) }
		proxy := &Proxy{Name:"authorized-dns-proxy", Mode:"rule", Type:"socks5", Server:"192.0.2.60", Port:1080, MachineCode:"node-dns", Enabled:true}
		if err := store.CreateProxy(proxy); err != nil { t.Fatalf("CreateProxy: %v", err) }
		grantProxyToAgentForTest(t, store, "node-dns", proxy.ID)

		candidate, existing, err := (&App{store:store}).buildNodeConfigCandidateContext(context.Background(), "node-dns")
		if err != nil { t.Fatalf("buildNodeConfigCandidateContext: %v", err) }
		if existing == nil || existing.YAML != custom { t.Fatalf("candidate build changed approved draft: %+v", existing) }
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(candidate), &doc); err != nil { t.Fatalf("decode candidate: %v", err) }
		dns := doc["dns"].(map[string]any)
		if dns["enable"] != true { t.Fatalf("managed candidate disabled Mihomo DNS: %#v", dns["enable"]) }
		for _, key := range []string{"nameserver", "nameserver-policy"} {
			encoded, err := yaml.Marshal(dns[key])
			if err != nil { t.Fatal(err) }
			if strings.Contains(string(encoded), "resolver.example") && !strings.Contains(string(encoded), "#PROXY") {
				t.Fatalf("%s retained an un-routed resolver after node YAML merge: %s", key, encoded)
			}
		}
		servers := dns["nameserver"].([]any)
		if len(servers) != 2 || servers[0] != "https://master-dns.example/dns-query#PROXY" || servers[1] != "tls://master-dot.example:853#PROXY" {
			t.Fatalf("Master-managed ordinary DNS upstreams not applied after saved YAML merge: %#v", servers)
		}
		policy := dns["nameserver-policy"].(map[string]any)
		cn := policy["geosite:cn"].([]any)
		if len(cn) != 1 || cn[0] != "https://cn-resolver.example/dns-query#PROXY" {
			t.Fatalf("managed CN DNS policy not routed through PROXY: %#v", cn)
		}
		for _, key := range []string{"default-nameserver", "proxy-server-nameserver"} {
			got := dns[key].([]any)
			if len(got) != 2 || got[0] != "tls://1.1.1.1" || got[1] != "tls://9.9.9.9" {
				t.Fatalf("%s did not use Master bootstrap pool: %#v", key, got)
			}
		}
	})

	t.Run("no authorized proxy removes resolver policies and fails closed", func(t *testing.T) {
		store, err := openTestStore(t, filepath.Join(t.TempDir(), "candidate-dns-no-proxy.db"))
		if err != nil { t.Fatalf("OpenStore: %v", err) }
		defer store.db.Close()
		if err := store.UpdateSettings(map[string]string{
			"agent_machine_node-no-proxy": "agent-token",
			"agent_mihomo_secret_node-no-proxy": "node-secret",
		}); err != nil { t.Fatalf("UpdateSettings: %v", err) }
		custom := `mode: rule
secret: keep-node-secret
tun:
  enable: true
dns:
  enable: true
  nameserver: [https://resolver.example/dns-query]
  nameserver-policy:
    geosite:cn: [https://cn-resolver.example/dns-query]
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
		if err := store.SaveNodeConfig("node-no-proxy", custom); err != nil { t.Fatalf("SaveNodeConfig: %v", err) }
		candidate, _, err := (&App{store:store}).buildNodeConfigCandidateContext(context.Background(), "node-no-proxy")
		if err != nil { t.Fatalf("buildNodeConfigCandidateContext: %v", err) }
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(candidate), &doc); err != nil { t.Fatalf("decode candidate: %v", err) }
		dns := doc["dns"].(map[string]any)
		servers := dns["nameserver"].([]any)
		if len(servers) != 1 || servers[0] != "rcode://refused" {
			t.Fatalf("no-proxy candidate nameserver must fail closed: %#v", servers)
		}
		if _, ok := dns["nameserver-policy"]; ok {
			t.Fatalf("no-proxy candidate retained unusable DNS policies: %#v", dns["nameserver-policy"])
		}
		if strings.Contains(candidate, "resolver.example") || strings.Contains(candidate, "cn-resolver.example") {
			t.Fatalf("no-proxy candidate retained public resolver configuration:\n%s", candidate)
		}
	})
}


func TestGeneratedConfigUsesDefaultProxyDoHResolvers(t *testing.T) {
	proxy := Proxy{
		Name: "default-dns-proxy", Mode: "proxy", Type: "socks5",
		Server: "192.0.2.10", Port: 1080, MachineCode: "node-dns-default",
		Enabled: true, Extra: map[string]any{},
	}
	generated, err := buildConfigFromProxiesWithMode(
		[]Proxy{proxy}, "node-dns-default", "test-secret", "rule", "",
	)
	if err != nil {
		t.Fatalf("buildConfigFromProxiesWithMode: %v", err)
	}
	var before map[string]any
	if err := yaml.Unmarshal([]byte(generated), &before); err != nil {
		t.Fatalf("decode generated YAML: %v", err)
	}
	dns, ok := before["dns"].(map[string]any)
	if !ok {
		t.Fatalf("generated DNS section missing: %#v", before["dns"])
	}
	if got, ok := dns["nameserver"].([]any); !ok || !reflect.DeepEqual(got, []any{"rcode://refused"}) {
		t.Fatalf("raw generator must remain fail-closed until Master DNS settings are applied: %#v", dns["nameserver"])
	}

	applied, err := mihomodns.ApplyWithDNSSettings(generated, true, true, mihomodns.DefaultBootstrapResolvers(), mihomodns.DefaultNameserverResolvers())
	if err != nil {
		t.Fatalf("mihomodns.Apply: %v", err)
	}
	var after map[string]any
	if err := yaml.Unmarshal([]byte(applied), &after); err != nil {
		t.Fatalf("decode managed YAML: %v", err)
	}
	managedDNS := after["dns"].(map[string]any)
	wantRouted := []any{
		"https://cloudflare-dns.com/dns-query#PROXY",
		"https://dns.google/dns-query#PROXY",
		"https://dns.quad9.net/dns-query#PROXY",
	}
	if got, ok := managedDNS["nameserver"].([]any); !ok || !reflect.DeepEqual(got, wantRouted) {
		t.Fatalf("managed default nameserver pool = %#v, want %#v", managedDNS["nameserver"], wantRouted)
	}
	rules, ok := after["rules"].([]any)
	if !ok {
		t.Fatalf("managed routing rules missing: %#v", after["rules"])
	}
	for _, domain := range []string{"cloudflare-dns.com", "dns.google", "dns.quad9.net"} {
		wantRule := "DOMAIN-SUFFIX," + domain + ",PROXY"
		found := false
		for _, rule := range rules {
			if rule == wantRule {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("DoH endpoint hostname %q is not explicitly routed through PROXY: %#v", domain, rules)
		}
	}
}


func TestBuildConfigWholePoolDoesNotEmitReservedHostDirectExceptions(t *testing.T) {
	proxies := []Proxy{{
		Name: "pool-proxy", Mode: "proxy", Type: "socks5",
		Server: "192.0.2.10", Port: 1080,
		SourceCIDR: "192.168.0.0/23", Enabled: true,
	}}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("build whole-pool config: %v", err)
	}
	if !strings.Contains(got, "SRC-IP-CIDR,192.168.0.0/23,pool-proxy") {
		t.Fatalf("whole-pool proxy rule missing:\\n%s", got)
	}
	for _, reserved := range []string{"192.168.0.1", "192.168.0.255", "192.168.1.1", "192.168.1.255"} {
		if strings.Contains(got, "SRC-IP-CIDR,"+reserved+"/32,DIRECT") {
			t.Fatalf("whole-pool mode must not emit a DIRECT exception for reserved address %s:\\n%s", reserved, got)
		}
	}
}

func TestBuildConfigSingleIPDoesNotAddWholePoolReservedExceptions(t *testing.T) {
	proxies := []Proxy{{
		Name: "single-proxy", Mode: "proxy", Type: "socks5",
		Server: "192.0.2.11", Port: 1080,
		SourceCIDR: "192.168.0.2/32", Enabled: true,
	}}
	got, err := buildConfigFromProxies(proxies, "", "test-secret")
	if err != nil {
		t.Fatalf("build single-IP config: %v", err)
	}
	if strings.Contains(got, "SRC-IP-CIDR,192.168.0.1/32,DIRECT") ||
		strings.Contains(got, "SRC-IP-CIDR,192.168.0.255/32,DIRECT") {
		t.Fatalf("single-IP allocation must not emit whole-pool exceptions:\\n%s", got)
	}
}


func TestMihomoTemplateCandidateUsesManagedDeviceAndDNSLayers(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "template-candidate-managed-layers.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	const code = "node-template-candidate"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + code: "dedicated-agent-token",
		"agent_mihomo_secret_" + code: "device-only-secret",
	}); err != nil { t.Fatalf("UpdateSettings: %v", err) }

	template := `secret: template-must-not-own-secret
mode: global
tun:
  enable: true
dns:
  enable: false
  nameserver: [https://template-resolver.example/dns-query]
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
	candidate, err := (&App{store: store}).buildMihomoTemplateCandidateContext(context.Background(), code, template)
	if err != nil { t.Fatalf("buildMihomoTemplateCandidateContext: %v", err) }
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(candidate), &doc); err != nil { t.Fatalf("decode candidate: %v", err) }
	if got := doc["secret"]; got != "device-only-secret" {
		t.Fatalf("candidate secret = %#v, want per-device secret", got)
	}
	if got := doc["mode"]; got != "rule" {
		t.Fatalf("candidate mode = %#v, want Master-managed rule mode", got)
	}
	tun, ok := doc["tun"].(map[string]any)
	if !ok || tun["enable"] != true {
		t.Fatalf("template platform tun block was not preserved: %#v", doc["tun"])
	}
	dns, ok := doc["dns"].(map[string]any)
	if !ok || dns["enable"] != true {
		t.Fatalf("Master DNS policy did not override template DNS toggle: %#v", doc["dns"])
	}
	servers, ok := dns["nameserver"].([]any)
	if !ok || len(servers) != 1 || servers[0] != "rcode://refused" {
		t.Fatalf("candidate without authorized proxies must fail closed: %#v", dns["nameserver"])
	}
	if strings.Contains(candidate, "template-resolver.example") {
		t.Fatalf("template resolver bypassed Master DNS policy:\n%s", candidate)
	}
}


func TestMihomoTemplateCandidateRequiresFreshCompatibleRuntimePlatform(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "template-runtime-platform.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	const code = "node-template-runtime"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + code: "dedicated-agent-token",
		"agent_mihomo_secret_" + code: "device-only-secret",
	}); err != nil { t.Fatalf("UpdateSettings: %v", err) }

	template := `mode: rule
ipv6: true
tun:
  enable: true
  auto-route: true
  stack: system
dns:
  enable: true
  ipv6: true
  fake-ip-range6: fdfe:dcba:9876::1/64
proxies: []
proxy-groups: []
rules:
  - MATCH,REJECT
`
	for _, tc := range []struct {
		name, platform, scope string
		tunSupported bool
		age time.Duration
		wantTUN bool
		wantErr bool
	}{
		{name: "linux compatible", platform: "linux_container", scope: "linux_container", tunSupported: true, wantTUN: true},
		{name: "routeros compatible", platform: "routeros_container", scope: "routeros_container", tunSupported: true, wantTUN: true},
		{name: "platform mismatch", platform: "routeros_container", scope: "linux_container", tunSupported: false, wantErr: true},
		{name: "unknown platform", platform: "unknown", scope: "any", tunSupported: false, wantErr: true},
		{name: "stale capability", platform: "linux_container", scope: "any", tunSupported: true, age: 2 * time.Minute, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtimeStatus := map[string]any{
				"runtime_platform": tc.platform,
				"tun_supported": tc.tunSupported,
				"received_at": time.Now().Add(-tc.age).Unix(),
			}
			if tc.platform == "routeros_container" && tc.tunSupported {
				runtimeStatus["capability_schema_version"] = 2
				runtimeStatus["tun_backend"] = "gvisor"
				runtimeStatus["tun_runtime_state"] = "active"
				runtimeStatus["ipv6_supported"] = true
				runtimeStatus["ipv6_tun_address_present"] = true
			}
			status, err := json.Marshal(runtimeStatus)
			if err != nil { t.Fatalf("marshal runtime status: %v", err) }
			candidate, err := (&App{store: store}).buildMihomoTemplateCandidateForRuntimeContext(
				context.Background(), code, template, tc.scope, string(status),
			)
			if tc.wantErr {
				if err == nil { t.Fatalf("expected platform rejection, candidate=%s", candidate) }
				return
			}
			if err != nil { t.Fatalf("build runtime-compatible candidate: %v", err) }
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(candidate), &doc); err != nil { t.Fatalf("decode candidate: %v", err) }
			tun, ok := doc["tun"].(map[string]any)
			if !ok || tun["enable"] != tc.wantTUN {
				t.Fatalf("candidate TUN = %#v, want enable=%v", doc["tun"], tc.wantTUN)
			}
			if tc.platform == "routeros_container" {
				if tun["stack"] != "gvisor" || tun["auto-route"] != false || tun["auto-redirect"] != false || tun["auto-detect-interface"] != false || tun["strict-route"] != false {
					t.Fatalf("RouterOS candidate does not use the managed gVisor TUN policy: %#v", tun)
				}
				if doc["ipv6"] != true || doc["dns"].(map[string]any)["ipv6"] != true {
					t.Fatalf("RouterOS candidate did not preserve the verified Dual IPv6 policy: %#v", doc)
				}
				addresses, ok := tun["inet6-address"].([]any)
				if !ok || len(addresses) != 1 || addresses[0] != "fdfe:dcba:9876:1::1/126" {
					t.Fatalf("RouterOS candidate is missing managed IPv6 TUN address: %#v", tun["inet6-address"])
				}
			}
		})
	}
}
