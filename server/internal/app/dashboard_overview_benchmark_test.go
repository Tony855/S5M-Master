package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// BenchmarkDashboardOverviewHandler measures the authenticated dashboard
// snapshot path at increasing Agent fleet sizes. Fixture creation, migrations,
// and proxy seeding are excluded from the timed region.
func BenchmarkDashboardOverviewHandler(b *testing.B) {
	for _, fleetSize := range []int{30, 100, 500} {
		b.Run(fmt.Sprintf("agents_%d", fleetSize), func(b *testing.B) {
			store, err := openTestStore(b, filepath.Join(b.TempDir(), "dashboard-overview.db"))
			if err != nil {
				b.Fatalf("OpenStore: %v", err)
			}
			defer store.db.Close()

			now := strconv.FormatInt(time.Now().Unix(), 10)
			settings := make(map[string]string, fleetSize*3+1)
			settings["agent_token"] = "dashboard-global-token"
			codes := make([]string, fleetSize)
			for i := range codes {
				code := fmt.Sprintf("bench_dashboard_%04d", i)
				codes[i] = code
				settings["agent_machine_"+code] = "dedicated-" + code
				settings["agent_lastseen_"+code] = now
				settings["agent_status_"+code] = `{"mihomo_healthy":true,"mihomo_version":"benchmark","connections":3,"download_speed":4,"upload_speed":5}`
			}
			if err := store.UpdateSettings(settings); err != nil {
				b.Fatalf("seed Agent settings: %v", err)
			}
			for _, code := range codes {
				if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
					b.Fatalf("EnsureAgentIdentity(%s): %v", code, err)
				}
			}
			if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP"); err != nil {
				b.Fatalf("mark benchmark Agents registered: %v", err)
			}

			statement, err := store.db.Prepare("INSERT INTO proxies(name,type,server,port,enabled) VALUES(?,?,?,?,?)")
			if err != nil {
				b.Fatalf("prepare proxy fixture insert: %v", err)
			}
			for i := 0; i < 1000; i++ {
				if _, err := statement.Exec(fmt.Sprintf("dashboard-proxy-%04d", i), "socks5", "127.0.0.1", 10000+i, i%5 != 0); err != nil {
					_ = statement.Close()
					b.Fatalf("seed proxy %d: %v", i, err)
				}
			}
			if err := statement.Close(); err != nil {
				b.Fatalf("close proxy fixture insert: %v", err)
			}

			app := &App{store: store}
			request := func() *httptest.ResponseRecorder {
				recorder := httptest.NewRecorder()
				app.handleOverview(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/monitor/overview", nil))
				if recorder.Code != http.StatusOK {
					b.Fatalf("dashboard overview status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
				}
				return recorder
			}
			initial := request()
			if got := strings.Count(initial.Body.String(), `"machine_code":`); got != fleetSize {
				b.Fatalf("dashboard returned %d Agents, want %d", got, fleetSize)
			}
			if !strings.Contains(initial.Body.String(), `"proxy_total":1000`) {
				b.Fatalf("dashboard did not return the 1000-proxy fixture: %s", initial.Body.String()[:min(500, initial.Body.Len())])
			}
			b.SetBytes(int64(initial.Body.Len()))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if recorder := request(); recorder.Body.Len() == 0 {
					b.Fatal("dashboard overview returned an empty response")
				}
			}
		})
	}
}
