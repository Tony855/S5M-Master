package app

import (
	"strings"
	"testing"
)

func TestBuildSmartDNSPerClientConfigWithDualStackIngress(t *testing.T) {
	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "192.168.60.10/32", ProxyName: "node-v4", ListenerName: "s5m-smartdns-16010", ListenerAddress: "127.0.0.1", ListenerPort: 16010},
		{ClientCIDR: "2001:4860:ffff:1::10/128", ProxyName: "node-v6", ListenerName: "s5m-smartdns-16011", ListenerAddress: "127.0.0.1", ListenerPort: 16011},
	}
	config, err := buildSmartDNSPerClientConfigWithIngress(mappings, "172.31.0.10", "2001:4860:ffff::10")
	if err != nil { t.Fatalf("build dual-stack SmartDNS config: %v", err) }
	for _, want := range []string{
		"bind 172.31.0.10:6055",
		"bind-tcp 172.31.0.10:6055",
		"bind [2001:4860:ffff::10]:6055",
		"bind-tcp [2001:4860:ffff::10]:6055",
		"group-match -client-ip 192.168.60.10/32",
		"group-match -client-ip 2001:4860:ffff:1::10/128",
		"proxy-server socks5://127.0.0.1:16010 -name s5m-smartdns-16010",
		"proxy-server socks5://127.0.0.1:16011 -name s5m-smartdns-16011",
	} {
		if !strings.Contains(config, want) { t.Errorf("dual-stack config missing %q:\n%s", want, config) }
	}
}

func TestBuildSmartDNSPerClientConfigWithDualStackIngressRequiresIPv6Address(t *testing.T) {
	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "2001:4860:ffff:1::10/128", ProxyName: "node-v6", ListenerName: "s5m-smartdns-16011", ListenerAddress: "127.0.0.1", ListenerPort: 16011},
	}
	if _, err := buildSmartDNSPerClientConfigWithIngress(mappings, "", ""); err == nil {
		t.Fatal("IPv6 client mapping without an attested IPv6 ingress address must fail closed")
	}
}

func TestBuildSmartDNSPerClientConfigWithDualStackIngressRejectsIPv4AsIPv6(t *testing.T) {
	mappings := []SmartDNSClientRuntimeMapping{
		{ClientCIDR: "2001:4860:ffff:1::10/128", ProxyName: "node-v6", ListenerName: "s5m-smartdns-16011", ListenerAddress: "127.0.0.1", ListenerPort: 16011},
	}
	if _, err := buildSmartDNSPerClientConfigWithIngress(mappings, "", "172.31.0.10"); err == nil {
		t.Fatal("IPv4 address must not be accepted as IPv6 ingress")
	}
}
