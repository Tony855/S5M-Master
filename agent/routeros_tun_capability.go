package main

import (
	"fmt"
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

// routerOSManagedTUNIPv6AddressPresent is diagnostic only. A global IPv6
// address on the TUN does not prove that RouterOS IPv6 PBR, forwarding,
// filtering, NAT and return-path enforcement are implemented.
func routerOSManagedTUNIPv6AddressPresent() bool {
	output, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "mihomo-tun", "scope", "global").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(output), " inet6 ")
}

func validateRouterOSTUNCapability() error {
	if isRouterOSRuntime() && !routerOSTUNCapabilityProbe() {
		return fmt.Errorf("RouterOS managed gVisor TUN interface is not active with the expected 198.18.0.1/30 address")
	}
	return nil
}
