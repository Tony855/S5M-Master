package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"strings"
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
	store, err := openTestStore(t, appURL.String())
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
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent registration complete: %v", err)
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
	for _, code := range agentCodes {
		var revision int64
		if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", code).Scan(&revision); err != nil {
			t.Fatalf("read authorization revision for %s: %v", code, err)
		}
		if revision <= 0 {
			t.Fatalf("Agent %s authorization revision = %d, want a positive revision after batch replacements", code, revision)
		}
	}
}


// TestPostgresProxyAgentBindingConcurrentRevokeReregister races grant writers
// against credential deletion and authenticated re-registration. The grant
// transaction must serialize on the credential row: a grant committed before
// deletion is revoked by that deletion; a grant arriving after deletion must
// fail closed. Re-registration must never resurrect revoked historical edges.
func TestPostgresProxyAgentBindingConcurrentRevokeReregister(t *testing.T) {
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL revoke/re-register stress test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatal(err) }
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil { t.Fatal(err) }

	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil { t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err) }
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil { t.Fatal(err) }
	databaseName := "s5m_revoke_stress_" + hex.EncodeToString(suffix[:])
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil { t.Fatal(err) }
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()

	appURL.Path = "/" + databaseName
	store, err := openTestStore(t, appURL.String())
	if err != nil { t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err) }
	defer store.db.Close()

	const machineCode = "pg-revoke-reregister-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:"initial-stress-token"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("register Agent: %v", err) }

	proxyIDs := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		proxy := &Proxy{Name:fmt.Sprintf("pg-revoke-stress-%d", i), Type:"socks5", Server:"127.0.0.1", Port:12080+i, SourceCIDR:"0.0.0.0/0", Extra:map[string]any{}, Enabled:true}
		if err := store.CreateProxy(proxy); err != nil { t.Fatalf("CreateProxy %d: %v", i, err) }
		proxyIDs = append(proxyIDs, proxy.ID)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs, []string{machineCode}); err != nil {
		t.Fatalf("seed initial grants: %v", err)
	}

	const grantWorkers = 8
	const grantIterations = 24
	const revokeIterations = 12
	start := make(chan struct{})
	errs := make(chan error, grantWorkers+1)
	var wg sync.WaitGroup
	for worker := 0; worker < grantWorkers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for iteration := 0; iteration < grantIterations; iteration++ {
				if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs, []string{machineCode}); err != nil {
					// Revocation intentionally removes the credential while grant
					// workers are running. Only that expected fail-closed outcome
					// is tolerated; SQL/deadlock/transaction failures are surfaced.
					if !strings.Contains(err.Error(), "未注册或已删除") &&
						!strings.Contains(err.Error(), "未注册，拒绝授权") &&
						!strings.Contains(err.Error(), "未注册或专属凭据为空") &&
						!strings.Contains(err.Error(), "尚未完成注册") {
						errs <- fmt.Errorf("grant worker %d iteration %d: %w", worker, iteration, err)
						return
					}
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for iteration := 0; iteration < revokeIterations; iteration++ {
			if err := store.DeleteAgentBinding(machineCode); err != nil && !errors.Is(err, sql.ErrNoRows) {
				errs <- fmt.Errorf("revoke iteration %d: %w", iteration, err)
				return
			}
			if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:fmt.Sprintf("stress-token-%d", iteration)}); err != nil {
				errs <- fmt.Errorf("recreate credential iteration %d: %w", iteration, err)
				return
			}
			if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil {
				errs <- fmt.Errorf("re-register iteration %d: %w", iteration, err)
				return
			}
			if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
				errs <- fmt.Errorf("mark Agent registration complete: %w", err)
				return
			}
		}
	}()
	close(start)

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("concurrent grant/revoke/re-register operations exceeded the PostgreSQL stress deadline")
	}
	close(errs)
	for err := range errs { t.Errorf("concurrent revoke/re-register stress: %v", err) }

	// Establish a deterministic final revoked state after all races have ended.
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:"final-revoke-token"}); err != nil {
		t.Fatalf("restore final credential before revoke: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("final pre-revoke registration: %v", err) }
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil { t.Fatalf("mark final pre-revoke registration: %v", err) }
	if err := store.DeleteAgentBinding(machineCode); err != nil { t.Fatalf("final revoke: %v", err) }
	active, err := store.ListActiveProxyIDsForAgent(machineCode)
	if err != nil { t.Fatalf("read grants after final revoke: %v", err) }
	if len(active) != 0 { t.Fatalf("revoked Agent retained active proxy grants: %v", active) }

	// A later authenticated registration reuses the stable identity but must
	// not inherit any previously revoked proxy grant.
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:"final-reregister-token"}); err != nil {
		t.Fatalf("seed re-registration credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("final re-register: %v", err) }
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark final re-registration complete: %v", err)
	}
	active, err = store.ListActiveProxyIDsForAgent(machineCode)
	if err != nil { t.Fatalf("read grants after re-registration: %v", err) }
	if len(active) != 0 { t.Fatalf("re-registered Agent inherited revoked grants: %v", active) }
	if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs, []string{machineCode}); err != nil {
		t.Fatalf("explicitly grant after fresh registration: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	active, err = store.ListActiveProxyIDsForAgent(machineCode)
	if err != nil { t.Fatalf("read explicit post-registration grants: %v", err) }
	if len(active) != len(proxyIDs) { t.Fatalf("explicit post-registration grants = %v, want %v", active, proxyIDs) }
}


// TestPostgresAgentRevocationOutboxIsDurableAndTransactional verifies that
// credential revocation and its replayable event share one PostgreSQL commit.
// An injected later-statement failure must roll back the credential deletion,
// grant revocation, epoch increment and outbox insertion together.
func TestPostgresAgentRevocationOutboxIsDurableAndTransactional(t *testing.T) {
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL revocation outbox test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatal(err) }
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil { t.Fatal(err) }
	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil { t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err) }
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil { t.Fatal(err) }
	databaseName := "s5m_revoke_outbox_" + hex.EncodeToString(suffix[:])
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil { t.Fatal(err) }
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()
	appURL.Path = "/" + databaseName
	store, err := openTestStore(t, appURL.String())
	if err != nil { t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err) }
	defer store.db.Close()

	const machineCode = "pg-revoke-outbox-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:"outbox-test-token"}); err != nil { t.Fatal(err) }
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil { t.Fatal(err) }
	proxy := &Proxy{Name:"pg-revoke-outbox-proxy",Type:"socks5",Server:"127.0.0.1",Port:19081,SourceCIDR:"0.0.0.0/0",Extra:map[string]any{},Enabled:true}
	if err := store.CreateProxy(proxy); err != nil { t.Fatal(err) }
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil { t.Fatal(err) }

	// Force the final statement of DeleteAgentBinding to fail. All earlier
	// mutations, including the newly inserted outbox event, must roll back.
	if _, err := store.db.Exec(`INSERT INTO node_template_bindings(machine_code,template_version,config_sha256,source,updated_at)
		VALUES(?,0,'','independent',CURRENT_TIMESTAMP)`, machineCode); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`CREATE FUNCTION fail_agent_template_binding_delete() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected revoke rollback'; END $$`); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec(`CREATE TRIGGER fail_agent_template_binding_delete
		BEFORE DELETE ON node_template_bindings FOR EACH ROW
		EXECUTE FUNCTION fail_agent_template_binding_delete()`); err != nil { t.Fatal(err) }
	if err := store.DeleteAgentBinding(machineCode); err == nil { t.Fatal("DeleteAgentBinding succeeded despite injected transaction failure") }
	var credential string
	if err := store.db.QueryRow("SELECT value FROM settings WHERE key=?", "agent_machine_"+machineCode).Scan(&credential); err != nil || credential == "" {
		t.Fatalf("credential deletion escaped rolled-back revoke transaction: credential=%q err=%v", credential, err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	var outboxCount int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox").Scan(&outboxCount); err != nil { t.Fatal(err) }
	if outboxCount != 0 { t.Fatalf("rolled-back revoke left %d outbox events, want 0", outboxCount) }
	active, err := store.ListActiveProxyIDsForAgent(machineCode)
	if err != nil { t.Fatal(err) }
	if len(active) != 1 || active[0] != proxy.ID { t.Fatalf("grant state changed despite rollback: got %v, want [%d]", active, proxy.ID) }
	if _, err := store.db.Exec("DROP TRIGGER fail_agent_template_binding_delete ON node_template_bindings"); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec("DROP FUNCTION fail_agent_template_binding_delete()"); err != nil { t.Fatal(err) }

	if err := store.DeleteAgentBinding(machineCode); err != nil { t.Fatalf("retry revoke after removing injected failure: %v", err) }
	var epoch int64
	var eventType, state string
	var proxyIDsJSON string
	if err := store.db.QueryRow(`SELECT revoke_epoch,event_type,delivery_state,revoked_proxy_ids::text
		FROM agent_authorization_revocation_outbox`).Scan(&epoch,&eventType,&state,&proxyIDsJSON); err != nil { t.Fatal(err) }
	var revokedIDs []int64
	if err := json.Unmarshal([]byte(proxyIDsJSON), &revokedIDs); err != nil { t.Fatal(err) }
	if epoch != 1 || eventType != "authorization_revoked" || state != "pending" || len(revokedIDs) != 1 || revokedIDs[0] != proxy.ID {
		t.Fatalf("unexpected durable revoke event: epoch=%d type=%q state=%q proxyIDs=%v",epoch,eventType,state,revokedIDs)
	}

	// A later registration and fresh explicit grant must receive a strictly
	// newer epoch; historical outbox events remain immutable and replayable.
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machineCode:"outbox-test-token-2"}); err != nil { t.Fatal(err) }
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatal(err) }
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil { t.Fatal(err) }
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil { t.Fatal(err) }
	if err := store.DeleteAgentBinding(machineCode); err != nil { t.Fatal(err) }
	rows, err := store.db.Query(`SELECT revoke_epoch,delivery_state,authorization_revision FROM agent_authorization_revocation_outbox
		ORDER BY revoke_epoch`)
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	var epochs, revisions []int64
	for rows.Next() {
		var gotEpoch, gotRevision int64
		var gotState string
		if err := rows.Scan(&gotEpoch,&gotState,&gotRevision); err != nil { t.Fatal(err) }
		if gotState != "pending" { t.Fatalf("new revoke event unexpectedly not pending: %q",gotState) }
		epochs = append(epochs,gotEpoch)
		revisions = append(revisions,gotRevision)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	if len(epochs) != 2 || epochs[0] != 1 || epochs[1] != 2 {
		t.Fatalf("revoke epochs = %v, want [1 2]",epochs)
	}
	if len(revisions) != 2 || revisions[0] != 2 || revisions[1] != 4 {
		t.Fatalf("outbox authorization revisions = %v, want [2 4] (grant then revoke for each registration)", revisions)
	}
	var currentRevision int64
	if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", machineCode).Scan(&currentRevision); err != nil {
		t.Fatal(err)
	}
	if currentRevision != revisions[len(revisions)-1] {
		t.Fatalf("stable Agent authorization revision = %d, latest revoke snapshot = %d", currentRevision, revisions[len(revisions)-1])
	}
}


