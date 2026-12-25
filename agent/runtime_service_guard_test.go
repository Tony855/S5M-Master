package main

import (
	"os"
	"strings"
	"testing"
)

func TestMihomoServicesDelegateProcessLifecycleToS6(t *testing.T) {
	for _, path := range []string{"services/mihomo/run", "routeros/services/mihomo/run"} {
		data, err := os.ReadFile(path)
		if err != nil { t.Fatalf("read %s: %v", path, err) }
		script := string(data)
		for _, required := range []string{
			"--validate-data-plane-before-service",
			"while ! /app/s5m-agent",
			"exec ",
		} {
			if !strings.Contains(script, required) {
				t.Errorf("%s missing s6 lifecycle contract %q", path, required)
			}
		}
		for _, retired := range []string{
			"--validate-data-plane-live",
			"MIHOMO_PID",
			"kill -TERM",
			"start_mihomo()",
		} {
			if strings.Contains(script, retired) {
				t.Errorf("%s still contains nested process management %q", path, retired)
			}
		}
	}
}
