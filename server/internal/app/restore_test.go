package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
	store, err := openTestStore(t, appURL.String())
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
	if err := store.SetMachineProxyMode(agentCode, "rule"); err != nil {
		t.Fatalf("seed backup-era Agent routing mode: %v", err)
	}
	var proxyID, mismatchedProxyID int64
	if err := store.db.QueryRow(`INSERT INTO proxies(name,type,server,port) VALUES('restore-agent-proxy','socks5','127.0.0.1',1080) RETURNING id`).Scan(&proxyID); err != nil {
		t.Fatalf("seed proxy for restored Agent grant: %v", err)
	}
	if err := store.db.QueryRow(`INSERT INTO proxies(name,type,server,port) VALUES('restore-agent-proxy-changed','socks5','127.0.0.2',1081) RETURNING id`).Scan(&mismatchedProxyID); err != nil {
		t.Fatalf("seed proxy for mismatch-fencing test: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		SELECT ?,agent_id,'active' FROM agent_identities WHERE machine_code=?
	`, proxyID, agentCode); err != nil {
		t.Fatalf("seed active Agent proxy grant: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		SELECT ?,agent_id,'active' FROM agent_identities WHERE machine_code=?
	`, mismatchedProxyID, agentCode); err != nil {
		t.Fatalf("seed active Agent proxy grant for changed proxy: %v", err)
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
	if err := store.UpdateSettings(map[string]string{
		"restore_marker": "live-state",
		"agent_token": "live-global-token",
		"agent_machine_" + agentCode: "live-dedicated-token",
		"agent_mihomo_secret_" + agentCode: "live-mihomo-secret",
	}); err != nil {
		t.Fatalf("mutate live database after backup: %v", err)
	}
	if _, err := store.db.Exec("UPDATE users SET password_hash='live-updated-password-hash',auth_version=auth_version+4 WHERE username='restore-admin'"); err != nil {
		t.Fatalf("rotate live administrator credentials after backup: %v", err)
	}
	if err := store.SetMachineProxyMode(agentCode, "split"); err != nil {
		t.Fatalf("change live Agent routing mode after backup: %v", err)
	}
	if _, err := store.db.Exec("UPDATE proxies SET server='192.0.2.20' WHERE id=?", mismatchedProxyID); err != nil {
		t.Fatalf("change live proxy identity after backup: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET authorization_revision=5 WHERE machine_code=?", agentCode); err != nil {
		t.Fatalf("advance live Agent authorization revision: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
		SELECT agent_id,2 FROM agent_identities WHERE machine_code=?
	`, agentCode); err != nil {
		t.Fatalf("seed live revocation epoch: %v", err)
	}
	var pendingEventID, acknowledgedEventID string
	if err := store.db.QueryRow(`
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids
		)
		SELECT agent_id,machine_code,'authorization_revoked',1,4,'[]'::jsonb
		  FROM agent_identities WHERE machine_code=?
		RETURNING event_id::text
	`, agentCode).Scan(&pendingEventID); err != nil {
		t.Fatalf("seed live pending revocation event: %v", err)
	}
	if err := store.db.QueryRow(`
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids,
			delivery_state,acknowledged_at
		)
		SELECT agent_id,machine_code,'authorization_revoked',2,5,'[]'::jsonb,
		       'acknowledged',CURRENT_TIMESTAMP
		  FROM agent_identities WHERE machine_code=?
		RETURNING event_id::text
	`, agentCode).Scan(&acknowledgedEventID); err != nil {
		t.Fatalf("seed live acknowledged revocation event: %v", err)
	}
	livePolicyHash := strings.Repeat("b", 64)
	var activatedTransactionID string
	if err := store.db.QueryRow(`
		INSERT INTO agent_apply_transactions(
			agent_id,generation,request_id,policy_yaml,policy_sha256,apply_state,
			applied_sha256,activation_state,activation_sha256,activated_at,authorization_revision
		)
		SELECT agent_id,2,'restore-live-activated-apply','mixed-port: 7891',?,'acknowledged',
		       ?,'activated',?,CURRENT_TIMESTAMP,5
		  FROM agent_identities WHERE machine_code=?
		RETURNING transaction_id::text
	`, livePolicyHash, livePolicyHash, livePolicyHash, agentCode).Scan(&activatedTransactionID); err != nil {
		t.Fatalf("seed live activated Apply receipt: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO agent_authorization_revocation_clear_outbox(
			agent_id,machine_code,supersedes_event_id,supersedes_revoke_epoch,
			supersedes_authorization_revision,current_authorization_revision,grant_set_sha256,
			apply_transaction_id,apply_request_id,apply_generation,delivery_state
		)
		SELECT a.agent_id,a.machine_code,?::uuid,1,4,5,?,t.transaction_id,
		       'restore-pending-apply',1,'pending'
		  FROM agent_identities a
		  JOIN agent_apply_transactions t ON t.agent_id=a.agent_id
		 WHERE a.machine_code=? AND t.request_id='restore-pending-apply'
	`, pendingEventID, livePolicyHash, agentCode); err != nil {
		t.Fatalf("seed live pending Fence clear authorization: %v", err)
	}
	if _, err := store.db.Exec(`
		INSERT INTO agent_authorization_revocation_clear_outbox(
			agent_id,machine_code,supersedes_event_id,supersedes_revoke_epoch,
			supersedes_authorization_revision,current_authorization_revision,grant_set_sha256,
			apply_transaction_id,apply_request_id,apply_generation,delivery_state,
			ack_payload,ack_sha256,acknowledged_at
		)
		SELECT agent_id,machine_code,?::uuid,2,4,5,?,?::uuid,
		       'restore-live-activated-apply',2,'acknowledged','{}'::jsonb,
		       decode(repeat('ab',32),'hex'),CURRENT_TIMESTAMP
		  FROM agent_identities WHERE machine_code=?
	`, acknowledgedEventID, livePolicyHash, activatedTransactionID, agentCode); err != nil {
		t.Fatalf("seed live acknowledged Fence clear authorization: %v", err)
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
	if afterUser.AuthVersion != beforeUser.AuthVersion+5 {
		t.Fatalf("restored administrator auth_version=%d, want live auth_version plus one (%d) after JWT invalidation", afterUser.AuthVersion, beforeUser.AuthVersion+5)
	}
	var mergedPasswordHash string
	if err := app.store.db.QueryRow("SELECT password_hash FROM users WHERE username='restore-admin'").Scan(&mergedPasswordHash); err != nil {
		t.Fatalf("read merged live administrator password hash: %v", err)
	}
	if mergedPasswordHash != "live-updated-password-hash" {
		t.Fatalf("restored administrator password hash=%q, want latest live credential", mergedPasswordHash)
	}
	if _, err := app.store.GetSetting("agent_command_" + agentCode); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("restored pending Agent command lookup error=%v, want sql.ErrNoRows", err)
	}
	if token, err := app.store.GetSetting("agent_machine_" + agentCode); err != nil || token != "live-dedicated-token" {
		t.Fatalf("merged Agent credential=%q err=%v, want live credential", token, err)
	}
	if token, err := app.store.GetSetting("agent_token"); err != nil || token != "live-global-token" {
		t.Fatalf("merged global Agent token=%q err=%v, want live token", token, err)
	}
	if secret, err := app.store.GetSetting("agent_mihomo_secret_" + agentCode); err != nil || secret != "live-mihomo-secret" {
		t.Fatalf("merged Agent Mihomo secret=%q err=%v, want live secret", secret, err)
	}
	var registeredAt sql.NullTime
	var authorizationRevision int64
	if err := app.store.db.QueryRow("SELECT registered_at,authorization_revision FROM agent_identities WHERE machine_code=?", agentCode).Scan(&registeredAt, &authorizationRevision); err != nil {
		t.Fatalf("read merged live Agent identity: %v", err)
	}
	if !registeredAt.Valid || authorizationRevision != 6 {
		t.Fatalf("merged identity registered_at=%v authorization_revision=%d, want registered and revision 6 after mismatch revocation", registeredAt, authorizationRevision)
	}
	if mode, err := app.store.GetMachineProxyMode(agentCode); err != nil || mode != "split" {
		t.Fatalf("restored Agent routing mode=%q err=%v, want latest live mode split", mode, err)
	}
	var activeGrants int
	if err := app.store.db.QueryRow("SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=? AND state='active'", proxyID).Scan(&activeGrants); err != nil {
		t.Fatalf("read merged active Agent grants: %v", err)
	}
	if activeGrants != 1 {
		t.Fatalf("merged active Agent grants=%d, want live grant preserved", activeGrants)
	}
	var mismatchedActiveGrants int
	if err := app.store.db.QueryRow("SELECT COUNT(*) FROM proxy_agent_bindings WHERE proxy_id=? AND state='active'", mismatchedProxyID).Scan(&mismatchedActiveGrants); err != nil {
		t.Fatalf("read mismatched restored Agent grant: %v", err)
	}
	if mismatchedActiveGrants != 0 {
		t.Fatalf("mismatched restored Agent grants=%d, want fail-closed omission", mismatchedActiveGrants)
	}
	if reason, err := app.store.GetSetting("agent_policy_review_" + agentCode); err != nil || reason == "" {
		t.Fatalf("mismatched proxy did not require Agent policy review: reason=%q err=%v", reason, err)
	}
	var revokeEpoch int64
	if err := app.store.db.QueryRow("SELECT revoke_epoch FROM agent_authorization_revocation_state WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=?)", agentCode).Scan(&revokeEpoch); err != nil {
		t.Fatalf("read merged revoke epoch: %v", err)
	}
	if revokeEpoch != 3 {
		t.Fatalf("merged revoke epoch=%d, want 3 after adding a mismatch fence", revokeEpoch)
	}
	var revocationEvents, pendingRevocations int
	if err := app.store.db.QueryRow("SELECT COUNT(*),COUNT(*) FILTER (WHERE delivery_state='pending') FROM agent_authorization_revocation_outbox").Scan(&revocationEvents,&pendingRevocations); err != nil {
		t.Fatalf("read merged revocation outbox: %v", err)
	}
	if revocationEvents != 3 || pendingRevocations != 2 {
		t.Fatalf("merged revocation events=%d pending=%d, want 3 total and 2 pending including the generated mismatch fence", revocationEvents,pendingRevocations)
	}
	var clearEvents, acknowledgedClearEvents int
	if err := app.store.db.QueryRow("SELECT COUNT(*),COUNT(*) FILTER (WHERE delivery_state='acknowledged') FROM agent_authorization_revocation_clear_outbox").Scan(&clearEvents,&acknowledgedClearEvents); err != nil {
		t.Fatalf("read merged clear-Fence outbox: %v", err)
	}
	if clearEvents != 1 || acknowledgedClearEvents != 1 {
		t.Fatalf("merged clear-Fence events=%d acknowledged=%d, want only the acknowledged receipt", clearEvents,acknowledgedClearEvents)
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

	// Simulate a process exit after the completed stage was durably written but
	// before the online handler removed the journal. Startup may clear only this
	// exact PostgreSQL catalog shape and must preserve the retained database.
	suffix := strings.TrimPrefix(retainedDatabase, databaseName+"_before_restore_")
	if len(suffix) != 16 || suffix == retainedDatabase {
		t.Fatalf("unexpected retained database name %q", retainedDatabase)
	}
	completedJournal := postgresRestoreJournal{
		Version: postgresRestoreJournalVersion,
		TargetDatabase: databaseName,
		AppUsername: appURL.User.Username(),
		CandidateDatabase: databaseName+"_restore_"+suffix,
		RetainedDatabase: retainedDatabase,
		Stage: "store_reopened",
		UpdatedAt: time.Now().UTC(),
	}
	if err := writePostgresRestoreJournal(app.cfg.BackupDir, completedJournal); err != nil {
		t.Fatalf("write simulated completed restore journal: %v", err)
	}
	if err := app.store.db.Close(); err != nil {
		t.Fatalf("close pre-restart application store: %v", err)
	}
	if err := inspectPendingPostgresRestoreJournal(ctx, app.cfg); err != nil {
		t.Fatalf("startup should reconcile the exact completed catalog state: %v", err)
	}
	reopenedStore, err := OpenStore(app.cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("reopen application store after startup reconciliation: %v", err)
	}
	app.store = reopenedStore
	if journal, err := readPostgresRestoreJournal(app.cfg.BackupDir); err != nil || journal != nil {
		t.Fatalf("completed restore journal after startup reconciliation = %#v, err=%v", journal, err)
	}
	if err := admin.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", retainedDatabase).Scan(&retainedExists); err != nil || !retainedExists {
		t.Fatalf("startup reconciliation must preserve retained database %q: exists=%t err=%v", retainedDatabase, retainedExists, err)
	}
}


func TestPostgresRestoreRollbackAggregatesFailuresAndKeepsStoreClosed(t *testing.T) {
	injected := errors.New("injected database rename failure")
	calls := 0
	reopened := false
	err := rollbackPostgresRestore(
		func(stage, statement string) error {
			calls++
			if stage == "restore original database name" {
				return injected
			}
			return nil
		},
		func() error {
			reopened = true
			return nil
		},
		postgresRestoreRecoveryStep{stage: "restore original database name", statement: "rename backup"},
		postgresRestoreRecoveryStep{stage: "re-enable original database", statement: "allow connections"},
	)
	if !errors.Is(err, injected) {
		t.Fatalf("rollback error=%v, want injected recovery failure", err)
	}
	if calls != 2 {
		t.Fatalf("recovery steps called %d times, want both compensations attempted", calls)
	}
	if reopened {
		t.Fatal("runtime Store must not reopen after any failed database recovery step")
	}
}

func TestPostgresRestoreRollbackReopensOnlyAfterAllStepsSucceed(t *testing.T) {
	calls := 0
	reopened := false
	err := rollbackPostgresRestore(
		func(stage, statement string) error {
			calls++
			return nil
		},
		func() error {
			reopened = true
			return nil
		},
		postgresRestoreRecoveryStep{stage: "restore original database name", statement: "rename backup"},
		postgresRestoreRecoveryStep{stage: "re-enable original database", statement: "allow connections"},
	)
	if err != nil {
		t.Fatalf("rollback error=%v, want success", err)
	}
	if calls != 2 || !reopened {
		t.Fatalf("recovery calls=%d reopened=%t, want two steps and Store reopen", calls, reopened)
	}
}

func TestPostgresRestoreRollbackReportsStoreReopenFailure(t *testing.T) {
	injected := errors.New("injected Store reopen failure")
	err := rollbackPostgresRestore(
		func(stage, statement string) error { return nil },
		func() error { return injected },
	)
	if !errors.Is(err, injected) {
		t.Fatalf("rollback error=%v, want Store reopen failure", err)
	}
}


// Every compensation stage must be attempted even when an earlier stage fails.
// The Store must remain closed for any failure combination, including multiple
// independent failures in the same rollback attempt.
func TestPostgresRestoreRollbackAttemptsEveryFailedCompensationCombination(t *testing.T) {
	steps := []postgresRestoreRecoveryStep{
		{stage: "move rejected restored database aside", statement: "move candidate"},
		{stage: "restore pre-restore database name", statement: "restore backup name"},
		{stage: "re-enable pre-restore database", statement: "allow connections"},
	}
	failureSets := [][]int{
		{0}, {1}, {2}, {0, 1}, {0, 2}, {1, 2}, {0, 1, 2},
	}
	for _, failed := range failureSets {
		failedSet := make(map[int]bool, len(failed))
		for _, index := range failed {
			failedSet[index] = true
		}
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			calls := make([]int, len(steps))
			reopened := false
			injected := make([]error, len(steps))
			for index := range steps {
				injected[index] = fmt.Errorf("injected compensation failure %d", index)
			}
			err := rollbackPostgresRestore(
				func(stage, statement string) error {
					for index, step := range steps {
						if stage == step.stage && statement == step.statement {
							calls[index]++
							if failedSet[index] {
								return injected[index]
							}
							return nil
						}
					}
					t.Fatalf("unexpected compensation stage %q (%q)", stage, statement)
					return nil
				},
				func() error {
					reopened = true
					return nil
				},
				steps...,
			)
			for index, count := range calls {
				if count != 1 {
					t.Errorf("compensation %q called %d times, want exactly once", steps[index].stage, count)
				}
			}
			if reopened {
				t.Fatal("runtime Store reopened despite an injected compensation failure")
			}
			if err == nil {
				t.Fatal("rollback unexpectedly succeeded with injected failures")
			}
			for index := range failedSet {
				if !errors.Is(err, injected[index]) {
					t.Errorf("rollback error %v does not include failure %d", err, index)
				}
			}
		})
	}
}



