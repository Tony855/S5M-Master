package app

import (
	"net/http"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newTemplateRollbackTestApp(t *testing.T) (*App, func()) {
	t.Helper()
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "template-rollback.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	a := &App{store: store}
	if _, err := store.db.Exec(`INSERT INTO settings(key,value) VALUES('agent_token','global'),('agent_machine_node-a','dedicated') ON CONFLICT(key) DO UPDATE SET value=excluded.value`); err != nil {
		store.db.Close()
		t.Fatalf("seed credentials: %v", err)
	}
	return a, func() { _ = store.db.Close() }
}

func seedTemplateRollback(t *testing.T, a *App, withCurrent bool) {
	t.Helper()
	if withCurrent {
		if _, err := a.store.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a','current-yaml',CURRENT_TIMESTAMP)`); err != nil {
			t.Fatalf("seed current config: %v", err)
		}
	}
	if _, err := a.store.db.Exec(`INSERT INTO node_template_history(machine_code,previous_yaml,previous_template_version,previous_source,previous_template_id,created_at) VALUES('node-a','previous-yaml',7,'template','default',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed history: %v", err)
	}
}

func callRollbackNodeTemplate(a *App) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/rollback", strings.NewReader(`{"machine_code":"node-a","confirm":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleRollbackNodeTemplate(rec, req)
	return rec
}

func TestRollbackNodeTemplateRestoresConfigAndAllowsMissingBinding(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read restored config: %v", err)
	}
	if yaml != "previous-yaml" {
		t.Fatalf("yaml = %q, want previous-yaml", yaml)
	}
	var templateID, source string
	var version int
	if err := a.store.db.QueryRow(`SELECT template_id,template_version,source FROM node_template_bindings WHERE machine_code='node-a'`).Scan(&templateID, &version, &source); err != nil {
		t.Fatalf("read restored binding: %v", err)
	}
	if templateID != "default" || version != 7 || source != "template" {
		t.Fatalf("binding = (%q,%d,%q), want (default,7,template)", templateID, version, source)
	}
}

func TestRollbackNodeTemplateRejectsMissingCurrentConfigWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, false)

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	var count int
	if err := a.store.db.QueryRow(`SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'`).Scan(&count); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if count != 1 {
		t.Fatalf("history count = %d, want 1", count)
	}
}

func TestRollbackNodeTemplateFailsClosedOnBindingReadError(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)
	var databaseName, schemaName, bindingRelation string
	var migrationCount, backendPID int
	if err := a.store.db.QueryRow(`
		SELECT current_database(), current_schema(),
		       COALESCE(to_regclass('public.node_template_bindings')::text, '<missing>'),
		       (SELECT COUNT(*) FROM schema_migrations), pg_backend_pid()
	`).Scan(&databaseName, &schemaName, &bindingRelation, &migrationCount, &backendPID); err != nil {
		t.Fatalf("read rollback test database diagnostics: %v", err)
	}
	fmt.Printf("S5M_TEMPLATE_DB_DIAG test=%s database=%s schema=%s binding_before=%s migrations=%d backend_pid=%d\n", t.Name(), databaseName, schemaName, bindingRelation, migrationCount, backendPID)
	if _, err := a.store.db.Exec(`ALTER TABLE node_template_bindings RENAME TO node_template_bindings_failure_fixture`); err != nil {
		t.Fatalf("rename binding table for failure injection: %v", err)
	}
	defer func() {
		if _, err := a.store.db.Exec(`ALTER TABLE node_template_bindings_failure_fixture RENAME TO node_template_bindings`); err != nil {
			t.Errorf("restore binding table after failure injection in database %s: %v", databaseName, err)
			return
		}
		var restoredRelation string
		if err := a.store.db.QueryRow("SELECT COALESCE(to_regclass('public.node_template_bindings')::text, '<missing>')").Scan(&restoredRelation); err != nil {
			t.Errorf("verify restored binding table in database %s: %v", databaseName, err)
			return
		}
		fmt.Printf("S5M_TEMPLATE_DB_DIAG test=%s database=%s binding_after_restore=%s\n", t.Name(), databaseName, restoredRelation)
		if restoredRelation != "node_template_bindings" {
			t.Errorf("binding table restore verification in database %s = %q, want node_template_bindings", databaseName, restoredRelation)
		}
	}()

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	if yaml != "current-yaml" {
		t.Fatalf("config changed after failed rollback: %q", yaml)
	}
	var count int
	if err := a.store.db.QueryRow(`SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'`).Scan(&count); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if count != 1 {
		t.Fatalf("history count = %d, want 1 after rollback", count)
	}
}

func TestRollbackNodeTemplatePreservesCurrentTemplateIdentityInHistory(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)
	if _, err := a.store.db.Exec(`INSERT INTO node_template_bindings(machine_code,template_id,template_version,config_sha256,source,updated_at) VALUES('node-a','default',9,?,'template',CURRENT_TIMESTAMP)`, hashConfig("current-yaml")); err != nil {
		t.Fatalf("seed current template binding: %v", err)
	}
	if rec := callRollbackNodeTemplate(a); rec.Code != http.StatusOK {
		t.Fatalf("rollback status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var templateID string
	var version int
	var source string
	if err := a.store.db.QueryRow(`SELECT previous_template_id,previous_template_version,previous_source FROM node_template_history WHERE machine_code='node-a' ORDER BY id DESC LIMIT 1`).Scan(&templateID,&version,&source); err != nil {
		t.Fatalf("read pre-rollback history snapshot: %v",err)
	}
	if templateID!="default" || version!=9 || source!="template" { t.Fatalf("history binding=(%q,%d,%q), want (default,9,template)",templateID,version,source) }
}

func TestApplyMihomoTemplateRejectsDeletedVersionWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if _, err := a.store.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a','keep-this-config','now')`); err != nil {
		t.Fatalf("seed current config: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/apply", strings.NewReader(`{"machine_code":"node-a","version":99,"confirm":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleApplyMihomoTemplate(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	if yaml != "keep-this-config" {
		t.Fatalf("node config mutated after missing template: %q", yaml)
	}
	var bindings int
	if err := a.store.db.QueryRow(`SELECT COUNT(*) FROM node_template_bindings WHERE machine_code='node-a'`).Scan(&bindings); err != nil {
		t.Fatalf("count bindings: %v", err)
	}
	if bindings != 0 {
		t.Fatalf("unexpected binding created: %d", bindings)
	}
}
