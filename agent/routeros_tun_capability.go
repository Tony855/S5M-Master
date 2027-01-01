package main

import (
	"os"
	"os/exec"
	"strings"
)

// routerOSTUNCapabilityProbe reports the live managed gVisor TUN interface.
// It intentionally does not allocate a second kernel TUN device: doing so is
// not equivalent to Mihomo's active dataplane and can produce transient,
// contradictory heartbeat snapshots.
var routerOSTUNCapabilityProbe = func() bool {
	return routerOSManagedTUNRuntimeProbe()
}

// routerOSManagedTUNRuntimeProbe verifies the interface and address that
// RouterOS F actually routes into. A configured YAML stanza or /dev/net/tun
// node alone is not sufficient evidence that the data plane is ready.
var routerOSManagedTUNRuntimeProbe = func() bool {
	linkOutput, err := exec.Command("ip", "-o", "link", "show", "dev", "mihomo-tun").Output()
	if err != nil || !routerOSManagedTUNLinkUp(string(linkOutput)) {
		return false
	}
	addressOutput, err := exec.Command("ip", "-o", "-4", "addr", "show", "dev", "mihomo-tun").Output()
	if err != nil {
		return false
	}
	return routerOSManagedTUNAddressReady(string(addressOutput))
}

func routerOSManagedTUNLinkUp(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		start := strings.Index(line, "<")
		end := strings.Index(line, ">")
		if start < 0 || end <= start { continue }
		for _, flag := range strings.Split(line[start+1:end], ",") {
			if flag == "UP" { return true }
		}
	}
	return false
}

func routerOSManagedTUNAddressReady(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "inet" && fields[i+1] == "198.18.0.1/30" {
				return true
			}
		}
	}
	return false
}

// routerOSManagedTUNIPv6AddressPresent verifies the fixed IPv6 address on
// Mihomo's managed gVisor TUN. It is only one input to the full readiness probe.
func routerOSManagedTUNIPv6AddressPresent() bool {
	output, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "mihomo-tun").Output()
	if err != nil { return false }
	return strings.Contains(string(output), "fdfe:dcba:9876:1::1/126")
}

func routerOSManagedIPv6VETHAddressReady(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "inet6" && strings.HasPrefix(fields[i+1], "fd") && strings.HasSuffix(fields[i+1], "/64") { return true }
		}
	}
	return false
}

func routerOSIPv6PolicyRouteReady(output string) bool {
	defaults := 0
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "default" { continue }
		defaults++
		if !strings.Contains(line, "default dev mihomo-tun") || strings.Contains(line, "unreachable") { return false }
	}
	return defaults == 1
}

var routerOSManagedIPv6DataplaneProbe = func() bool {
	if !routerOSManagedTUNIPv6AddressPresent() { return false }
	lanOutput, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "veth-s5m-lan").Output()
	if err != nil || !strings.Contains(string(lanOutput), "fd16:16:16::254/64") { return false }
	ruleOutput, err := exec.Command("ip", "-6", "rule", "show").Output()
	if err != nil || !strings.Contains(string(ruleOutput), "iif veth-s5m-lan lookup 2022") || !strings.Contains(string(ruleOutput), "iif veth-s5m-lan unreachable") { return false }
	routeOutput, err := exec.Command("ip", "-6", "route", "show", "table", "2022").Output()
	if err != nil || !strings.Contains(string(routeOutput), "default dev mihomo-tun") { return false }
	forwarding, err := os.ReadFile("/proc/sys/net/ipv6/conf/all/forwarding")
	if err != nil || strings.TrimSpace(string(forwarding)) != "1" { return false }
	return true
}