// waitForRestoreCatalogFixtureConnectionsToDrain ensures setup-only sessions
// have actually left PostgreSQL before startup recovery tests the production
// active-connection fail-closed gate. A timeout reports the owning backend
// metadata; it never changes or bypasses the production gate.
func waitForRestoreCatalogFixtureConnectionsToDrain(t *testing.T, ctx context.Context, admin *sql.DB, database string) {
	t.Helper()
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		var active int
		var backends string
		err := admin.QueryRowContext(waitCtx, `
			SELECT COUNT(*),
			       COALESCE(string_agg(
				       format('pid=%s user=%s app=%s client=%s state=%s',
				              pid, usename, COALESCE(application_name,''), COALESCE(client_addr::text,''), state),
				       '; ' ORDER BY pid), '')
			FROM pg_stat_activity
			WHERE datname=$1 AND pid<>pg_backend_pid()
		`, database).Scan(&active, &backends)
		if err != nil {
			t.Fatalf("inspect fixture sessions for database %s: %v", database, err)
		}
		if active == 0 {
			return
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			t.Fatalf("fixture database %s still has %d active session(s) after setup pool close: %s", database, active, backends)
		case <-timer.C:
		}
	}
}

func createRestoreCatalogDatabase(t *testing.T, ctx context.Context, admin *sql.DB, appURLRaw, name, marker string, allowConnections bool) {
	t.Helper()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" OWNER "+pgx.Identifier{mustRestoreAppUsername(t, appURLRaw)}.Sanitize()); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	databaseURL, err := postgresDatabaseURL(appURLRaw, name)
	if err != nil { t.Fatalf("build URL for database %s: %v", name, err) }
	fixtureURL, err := url.Parse(databaseURL)
	if err != nil { t.Fatalf("parse fixture URL for database %s: %v", name, err) }
	fixtureQuery := fixtureURL.Query()
	fixtureQuery.Set("application_name", "s5m-restore-fixture")
	fixtureURL.RawQuery = fixtureQuery.Encode()
	db, err := sql.Open("pgx", fixtureURL.String())
	if err != nil { t.Fatalf("open database %s: %v", name, err) }
	// These fixture databases are opened only for setup. Disable idle pooling so
	// no helper-owned session can race the recovery code's active-connection gate.
	db.SetMaxIdleConns(0)
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); t.Fatalf("ping database %s: %v", name, err) }
	if _, err := db.ExecContext(ctx, "CREATE TABLE restore_catalog_marker(value text NOT NULL)"); err != nil {
		_ = db.Close()
		t.Fatalf("create marker table in %s: %v", name, err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO restore_catalog_marker(value) VALUES($1)", marker); err != nil {
		_ = db.Close()
		t.Fatalf("insert marker in %s: %v", name, err)
	}
	if err := db.Close(); err != nil { t.Fatalf("close database %s: %v", name, err) }
	waitForRestoreCatalogFixtureConnectionsToDrain(t, ctx, admin, name)
	if !allowConnections {
		if _, err := admin.ExecContext(ctx, "ALTER DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH ALLOW_CONNECTIONS false"); err != nil {
			t.Fatalf("disable connections for %s: %v", name, err)
		}
	}
}

