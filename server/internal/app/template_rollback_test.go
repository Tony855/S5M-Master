package app

import (
	"net/http"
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
	if _, err := a.store.db.Exec(`DROP TABLE node_template_bindings`); err != nil {
		t.Fatalf("drop binding table: %v", err)
	}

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
