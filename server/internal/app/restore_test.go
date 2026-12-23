package app

import (
	"bytes"
	"encoding/json"
	"context"
	"database/sql"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func restoreRequest(t *testing.T, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "backup.dump")
	if err != nil { t.Fatalf("CreateFormFile: %v", err) }
	if _, err := part.Write(data); err != nil { t.Fatalf("write multipart file: %v", err) }
	if err := writer.Close(); err != nil { t.Fatalf("close multipart writer: %v", err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/restore", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	admin := &User{Username: "admin", Role: "admin", Enabled: true}
	return req.WithContext(context.WithValue(req.Context(), userKey, admin))
}

func TestRestoreBackupRejectsInvalidPostgresArchive(t *testing.T) {
	app := &App{cfg: Config{BackupDir: t.TempDir()}}
	rec := httptest.NewRecorder()
	app.handleRestoreBackup(rec, restoreRequest(t, []byte("not a PostgreSQL custom-format archive")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want invalid archive 400", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "custom-format") {
		t.Fatalf("unexpected error response: %s", rec.Body.String())
	}
}

func TestPostgresDatabaseURLReplacesDatabaseName(t *testing.T) {
	got, err := postgresDatabaseURL("postgres://app:secret@127.0.0.1:5432/s5m_master?sslmode=disable", "s5m_restore_123")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(got, "/s5m_restore_123?") || !strings.Contains(got, "sslmode=disable") {
		t.Fatalf("unexpected database URL: %s", got)
	}
}

func TestPostgresURLPartsAndCLISecretRedaction(t *testing.T) {
	name, user, _, err := postgresURLParts("postgres://app:topsecret@db.example:5432/s5m_master?sslmode=require")
	if err != nil { t.Fatal(err) }
	if name != "s5m_master" || user != "app" { t.Fatalf("parts=(%q,%q)", name, user) }
	cliURL, env, err := postgresCLIURL("postgres://app:topsecret@db.example:5432/s5m_master?sslmode=require")
	if err != nil { t.Fatal(err) }
	if strings.Contains(cliURL, "topsecret") { t.Fatal("password leaked into PostgreSQL CLI arguments") }
	if len(env) != 1 || env[0] != "PGPASSWORD=topsecret" { t.Fatalf("unexpected CLI environment: %#v", env) }
}

func TestPostgresRestoreRecoveryContextSurvivesRequestCancellation(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	if raw == "" {
		t.Skip("S5M_TEST_DATABASE_URL is not configured")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatalf("open PostgreSQL test database: %v", err)
	}
	defer db.Close()

	requestCtx, cancelRequest := context.WithCancel(context.Background())
	cancelRequest()
	if _, err := db.ExecContext(requestCtx, "SELECT 1"); err == nil {
		t.Fatal("request context unexpectedly remained usable after cancellation")
	}

	recoveryCtx, cancelRecovery := postgresRestoreRecoveryContext()
	defer cancelRecovery()
	if _, err := db.ExecContext(recoveryCtx, "SELECT 1"); err != nil {
		t.Fatalf("recovery context must remain usable after request cancellation: %v", err)
	}
}

func TestPostgresRestoreLockSerializesSameTarget(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	if raw == "" {
		t.Skip("S5M_TEST_DATABASE_URL is not configured")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatalf("open PostgreSQL test database: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	target := "restore-lock-test-" + randomHex(8)

	_, releaseFirst, err := acquirePostgresRestoreLock(ctx, db, target)
	if err != nil {
		t.Fatalf("acquire first restore lock: %v", err)
	}
	t.Cleanup(releaseFirst)

	if _, _, err := acquirePostgresRestoreLock(ctx, db, target); !errors.Is(err, errPostgresRestoreInProgress) {
		t.Fatalf("second restore lock error=%v, want errPostgresRestoreInProgress", err)
	}

	// Different target databases must not block each other.
	_, releaseOther, err := acquirePostgresRestoreLock(ctx, db, target+"-other")
	if err != nil {
		t.Fatalf("acquire independent restore lock: %v", err)
	}
	releaseOther()

	releaseFirst()
	_, releaseSecond, err := acquirePostgresRestoreLock(ctx, db, target)
	if err != nil {
		t.Fatalf("acquire restore lock after release: %v", err)
	}
	t.Cleanup(releaseSecond)
}

func TestPostgresRestoreSwapsValidatedDatabaseAndInvalidatesRestoredSecurityState(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL restore integration test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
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
	databaseName := "s5m_" + randomHex(6)
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil {
		t.Fatalf("create isolated restore target: %v", err)
	}

	var app *App
	var retainedDatabase string
	defer func() {
		if app != nil && app.store != nil {
			_ = app.store.db.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if retainedDatabase != "" {
			_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{retainedDatabase}.Sanitize()+" WITH (FORCE)")
		}
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	}()

	appURL.Path = "/" + databaseName
	store, err := OpenStore(appURL.String())
	if err != nil {
		t.Fatalf("open isolated restore target: %v", err)
	}
	const agentCode = "restore-e2e-agent"
	if err := store.CreateUser("restore-admin", "non-empty-test-hash", "admin"); err != nil {
		t.Fatalf("seed enabled administrator: %v", err)
	}
	if err := store.UpdateSettings(map[string]string{
		"restore_marker": "backup-state",
		"agent_token": "restore-global-token",
		"agent_machine_" + agentCode: "restore-dedicated-token",
		"agent_command_" + agentCode: `{"id":"restore-pending-command","type":"update_mihomo"}`,
	}); err != nil {
		t.Fatalf("seed restore state: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, agentCode); err != nil {
		t.Fatalf("create Agent identity: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", agentCode); err != nil {
		t.Fatalf("mark Agent registered: %v", err)
	}
	var proxyID int64
	if err := store.db.QueryRow(`INSERT INTO proxies(name,type,server,port) VALUES('restore-agent-proxy','socks5','127.0.0.1',1080) RETURNING id`).Scan(&proxyID); err != nil {
		t.Fatalf("seed proxy for restored Agent grant: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		SELECT ?,agent_id,'active' FROM agent_identities WHERE machine_code=?
	`, proxyID, agentCode); err != nil {
		t.Fatalf("seed active Agent proxy grant: %v", err)
	}
	pending, err := store.PrepareAgentApplySnapshot(ctx, agentCode, "restore-pending-apply", "mixed-port: 7890\n")
	if err != nil || pending == nil {
		t.Fatalf("seed unresolved Apply transaction: snapshot=%+v err=%v", pending, err)
	}
	beforeUser, err := store.UserByUsername("restore-admin")
	if err != nil {
		t.Fatalf("read seeded administrator: %v", err)
	}

	archive, err := os.CreateTemp(t.TempDir(), "s5m-restore-e2e-*.dump")
	if err != nil {
		t.Fatalf("create backup archive: %v", err)
	}
	archivePath := archive.Name()
	if err := archive.Close(); err != nil {
		t.Fatalf("close backup archive placeholder: %v", err)
	}
	defer os.Remove(archivePath)
	if err := runPostgresCLI(ctx, "pg_dump", []string{
		"--format=custom", "--no-owner", "--no-privileges", "--file", archivePath,
	}, appURL.String()); err != nil {
		t.Fatalf("create PostgreSQL custom-format backup: %v", err)
	}
	if err := store.UpdateSettings(map[string]string{"restore_marker": "live-state"}); err != nil {
		t.Fatalf("mutate live database after backup: %v", err)
	}
	archiveBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read backup archive: %v", err)
	}

	app = &App{
		cfg: Config{
			DatabaseURL: appURL.String(), DatabaseAdminURL: adminURL, BackupDir: t.TempDir(),
		},
		store: store,
	}
	rec := httptest.NewRecorder()
	app.handleRestoreBackup(rec, restoreRequest(t, archiveBytes))
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		BackupDatabase string `json:"backup_database"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode restore response: %v", err)
	}
	if strings.TrimSpace(response.BackupDatabase) == "" {
		t.Fatalf("restore response omitted retained database name: %s", rec.Body.String())
	}
	retainedDatabase = response.BackupDatabase

	marker, err := app.store.GetSetting("restore_marker")
	if err != nil || marker != "backup-state" {
		t.Fatalf("restored marker=%q err=%v, want backup-state", marker, err)
	}
	afterUser, err := app.store.UserByUsername("restore-admin")
	if err != nil {
		t.Fatalf("read restored administrator: %v", err)
	}
	if afterUser.AuthVersion != beforeUser.AuthVersion+1 {
		t.Fatalf("restored administrator auth_version=%d, want %d after JWT invalidation", afterUser.AuthVersion, beforeUser.AuthVersion+1)
	}
	if _, err := app.store.GetSetting("agent_command_" + agentCode); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("restored pending Agent command lookup error=%v, want sql.ErrNoRows", err)
	}
	if _, err := app.store.GetSetting("agent_machine_" + agentCode); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("restored Agent credential lookup error=%v, want sql.ErrNoRows", err)
	}
	var activeGrants int
	if err := app.store.db.QueryRow("SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=? AND state='active'", proxyID).Scan(&activeGrants); err != nil {
		t.Fatalf("read restored active Agent grants: %v", err)
	}
	if activeGrants != 0 {
		t.Fatalf("restored active Agent grants=%d, want all old grants revoked", activeGrants)
	}
	var applyState string
	if err := app.store.db.QueryRow("SELECT apply_state FROM agent_apply_transactions WHERE request_id=?", pending.RequestID).Scan(&applyState); err != nil {
		t.Fatalf("read restored Apply terminal state: %v", err)
	}
	if applyState != "failed" {
		t.Fatalf("restored unresolved Apply state=%q, want failed", applyState)
	}
	adminCount, err := app.store.CountEnabledAdmins()
	if err != nil || adminCount < 1 {
		t.Fatalf("restored enabled administrator count=%d err=%v", adminCount, err)
	}
	var retainedExists bool
	if err := admin.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", retainedDatabase).Scan(&retainedExists); err != nil {
		t.Fatalf("check retained pre-restore database: %v", err)
	}
	if !retainedExists {
		t.Fatalf("pre-restore database %q was not retained", retainedDatabase)
	}
	if err := app.store.db.Ping(); err != nil {
		t.Fatalf("new active database pool is not usable after restore: %v", err)
	}
}
