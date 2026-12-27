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

type restoreRecoveryFixture struct {
	admin *sql.DB
	cfg Config
	journal postgresRestoreJournal
	names []string
}

func newRestoreRecoveryFixture(t *testing.T, stage, shape string) *restoreRecoveryFixture {
	t.Helper()
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL restore recovery integration test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatalf("open PostgreSQL maintenance database: %v", err) }
	if err := admin.PingContext(ctx); err != nil { _ = admin.Close(); t.Fatalf("ping PostgreSQL maintenance database: %v", err) }

	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil { _ = admin.Close(); t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err) }
	owner := appURL.User.Username()
	target := "s5m_restore_recovery_" + randomHex(4)
	suffix := randomHex(8)
	candidate := target + "_restore_" + suffix
	retained := target + "_before_restore_" + suffix
	names := []string{target, candidate, retained}
	cleanup := func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		for _, name := range names {
			_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		}
		_ = admin.Close()
	}
	t.Cleanup(cleanup)

	create := func(name string) {
		t.Helper()
		if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" OWNER "+pgx.Identifier{owner}.Sanitize()); err != nil {
			t.Fatalf("create fixture database %s: %v", name, err)
		}
	}
	switch shape {
	case "target_and_candidate":
		create(target)
		create(candidate)
	case "candidate_and_retained":
		create(candidate)
		create(retained)
	case "promoted_target_and_retained":
		create(target)
		create(retained)
	case "completed_target_and_retained":
		create(target)
		create(retained)
	case "candidate_only_ambiguous":
		create(candidate)
	default:
		t.Fatalf("unknown recovery fixture shape %q", shape)
	}
	if stage == "original_connections_disabled" {
		if _, err := admin.ExecContext(ctx, "ALTER DATABASE "+pgx.Identifier{target}.Sanitize()+" WITH ALLOW_CONNECTIONS false"); err != nil { t.Fatal(err) }
	}
	if shape == "candidate_and_retained" || shape == "promoted_target_and_retained" || shape == "completed_target_and_retained" {
		if _, err := admin.ExecContext(ctx, "ALTER DATABASE "+pgx.Identifier{retained}.Sanitize()+" WITH ALLOW_CONNECTIONS false"); err != nil { t.Fatal(err) }
	}
	if shape == "promoted_target_and_retained" {
		if _, err := admin.ExecContext(ctx, "ALTER DATABASE "+pgx.Identifier{target}.Sanitize()+" WITH ALLOW_CONNECTIONS true"); err != nil { t.Fatal(err) }
	}

	targetURL, err := postgresDatabaseURL(appURLRaw, target)
	if err != nil { t.Fatalf("build target application URL: %v", err) }
	backupDir := t.TempDir()
	journal := postgresRestoreJournal{
		Version: postgresRestoreJournalVersion,
		TargetDatabase: target,
		AppUsername: owner,
		CandidateDatabase: candidate,
		RetainedDatabase: retained,
		Stage: stage,
		UpdatedAt: time.Now().UTC(),
	}
	if err := writePostgresRestoreJournal(backupDir, journal); err != nil { t.Fatalf("write recovery journal: %v", err) }
	return &restoreRecoveryFixture{
		admin: admin,
		cfg: Config{DatabaseURL: targetURL, DatabaseAdminURL: adminURL, BackupDir: backupDir},
		journal: journal,
		names: names,
	}
}

func (f *restoreRecoveryFixture) exists(t *testing.T, name string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var exists bool
	if err := f.admin.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&exists); err != nil {
		t.Fatalf("inspect fixture database %s: %v", name, err)
	}
	return exists
}

func (f *restoreRecoveryFixture) allowConnections(t *testing.T, name string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var allowed bool
	if err := f.admin.QueryRowContext(ctx, "SELECT datallowconn FROM pg_database WHERE datname=$1", name).Scan(&allowed); err != nil {
		t.Fatalf("read connection state for %s: %v", name, err)
	}
	return allowed
}

func TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates(t *testing.T) {
	cases := []struct {
		stage string
		shape string
		wantTarget, wantCandidate, wantRetained bool
	}{
		{stage: "prepared", shape: "target_and_candidate", wantTarget: true, wantCandidate: true},
		{stage: "original_connections_disabled", shape: "target_and_candidate", wantTarget: true, wantCandidate: true},
		{stage: "original_renamed", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true},
		{stage: "security_state_merged", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true},
		{stage: "candidate_promoted", shape: "promoted_target_and_retained", wantTarget: true, wantCandidate: true},
		{stage: "rollback_started", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true},
		{stage: "store_reopened", shape: "completed_target_and_retained", wantTarget: true, wantRetained: true},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			fixture := newRestoreRecoveryFixture(t, tc.stage, tc.shape)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg); err != nil {
				t.Fatalf("reconcile simulated process-restart state: %v", err)
			}
			if got := fixture.exists(t, fixture.journal.TargetDatabase); got != tc.wantTarget { t.Fatalf("target exists=%t, want %t", got, tc.wantTarget) }
			if got := fixture.exists(t, fixture.journal.CandidateDatabase); got != tc.wantCandidate { t.Fatalf("candidate exists=%t, want %t", got, tc.wantCandidate) }
			if got := fixture.exists(t, fixture.journal.RetainedDatabase); got != tc.wantRetained { t.Fatalf("retained exists=%t, want %t", got, tc.wantRetained) }
			journal, err := readPostgresRestoreJournal(fixture.cfg.BackupDir)
			if err != nil || journal != nil { t.Fatalf("journal after successful reconciliation=%#v err=%v; want removed", journal, err) }
			if !fixture.allowConnections(t, fixture.journal.TargetDatabase) { t.Fatal("recovered target database still rejects connections") }
			// A second startup after the successful reconciliation must be a no-op.
			if err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg); err != nil { t.Fatalf("second startup after recovery: %v", err) }
		})
	}
}

func TestPostgresRestoreRecoveryKeepsAmbiguousCatalogFailClosed(t *testing.T) {
	fixture := newRestoreRecoveryFixture(t, "original_renamed", "candidate_only_ambiguous")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg)
	if err == nil || !strings.Contains(err.Error(), "拒绝启动") {
		t.Fatalf("ambiguous recovery error=%v, want fail-closed rejection", err)
	}
	if fixture.exists(t, fixture.journal.TargetDatabase) { t.Fatal("ambiguous recovery unexpectedly created the target database") }
	if !fixture.exists(t, fixture.journal.CandidateDatabase) { t.Fatal("ambiguous recovery removed the candidate database") }
	if fixture.exists(t, fixture.journal.RetainedDatabase) { t.Fatal("ambiguous recovery unexpectedly created the retained database") }
	journal, readErr := readPostgresRestoreJournal(fixture.cfg.BackupDir)
	if readErr != nil || journal == nil { t.Fatalf("ambiguous recovery journal=%#v err=%v; want preserved journal", journal, readErr) }
	if !errors.Is(ctx.Err(), nil) { t.Fatal("unexpected recovery context state") }
}
