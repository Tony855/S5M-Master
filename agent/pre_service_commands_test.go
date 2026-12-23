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

	config := []byte("secret: test-secret\ntun:\n  enable: true\ndns:\n  enable: true\n  listen: 127.0.0.1:5353\nrules:\n  - MATCH,REJECT\n")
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
	if !strings.Contains(string(got), "DOMAIN,control.example.net,DIRECT") {
		t.Fatalf("controller direct rule missing from repaired config:\n%s", got)
	}
	dns := cfg["dns"].(map[string]interface{})
	policy := dns["nameserver-policy"].(map[string]interface{})
	if _, ok := policy["control.example.net"]; !ok {
		t.Fatalf("controller DNS bootstrap policy missing: %#v", policy)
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
