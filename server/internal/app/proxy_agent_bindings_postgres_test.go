package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// This test deliberately uses a real PostgreSQL database. SQLite cannot prove
// row-lock ordering, deadlock behavior, or atomic visibility of overlapping
// N:M binding replacements.
func TestPostgresProxyAgentBindingBatchConcurrency(t *testing.T) {
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL binding concurrency test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatal(err)
	}

	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil {
		t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	databaseName := "s5m_binding_stress_" + hex.EncodeToString(suffix[:])
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()

	appURL.Path = "/" + databaseName
	store, err := OpenStore(appURL.String())
	if err != nil {
		t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err)
	}
	defer store.db.Close()

	const proxyCount = 4
	const agentCount = 4
	proxyIDs := make([]int64, 0, proxyCount)
	for i := 0; i < proxyCount; i++ {
		proxy := &Proxy{
			Name: fmt.Sprintf("pg-binding-stress-%d", i), Type: "socks5",
			Server: "127.0.0.1", Port: 1080 + i, SourceCIDR: "0.0.0.0/0",
			Extra: map[string]any{}, Enabled: true,
		}
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatalf("CreateProxy %d: %v", i, err)
		}
		proxyIDs = append(proxyIDs, proxy.ID)
	}
	agentCodes := make([]string, 0, agentCount)
	for i := 0; i < agentCount; i++ {
		code := fmt.Sprintf("pg-binding-agent-%d", i)
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "stress-token-" + code}); err != nil {
			t.Fatalf("seed Agent credential %s: %v", code, err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, code); err != nil {
			t.Fatalf("register Agent %s: %v", code, err)
		}
		agentCodes = append(agentCodes, code)
	}

	const workers = 12
	const iterations = 20
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for iteration := 0; iteration < iterations; iteration++ {
				// Every writer touches the same sorted proxy lock set, while
				// changing the selected Agent set to exercise overlapping grants.
				selected := make([]string, 0, 2)
				selected = append(selected, agentCodes[(worker+iteration)%agentCount])
				if (worker+iteration)%3 != 0 {
					selected = append(selected, agentCodes[(worker+iteration+1)%agentCount])
				}
				if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs, selected); err != nil {
					errs <- fmt.Errorf("worker %d iteration %d: %w", worker, iteration, err)
					return
				}
			}
		}()
	}
	close(start)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("overlapping PostgreSQL binding replacements did not complete within the deadline")
	}
	close(errs)
	for err := range errs {
		t.Errorf("concurrent batch replacement failed: %v", err)
	}

	// A single batch replacement is atomic across the entire proxy set: after
	// all writers finish, every Agent must have either all four grants or none.
	grantedAgents := 0
	for _, code := range agentCodes {
		active, err := store.ListActiveProxyIDsForAgent(code)
		if err != nil {
			t.Fatalf("read final grants for %s: %v", code, err)
		}
		if len(active) != 0 {
			grantedAgents++
			if len(active) != proxyCount {
				t.Fatalf("partial batch visibility for %s: got proxy IDs %v; want 0 or %d", code, active, proxyCount)
			}
			for index, proxyID := range active {
				if proxyID != proxyIDs[index] {
					t.Fatalf("unexpected/cross-proxy grant set for %s: got %v, want %v", code, active, proxyIDs)
				}
			}
		}
	}
	if grantedAgents < 1 || grantedAgents > 2 {
		t.Fatalf("final grant set leaked across Agents: %d Agents have grants, want the last atomic batch's 1-2 Agents", grantedAgents)
	}
}
