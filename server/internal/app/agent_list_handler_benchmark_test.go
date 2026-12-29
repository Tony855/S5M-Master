package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkAgentListHandler measures the complete authenticated-data lookup
// handler used by the Agent management list, including settings retrieval,
// registered-identity lookup, node YAML retrieval and JSON serialization.
// Fixture creation and database migrations are excluded from the timed region.
func BenchmarkAgentListHandler(b *testing.B) {
	for _, fleetSize := range []int{30, 100, 500, 1000} {
		b.Run(fmt.Sprintf("agents_%d", fleetSize), func(b *testing.B) {
			store, err := openTestStore(b, filepath.Join(b.TempDir(), "agent-list-benchmark.db"))
			if err != nil {
				b.Fatalf("OpenStore: %v", err)
			}
			defer store.db.Close()

			settings := make(map[string]string, fleetSize*3)
			codes := make([]string, fleetSize)
			for i := range codes {
				code := fmt.Sprintf("bench_agent_%04d", i)
				codes[i] = code
				settings["agent_machine_"+code] = "dedicated-token-" + code
				settings["agent_lastseen_"+code] = "1790000000"
				settings["agent_status_"+code] = fmt.Sprintf(
					`{"hostname":"node-%04d","os":"linux","arch":"amd64","mihomo_version":"benchmark","mihomo_api_healthy":true,"config_sha256":"%s"}`,
					i, strings.Repeat("a", 64),
				)
			}
			if err := store.UpdateSettings(settings); err != nil {
				b.Fatalf("seed Agent settings: %v", err)
			}

			for _, code := range codes {
				if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
					b.Fatalf("EnsureAgentIdentity(%s): %v", code, err)
				}
				if _, err := store.db.Exec(
					"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?",
					code,
				); err != nil {
					b.Fatalf("mark Agent %s registered: %v", code, err)
				}
				configYAML := fmt.Sprintf("mixed-port: 7890\nmode: rule\n# benchmark Agent %s\n", code)
				if _, err := store.db.Exec(
					"INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES(?,?,CURRENT_TIMESTAMP)",
					code, configYAML,
				); err != nil {
					b.Fatalf("seed node config for Agent %s: %v", code, err)
				}
			}

			app := &App{store: store}
			request := func() *httptest.ResponseRecorder {
				recorder := httptest.NewRecorder()
				app.handleGetAgents(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil))
				if recorder.Code != http.StatusOK {
					b.Fatalf("Agent list status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
				}
				return recorder
			}

			// Validate the fixture and report the serialized response size before
			// timing; this also prevents a fast but empty/error response looking good.
			initial := request()
			if got := strings.Count(initial.Body.String(), `"token_configured":true`); got != fleetSize {
				b.Fatalf("Agent list returned %d configured Agents, want %d", got, fleetSize)
			}
			if got := strings.Count(initial.Body.String(), `"desired_config_sha256":"`); got != fleetSize {
				b.Fatalf("Agent list returned %d desired config hashes, want %d", got, fleetSize)
			}
			b.SetBytes(int64(initial.Body.Len()))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				recorder := request()
				if recorder.Body.Len() == 0 {
					b.Fatal("Agent list returned an empty response")
				}
			}
		})
	}
}
