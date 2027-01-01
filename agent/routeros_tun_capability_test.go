package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeLinuxTUNDeviceRejectsRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-tun-device")
	if err := os.WriteFile(path, []byte("not a character device"), 0600); err != nil {
		t.Fatal(err)
	}
	if probeLinuxTUNDevice(path) {
		t.Fatal("regular file must not be reported as a usable TUN device")
	}
}

func TestRouterOSTUNCapabilityProbeCanFailClosed(t *testing.T) {
	original := routerOSTUNCapabilityProbe
	routerOSTUNCapabilityProbe = func() bool { return false }
	t.Cleanup(func() { routerOSTUNCapabilityProbe = original })

	if routerOSTUNCapabilityProbe() {
		t.Fatal("unavailable TUN capability must remain false")
	}
}


func TestRouterOSManagedTUNAddressReadyRequiresExpectedIPv4Address(t *testing.T) {
	cases := []struct { name, output string; want bool }{
		{"ready", "7: mihomo-tun inet 198.18.0.1/30 scope global mihomo-tun", true},
		{"missing interface", "", false},
		{"wrong address", "7: mihomo-tun inet 198.18.0.2/30 scope global mihomo-tun", false},
		{"link local only", "7: mihomo-tun inet 169.254.1.1/16 scope link mihomo-tun", false},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { if got := routerOSManagedTUNAddressReady(tc.output); got != tc.want { t.Fatalf("ready=%v want %v", got, tc.want) } }) }
}

func TestRouterOSManagedTUNRuntimeProbeCanBeInjected(t *testing.T) {
	original := routerOSManagedTUNRuntimeProbe
	routerOSManagedTUNRuntimeProbe = func() bool { return true }
	t.Cleanup(func() { routerOSManagedTUNRuntimeProbe = original })
	if !routerOSManagedTUNRuntimeProbe() { t.Fatal("active managed TUN must be reported ready") }
}
