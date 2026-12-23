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
	liveStore, err := OpenStore(liveURL)
	if err != nil {
		t.Fatalf("open live source database: %v", err)
	}
	defer liveStore.db.Close()
	candidateStore, err := OpenStore(candidateURL)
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
