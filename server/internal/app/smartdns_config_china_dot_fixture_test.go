package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteSmartDNSChinaDotConfigForLab exports the exact production-generated
// SmartDNS configuration, including the shared six-endpoint china-dot group.
func TestWriteSmartDNSChinaDotConfigForLab(t *testing.T) {
	output := os.Getenv("S5M_SMARTDNS_CHINA_DOT_OUTPUT")
	if output == "" {
		t.Skip("set S5M_SMARTDNS_CHINA_DOT_OUTPUT to export the production-generated config")
	}
	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "192.0.2.10/32", ProxyName: "lab-node-a", ListenerName: "s5m-smartdns-16000", ListenerAddress: "127.0.0.1", ListenerPort: 16000},
	}
	config, err := buildSmartDNSPerClientConfig(mappings)
	if err != nil {
		t.Fatalf("generate production SmartDNS config: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		t.Fatalf("create output directory: %v", err)
	}
	if err := os.WriteFile(output, []byte(config), 0o644); err != nil {
		t.Fatalf("write generated config: %v", err)
	}
}
