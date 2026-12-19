package main

import (
	"os"
	"strings"
	"testing"
)

func TestMihomoSupervisorsStopOnLiveLifecycleOrFenceChange(t *testing.T) {
	for _, path := range []string{"services/mihomo/run", "routeros/services/mihomo/run"} {
		data, err := os.ReadFile(path)
		if err != nil { t.Fatalf("read %s: %v", path, err) }
		script := string(data)
		for _, required := range []string{
			"--validate-data-plane-before-service",
			"while :; do",
			"kill -TERM \"$MIHOMO_PID\"",
			"sleep 2",
		} {
			if !strings.Contains(script, required) {
				t.Errorf("%s missing live-isolation contract %q", path, required)
			}
		}
		if strings.Contains(script, "\nexec ") {
			t.Errorf("%s still replaces the supervisor with Mihomo", path)
		}
	}
}

func TestSmartDNSSupervisorStopsOnLiveLifecycleOrFenceChange(t *testing.T) {
	data, err := os.ReadFile("smartdns/services/smartdns/run")
	if err != nil { t.Fatal(err) }
	script := string(data)
	if strings.Count(script, "--validate-data-plane-before-service") < 3 {
		t.Fatal("SmartDNS must check lifecycle before startup and continuously while running")
	}
	if !strings.Contains(script, "kill -TERM \"$SMARTDNS_PID\"") ||
		!strings.Contains(script, "wait_for_lifecycle") {
		t.Fatal("SmartDNS supervisor does not stop and wait through Locked/Fence state")
	}
	if strings.Contains(script, "\nexec ") {
		t.Fatal("SmartDNS run script must remain a supervisor while the service is running")
	}
}
