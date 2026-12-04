package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteSmartDNSPerClientConfigForRoutedLab exports the exact production
// generator output for the routed integration lab. It is opt-in so ordinary
// unit-test runs never write files into the developer's workspace.
func TestWriteSmartDNSPerClientConfigForRoutedLab(t *testing.T) {
	output := os.Getenv("S5M_SMARTDNS_FIXTURE_OUTPUT")
	if output == "" {
		t.Skip("set S5M_SMARTDNS_FIXTURE_OUTPUT to export the production-generated config")
	}

	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "192.168.50.10/32", ProxyName: "node-a-egress", ListenerName: "s5m-smartdns-16000", ListenerAddress: "127.0.0.1", ListenerPort: 16000},
		{ClientCIDR: "192.168.50.20/32", ProxyName: "node-b-egress", ListenerName: "s5m-smartdns-16001", ListenerAddress: "127.0.0.1", ListenerPort: 16001},
		{ClientCIDR: "fd31:50::10/128", ProxyName: "node-v6-egress", ListenerName: "s5m-smartdns-16002", ListenerAddress: "127.0.0.1", ListenerPort: 16002},
	}
	config, err := buildSmartDNSPerClientConfigWithIngress(mappings, "172.31.0.10", "fd31:31:1::10")
	if err != nil {
		t.Fatalf("generate production SmartDNS config: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		t.Fatalf("create output directory: %v", err)
	}
	if err := os.WriteFile(output, []byte(config), 0o644); err != nil {
		t.Fatalf("write generated SmartDNS config: %v", err)
	}
}