func mustRestoreAppUsername(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User == nil { t.Fatalf("invalid app database URL: %v", err) }
	return parsed.User.Username()
}

func readRestoreCatalogMarker(t *testing.T, ctx context.Context, appURLRaw, name string) string {
	t.Helper()
	databaseURL, err := postgresDatabaseURL(appURLRaw, name)
	if err != nil { t.Fatalf("build URL for database %s: %v", name, err) }
	db, err := sql.Open("pgx", databaseURL)
	if err != nil { t.Fatalf("open database %s: %v", name, err) }
	defer db.Close()
	var marker string
	if err := db.QueryRowContext(ctx, "SELECT value FROM restore_catalog_marker").Scan(&marker); err != nil {
		t.Fatalf("read marker from database %s: %v", name, err)
	}
	return marker
}

func TestPostgresRestoreStartupRecoversUnambiguousCatalogStates(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL restore startup test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatalf("open maintenance database: %v", err) }
	defer admin.Close()
	if err := admin.PingContext(ctx); err != nil { t.Fatalf("ping maintenance database: %v", err) }
	owner := mustRestoreAppUsername(t, appURLRaw)

	tests := []struct {
		name string
		stage string
		targetMarker string
		targetExists bool
		targetAllows bool
		candidateExists bool
		retainedExists bool
		wantTargetMarker string
		wantCandidateExists bool
		wantRetainedExists bool
		wantCandidateMarker string
		wantRetainedMarker string
	}{
		{name: "prepared", stage: "prepared", targetMarker: "original", targetExists: true, targetAllows: true, candidateExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
		{name: "original connections disabled", stage: "original_connections_disabled", targetMarker: "original", targetExists: true, targetAllows: false, candidateExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
		{name: "original renamed", stage: "original_renamed", candidateExists: true, retainedExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
		{name: "security state merged", stage: "security_state_merged", candidateExists: true, retainedExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
		{name: "candidate promoted", stage: "candidate_promoted", targetMarker: "candidate", targetExists: true, targetAllows: true, retainedExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
		{name: "store reopened", stage: "store_reopened", targetMarker: "candidate", targetExists: true, targetAllows: true, retainedExists: true, wantTargetMarker: "candidate", wantRetainedExists: true, wantRetainedMarker: "original"},
		{name: "rollback interrupted after original restored", stage: "rollback_started", targetMarker: "original", targetExists: true, targetAllows: true, candidateExists: true, wantTargetMarker: "original", wantCandidateExists: true, wantCandidateMarker: "candidate"},
	}
	for _, scenario := range tests {
		t.Run(scenario.name, func(t *testing.T) {
			suffix := randomHex(8)
			target := "s5m_crash_" + suffix
			candidate := target + "_restore_" + suffix
			retained := target + "_before_restore_" + suffix
			created := []string{target, candidate, retained}
			if scenario.targetExists {
				marker := scenario.targetMarker
				if marker == "" { marker = "original" }
				createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, target, marker, scenario.targetAllows)
			}
			if scenario.candidateExists {
				createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, candidate, "candidate", true)
			}
			if scenario.retainedExists {
				createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, retained, "original", true)
			}
			t.Cleanup(func() {
				cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cleanupCancel()
				for _, name := range created {
					_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
				}
			})
			journal := postgresRestoreJournal{
				Version: postgresRestoreJournalVersion, TargetDatabase: target, AppUsername: owner,
				CandidateDatabase: candidate, RetainedDatabase: retained,
				Stage: scenario.stage, UpdatedAt: time.Now().UTC(),
			}
			backupDir := t.TempDir()
			if err := writePostgresRestoreJournal(backupDir, journal); err != nil { t.Fatalf("write restore journal: %v", err) }
			configuredURL, err := postgresDatabaseURL(appURLRaw, target)
			if err != nil { t.Fatalf("build target URL: %v", err) }
			startupURL, err := url.Parse(configuredURL)
			if err != nil { t.Fatalf("parse startup target URL: %v", err) }
			startupQuery := startupURL.Query()
			startupQuery.Set("application_name", "s5m-restore-startup")
			startupURL.RawQuery = startupQuery.Encode()
			cfg := Config{DatabaseURL: startupURL.String(), DatabaseAdminURL: adminURL, BackupDir: backupDir}
			if err := inspectPendingPostgresRestoreJournal(ctx, cfg); err != nil {
				var active int
				var sessions string
				diagnosticErr := admin.QueryRowContext(ctx, `
					SELECT COUNT(*),
					       COALESCE(string_agg(
					       format('pid=%s user=%s app=%s client=%s state=%s',
					              pid, usename, COALESCE(application_name,''), COALESCE(client_addr::text,''), state),
					       '; ' ORDER BY pid), '')
					FROM pg_stat_activity
					WHERE datname=$1 AND pid<>pg_backend_pid()
				`, target).Scan(&active, &sessions)
				t.Fatalf("startup recovery for stage %s failed: %v; post-failure active sessions=%d [%s] diagnostic_error=%v",
					scenario.stage, err, active, sessions, diagnosticErr)
			}
			if journal, err := readPostgresRestoreJournal(backupDir); err != nil || journal != nil {
				t.Fatalf("journal after recovery = %#v, err=%v", journal, err)
			}
			if got := readRestoreCatalogMarker(t, ctx, appURLRaw, target); got != scenario.wantTargetMarker {
				t.Fatalf("target database marker=%q, want %q", got, scenario.wantTargetMarker)
			}
			var exists bool
			if err := admin.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", candidate).Scan(&exists); err != nil { t.Fatal(err) }
			if exists != scenario.wantCandidateExists || (scenario.wantCandidateMarker != "" && readRestoreCatalogMarker(t, ctx, appURLRaw, candidate) != scenario.wantCandidateMarker) {
				t.Fatalf("candidate database exists=%t, want %t", exists, scenario.candidateExists)
			}
			if err := admin.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", retained).Scan(&exists); err != nil { t.Fatal(err) }
			if exists != scenario.wantRetainedExists || (scenario.wantRetainedMarker != "" && readRestoreCatalogMarker(t, ctx, appURLRaw, retained) != scenario.wantRetainedMarker) {
				t.Fatalf("retained database exists=%t, want %t", exists, scenario.retainedExists)
			}
			var targetAllows bool
			if err := admin.QueryRowContext(ctx, "SELECT datallowconn FROM pg_database WHERE datname=$1", target).Scan(&targetAllows); err != nil { t.Fatal(err) }
			if !targetAllows { t.Fatal("recovered target database still disallows connections") }
		})
	}
}

func TestPostgresRestoreStartupKeepsAmbiguousCatalogStatesFailClosed(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL restore startup test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatalf("open maintenance database: %v", err) }
	defer admin.Close()
	owner := mustRestoreAppUsername(t, appURLRaw)
	suffix := randomHex(8)
	target := "s5m_ambiguous_" + suffix
	candidate := target + "_restore_" + suffix
	retained := target + "_before_restore_" + suffix
	created := []string{target, candidate, retained}
	createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, target, "target", true)
	createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, candidate, "candidate", true)
	createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, retained, "retained", true)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		for _, name := range created {
			_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		}
	})
	backupDir := t.TempDir()
	journal := postgresRestoreJournal{
		Version: postgresRestoreJournalVersion, TargetDatabase: target, AppUsername: owner,
		CandidateDatabase: candidate, RetainedDatabase: retained,
		Stage: "original_renamed", UpdatedAt: time.Now().UTC(),
	}
	if err := writePostgresRestoreJournal(backupDir, journal); err != nil { t.Fatal(err) }
	configuredURL, err := postgresDatabaseURL(appURLRaw, target)
	if err != nil { t.Fatal(err) }
	cfg := Config{DatabaseURL: configuredURL, DatabaseAdminURL: adminURL, BackupDir: backupDir}
	if err := inspectPendingPostgresRestoreJournal(ctx, cfg); err == nil {
		t.Fatal("ambiguous catalog state unexpectedly allowed startup")
	}
	if _, err := readPostgresRestoreJournal(backupDir); err != nil {
		t.Fatalf("ambiguous journal must be preserved: %v", err)
	}
	for name, want := range map[string]string{target: "target", candidate: "candidate", retained: "retained"} {
		if got := readRestoreCatalogMarker(t, ctx, appURLRaw, name); got != want {
			t.Fatalf("ambiguous catalog database %s marker=%q, want %q", name, got, want)
		}
	}
}

