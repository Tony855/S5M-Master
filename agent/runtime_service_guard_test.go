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

