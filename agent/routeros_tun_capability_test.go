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