func TestPostgresRestoreStartupRefusesToRenameActiveCandidate(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	appURLRaw := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if adminURL == "" || appURLRaw == "" {
		t.Skip("PostgreSQL restore startup test requires S5M_TEST_DATABASE_URL and S5M_TEST_APP_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatalf("open maintenance database: %v", err) }
	defer admin.Close()
	owner := mustRestoreAppUsername(t, appURLRaw)
	suffix := randomHex(8)
	target := "s5m_active_" + suffix
	candidate := target + "_restore_" + suffix
	retained := target + "_before_restore_" + suffix
	createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, target, "candidate", true)
	createRestoreCatalogDatabase(t, ctx, admin, appURLRaw, retained, "original", true)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		for _, name := range []string{target, candidate, retained} {
			_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		}
	})
	activeURL, err := postgresDatabaseURL(appURLRaw, target)
	if err != nil { t.Fatal(err) }
	active, err := sql.Open("pgx", activeURL)
	if err != nil { t.Fatal(err) }
	defer active.Close()
	if err := active.PingContext(ctx); err != nil { t.Fatalf("open active candidate connection: %v", err) }

	backupDir := t.TempDir()
	journal := postgresRestoreJournal{
		Version: postgresRestoreJournalVersion, TargetDatabase: target, AppUsername: owner,
		CandidateDatabase: candidate, RetainedDatabase: retained,
		Stage: "candidate_promoted", UpdatedAt: time.Now().UTC(),
	}
	if err := writePostgresRestoreJournal(backupDir, journal); err != nil { t.Fatal(err) }
	cfgURL, err := postgresDatabaseURL(appURLRaw, target)
	if err != nil { t.Fatal(err) }
	cfg := Config{DatabaseURL: cfgURL, DatabaseAdminURL: adminURL, BackupDir: backupDir}
	if err := inspectPendingPostgresRestoreJournal(ctx, cfg); err == nil {
		t.Fatal("startup unexpectedly renamed a candidate database with an active connection")
	}
	if journal, err := readPostgresRestoreJournal(backupDir); err != nil || journal == nil {
		t.Fatalf("active-connection journal must be preserved: %#v err=%v", journal, err)
	}
	if got := readRestoreCatalogMarker(t, ctx, appURLRaw, target); got != "candidate" {
		t.Fatalf("active target marker=%q, want candidate", got)
	}
	if got := readRestoreCatalogMarker(t, ctx, appURLRaw, retained); got != "original" {
		t.Fatalf("retained marker=%q, want original", got)
	}
	var targetAllows bool
	if err := admin.QueryRowContext(ctx, "SELECT datallowconn FROM pg_database WHERE datname=$1", target).Scan(&targetAllows); err != nil { t.Fatal(err) }
	if !targetAllows { t.Fatal("active target database was unexpectedly disabled") }
}

