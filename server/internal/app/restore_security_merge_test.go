package app

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestMergeLiveAgentSecurityStateRollsBackCandidateOnFailure(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL security merge rollback test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	owner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	liveName := "s5m_merge_live_" + randomHex(6)
	candidateName := "s5m_merge_candidate_" + randomHex(6)
	for _, name := range []string{liveName, candidateName} {
		if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" OWNER "+owner); err != nil {
			t.Fatalf("create isolated database %s: %v", name, err)
		}
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{liveName}.Sanitize()+" WITH (FORCE)")
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{candidateName}.Sanitize()+" WITH (FORCE)")
	}()

	liveURL, err := postgresDatabaseURL(appURLRaw, liveName)
	if err != nil {
		t.Fatal(err)
	}
	candidateURL, err := postgresDatabaseURL(appURLRaw, candidateName)
	if err != nil {
		t.Fatal(err)
	}
	liveStore, err := openTestStore(t, liveURL)
	if err != nil {
		t.Fatalf("open live source database: %v", err)
	}
	defer liveStore.db.Close()
	candidateStore, err := openTestStore(t, candidateURL)
	if err != nil {
		t.Fatalf("open restore candidate database: %v", err)
	}
	defer candidateStore.db.Close()

	if _, err := liveStore.EnsureAgentIdentity(ctx, "live-agent"); err != nil {
		t.Fatalf("seed live Agent identity: %v", err)
	}
	if _, err := candidateStore.EnsureAgentIdentity(ctx, "candidate-only-agent"); err != nil {
		t.Fatalf("seed candidate-only Agent identity: %v", err)
	}
	if err := liveStore.UpdateSettings(map[string]string{
		"agent_machine_live-agent": "live-token",
		"agent_token": "live-global-token",
	}); err != nil {
		t.Fatalf("seed live Agent credentials: %v", err)
	}
	if err := candidateStore.UpdateSettings(map[string]string{
		"agent_machine_candidate-only-agent": "candidate-token",
		"agent_token": "candidate-global-token",
	}); err != nil {
		t.Fatalf("seed candidate Agent credentials: %v", err)
	}
	if _, err := candidateStore.db.Exec(`
		CREATE FUNCTION fail_restore_security_merge() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected security merge failure'; END $$
	`); err != nil {
		t.Fatalf("create candidate failure trigger function: %v", err)
	}
	if _, err := candidateStore.db.Exec(`
		CREATE TRIGGER fail_restore_security_merge
		BEFORE INSERT ON agent_identities
		FOR EACH ROW EXECUTE FUNCTION fail_restore_security_merge()
	`); err != nil {
		t.Fatalf("create candidate failure trigger: %v", err)
	}

	if err := mergeLiveAgentSecurityState(ctx, liveStore.db.DB, candidateStore.db.DB); err == nil {
		t.Fatal("merge unexpectedly succeeded despite injected candidate write failure")
	}
	var candidateIdentityCount, liveIdentityCount int
	if err := candidateStore.db.QueryRow("SELECT COUNT(*) FROM agent_identities WHERE machine_code='candidate-only-agent'").Scan(&candidateIdentityCount); err != nil {
		t.Fatal(err)
	}
	if err := candidateStore.db.QueryRow("SELECT COUNT(*) FROM agent_identities WHERE machine_code='live-agent'").Scan(&liveIdentityCount); err != nil {
		t.Fatal(err)
	}
	if candidateIdentityCount != 1 || liveIdentityCount != 0 {
		t.Fatalf("candidate transaction was not rolled back: candidate identity=%d live identity=%d", candidateIdentityCount, liveIdentityCount)
	}
	if token, err := candidateStore.GetSetting("agent_machine_candidate-only-agent"); err != nil || token != "candidate-token" {
		t.Fatalf("candidate credentials changed after failed merge: token=%q err=%v", token, err)
	}
	if token, err := candidateStore.GetSetting("agent_machine_live-agent"); err == nil || !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("live credentials leaked into failed candidate transaction: token=%q err=%v", token, err)
	}
	if token, err := liveStore.GetSetting("agent_machine_live-agent"); err != nil || token != "live-token" {
		t.Fatalf("live source database changed during failed merge: token=%q err=%v", token, err)
	}
}


