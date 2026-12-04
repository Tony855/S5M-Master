package app

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