// TestPostgresProxyGrantReplacementEmitsRevocationOutbox verifies that removed
// grants produce one durable event per affected Agent, while pure additions do
// not produce revocation events. Single and batch replacement share the same
// transaction-level revocation contract.
func TestPostgresProxyGrantReplacementEmitsRevocationOutbox(t *testing.T) {
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL proxy grant revocation test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatal(err) }
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil { t.Fatal(err) }
	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil { t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err) }
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil { t.Fatal(err) }
	databaseName := "s5m_grant_revoke_" + hex.EncodeToString(suffix[:])
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil { t.Fatal(err) }
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()
	appURL.Path = "/" + databaseName
	store, err := openTestStore(t, appURL.String())
	if err != nil { t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err) }
	defer store.db.Close()

	codes := []string{"pg-grant-revoke-a", "pg-grant-revoke-b"}
	for _, code := range codes {
		if err := store.UpdateSettings(map[string]string{"agent_machine_"+code:"grant-revoke-token-"+code}); err != nil { t.Fatal(err) }
		if _, err := store.EnsureAgentIdentity(ctx, code); err != nil { t.Fatal(err) }
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil { t.Fatal(err) }
	}
	proxyIDs := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		proxy := &Proxy{Name:fmt.Sprintf("pg-grant-revoke-proxy-%d",i),Type:"socks5",Server:"127.0.0.1",Port:20080+i,SourceCIDR:"0.0.0.0/0",Extra:map[string]any{},Enabled:true}
		if err := store.CreateProxy(proxy); err != nil { t.Fatal(err) }
		proxyIDs = append(proxyIDs,proxy.ID)
	}
	if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs[:3],codes); err != nil { t.Fatalf("seed initial grants: %v",err) }

	// Adding an Agent while retaining every existing grant is not a revoke.
	if err := store.ReplaceProxyAgentBindings(proxyIDs[3],[]string{codes[0]}); err != nil { t.Fatal(err) }
	if err := store.ReplaceProxyAgentBindings(proxyIDs[3],codes); err != nil { t.Fatalf("pure grant addition: %v",err) }
	var eventCount int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox").Scan(&eventCount); err != nil { t.Fatal(err) }
	if eventCount != 0 { t.Fatalf("pure grant addition created %d revocation events, want 0",eventCount) }

	// Single-proxy replacement removes Agent A from exactly one proxy.
	if err := store.ReplaceProxyAgentBindings(proxyIDs[0],[]string{codes[1]}); err != nil { t.Fatalf("single replacement: %v",err) }
	var aEpoch int64
	var aRevision int64
	var aProxyJSON string
	if err := store.db.QueryRow(`
		SELECT o.revoke_epoch,o.authorization_revision,o.revoked_proxy_ids::text
		FROM agent_authorization_revocation_outbox o
		JOIN agent_identities a ON a.agent_id=o.agent_id
		WHERE a.machine_code=?`,codes[0]).Scan(&aEpoch,&aRevision,&aProxyJSON); err != nil { t.Fatal(err) }
	var aProxyIDs []int64
	if err := json.Unmarshal([]byte(aProxyJSON),&aProxyIDs); err != nil { t.Fatal(err) }
	if aEpoch != 1 || len(aProxyIDs)!=1 || aProxyIDs[0]!=proxyIDs[0] { t.Fatalf("single revoke event epoch=%d proxyIDs=%v, want epoch=1 proxyIDs=[%d]",aEpoch,aProxyIDs,proxyIDs[0]) }
	var aCurrentRevision int64
	if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?",codes[0]).Scan(&aCurrentRevision); err != nil { t.Fatal(err) }
	if aRevision != aCurrentRevision { t.Fatalf("single revoke event revision=%d, current revision=%d",aRevision,aCurrentRevision) }

	// Batch replacement removes Agent B from two proxies and emits one
	// aggregated event containing both sorted proxy IDs.
	if err := store.ReplaceProxyAgentBindingsBatch(proxyIDs[1:3],[]string{codes[0]}); err != nil { t.Fatalf("batch replacement: %v",err) }
	var bEpoch int64
	var bProxyJSON string
	if err := store.db.QueryRow(`
		SELECT o.revoke_epoch,o.revoked_proxy_ids::text
		FROM agent_authorization_revocation_outbox o
		JOIN agent_identities a ON a.agent_id=o.agent_id
		WHERE a.machine_code=?`,codes[1]).Scan(&bEpoch,&bProxyJSON); err != nil { t.Fatal(err) }
	var bProxyIDs []int64
	if err := json.Unmarshal([]byte(bProxyJSON),&bProxyIDs); err != nil { t.Fatal(err) }
	if bEpoch != 1 || len(bProxyIDs)!=2 || bProxyIDs[0]!=proxyIDs[1] || bProxyIDs[1]!=proxyIDs[2] {
		t.Fatalf("batch revoke event epoch=%d proxyIDs=%v, want epoch=1 proxyIDs=[%d %d]",bEpoch,bProxyIDs,proxyIDs[1],proxyIDs[2])
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox").Scan(&eventCount); err != nil { t.Fatal(err) }
	if eventCount != 2 { t.Fatalf("outbox contains %d events, want exactly 2 (one per revoked Agent)",eventCount) }
	for _, code := range codes {
		active, err := store.ListActiveProxyIDsForAgent(code)
		if err != nil { t.Fatal(err) }
		for _, id := range active {
			if code == codes[0] && id == proxyIDs[0] { t.Fatalf("Agent A retained removed proxy %d",id) }
			if code == codes[1] && (id == proxyIDs[1] || id == proxyIDs[2]) { t.Fatalf("Agent B retained removed proxy %d",id) }
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent registration complete: %v", err)
		}
	}
}

