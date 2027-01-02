package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// routerOSTUNCapabilityProbe reports the live managed gVisor TUN interface.
// It intentionally does not allocate a second temporary kernel TUN device.
var routerOSTUNCapabilityProbe = func() bool {
	return routerOSManagedTUNRuntimeProbe()
}

// routerOSTUNCreationCapabilityProbe checks whether this container can create
// the managed TUN device. Unlike routerOSTUNCapabilityProbe, it deliberately
// does not require mihomo-tun to exist: Mihomo creates that interface only
// after its supervised service starts.
var routerOSTUNCreationCapabilityProbe = func() bool {
	return routerOSManagedTUNCreationCapabilityReady()
}

func routerOSManagedTUNCreationCapabilityReady() bool {
	info, err := os.Stat("/dev/net/tun")
	if err != nil || info.Mode()&os.ModeDevice == 0 || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(status), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "CapEff:" {
			continue
		}
		capabilities, err := strconv.ParseUint(fields[1], 16, 64)
		return err == nil && capabilities&(uint64(1)<<12) != 0 // CAP_NET_ADMIN
	}
	return false
}

// routerOSManagedTUNRuntimeProbe verifies the actual Mihomo interface used by
// RouterOS F policy routing, not merely the presence of /dev/net/tun.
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
		if start < 0 || end <= start {
			continue
		}
		for _, flag := range strings.Split(line[start+1:end], ",") {
			if flag == "UP" {
				return true
			}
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

// routerOSManagedTUNIPv6AddressPresent verifies Mihomo's fixed gVisor TUN
// IPv6 address. It is diagnostic evidence, not by itself a Dual-stack proof.
func routerOSManagedTUNIPv6AddressPresent() bool {
	output, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "mihomo-tun").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(output), "fdfe:dcba:9876:1::1/126")
}

func routerOSManagedIPv6VETHAddressReady(output string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "inet6" && strings.HasPrefix(fields[i+1], "fd") && strings.HasSuffix(fields[i+1], "/64") {
				return true
			}
		}
	}
	return false
}

func routerOSIPv6MainRouteReady(output string) bool {
	defaults := 0
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "default ") {
			continue
		}
		defaults++
		if !strings.HasPrefix(line, "default via ") || !strings.Contains(line, "dev veth-s5m-lan") {
			return false
		}
	}
	return defaults == 1
}

func routerOSIPv6PolicyRouteReady(output string) bool {
	defaults := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "unreachable default") {
			return false
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "default" {
			continue
		}
		defaults++
		if !strings.Contains(line, "default dev mihomo-tun") {
			return false
		}
	}
	return defaults == 1
}

// routerOSManagedIPv6DataplaneProbe verifies the container-side IPv6 path:
// generated ULA on VETH, VETH default gateway, LAN-ingress policy/fail-safe
// rules, Mihomo TUN address/route, and IPv6 forwarding.
var routerOSManagedIPv6DataplaneProbe = func() bool {
	if !routerOSManagedTUNIPv6AddressPresent() {
		return false
	}
	lanOutput, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "veth-s5m-lan").Output()
	if err != nil || !routerOSManagedIPv6VETHAddressReady(string(lanOutput)) {
		return false
	}
	mainRouteOutput, err := exec.Command("ip", "-6", "route", "show", "default").Output()
	if err != nil || !routerOSIPv6MainRouteReady(string(mainRouteOutput)) {
		return false
	}
	ruleOutput, err := exec.Command("ip", "-6", "rule", "show").Output()
	if err != nil ||
		!strings.Contains(string(ruleOutput), "iif veth-s5m-lan lookup 2022") ||
		!strings.Contains(string(ruleOutput), "iif veth-s5m-lan unreachable") {
		return false
	}
	routeOutput, err := exec.Command("ip", "-6", "route", "show", "table", "2022").Output()
	if err != nil || !routerOSIPv6PolicyRouteReady(string(routeOutput)) {
		return false
	}
	forwarding, err := os.ReadFile("/proc/sys/net/ipv6/conf/all/forwarding")
	if err != nil || strings.TrimSpace(string(forwarding)) != "1" {
		return false
	}
	return true
}
