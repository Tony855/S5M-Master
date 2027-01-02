package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type restoreRecoveryFixture struct {
	admin *sql.DB
	cfg Config
	journal postgresRestoreJournal
	adminURL string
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
		databaseURL, err := postgresDatabaseURL(adminURL, name)
		if err != nil { t.Fatalf("build marker database URL for %s: %v", name, err) }
		markerDB, err := sql.Open("pgx", databaseURL)
		if err != nil { t.Fatalf("open marker database %s: %v", name, err) }
		markerDB.SetMaxOpenConns(1)
		markerDB.SetMaxIdleConns(0)
		defer markerDB.Close()
		if err := markerDB.PingContext(ctx); err != nil { t.Fatalf("ping marker database %s: %v", name, err) }
		if _, err := markerDB.ExecContext(ctx, "CREATE TABLE s5m_restore_recovery_marker (value TEXT NOT NULL)"); err != nil {
			t.Fatalf("create marker table in %s: %v", name, err)
		}
		marker := "restored-candidate"
		if name == target {
			marker = "original-target"
			if shape == "promoted_target_and_retained" || shape == "completed_target_and_retained" { marker = "promoted-candidate" }
		} else if name == retained {
			marker = "original-retained"
		}
		if _, err := markerDB.ExecContext(ctx, "INSERT INTO s5m_restore_recovery_marker(value) VALUES($1)", marker); err != nil {
			t.Fatalf("insert marker in %s: %v", name, err)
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
	if shape == "candidate_and_retained" || shape == "promoted_target_and_retained" {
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
		adminURL: adminURL,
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


func (f *restoreRecoveryFixture) marker(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	databaseURL, err := postgresDatabaseURL(f.adminURL, name)
	if err != nil { t.Fatalf("build marker URL for %s: %v", name, err) }
	db, err := sql.Open("pgx", databaseURL)
	if err != nil { t.Fatalf("open marker database %s: %v", name, err) }
	defer db.Close()
	var marker string
	if err := db.QueryRowContext(ctx, "SELECT value FROM s5m_restore_recovery_marker").Scan(&marker); err != nil {
		t.Fatalf("read marker from %s: %v", name, err)
	}
	return marker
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

func (f *restoreRecoveryFixture) waitForNoFixtureConnections(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		var active int
		if err := f.admin.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname = ANY($1::text[]) AND pid <> pg_backend_pid()
		`, pqTextArray(f.names)).Scan(&active); err != nil {
			t.Fatalf("inspect fixture database connections after subprocess exit: %v", err)
		}
		if active == 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("fixture database connections did not drain after child process exit (active=%d)", active)
		case <-ticker.C:
		}
	}
}

func (f *restoreRecoveryFixture) describeDatabaseConnections(t *testing.T, database string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, err := f.admin.QueryContext(ctx, `
		SELECT pid, backend_type, usename, application_name, state, wait_event_type, wait_event
		FROM pg_stat_activity
		WHERE datname = $1 AND pid <> pg_backend_pid()
		ORDER BY pid
	`, database)
	if err != nil {
		return "diagnostic query failed: " + err.Error()
	}
	defer rows.Close()
	var sessions []string
	for rows.Next() {
		var pid int
		var backendType, username, applicationName, state, waitEventType, waitEvent sql.NullString
		if err := rows.Scan(&pid, &backendType, &username, &applicationName, &state, &waitEventType, &waitEvent); err != nil {
			return "diagnostic scan failed: " + err.Error()
		}
		sessions = append(sessions, fmt.Sprintf("pid=%d type=%s user=%s app=%s state=%s wait=%s/%s",
			pid, backendType.String, username.String, applicationName.String, state.String, waitEventType.String, waitEvent.String))
	}
	if err := rows.Err(); err != nil {
		return "diagnostic iteration failed: " + err.Error()
	}
	if len(sessions) == 0 {
		return "none (session exited before diagnostics)"
	}
	return strings.Join(sessions, "; ")
}

func TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates(t *testing.T) {
	cases := []struct {
		stage string
		shape string
		wantTarget, wantCandidate, wantRetained bool
		wantTargetMarker, wantCandidateMarker, wantRetainedMarker string
	}{
		{stage: "prepared", shape: "target_and_candidate", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "original_connections_disabled", shape: "target_and_candidate", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "original_renamed", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-retained", wantCandidateMarker: "restored-candidate"},
		{stage: "security_state_merged", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-retained", wantCandidateMarker: "restored-candidate"},
		{stage: "candidate_promoted", shape: "promoted_target_and_retained", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-retained", wantCandidateMarker: "promoted-candidate"},
		{stage: "rollback_started", shape: "candidate_and_retained", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-retained", wantCandidateMarker: "restored-candidate"},
		{stage: "rollback_started", shape: "target_and_candidate", wantTarget: true, wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "store_reopened", shape: "completed_target_and_retained", wantTarget: true, wantRetained: true, wantTargetMarker: "promoted-candidate", wantRetainedMarker: "original-retained"},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			fixture := newRestoreRecoveryFixture(t, tc.stage, tc.shape)
			// Fixture setup closes each marker DB pool; wait until PostgreSQL
			// has observed all of those connections draining before recovery.
			fixture.waitForNoFixtureConnections(t)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg); err != nil {
				diagnostics := fixture.describeDatabaseConnections(t, fixture.journal.RetainedDatabase)
				t.Fatalf("reconcile simulated process-restart state: %v; retained database sessions: %s", err, diagnostics)
			}
			if got := fixture.exists(t, fixture.journal.TargetDatabase); got != tc.wantTarget { t.Fatalf("target exists=%t, want %t", got, tc.wantTarget) }
			if got := fixture.exists(t, fixture.journal.CandidateDatabase); got != tc.wantCandidate { t.Fatalf("candidate exists=%t, want %t", got, tc.wantCandidate) }
			if got := fixture.exists(t, fixture.journal.RetainedDatabase); got != tc.wantRetained { t.Fatalf("retained exists=%t, want %t", got, tc.wantRetained) }
			journal, err := readPostgresRestoreJournal(fixture.cfg.BackupDir)
			if err != nil || journal != nil { t.Fatalf("journal after successful reconciliation=%#v err=%v; want removed", journal, err) }
			if !fixture.allowConnections(t, fixture.journal.TargetDatabase) { t.Fatal("recovered target database still rejects connections") }
			if got := fixture.marker(t, fixture.journal.TargetDatabase); got != tc.wantTargetMarker {
				t.Fatalf("target data marker=%q, want %q", got, tc.wantTargetMarker)
			}
			if tc.wantCandidate {
				if got := fixture.marker(t, fixture.journal.CandidateDatabase); got != tc.wantCandidateMarker {
					t.Fatalf("candidate data marker=%q, want %q", got, tc.wantCandidateMarker)
				}
			}
			if tc.wantRetained {
				if got := fixture.marker(t, fixture.journal.RetainedDatabase); got != tc.wantRetainedMarker {
					t.Fatalf("retained data marker=%q, want %q", got, tc.wantRetainedMarker)
				}
			}
			// A second startup after the successful reconciliation must be a no-op.
			fixture.waitForNoFixtureConnections(t)
			if err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg); err != nil { t.Fatalf("second startup after recovery: %v", err) }
		})
	}
}


func TestPostgresRestoreRecoverySurvivesSubprocessCrashAtPersistedStages(t *testing.T) {
	cases := []struct {
		stage string
		wantCandidate bool
		wantRetained bool
		wantTargetMarker, wantCandidateMarker, wantRetainedMarker string
	}{
		{stage: "prepared", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "original_connections_disabled", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "original_renamed", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "security_state_merged", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "candidate_promoted", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "rollback_started", wantCandidate: true, wantTargetMarker: "original-target", wantCandidateMarker: "restored-candidate"},
		{stage: "store_reopened", wantRetained: true, wantTargetMarker: "restored-candidate", wantRetainedMarker: "original-target"},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			fixture := newRestoreRecoveryFixture(t, "prepared", "target_and_candidate")
			if err := os.Remove(postgresRestoreJournalPath(fixture.cfg.BackupDir)); err != nil {
				t.Fatalf("remove parent-process journal before crash helper: %v", err)
			}
			journalJSON, err := json.Marshal(fixture.journal)
			if err != nil { t.Fatalf("marshal crash-helper journal: %v", err) }
			cmd := exec.Command(os.Args[0], "-test.run=^TestPostgresRestoreRecoveryCrashHelper$")
			cmd.Env = append(os.Environ(),
				"S5M_RESTORE_CRASH_HELPER=1",
				"S5M_RESTORE_CRASH_STAGE="+tc.stage,
				"S5M_RESTORE_CRASH_BACKUP_DIR="+fixture.cfg.BackupDir,
				"S5M_RESTORE_CRASH_ADMIN_URL="+fixture.cfg.DatabaseAdminURL,
				"S5M_RESTORE_CRASH_APP_URL="+fixture.cfg.DatabaseURL,
				"S5M_RESTORE_CRASH_JOURNAL="+string(journalJSON),
			)
			output, childErr := cmd.CombinedOutput()
			exitErr, ok := childErr.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 73 {
				t.Fatalf("crash helper exit=%v, want deliberate process exit 73; output=%s", childErr, output)
			}
			fixture.waitForNoFixtureConnections(t)

			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg); err != nil {
				t.Fatalf("reconcile PostgreSQL catalog after child process exit: %v", err)
			}
			if !fixture.exists(t, fixture.journal.TargetDatabase) { t.Fatal("recovery did not leave the application target database") }
			if got := fixture.exists(t, fixture.journal.CandidateDatabase); got != tc.wantCandidate {
				t.Fatalf("candidate exists=%t, want %t after %s restart", got, tc.wantCandidate, tc.stage)
			}
			if got := fixture.exists(t, fixture.journal.RetainedDatabase); got != tc.wantRetained {
				t.Fatalf("retained exists=%t, want %t after %s restart", got, tc.wantRetained, tc.stage)
			}
			if !fixture.allowConnections(t, fixture.journal.TargetDatabase) {
				t.Fatal("recovered target database does not allow connections")
			}
			if got := fixture.marker(t, fixture.journal.TargetDatabase); got != tc.wantTargetMarker {
				t.Fatalf("target data marker=%q, want %q after %s restart", got, tc.wantTargetMarker, tc.stage)
			}
			if tc.wantCandidate {
				if got := fixture.marker(t, fixture.journal.CandidateDatabase); got != tc.wantCandidateMarker {
					t.Fatalf("candidate data marker=%q, want %q after %s restart", got, tc.wantCandidateMarker, tc.stage)
				}
			}
			if tc.wantRetained {
				if got := fixture.marker(t, fixture.journal.RetainedDatabase); got != tc.wantRetainedMarker {
					t.Fatalf("retained data marker=%q, want %q after %s restart", got, tc.wantRetainedMarker, tc.stage)
				}
			}
			journal, err := readPostgresRestoreJournal(fixture.cfg.BackupDir)
			if err != nil || journal != nil { t.Fatalf("journal after process-restart recovery=%#v err=%v; want removed", journal, err) }
		})
	}
}

// TestPostgresRestoreRecoveryCrashHelper is run only as a child process by the
// PG17 integration test above. os.Exit deliberately bypasses Go test cleanup so
// the parent verifies the durable journal and PostgreSQL catalog after a real
// process boundary, not merely after returning from a helper function.
func TestPostgresRestoreRecoveryCrashHelper(t *testing.T) {
	if os.Getenv("S5M_RESTORE_CRASH_HELPER") != "1" { return }
	var journal postgresRestoreJournal
	if err := json.Unmarshal([]byte(os.Getenv("S5M_RESTORE_CRASH_JOURNAL")), &journal); err != nil { t.Fatalf("decode crash-helper journal: %v", err) }
	backupDir := os.Getenv("S5M_RESTORE_CRASH_BACKUP_DIR")
	adminURL := os.Getenv("S5M_RESTORE_CRASH_ADMIN_URL")
	appURL := os.Getenv("S5M_RESTORE_CRASH_APP_URL")
	stage := os.Getenv("S5M_RESTORE_CRASH_STAGE")
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatalf("open crash-helper maintenance database: %v", err) }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := admin.PingContext(ctx); err != nil { t.Fatalf("ping crash-helper maintenance database: %v", err) }
	persist := func(next string) {
		t.Helper()
		journal.Stage = next
		journal.UpdatedAt = time.Now().UTC()
		if err := writePostgresRestoreJournal(backupDir, journal); err != nil { t.Fatalf("persist %s journal: %v", next, err) }
	}
	execSQL := func(statement string) {
		t.Helper()
		if _, err := admin.ExecContext(ctx, statement); err != nil { t.Fatalf("execute simulated restore phase %q: %v", statement, err) }
	}
	target := pgx.Identifier{journal.TargetDatabase}.Sanitize()
	candidate := pgx.Identifier{journal.CandidateDatabase}.Sanitize()
	retained := pgx.Identifier{journal.RetainedDatabase}.Sanitize()

	persist("prepared")
	if stage == "prepared" { _ = admin.Close(); os.Exit(73) }
	execSQL("ALTER DATABASE " + target + " WITH ALLOW_CONNECTIONS false")
	persist("original_connections_disabled")
	if stage == "original_connections_disabled" { _ = admin.Close(); os.Exit(73) }
	execSQL("ALTER DATABASE " + target + " RENAME TO " + retained)
	persist("original_renamed")
	if stage == "original_renamed" { _ = admin.Close(); os.Exit(73) }
	persist("security_state_merged")
	if stage == "security_state_merged" { _ = admin.Close(); os.Exit(73) }
	execSQL("ALTER DATABASE " + candidate + " RENAME TO " + target)
	execSQL("ALTER DATABASE " + target + " WITH ALLOW_CONNECTIONS true")
	persist("candidate_promoted")
	if stage == "candidate_promoted" { _ = admin.Close(); os.Exit(73) }
	if stage == "rollback_started" {
		// Simulate a process crash after rollback intent is durable but before
		// any compensating rename has run. Startup must restore the retained
		// original and preserve the rejected candidate under its own name.
		persist("rollback_started")
		_ = admin.Close()
		os.Exit(73)
	}
	execSQL("ALTER DATABASE " + retained + " WITH ALLOW_CONNECTIONS true")
	probe, err := sql.Open("pgx", appURL)
	if err != nil { t.Fatalf("open promoted target as application user: %v", err) }
	if err := probe.PingContext(ctx); err != nil { t.Fatalf("ping promoted target as application user: %v", err) }
	_ = probe.Close()
	persist("store_reopened")
	if stage == "store_reopened" { _ = admin.Close(); os.Exit(73) }
	t.Fatalf("unsupported crash stage %q", stage)
}

func TestPostgresRestoreRollbackPermissionFailuresKeepStoreClosedAndDatabasesIntact(t *testing.T) {
	fixture := newRestoreRecoveryFixture(t, "candidate_promoted", "promoted_target_and_retained")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	adminURL, err := url.Parse(fixture.adminURL)
	if err != nil {
		t.Fatalf("parse maintenance URL: %v", err)
	}
	maintenanceDB := strings.TrimPrefix(adminURL.Path, "/")
	role := "s5m_restore_denied_" + randomHex(4)
	password := "test-only-" + randomHex(8)
	roleIdent := pgx.Identifier{role}.Sanitize()
	if _, err := fixture.admin.ExecContext(ctx, "CREATE ROLE "+roleIdent+" LOGIN PASSWORD '"+password+"'"); err != nil {
		t.Fatalf("create restricted recovery role: %v", err)
	}
	defer func() {
		_, _ = fixture.admin.ExecContext(context.Background(), "REVOKE CONNECT ON DATABASE "+pgx.Identifier{maintenanceDB}.Sanitize()+" FROM "+roleIdent)
		_, _ = fixture.admin.ExecContext(context.Background(), "DROP ROLE IF EXISTS "+roleIdent)
	}()
	if _, err := fixture.admin.ExecContext(ctx, "GRANT CONNECT ON DATABASE "+pgx.Identifier{maintenanceDB}.Sanitize()+" TO "+roleIdent); err != nil {
		t.Fatalf("grant maintenance database connect: %v", err)
	}

	restrictedURL := *adminURL
	restrictedURL.User = url.UserPassword(role, password)
	restrictedDB, err := sql.Open("pgx", restrictedURL.String())
	if err != nil {
		t.Fatalf("open restricted maintenance connection: %v", err)
	}
	defer restrictedDB.Close()
	conn, err := restrictedDB.Conn(ctx)
	if err != nil {
		t.Fatalf("acquire restricted maintenance connection: %v", err)
	}
	defer conn.Close()

	steps := []postgresRestoreRecoveryStep{
		{
			stage: "disable target database",
			statement: "ALTER DATABASE " + pgx.Identifier{fixture.journal.TargetDatabase}.Sanitize() + " WITH ALLOW_CONNECTIONS false",
		},
		{
			stage: "rename retained database",
			statement: "ALTER DATABASE " + pgx.Identifier{fixture.journal.RetainedDatabase}.Sanitize() + " RENAME TO " + pgx.Identifier{fixture.journal.TargetDatabase + "_denied"}.Sanitize(),
		},
	}
	reopened := false
	err = rollbackPostgresRestore(
		func(stage, statement string) error {
			_, execErr := execPostgresRestoreRecovery(conn, statement)
			return execErr
		},
		func() error {
			reopened = true
			return nil
		},
		steps...,
	)
	if err == nil || !strings.Contains(err.Error(), "must be owner") {
		t.Fatalf("rollback error=%v, want PostgreSQL ownership failures", err)
	}
	if reopened {
		t.Fatal("runtime Store reopened after PostgreSQL rejected recovery statements")
	}
	if !fixture.exists(t, fixture.journal.TargetDatabase) || !fixture.exists(t, fixture.journal.RetainedDatabase) {
		t.Fatal("restricted rollback altered or removed a protected database")
	}
	if !fixture.allowConnections(t, fixture.journal.TargetDatabase) {
		t.Fatal("restricted rollback disabled connections on the production target")
	}
	journal, readErr := readPostgresRestoreJournal(fixture.cfg.BackupDir)
	if readErr != nil || journal == nil {
		t.Fatalf("journal after permission-denied rollback=%#v err=%v; want preserved journal", journal, readErr)
	}
}

func TestPostgresRestoreRecoveryKeepsAmbiguousCatalogFailClosed(t *testing.T) {
	cases := []struct {
		name, stage, shape string
		wantTarget, wantCandidate, wantRetained bool
	}{
		{name: "missing original database", stage: "original_renamed", shape: "candidate_only_ambiguous", wantCandidate: true},
		{name: "candidate promoted stage without retained original", stage: "candidate_promoted", shape: "target_and_candidate", wantTarget: true, wantCandidate: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newRestoreRecoveryFixture(t, tc.stage, tc.shape)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			err := inspectPendingPostgresRestoreJournal(ctx, fixture.cfg)
			if err == nil || !strings.Contains(err.Error(), "拒绝启动") {
				t.Fatalf("ambiguous recovery error=%v, want fail-closed rejection", err)
			}
			if got := fixture.exists(t, fixture.journal.TargetDatabase); got != tc.wantTarget {
				t.Fatalf("target exists=%t, want %t; recovery must not alter ambiguous catalog", got, tc.wantTarget)
			}
			if got := fixture.exists(t, fixture.journal.CandidateDatabase); got != tc.wantCandidate {
				t.Fatalf("candidate exists=%t, want %t; recovery must preserve ambiguous catalog", got, tc.wantCandidate)
			}
			if got := fixture.exists(t, fixture.journal.RetainedDatabase); got != tc.wantRetained {
				t.Fatalf("retained exists=%t, want %t; recovery must preserve ambiguous catalog", got, tc.wantRetained)
			}
			if tc.wantTarget {
				if got := fixture.marker(t, fixture.journal.TargetDatabase); got != "original-target" {
					t.Fatalf("ambiguous target marker changed to %q", got)
				}
			}
			if tc.wantCandidate {
				if got := fixture.marker(t, fixture.journal.CandidateDatabase); got != "restored-candidate" {
					t.Fatalf("ambiguous candidate marker changed to %q", got)
				}
			}
			journal, readErr := readPostgresRestoreJournal(fixture.cfg.BackupDir)
			if readErr != nil || journal == nil {
				t.Fatalf("ambiguous recovery journal=%#v err=%v; want preserved journal", journal, readErr)
			}
		})
	}
}

func TestPostgresRestoreRecoveryRefusesActiveDatabaseConnections(t *testing.T) {
	cases := []struct {
		name, stage, shape, activeDatabase string
		enableActiveDatabase              bool
	}{
		{
			name:           "active original target before rename",
			stage:          "prepared",
			shape:          "target_and_candidate",
			activeDatabase: "target",
		},
		{
			name:                 "active retained original before rollback",
			stage:                "candidate_promoted",
			shape:                "promoted_target_and_retained",
			activeDatabase:       "retained",
			enableActiveDatabase: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newRestoreRecoveryFixture(t, tc.stage, tc.shape)
			activeName := fixture.journal.TargetDatabase
			if tc.activeDatabase == "retained" {
				activeName = fixture.journal.RetainedDatabase
			}
			if tc.enableActiveDatabase {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if _, err := fixture.admin.ExecContext(ctx,
					"ALTER DATABASE "+pgx.Identifier{activeName}.Sanitize()+" WITH ALLOW_CONNECTIONS true"); err != nil {
					t.Fatalf("enable active fixture database: %v", err)
				}
			}
			activeURL, err := postgresDatabaseURL(fixture.adminURL, activeName)
			if err != nil {
				t.Fatalf("build active connection URL: %v", err)
			}
			activeDB, err := sql.Open("pgx", activeURL)
			if err != nil {
				t.Fatalf("open active fixture database: %v", err)
			}
			defer activeDB.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := activeDB.PingContext(ctx); err != nil {
				t.Fatalf("establish active fixture connection: %v", err)
			}

			initialStates := make(map[string]bool, len(fixture.names))
			for _, name := range fixture.names {
				initialStates[name] = fixture.exists(t, name)
			}
			err = inspectPendingPostgresRestoreJournal(ctx, fixture.cfg)
			if err == nil || !strings.Contains(err.Error(), "活动连接") {
				t.Fatalf("recovery error=%v, want active-connection fail-closed rejection", err)
			}
			journal, readErr := readPostgresRestoreJournal(fixture.cfg.BackupDir)
			if readErr != nil || journal == nil {
				t.Fatalf("journal after active-connection rejection=%#v err=%v; want preserved journal", journal, readErr)
			}
			for _, name := range fixture.names {
				if got := fixture.exists(t, name); got != initialStates[name] {
					t.Errorf("database %s exists=%t after rejection, want original state %t", name, got, initialStates[name])
				}
			}
			if tc.activeDatabase == "target" {
				if got := fixture.marker(t, fixture.journal.TargetDatabase); got != "original-target" {
					t.Fatalf("active target marker changed to %q", got)
				}
			} else if got := readRestoreRecoveryMarkerPreservingAllowConnections(t, fixture, fixture.journal.RetainedDatabase); got != "original-retained" {
				t.Fatalf("active retained marker changed to %q", got)
			}
		})
	}
}




func readRestoreRecoveryMarkerPreservingAllowConnections(t *testing.T, fixture *restoreRecoveryFixture, database string) string {
	t.Helper()
	if fixture.allowConnections(t, database) {
		return fixture.marker(t, database)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := fixture.admin.ExecContext(ctx,
		"ALTER DATABASE "+pgx.Identifier{database}.Sanitize()+" WITH ALLOW_CONNECTIONS true"); err != nil {
		t.Fatalf("temporarily enable marker database %s: %v", database, err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := fixture.admin.ExecContext(cleanupCtx,
			"ALTER DATABASE "+pgx.Identifier{database}.Sanitize()+" WITH ALLOW_CONNECTIONS false"); err != nil {
			t.Errorf("restore disabled connection state for marker database %s: %v", database, err)
		}
	}()
	return fixture.marker(t, database)
}

func assertPromotedRestoreFixtureUnchanged(t *testing.T, fixture *restoreRecoveryFixture) {
	t.Helper()
	if !fixture.exists(t, fixture.journal.TargetDatabase) {
		t.Fatal("promoted target database disappeared after failed recovery")
	}
	if fixture.exists(t, fixture.journal.CandidateDatabase) {
		t.Fatal("candidate database unexpectedly appeared after failed recovery")
	}
	if !fixture.exists(t, fixture.journal.RetainedDatabase) {
		t.Fatal("retained original database disappeared after failed recovery")
	}
	if !fixture.allowConnections(t, fixture.journal.TargetDatabase) {
		t.Fatal("promoted target connection state changed after failed recovery")
	}
	if fixture.allowConnections(t, fixture.journal.RetainedDatabase) {
		t.Fatal("retained original connection state changed after failed recovery")
	}
	if got := fixture.marker(t, fixture.journal.TargetDatabase); got != "promoted-candidate" {
		t.Fatalf("promoted target marker=%q, want promoted-candidate", got)
	}
	if got := readRestoreRecoveryMarkerPreservingAllowConnections(t, fixture, fixture.journal.RetainedDatabase); got != "original-retained" {
		t.Fatalf("retained original marker=%q, want original-retained", got)
	}
	journal, err := readPostgresRestoreJournal(fixture.cfg.BackupDir)
	if err != nil || journal == nil {
		t.Fatalf("journal after failed recovery=%#v err=%v; want the original durable journal", journal, err)
	}
	if journal.Version != fixture.journal.Version ||
		journal.TargetDatabase != fixture.journal.TargetDatabase ||
		journal.AppUsername != fixture.journal.AppUsername ||
		journal.CandidateDatabase != fixture.journal.CandidateDatabase ||
		journal.RetainedDatabase != fixture.journal.RetainedDatabase ||
		journal.Stage != fixture.journal.Stage ||
		!journal.UpdatedAt.Equal(fixture.journal.UpdatedAt) {
		t.Fatalf("journal after failed recovery=%#v; want unchanged journal %#v", journal, fixture.journal)
	}
}

func TestPostgresRestoreRecoveryCancellationPreservesJournalAndCatalog(t *testing.T) {
	lockCtx, cancelLock := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelLock()
	recoveryCtx, cancelRecovery := context.WithCancel(context.Background())
	defer cancelRecovery()
	fixture := newRestoreRecoveryFixture(t, "candidate_promoted", "promoted_target_and_retained")

	conn, release, err := acquirePostgresRestoreLock(lockCtx, fixture.admin, fixture.journal.TargetDatabase)
	if err != nil {
		t.Fatalf("acquire restore recovery lock: %v", err)
	}
	defer release()

	states, err := readPostgresRestoreDatabaseStates(lockCtx, postgresRestoreSQLCatalogQueryer{conn: conn}, fixture.names)
	if err != nil {
		t.Fatalf("read catalog before cancellation: %v", err)
	}
	cancelRecovery()

	err = reconcilePendingPostgresRestoreCatalog(recoveryCtx, conn, fixture.cfg, fixture.journal, states)
	if err == nil || !strings.Contains(err.Error(), "拒绝自动恢复") {
		t.Fatalf("recovery error=%v, want cancellation to abort recovery fail-closed", err)
	}
	assertPromotedRestoreFixtureUnchanged(t, fixture)
}

func TestPostgresRestoreRecoveryMaintenanceConnectionLossPreservesJournalAndCatalog(t *testing.T) {
	fixture := newRestoreRecoveryFixture(t, "candidate_promoted", "promoted_target_and_retained")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn, _, err := acquirePostgresRestoreLock(ctx, fixture.admin, fixture.journal.TargetDatabase)
	if err != nil {
		t.Fatalf("acquire restore recovery lock: %v", err)
	}
	defer conn.Close()

	states, err := readPostgresRestoreDatabaseStates(ctx, postgresRestoreSQLCatalogQueryer{conn: conn}, fixture.names)
	if err != nil {
		t.Fatalf("read catalog before maintenance connection loss: %v", err)
	}
	var backendPID int
	if err := conn.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&backendPID); err != nil {
		t.Fatalf("read maintenance backend PID: %v", err)
	}
	var terminated bool
	if err := fixture.admin.QueryRowContext(ctx, "SELECT pg_terminate_backend($1)", backendPID).Scan(&terminated); err != nil {
		t.Fatalf("terminate maintenance backend: %v", err)
	}
	if !terminated {
		t.Fatal("PostgreSQL did not terminate the recovery maintenance backend")
	}

	err = reconcilePendingPostgresRestoreCatalog(ctx, conn, fixture.cfg, fixture.journal, states)
	if err == nil {
		t.Fatal("recovery unexpectedly continued after its maintenance connection was terminated")
	}
	assertPromotedRestoreFixtureUnchanged(t, fixture)
}


func TestPostgresRestoreRecoveryRejectsStaleCatalogSnapshot(t *testing.T) {
	fixture := newRestoreRecoveryFixture(t, "candidate_promoted", "promoted_target_and_retained")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	conn, release, err := acquirePostgresRestoreLock(ctx, fixture.admin, fixture.journal.TargetDatabase)
	if err != nil {
		t.Fatalf("acquire restore recovery lock: %v", err)
	}
	defer release()

	states, err := readPostgresRestoreDatabaseStates(ctx, postgresRestoreSQLCatalogQueryer{conn: conn}, fixture.names)
	if err != nil {
		t.Fatalf("read catalog before external state change: %v", err)
	}

	// Simulate an out-of-band administrator changing the catalog after the
	// recovery snapshot was read. The recovery coordinator must not treat the
	// stale snapshot as authority to rename or clear the journal.
	if _, err := fixture.admin.ExecContext(ctx,
		"ALTER DATABASE "+pgx.Identifier{fixture.journal.TargetDatabase}.Sanitize()+
			" RENAME TO "+pgx.Identifier{fixture.journal.CandidateDatabase}.Sanitize()); err != nil {
		t.Fatalf("simulate external catalog rename after snapshot: %v", err)
	}

	err = reconcilePendingPostgresRestoreCatalog(ctx, conn, fixture.cfg, fixture.journal, states)
	if err == nil {
		t.Fatal("recovery unexpectedly accepted a stale catalog snapshot after an external rename")
	}
	if fixture.exists(t, fixture.journal.TargetDatabase) {
		t.Fatal("stale-snapshot recovery unexpectedly recreated or retained the old target name")
	}
	if !fixture.exists(t, fixture.journal.CandidateDatabase) {
		t.Fatal("external rename target disappeared after stale-snapshot recovery")
	}
	if !fixture.exists(t, fixture.journal.RetainedDatabase) {
		t.Fatal("retained original database disappeared after stale-snapshot recovery")
	}
	if !fixture.allowConnections(t, fixture.journal.CandidateDatabase) {
		t.Fatal("candidate database connection state changed after stale-snapshot rejection")
	}
	if fixture.allowConnections(t, fixture.journal.RetainedDatabase) {
		t.Fatal("retained database connection state changed after stale-snapshot rejection")
	}
	if got := fixture.marker(t, fixture.journal.CandidateDatabase); got != "promoted-candidate" {
		t.Fatalf("candidate marker=%q, want promoted-candidate", got)
	}
	if got := readRestoreRecoveryMarkerPreservingAllowConnections(t, fixture, fixture.journal.RetainedDatabase); got != "original-retained" {
		t.Fatalf("retained marker=%q, want original-retained", got)
	}
	journal, err := readPostgresRestoreJournal(fixture.cfg.BackupDir)
	if err != nil || journal == nil {
		t.Fatalf("journal after stale-snapshot rejection=%#v err=%v; want preserved journal", journal, err)
	}
	if journal.Version != fixture.journal.Version ||
		journal.TargetDatabase != fixture.journal.TargetDatabase ||
		journal.AppUsername != fixture.journal.AppUsername ||
		journal.CandidateDatabase != fixture.journal.CandidateDatabase ||
		journal.RetainedDatabase != fixture.journal.RetainedDatabase ||
		journal.Stage != fixture.journal.Stage ||
		!journal.UpdatedAt.Equal(fixture.journal.UpdatedAt) {
		t.Fatalf("journal after stale-snapshot rejection=%#v; want unchanged journal %#v", journal, fixture.journal)
	}
}
