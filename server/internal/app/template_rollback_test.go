package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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
	status := fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false,"runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`, time.Now().Unix())
	if err := store.UpdateSettings(map[string]string{
		"agent_status_node-a": status,
		"agent_lastseen_node-a": fmt.Sprint(time.Now().Unix()),
		"agent_mihomo_secret_node-a": "rollback-test-mihomo-secret",
	}); err != nil {
		store.db.Close()
		t.Fatalf("seed Agent runtime capability and Mihomo secret: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), "node-a"); err != nil {
		store.db.Close()
		t.Fatalf("create Agent identity: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code='node-a'"); err != nil {
		store.db.Close()
		t.Fatalf("mark Agent registered: %v", err)
	}
	versionYAML := "log-level: debug\n"
	if _, err := store.db.Exec(`
		INSERT INTO mihomo_template_profile_versions(template_id,version,yaml_text,sha256,note,created_at)
		VALUES('default',7,$1,$2,'rollback fixture',CURRENT_TIMESTAMP)
		ON CONFLICT(template_id,version) DO NOTHING
	`, versionYAML, hashConfig(versionYAML)); err != nil {
		store.db.Close()
		t.Fatalf("seed immutable default template version: %v", err)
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
	if _, err := a.store.db.Exec(`INSERT INTO node_template_history(machine_code,previous_yaml,previous_template_version,previous_source,previous_template_id,created_at) VALUES('node-a',E'log-level: debug\n',7,'template','default',CURRENT_TIMESTAMP)`); err != nil {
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
	if !strings.Contains(yaml, "log-level: debug") {
		t.Fatalf("restored candidate does not preserve historical template base: %q", yaml)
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
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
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


func TestRollbackNodeTemplatePreservesIndependentSource(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if _, err := a.store.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a',E'mixed-port: 7890\n',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed current config: %v", err)
	}
	if _, err := a.store.db.Exec(`
		INSERT INTO node_template_history(machine_code,previous_yaml,previous_template_version,previous_source,previous_template_id,created_at)
		VALUES('node-a',E'mixed-port: 7892\n',0,'independent',NULL,CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed independent history: %v", err)
	}
	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var source string
	var templateID *string
	var version int
	if err := a.store.db.QueryRow(`
		SELECT source, template_id, template_version FROM node_template_bindings WHERE machine_code='node-a'
	`).Scan(&source, &templateID, &version); err != nil {
		t.Fatalf("read restored independent binding: %v", err)
	}
	if source != "independent" || templateID != nil || version != 0 {
		t.Fatalf("restored binding=(%q,%v,%d), want independent/null/0", source, templateID, version)
	}
	var generations int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count rollback Apply generations: %v", err)
	}
	if generations != 1 {
		t.Fatalf("rollback generations=%d, want 1", generations)
	}
}

func TestRollbackNodeTemplateRejectsDeletedHistoricalProfileVersion(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if _, err := a.store.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a',E'mixed-port: 7890\n',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed current config: %v", err)
	}
	if _, err := a.store.db.Exec(`
		INSERT INTO node_template_history(machine_code,previous_yaml,previous_template_version,previous_source,previous_template_id,created_at)
		VALUES('node-a',E'mixed-port: 7892\n',999,'template','default',CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed missing-version history: %v", err)
	}
	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("rollback status=%d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	var current string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&current); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	if current != "mixed-port: 7890\n" {
		t.Fatalf("current config mutated after missing historical version: %q", current)
	}
	var generations int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count Apply generations: %v", err)
	}
	if generations != 0 {
		t.Fatalf("missing historical version created %d Apply generations", generations)
	}
}


func TestRollbackNodeTemplateRejectsUnresolvedApplyWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if _, err := a.store.db.Exec(`INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a',E'mixed-port: 7890\n',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("seed current config: %v", err)
	}
	if _, err := a.store.db.Exec(`
		INSERT INTO node_template_history(machine_code,previous_yaml,previous_template_version,previous_source,previous_template_id,created_at)
		VALUES('node-a',E'mixed-port: 7892\n',0,'independent',NULL,CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed independent history: %v", err)
	}
	if _, err := a.store.PrepareAgentApplySnapshot(context.Background(), "node-a", "preexisting-pending", "mixed-port: 7890\n"); err != nil {
		t.Fatalf("seed unresolved Apply generation: %v", err)
	}
	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409 while Apply is unresolved; body=%s", rec.Code, rec.Body.String())
	}
	var current string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&current); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	if current != "mixed-port: 7890\n" {
		t.Fatalf("current config mutated while Apply was unresolved: %q", current)
	}
	var historyCount, generationCount int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'").Scan(&historyCount); err != nil {
		t.Fatalf("count rollback history: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generationCount); err != nil {
		t.Fatalf("count Apply generations: %v", err)
	}
	if historyCount != 1 || generationCount != 1 {
		t.Fatalf("failed rollback changed durable state: history=%d generations=%d, want 1/1", historyCount, generationCount)
	}
}


// TestRollbackNodeTemplateConcurrentRequestsCreateOnlyOnePendingGeneration
// verifies that concurrent rollback requests cannot consume the same history
// snapshot twice before the first Apply V2 generation is resolved.
func TestRollbackNodeTemplateConcurrentRequestsCreateOnlyOnePendingGeneration(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	const attempts = 2
	start := make(chan struct{})
	responses := make([]*httptest.ResponseRecorder, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			responses[index] = callRollbackNodeTemplate(a)
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	for i, response := range responses {
		if response == nil {
			t.Fatalf("rollback request %d returned no response", i)
		}
		if response.Code == http.StatusOK {
			successes++
			continue
		}
		if response.Code != http.StatusConflict {
			t.Errorf("rollback request %d status=%d, want 200 or 409; body=%s", i, response.Code, response.Body.String())
		}
	}
	if successes != 1 {
		t.Fatalf("successful concurrent rollbacks=%d, want exactly one", successes)
	}

	var generations, historyCount int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count rollback generations: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'
	`).Scan(&historyCount); err != nil {
		t.Fatalf("count rollback history: %v", err)
	}
	if generations != 1 || historyCount != 2 {
		t.Fatalf("concurrent rollback left generations/history=%d/%d, want 1/2", generations, historyCount)
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read final config: %v", err)
	}
	if !strings.Contains(yaml, "log-level: debug") {
		t.Fatalf("successful rollback candidate was not persisted: %q", yaml)
	}
}

// TestRollbackNodeTemplateRejectsPolicyReviewWithoutMutation ensures the
// explicit policy-review gate blocks rollback before creating any durable state.
func TestRollbackNodeTemplateRejectsPolicyReviewWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)
	if err := a.store.SetAgentPolicyReview("node-a", "管理员需要复核来源策略"); err != nil {
		t.Fatalf("set policy review gate: %v", err)
	}

	rec := callRollbackNodeTemplate(a)
	if rec.Code == http.StatusOK {
		t.Fatalf("rollback succeeded while policy review was required: %s", rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	var generations, historyCount int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count rollback generations: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'
	`).Scan(&historyCount); err != nil {
		t.Fatalf("count rollback history: %v", err)
	}
	if yaml != "current-yaml" || generations != 0 || historyCount != 1 {
		t.Fatalf("policy-review rejection mutated state: yaml=%q generations=%d history=%d", yaml, generations, historyCount)
	}
}

// TestRollbackNodeTemplateRejectsStaleRuntimeCapabilityWithoutMutation verifies
// that stale runtime capability reports cannot authorize a rollback candidate.
func TestRollbackNodeTemplateRejectsStaleRuntimeCapabilityWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	staleStatus := fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false,"runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`, time.Now().Add(-2*time.Minute).Unix())
	if err := a.store.UpdateSettings(map[string]string{"agent_status_node-a": staleStatus}); err != nil {
		t.Fatalf("set stale runtime capability snapshot: %v", err)
	}

	rec := callRollbackNodeTemplate(a)
	if rec.Code == http.StatusOK {
		t.Fatalf("rollback succeeded with stale runtime capability: %s", rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	var generations, historyCount int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count rollback generations: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'
	`).Scan(&historyCount); err != nil {
		t.Fatalf("count rollback history: %v", err)
	}
	if yaml != "current-yaml" || generations != 0 || historyCount != 1 {
		t.Fatalf("stale-capability rejection mutated state: yaml=%q generations=%d history=%d", yaml, generations, historyCount)
	}
}


// TestRollbackNodeTemplateRejectsPendingFailureReceiptWithoutMutation ensures
// a prior failed Apply receipt keeps rollback fail-closed until reconciliation.
func TestRollbackNodeTemplateRejectsPendingFailureReceiptWithoutMutation(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	pendingReceiptStatus := fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":1,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":1,"agent_failed_apply_receipt_pending":true,"runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`, time.Now().Unix())
	if err := a.store.UpdateSettings(map[string]string{"agent_status_node-a": pendingReceiptStatus}); err != nil {
		t.Fatalf("set pending failed Apply receipt: %v", err)
	}

	rec := callRollbackNodeTemplate(a)
	if rec.Code == http.StatusOK {
		t.Fatalf("rollback succeeded while a failed Apply receipt was pending: %s", rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow(`SELECT yaml_text FROM node_configs WHERE machine_code='node-a'`).Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	var generations, historyCount int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generations); err != nil {
		t.Fatalf("count rollback generations: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'
	`).Scan(&historyCount); err != nil {
		t.Fatalf("count rollback history: %v", err)
	}
	if yaml != "current-yaml" || generations != 0 || historyCount != 1 {
		t.Fatalf("pending-receipt rejection mutated state: yaml=%q generations=%d history=%d", yaml, generations, historyCount)
	}
}

// TestRollbackNodeTemplateRollsBackGenerationAndHistoryWhenConfigWriteFails
// injects a database error after the Apply snapshot and history insert have
// occurred, proving all three writes share one transaction.
func TestRollbackNodeTemplateRollsBackGenerationAndHistoryWhenConfigWriteFails(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	if _, err := a.store.db.Exec(`
		CREATE FUNCTION reject_rollback_config_update() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'injected rollback config write failure';
		END;
		$$ LANGUAGE plpgsql
	`); err != nil {
		t.Fatalf("create config failure trigger function: %v", err)
	}
	if _, err := a.store.db.Exec(`
		CREATE TRIGGER reject_rollback_config_update
		BEFORE UPDATE ON node_configs
		FOR EACH ROW EXECUTE FUNCTION reject_rollback_config_update()
	`); err != nil {
		t.Fatalf("create config failure trigger: %v", err)
	}
	defer func() {
		_, _ = a.store.db.Exec("DROP TRIGGER IF EXISTS reject_rollback_config_update ON node_configs")
		_, _ = a.store.db.Exec("DROP FUNCTION IF EXISTS reject_rollback_config_update()")
	}()

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	var historyCount, generationCount int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'").Scan(&historyCount); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generationCount); err != nil {
		t.Fatalf("count generations: %v", err)
	}
	if yaml != "current-yaml" || historyCount != 1 || generationCount != 0 {
		t.Fatalf("config-write failure left partial state: yaml=%q history=%d generations=%d", yaml, historyCount, generationCount)
	}
}

// TestRollbackNodeTemplateRollsBackConfigAndGenerationWhenBindingWriteFails
// injects a failure after the candidate YAML and history have been written.
func TestRollbackNodeTemplateRollsBackConfigAndGenerationWhenBindingWriteFails(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	if _, err := a.store.db.Exec(`
		CREATE FUNCTION reject_rollback_binding_write() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'injected rollback binding write failure';
		END;
		$$ LANGUAGE plpgsql
	`); err != nil {
		t.Fatalf("create binding failure trigger function: %v", err)
	}
	if _, err := a.store.db.Exec(`
		CREATE TRIGGER reject_rollback_binding_write
		BEFORE INSERT OR UPDATE ON node_template_bindings
		FOR EACH ROW EXECUTE FUNCTION reject_rollback_binding_write()
	`); err != nil {
		t.Fatalf("create binding failure trigger: %v", err)
	}
	defer func() {
		_, _ = a.store.db.Exec("DROP TRIGGER IF EXISTS reject_rollback_binding_write ON node_template_bindings")
		_, _ = a.store.db.Exec("DROP FUNCTION IF EXISTS reject_rollback_binding_write()")
	}()

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	var yaml string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&yaml); err != nil {
		t.Fatalf("read current config: %v", err)
	}
	var historyCount, generationCount, bindingCount int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'").Scan(&historyCount); err != nil {
		t.Fatalf("count history: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generationCount); err != nil {
		t.Fatalf("count generations: %v", err)
	}
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_bindings WHERE machine_code='node-a'").Scan(&bindingCount); err != nil {
		t.Fatalf("count bindings: %v", err)
	}
	if yaml != "current-yaml" || historyCount != 1 || generationCount != 0 || bindingCount != 0 {
		t.Fatalf("binding-write failure left partial state: yaml=%q history=%d generations=%d bindings=%d", yaml, historyCount, generationCount, bindingCount)
	}
}

// TestRollbackNodeTemplateRejectsRuntimeCapabilityChangedAfterCandidateBuild
// changes the trusted runtime snapshot after candidate construction and before
// the SERIALIZABLE transaction rechecks it.
func TestRollbackNodeTemplateRejectsRuntimeCapabilityChangedAfterCandidateBuild(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	a.afterRollbackCandidateBuilt = func(ctx context.Context, machineCode string) error {
		_, err := a.store.db.ExecContext(ctx,
			"UPDATE settings SET value=value || ' ' WHERE key=$1", "agent_status_"+machineCode)
		return err
	}
	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	assertRollbackStateUnchanged(t, a, "runtime capability race")
}

// TestRollbackNodeTemplateRejectsAuthorizationRevisionChangedAfterCandidateBuild
// advances the durable authorization revision after candidate construction.
// The Apply snapshot fence must reject the stale candidate without side effects.
func TestRollbackNodeTemplateRejectsAuthorizationRevisionChangedAfterCandidateBuild(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	a.afterRollbackCandidateBuilt = func(ctx context.Context, machineCode string) error {
		result, err := a.store.db.ExecContext(ctx,
			"UPDATE agent_identities SET authorization_revision=authorization_revision+1 WHERE machine_code=$1 AND registered_at IS NOT NULL",
			machineCode)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return fmt.Errorf("authorization revision update affected %d rows, want 1", n)
		}
		return nil
	}
	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	assertRollbackStateUnchanged(t, a, "authorization revision race")
}

func assertRollbackStateUnchanged(t *testing.T, a *App, scenario string) {
	t.Helper()
	var yaml string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&yaml); err != nil {
		t.Fatalf("%s: read current config: %v", scenario, err)
	}
	var historyCount, generationCount, bindingCount int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'").Scan(&historyCount); err != nil {
		t.Fatalf("%s: count history: %v", scenario, err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generationCount); err != nil {
		t.Fatalf("%s: count generations: %v", scenario, err)
	}
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_bindings WHERE machine_code='node-a'").Scan(&bindingCount); err != nil {
		t.Fatalf("%s: count bindings: %v", scenario, err)
	}
	if yaml != "current-yaml" || historyCount != 1 || generationCount != 0 || bindingCount != 0 {
		t.Fatalf("%s left partial state: yaml=%q history=%d generations=%d bindings=%d", scenario, yaml, historyCount, generationCount, bindingCount)
	}
}


// TestRollbackNodeTemplateRollsBackAllStateWhenCommitFails injects a deferred
// PostgreSQL constraint-trigger failure. All rollback writes succeed inside
// the transaction, but COMMIT fails; no YAML, history, binding, or Generation
// change may escape the failed transaction.
func TestRollbackNodeTemplateRollsBackAllStateWhenCommitFails(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	if _, err := a.store.db.Exec(`
		CREATE FUNCTION reject_rollback_commit() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'injected deferred rollback commit failure';
		END;
		$$ LANGUAGE plpgsql
	`); err != nil {
		t.Fatalf("create deferred commit failure function: %v", err)
	}
	if _, err := a.store.db.Exec(`
		CREATE CONSTRAINT TRIGGER reject_rollback_commit
		AFTER INSERT ON node_template_history
		DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION reject_rollback_commit()
	`); err != nil {
		t.Fatalf("create deferred commit failure trigger: %v", err)
	}
	defer func() {
		_, _ = a.store.db.Exec("DROP TRIGGER IF EXISTS reject_rollback_commit ON node_template_history")
		_, _ = a.store.db.Exec("DROP FUNCTION IF EXISTS reject_rollback_commit()")
	}()

	rec := callRollbackNodeTemplate(a)
	if rec.Code != http.StatusConflict {
		t.Fatalf("rollback status=%d, want 409 after commit failure; body=%s", rec.Code, rec.Body.String())
	}

	var yaml string
	if err := a.store.db.QueryRow("SELECT yaml_text FROM node_configs WHERE machine_code='node-a'").Scan(&yaml); err != nil {
		t.Fatalf("read current config after failed commit: %v", err)
	}
	var historyCount, generationCount, bindingCount int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_history WHERE machine_code='node-a'").Scan(&historyCount); err != nil {
		t.Fatalf("count history after failed commit: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&generationCount); err != nil {
		t.Fatalf("count generations after failed commit: %v", err)
	}
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM node_template_bindings WHERE machine_code='node-a'").Scan(&bindingCount); err != nil {
		t.Fatalf("count bindings after failed commit: %v", err)
	}
	if yaml != "current-yaml" || historyCount != 1 || generationCount != 0 || bindingCount != 0 {
		t.Fatalf("failed commit leaked partial rollback state: yaml=%q history=%d generations=%d bindings=%d",
			yaml, historyCount, generationCount, bindingCount)
	}
}



func TestRollbackMihomoTemplateProfileRESTHandler(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	seedTemplateRollback(t, a, true)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node-a/template/rollback", strings.NewReader(`{"confirm":true}`))
	req.SetPathValue("code", "node-a")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleRollbackMihomoTemplateProfile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"generation":`) {
		t.Fatalf("REST rollback response missing Apply V2 Generation: %s", rec.Body.String())
	}
}
