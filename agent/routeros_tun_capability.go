package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	linuxTUNSetIFF = 0x400454ca
	linuxIFFTUN    = 0x0001
	linuxIFFNoPI   = 0x1000
)

var routerOSTUNProbeCounter atomic.Uint32

// routerOSTUNCapabilityProbe is a seam for deterministic policy tests. The
// production probe creates a temporary TUN interface and closes its file
// descriptor immediately, which removes the temporary interface.
var routerOSTUNCapabilityProbe = func() bool {
	return probeLinuxTUNDevice("/dev/net/tun")
}

// probeLinuxTUNDevice verifies more than the existence of the device node:
// opening it and successfully issuing TUNSETIFF proves that the container has
// the device access and kernel permission required by Mihomo's managed TUN.
func probeLinuxTUNDevice(path string) bool {
	device, err := os.OpenFile(path, os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return false
	}

	var request [40]byte // Linux ifreq on supported RouterOS x86_64/arm64 targets.
	name := []byte(fmt.Sprintf("s5mp%08x", uint32(os.Getpid())^routerOSTUNProbeCounter.Add(1)))
	copy(request[:16], name)
	binary.LittleEndian.PutUint16(request[16:18], linuxIFFTUN|linuxIFFNoPI)

	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		device.Fd(),
		uintptr(linuxTUNSetIFF),
		uintptr(unsafe.Pointer(&request[0])),
	)
	closeErr := device.Close()
	return errno == 0 && closeErr == nil
}


// routerOSManagedTUNRuntimeProbe verifies the live gVisor TUN interface used
// by Mihomo. Capability reporting describes the running data plane rather than
// a transient second kernel TUNSETIFF allocation.
var routerOSManagedTUNRuntimeProbe = func() bool {
	output, err := exec.Command("ip", "-o", "-4", "addr", "show", "dev", "mihomo-tun").Output()
	if err != nil {
		return false
	}
	return routerOSManagedTUNAddressReady(string(output))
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


// routerOSManagedTUNIPv6AddressPresent reports only a non-link-local IPv6
// address on the live managed TUN. This is diagnostic evidence, not proof that
// RouterOS IPv6 policy routing, NAT and return-path enforcement are complete.
func routerOSManagedTUNIPv6AddressPresent() bool {
	output, err := exec.Command("ip", "-o", "-6", "addr", "show", "dev", "mihomo-tun", "scope", "global").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(output), " inet6 ")
}
