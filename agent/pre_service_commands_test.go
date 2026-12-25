package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPreServiceCommandsAreHandledWithoutEnteringAgentLoop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)

	handled, err := runPreServiceStartupCommand([]string{"--recover-config-transaction-before-services"})
	if !handled || err != nil {
		t.Fatalf("recovery command = handled %v, err %v", handled, err)
	}
	lifecycle, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatalf("pre-service recovery did not initialize lifecycle state: %v", err)
	}
	if lifecycle.Mode != agentRuntimeBootstrapDirect {
		t.Fatalf("fresh unbound volume lifecycle mode = %q, want bootstrap_direct", lifecycle.Mode)
	}

	config := []byte("secret: test-secret\ntun:\n  enable: true\ndns:\n  enable: true\n  listen: 127.0.0.1:5353\n  nameserver-policy:\n    geosite:cn:\n      - https://dns.alidns.com/dns-query\n      - https://doh.pub/dns-query\n  fallback:\n    - https://legacy-fallback.example/dns-query\n  fallback-filter:\n    geoip: true\nrules:\n  - MATCH,REJECT\n")
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), config, 0600); err != nil {
		t.Fatal(err)
	}
	agentConfig := []byte(`{"central_url":"https://control.example.net","token":"test-token"}`)
	if err := os.WriteFile(filepath.Join(home, "agent.json"), agentConfig, 0600); err != nil {
		t.Fatal(err)
	}

	handled, err = runPreServiceStartupCommand([]string{"--ensure-v2net-dns-bootstrap-before-services"})
	if !handled || err != nil {
		t.Fatalf("DNS bootstrap command = handled %v, err %v", handled, err)
	}
	got, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(got, &cfg); err != nil {
		t.Fatal(err)
	}
	rules, ok := cfg["rules"].([]interface{})
	if !ok {
		t.Fatalf("repaired config rules are not an array: %#v", cfg["rules"])
	}
	rulePositions := map[string]int{}
	for i, raw := range rules {
		if rule, ok := raw.(string); ok {
			rulePositions[rule] = i
		}
	}
	exactControllerRule := "DOMAIN,control.example.net,DIRECT"
	v2netSuffixRule := "DOMAIN-SUFFIX,v2net.cc,DIRECT"
	for _, required := range []string{exactControllerRule, v2netSuffixRule} {
		if _, exists := rulePositions[required]; !exists {
			t.Fatalf("required startup routing rule %q missing from repaired config:\\n%s", required, got)
		}
	}
	if rulePositions[exactControllerRule] >= rulePositions[v2netSuffixRule] {
		t.Fatalf("exact controller rule must precede the broad v2net.cc DIRECT rule:\\n%s", got)
	}
	if rulePositions[v2netSuffixRule] >= rulePositions["MATCH,REJECT"] {
		t.Fatalf("broad v2net.cc DIRECT rule must precede MATCH:\\n%s", got)
	}
	dns := cfg["dns"].(map[string]interface{})
	for _, key := range []string{"fallback", "fallback-filter"} {
		if _, exists := dns[key]; exists {
			t.Fatalf("legacy persistent config retained unsupported dns.%s: %#v", key, dns[key])
		}
	}
	if strings.Contains(string(got), "legacy-fallback.example") {
		t.Fatalf("legacy fallback resolver remained in repaired config:\n%s", got)
	}
	policy := dns["nameserver-policy"].(map[string]interface{})
	if _, ok := policy["control.example.net"]; ok {
		t.Fatalf("controller hostname must not have a dedicated DNS policy: %#v", policy)
	}
	if _, ok := policy["geosite:cn"]; !ok {
		t.Fatalf("ordinary China DNS policy was not preserved: %#v", policy)
	}

	// The repair is idempotent and does not rewrite an already-correct config.
	before := append([]byte(nil), got...)
	handled, err = runPreServiceStartupCommand([]string{"--ensure-v2net-dns-bootstrap-before-services"})
	if !handled || err != nil {
		t.Fatalf("idempotent DNS bootstrap command = handled %v, err %v", handled, err)
	}
	after, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("second bootstrap pass unexpectedly rewrote the config")
	}

	if handled, err := runPreServiceStartupCommand([]string{"--unknown-command"}); handled || err != nil {
		t.Fatalf("unknown command = handled %v, err %v; want unhandled", handled, err)
	}
}

func TestPreServiceDNSBootstrapRejectsSymlinkedConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	target := filepath.Join(home, "outside.yaml")
	if err := os.WriteFile(target, []byte("secret: test-secret\ntun: {}\ndns: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, "config.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := ensureV2NetDNSBootstrapOnDisk(); err == nil {
		t.Fatal("symlinked Mihomo config unexpectedly accepted")
	}
}


func TestPreServiceRecoveryLocksBoundVolumeWhenLifecycleStateIsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	agentConfig := []byte(`{"central_url":"https://control.example.net","token":"test-token"}`)
	if err := os.WriteFile(filepath.Join(home, "agent.json"), agentConfig, 0600); err != nil {
		t.Fatal(err)
	}

	handled, err := runPreServiceStartupCommand([]string{"--recover-config-transaction-before-services"})
	if !handled || err != nil {
		t.Fatalf("recovery command = handled %v, err %v", handled, err)
	}
	lifecycle, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatalf("bound volume lifecycle state was not initialized: %v", err)
	}
	if lifecycle.Mode != agentRuntimeLocked || !lifecycle.EverManaged || !lifecycle.PolicyActivated {
		t.Fatalf("missing lifecycle on a bound volume must fail closed as Locked: %+v", lifecycle)
	}
	if err := validateAgentDataPlaneStart(); err == nil {
		t.Fatal("data plane unexpectedly accepted a bound volume with missing lifecycle history")
	}
}