func TestPostgresProxyDeletionPersistsAgentRevocationOutbox(t *testing.T) {
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL proxy deletion revocation test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatalf("open PostgreSQL maintenance connection: %v", err)
	}
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil {
		t.Fatalf("ping PostgreSQL maintenance connection: %v", err)
	}
	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil {
		t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err)
	}
	databaseName := "s5m_proxy_delete_" + hex.EncodeToString([]byte(randomHex(4)))
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil {
		t.Fatalf("create isolated PostgreSQL database: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()
	appURL.Path = "/" + databaseName
	store, err := openTestStore(t, appURL.String())
	if err != nil {
		t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err)
	}
	defer store.db.Close()

	proxies := make([]*Proxy, 3)
	for i := range proxies {
		proxy := &Proxy{
			Name: fmt.Sprintf("delete-revoke-proxy-%d", i), Type: "socks5",
			Server: "127.0.0.1", Port: 13080 + i, SourceCIDR: "0.0.0.0/0",
			Extra: map[string]any{}, Enabled: true,
		}
		if err := store.CreateProxy(proxy); err != nil {
			t.Fatalf("CreateProxy %d: %v", i, err)
		}
		proxies[i] = proxy
	}
	if err := store.UpdateSettings(map[string]string{
		"agent_token": "delete-revoke-global-token",
		"agent_machine_delete-single-agent": "delete-single-dedicated-token",
		"agent_machine_delete-bulk-agent": "delete-bulk-dedicated-token",
	}); err != nil {
		t.Fatalf("seed Agent credentials: %v", err)
	}
	for _, code := range []string{"delete-single-agent", "delete-bulk-agent"} {
		if _, err := store.EnsureAgentIdentity(ctx, code); err != nil {
			t.Fatalf("EnsureAgentIdentity %s: %v", code, err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent %s registered: %v", code, err)
		}
	}
	if err := store.ReplaceProxyAgentBindings(proxies[0].ID, []string{"delete-single-agent"}); err != nil {
		t.Fatalf("grant single-delete proxy: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxies[1].ID, proxies[2].ID}, []string{"delete-bulk-agent"}); err != nil {
		t.Fatalf("grant bulk-delete proxies: %v", err)
	}
	for _, code := range []string{"delete-single-agent", "delete-bulk-agent"} {
		if _, err := store.PrepareAgentApplySnapshot(ctx, code, "delete-revoke-"+code, "mixed-port: 7890\n"); err != nil {
			t.Fatalf("prepare pending Apply for %s: %v", code, err)
		}
	}
	beforeRevision := make(map[string]int64)
	for _, code := range []string{"delete-single-agent", "delete-bulk-agent"} {
		var revision int64
		if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", code).Scan(&revision); err != nil {
			t.Fatalf("read initial authorization revision for %s: %v", code, err)
		}
		beforeRevision[code] = revision
	}

	if err := store.DeleteProxy(proxies[0].ID); err != nil {
		t.Fatalf("DeleteProxy: %v", err)
	}
	if err := store.DeleteProxies([]int64{proxies[1].ID, proxies[2].ID}); err != nil {
		t.Fatalf("DeleteProxies: %v", err)
	}

	expected := map[string][]int64{
		"delete-single-agent": {proxies[0].ID},
		"delete-bulk-agent": {proxies[1].ID, proxies[2].ID},
	}
	for code, wantProxyIDs := range expected {
		active, err := store.ListActiveProxyIDsForAgent(code)
		if err != nil {
			t.Fatalf("ListActiveProxyIDsForAgent %s: %v", code, err)
		}
		if len(active) != 0 {
			t.Fatalf("Agent %s retained active grants after proxy deletion: %v", code, active)
		}
		var revision int64
		if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", code).Scan(&revision); err != nil {
			t.Fatalf("read final authorization revision for %s: %v", code, err)
		}
		if revision != beforeRevision[code]+1 {
			t.Fatalf("Agent %s authorization revision=%d, want exactly one increment from %d", code, revision, beforeRevision[code])
		}
		var state, rollbackState string
		if err := store.db.QueryRow("SELECT apply_state,rollback_state FROM agent_apply_transactions WHERE request_id=?", "delete-revoke-"+code).Scan(&state, &rollbackState); err != nil {
			t.Fatalf("read pending Apply invalidation for %s: %v", code, err)
		}
		if state != "failed" || rollbackState != "authorization_revoked" {
			t.Fatalf("Agent %s pending Apply state=(%q,%q), want failed/authorization_revoked", code, state, rollbackState)
		}
		var payload string
		var eventCount int
		if err := store.db.QueryRow("SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE machine_code=? AND delivery_state='pending'", code).Scan(&eventCount); err != nil {
			t.Fatalf("count pending revoke events for %s: %v", code, err)
		}
		if eventCount != 1 {
			t.Fatalf("Agent %s has %d pending revoke events, want one aggregated event", code, eventCount)
		}
		if err := store.db.QueryRow("SELECT revoked_proxy_ids::text FROM agent_authorization_revocation_outbox WHERE machine_code=? AND delivery_state='pending'", code).Scan(&payload); err != nil {
			t.Fatalf("read revoke event payload for %s: %v", code, err)
		}
		var gotProxyIDs []int64
		if err := json.Unmarshal([]byte(payload), &gotProxyIDs); err != nil {
			t.Fatalf("decode revoke event payload for %s: %v", code, err)
		}
		if len(gotProxyIDs) != len(wantProxyIDs) {
			t.Fatalf("Agent %s revoke payload=%v, want proxy IDs %v", code, gotProxyIDs, wantProxyIDs)
		}
		for i := range wantProxyIDs {
			if gotProxyIDs[i] != wantProxyIDs[i] {
				t.Fatalf("Agent %s revoke payload=%v, want proxy IDs %v", code, gotProxyIDs, wantProxyIDs)
			}
		}
	}
}
