package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteSmartDNSPerClientConfigForIPv6RoutedLab exports production generator
// output for the isolated dual-stack routed ingress acceptance harness.
func TestWriteSmartDNSPerClientConfigForIPv6RoutedLab(t *testing.T) {
	output := os.Getenv("S5M_SMARTDNS_IPV6_FIXTURE_OUTPUT")
	if output == "" {
		t.Skip("set S5M_SMARTDNS_IPV6_FIXTURE_OUTPUT to export the production-generated IPv6 config")
	}
	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "192.168.60.10/32", ProxyName: "node-v4-egress", ListenerName: "s5m-smartdns-16000", ListenerAddress: "127.0.0.1", ListenerPort: 16000},
		{ClientCIDR: "fd31:50::10/128", ProxyName: "node-v6-egress", ListenerName: "s5m-smartdns-16002", ListenerAddress: "127.0.0.1", ListenerPort: 16002},
	}
	config, err := buildSmartDNSPerClientConfigWithIngress(mappings, "172.31.10.10", "fd31:31:10::10")
	if err != nil {
		t.Fatalf("generate dual-stack production SmartDNS config: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		t.Fatalf("create output directory: %v", err)
	}
	if err := os.WriteFile(output, []byte(config), 0o644); err != nil {
		t.Fatalf("write generated dual-stack config: %v", err)
	}
}