func TestMergeLiveAgentSecurityStateRestoresSourcePoolsAndRemapsProxyIDs(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL source CIDR restore test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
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
	owner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	liveName := "s5m_cidr_live_" + randomHex(6)
	candidateName := "s5m_cidr_candidate_" + randomHex(6)
	for _, name := range []string{liveName, candidateName} {
		if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" OWNER "+owner); err != nil {
			t.Fatalf("create isolated database %s: %v", name, err)
		}
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{liveName}.Sanitize()+" WITH (FORCE)")
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{candidateName}.Sanitize()+" WITH (FORCE)")
	}()

	liveURL, err := postgresDatabaseURL(appURLRaw, liveName)
	if err != nil { t.Fatal(err) }
	candidateURL, err := postgresDatabaseURL(appURLRaw, candidateName)
	if err != nil { t.Fatal(err) }
	liveStore, err := openTestStore(t, liveURL)
	if err != nil { t.Fatalf("open live source database: %v", err) }
	defer liveStore.db.Close()
	candidateStore, err := openTestStore(t, candidateURL)
	if err != nil { t.Fatalf("open restore candidate database: %v", err) }
	defer candidateStore.db.Close()

	liveAgentID, err := liveStore.EnsureAgentIdentity(ctx, "live-cidr-agent")
	if err != nil { t.Fatalf("seed live Agent identity: %v", err) }
	if _, err := candidateStore.EnsureAgentIdentity(ctx, "candidate-only-cidr-agent"); err != nil {
		t.Fatalf("seed candidate Agent identity: %v", err)
	}
	if _, err := liveStore.db.ExecContext(ctx, "UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE agent_id=$1::uuid", liveAgentID); err != nil {
		t.Fatalf("mark live Agent registered: %v", err)
	}

	insertProxy := func(store *Store, name string) int64 {
		t.Helper()
		var id int64
		err := store.db.QueryRowContext(ctx, `
			INSERT INTO proxies(name,mode,type,server,port,machine_code,config_json,enabled)
			VALUES($1,'rule','socks5','192.0.2.10',1080,'','{}'::jsonb,TRUE)
			RETURNING id
		`, name).Scan(&id)
		if err != nil { t.Fatalf("insert restore test proxy %s: %v", name, err) }
		return id
	}
	liveProxyID := insertProxy(liveStore, "shared-cidr-proxy")
	_ = insertProxy(candidateStore, "candidate-decoy")
	candidateProxyID := insertProxy(candidateStore, "shared-cidr-proxy")
	if candidateProxyID == liveProxyID {
		t.Fatal("test setup did not create different live and candidate proxy IDs")
	}
	if _, err := liveStore.db.ExecContext(ctx, "INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state) VALUES($1,$2::uuid,'active')", liveProxyID, liveAgentID); err != nil {
		t.Fatalf("grant live proxy to Agent: %v", err)
	}
	pool, err := liveStore.CreateAgentSourceCIDRPoolContext(ctx, "live-cidr-agent", "LAN-A", "192.168.50.0/24")
	if err != nil { t.Fatalf("create live Agent source pool: %v", err) }
	if _, err := liveStore.db.ExecContext(ctx, `
		INSERT INTO agent_proxy_source_allocations(agent_id,pool_id,proxy_id,source_cidr,allocation_mode,state)
		VALUES($1::uuid,$2,$3,'192.168.50.2/32'::cidr,'single','active')
	`, liveAgentID, pool.ID, liveProxyID); err != nil {
		t.Fatalf("seed live Agent source allocation: %v", err)
	}
	if _, err := liveStore.db.ExecContext(ctx, "INSERT INTO legacy_proxy_source_cidr_archive(proxy_id,proxy_name,source_cidr,active_binding_count,migration_state) VALUES($1,'shared-cidr-proxy','192.168.50.0/24',1,'review_required')", liveProxyID); err != nil {
		t.Fatalf("seed live legacy CIDR archive: %v", err)
	}

	if err := mergeLiveAgentSecurityState(ctx, liveStore.db.DB, candidateStore.db.DB); err != nil {
		t.Fatalf("merge live security and source routing state: %v", err)
	}
	var restoredAgentID string
	if err := candidateStore.db.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code='live-cidr-agent'").Scan(&restoredAgentID); err != nil {
		t.Fatalf("read restored Agent identity: %v", err)
	}
	var poolCount int
	if err := candidateStore.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_source_cidr_pools WHERE agent_id=$1::uuid AND name='LAN-A' AND source_cidr='192.168.50.0/24'::cidr", restoredAgentID).Scan(&poolCount); err != nil {
		t.Fatal(err)
	}
	if poolCount != 1 { t.Fatalf("restored pool count=%d, want 1", poolCount) }
	var restoredProxyID, restoredPoolID int64
	var restoredCIDR, restoredMode, restoredState string
	if err := candidateStore.db.QueryRowContext(ctx, `
		SELECT proxy_id,pool_id,source_cidr::text,allocation_mode,state
		  FROM agent_proxy_source_allocations
		 WHERE agent_id=$1::uuid AND state='active'
	`, restoredAgentID).Scan(&restoredProxyID, &restoredPoolID, &restoredCIDR, &restoredMode, &restoredState); err != nil {
		t.Fatalf("read restored source allocation: %v", err)
	}
	if restoredProxyID != candidateProxyID || restoredPoolID != pool.ID || restoredCIDR != "192.168.50.2/32" || restoredMode != "single" || restoredState != "active" {
		t.Fatalf("restored allocation mismatch: proxy=%d pool=%d cidr=%s mode=%s state=%s", restoredProxyID, restoredPoolID, restoredCIDR, restoredMode, restoredState)
	}
	var bindingCount int
	if err := candidateStore.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM proxy_agent_bindings WHERE agent_id=$1::uuid AND proxy_id=$2 AND state='active'", restoredAgentID, candidateProxyID).Scan(&bindingCount); err != nil {
		t.Fatal(err)
	}
	if bindingCount != 1 { t.Fatalf("restored active binding count=%d, want 1", bindingCount) }
	var archivedCIDR, archiveState string
	if err := candidateStore.db.QueryRowContext(ctx, "SELECT source_cidr,migration_state FROM legacy_proxy_source_cidr_archive WHERE proxy_id=$1", candidateProxyID).Scan(&archivedCIDR, &archiveState); err != nil {
		t.Fatalf("read restored legacy CIDR archive: %v", err)
	}
	if archivedCIDR != "192.168.50.0/24" || archiveState != "review_required" {
		t.Fatalf("restored legacy archive mismatch: cidr=%s state=%s", archivedCIDR, archiveState)
	}
}
