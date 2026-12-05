package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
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
