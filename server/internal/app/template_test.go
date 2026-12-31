package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateMihomoTemplate(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
	}{
		{name: "valid fail-closed starter", yaml: defaultMihomoTemplate},
		{name: "empty", yaml: "  \n", wantErr: true},
		{name: "invalid syntax", yaml: "mixed-port: [\n", wantErr: true},
		{name: "empty document", yaml: "{}\n", wantErr: true},
		{name: "invalid secret type", yaml: "secret: 123\n", wantErr: true},
		{name: "mixed refused and resolver defaults", yaml: strings.Replace(defaultMihomoTemplate, "    - rcode://refused", "    - rcode://refused\n    - https://resolver.example/dns-query", 1), wantErr: true},
		{name: "invalid tun type", yaml: "tun: true\n", wantErr: true},
		{name: "invalid dns type", yaml: "dns: true\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMihomoTemplate(tt.yaml)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateMihomoTemplate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDefaultMihomoTemplateIsUsableStarter(t *testing.T) {
	if err := validateMihomoTemplate(defaultMihomoTemplate); err != nil {
		t.Fatalf("default Mihomo template should be valid YAML: %v", err)
	}
	for _, want := range []string{
		"+.v2net.cc",
		"allow-lan: false",
		"external-controller: 127.0.0.1:8088",
		"listen: 127.0.0.1:5353",
		"enable: true",
		"respect-rules: true",
		"rcode://refused",
		"https://dns.alidns.com/dns-query",
		"https://doh.pub/dns-query",
		"MATCH,REJECT",
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
	} {
		if !strings.Contains(defaultMihomoTemplate, want) {
			t.Errorf("default template missing %q", want)
		}
	}
	for _, unwanted := range []string{`    - "v2net.cc"`, `    - "*.v2net.cc"`, `    - "bind.v2net.cc"`} {
		if strings.Contains(defaultMihomoTemplate, unwanted) {
			t.Fatalf("default template contains obsolete Fake-IP exception %q", unwanted)
		}
	}
	fakeFilterStart := strings.Index(defaultMihomoTemplate, "  fake-ip-filter:\n")
	if fakeFilterStart < 0 {
		t.Fatal("default template fake-ip-filter section is missing")
	}
	fakeFilterEnd := strings.Index(defaultMihomoTemplate[fakeFilterStart:], "  default-nameserver:")
	if fakeFilterEnd < 0 {
		t.Fatal("default template default-nameserver section is missing")
	}
	fakeFilter := defaultMihomoTemplate[fakeFilterStart : fakeFilterStart+fakeFilterEnd]
	if !strings.Contains(fakeFilter, `    - "+.v2net.cc"`) {
		t.Fatal("default template must retain +.v2net.cc as its only v2net Fake-IP exception")
	}
	for _, obsolete := range []string{`    - "v2net.cc"`, `    - "*.v2net.cc"`, `    - "bind.v2net.cc"`} {
		if strings.Contains(fakeFilter, obsolete) {
			t.Fatalf("default template contains obsolete v2net Fake-IP entry %q", obsolete)
		}
	}
	if strings.Contains(defaultMihomoTemplate, "DOMAIN,bind.v2net.cc,DIRECT") {
		t.Fatal("default template must not duplicate the v2net.cc suffix DIRECT rule with an exact controller rule")
	}
	if strings.Contains(defaultMihomoTemplate, "127.0.0.1:6053") || strings.Contains(defaultMihomoTemplate, "MATCH,DIRECT") {
		t.Fatal("starter template must not depend on SmartDNS or use a DIRECT catch-all")
	}
	if strings.Contains(defaultMihomoTemplate, "tls://dns.alidns.com:853") || strings.Contains(defaultMihomoTemplate, `"+.v2net.cc":`) {
		t.Fatal("starter template must not define a dedicated v2net.cc DNS resolver policy")
	}
	if strings.Contains(defaultMihomoTemplate, "fallback:") || strings.Contains(defaultMihomoTemplate, "fallback-filter:") {
		t.Fatal("starter template must not advertise unsupported DNS fallback settings")
	}
	if strings.Contains(defaultMihomoTemplate, "151.242.11.70") ||
		strings.Contains(defaultMihomoTemplate, "0103da505e81003e") {
		t.Fatal("starter template must not expose a user's proxy endpoint or API secret")
	}

	for _, want := range []string{"proxies: []", "proxy-groups: []", "rules:", "tun:", "auto-route: true"} {
		if !strings.Contains(defaultMihomoTemplate, want) {
			t.Errorf("default template missing baseline section %q", want)
		}
	}
	for _, unwanted := range []string{"mixed-port:", "socks-port:", "redir-port:", "tproxy-port:", "listeners:", "allow-lan: true", "YOUR_PROXY_SERVER", "221111cdn"} {
		if strings.Contains(defaultMihomoTemplate, unwanted) {
			t.Fatalf("default template must not contain placeholder/hard-coded rule %q", unwanted)
		}
	}
}

func TestGetMihomoTemplateReturnsStarterWithoutPersistingIt(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	rec := httptest.NewRecorder()
	a.handleGetMihomoTemplate(rec, httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/template", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		DraftYAML      string                 `json:"draft_yaml"`
		Versions       []mihomoTemplateVersion `json:"versions"`
		CurrentVersion int                    `json:"current_version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode template response: %v", err)
	}
	if response.DraftYAML != defaultMihomoTemplate || len(response.Versions) != 0 || response.CurrentVersion != 0 {
		t.Fatalf("unexpected initial template response: %#v", response)
	}
	if _, err := a.store.GetSettingContext(context.Background(), "mihomo_template_draft"); err == nil {
		t.Fatal("reading the starter template must not persist a draft")
	}
}

func TestSaveMihomoTemplateDraftPersistsOnlyAfterExplicitSave(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	body, err := json.Marshal(map[string]string{"yaml": defaultMihomoTemplate})
	if err != nil {
		t.Fatalf("marshal template: %v", err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/mihomo/template", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleSaveMihomoTemplateDraft(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	stored, err := a.store.GetSettingContext(context.Background(), "mihomo_template_draft")
	if err != nil || stored != defaultMihomoTemplate {
		t.Fatalf("saved draft = %q, err=%v", stored, err)
	}
}

func TestPublishMihomoTemplateReadsDraftUnderDatabaseRowLock(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	oldDraft := defaultMihomoTemplate
	newDraft := strings.Replace(defaultMihomoTemplate, "log-level: info", "log-level: warning", 1)
	if err := a.store.UpdateSettingsContext(ctx, map[string]string{"mihomo_template_draft": oldDraft}); err != nil {
		t.Fatalf("seed old template draft: %v", err)
	}

	// Model a concurrent Save Draft transaction that wins the database row
	// lock, writes the new YAML, and commits while Publish is waiting.
	tx, err := a.store.db.BeginTxx(ctx, nil)
	if err != nil { t.Fatalf("begin draft save transaction: %v", err) }
	var lockedDraft string
	if err := tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key=$1 FOR UPDATE", "mihomo_template_draft",
	).Scan(&lockedDraft); err != nil {
		_ = tx.Rollback()
		t.Fatalf("lock template draft row: %v", err)
	}
	if lockedDraft != oldDraft { _ = tx.Rollback(); t.Fatalf("locked draft changed unexpectedly") }
	if _, err := tx.ExecContext(ctx,
		"UPDATE settings SET value=$1 WHERE key=$2", newDraft, "mihomo_template_draft",
	); err != nil {
		_ = tx.Rollback()
		t.Fatalf("write concurrent draft: %v", err)
	}

	type publishResult struct { status int; body string }
	published := make(chan publishResult, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/publish", strings.NewReader("{}"))
		a.handlePublishMihomoTemplate(rec, req)
		published <- publishResult{status: rec.Code, body: rec.Body.String()}
	}()

	// Assert Publish is actually blocked on the draft row, rather than merely
	// sleeping and hoping the competing goroutine reached the SQL statement.
	deadline := time.Now().Add(5 * time.Second)
	observedWait := false
	for time.Now().Before(deadline) {
		var waiting int
		if err := a.store.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname=current_database() AND wait_event_type='Lock'
			  AND query ILIKE '%SELECT value FROM settings%'
			  AND query ILIKE '%FOR SHARE%'
		`).Scan(&waiting); err != nil {
			_ = tx.Rollback()
			t.Fatalf("inspect template draft row-lock wait: %v", err)
		}
		if waiting > 0 { observedWait = true; break }
		select {
		case result := <-published:
			_ = tx.Rollback()
			t.Fatalf("publish completed before the competing draft transaction committed: %+v", result)
		case <-ctx.Done():
			_ = tx.Rollback()
			t.Fatalf("timed out waiting for Publish row lock: %v", ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !observedWait {
		_ = tx.Rollback()
		t.Fatal("Publish never waited for the draft row lock")
	}
	if err := tx.Commit(); err != nil { t.Fatalf("commit concurrent draft save: %v", err) }

	var result publishResult
	select {
	case result = <-published:
	case <-ctx.Done(): t.Fatalf("Publish did not finish after draft commit: %v", ctx.Err())
	}
	if result.status != http.StatusOK {
		t.Fatalf("publish status=%d, want 200; body=%s", result.status, result.body)
	}
	var publishedYAML string
	if err := a.store.db.QueryRowContext(ctx,
		"SELECT yaml_text FROM mihomo_template_versions WHERE version=1",
	).Scan(&publishedYAML); err != nil {
		t.Fatalf("read published version: %v", err)
	}
	if publishedYAML != newDraft {
		t.Fatal("published version did not use the draft committed before Publish acquired its row lock")
	}
}

func TestHashConfigIsStable(t *testing.T) {
	yaml := "mixed-port: 7890\nmode: rule\n"
	if got, want := hashConfig(yaml), hashConfig(yaml); got != want {
		t.Fatalf("hashConfig is not stable: %q != %q", got, want)
	}
	if hashConfig(yaml) == hashConfig(yaml+"# changed\n") {
		t.Fatal("different YAML unexpectedly produced the same hash")
	}
}


func TestValidateMihomoTemplateDoesNotRequireMasterBinary(t *testing.T) {
	a := &App{}
	body, err := json.Marshal(map[string]string{"yaml": defaultMihomoTemplate})
	if err != nil { t.Fatalf("marshal template: %v", err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/validate", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleValidateMihomoTemplate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 without a local Mihomo binary; body=%s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode validation response: %v", err)
	}
	if response["validated_by"] != "s5m-master-policy" {
		t.Fatalf("validated_by = %#v, want s5m-master-policy", response["validated_by"])
	}
	if _, exists := response["output"]; exists {
		t.Fatal("Master policy validation must not claim Mihomo kernel output")
	}
}

func TestValidateMihomoTemplateRejectsInvalidPolicyWithoutBinary(t *testing.T) {
	body, err := json.Marshal(map[string]string{"yaml": strings.Replace(defaultMihomoTemplate, "MATCH,REJECT", "MATCH,DIRECT", 1)})
	if err != nil { t.Fatalf("marshal template: %v", err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/validate", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	(&App{}).handleValidateMihomoTemplate(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

func TestPublishMihomoTemplateRejectsMalformedJSON(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if err := a.store.UpdateSettings(map[string]string{"mihomo_template_draft": defaultMihomoTemplate}); err != nil {
		t.Fatalf("seed draft: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/publish", strings.NewReader("{"))
	rec := httptest.NewRecorder()
	a.handlePublishMihomoTemplate(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	var count int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM mihomo_template_versions").Scan(&count); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if count != 0 {
		t.Fatalf("malformed publish request created %d versions", count)
	}
}

func TestGetNodeTemplateStatusFailsOnConfigReadError(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	if _, err := a.store.db.Exec("INSERT INTO node_template_bindings(machine_code,template_version,config_sha256,source,updated_at) VALUES('node-a',1,'hash','template','now')"); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := a.store.db.Exec("DROP TABLE node_configs"); err != nil {
		t.Fatalf("drop node configs: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/template/status", nil)
	rec := httptest.NewRecorder()
	a.handleGetNodeTemplateStatus(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
}


func TestValidateMihomoTemplateRejectsUnsafeDNSAndRoutes(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{name: "catch all direct", yaml: strings.Replace(defaultMihomoTemplate, "MATCH,REJECT", "MATCH,DIRECT", 1)},
		{name: "plaintext DNS", yaml: strings.Replace(defaultMihomoTemplate, "tls://223.5.5.5", "8.8.8.8", 1)},
		{name: "DNS rules ignored", yaml: strings.Replace(defaultMihomoTemplate, "respect-rules: true", "respect-rules: false", 1)},
		{name: "unapproved direct", yaml: strings.Replace(defaultMihomoTemplate, "IP-CIDR,223.5.5.5/32,DIRECT,no-resolve", "DOMAIN-SUFFIX,example.com,DIRECT", 1)},
		{name: "hostname bootstrap", yaml: strings.Replace(defaultMihomoTemplate, "tls://223.5.5.5", "tls://dns.alidns.com", 1)},
		{name: "duplicate DNS key", yaml: strings.Replace(defaultMihomoTemplate, "  enable: true", "  enable: true\n  enable: false", 1)},
		{name: "LAN exposure", yaml: strings.Replace(defaultMihomoTemplate, "allow-lan: false", "allow-lan: true", 1)},
		{name: "device secret in public template", yaml: strings.Replace(defaultMihomoTemplate, "allow-lan: false", "allow-lan: false\nsecret: shared-template-secret", 1)},
		{name: "public DNS listener", yaml: strings.Replace(defaultMihomoTemplate, "127.0.0.1:5353", "0.0.0.0:5353", 1)},
		{name: "public controller listener", yaml: strings.Replace(defaultMihomoTemplate, "127.0.0.1:8088", "0.0.0.0:8088", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateMihomoTemplate(tc.yaml); err == nil {
				t.Fatal("unsafe template unexpectedly passed validation")
			}
		})
	}
}

func TestValidateMihomoTemplateAllowsOnlyEncryptedBootstrapDirect(t *testing.T) {
	if err := validateMihomoTemplate(defaultMihomoTemplate); err != nil {
		t.Fatalf("safe bootstrap exceptions should be accepted: %v", err)
	}
}

func TestValidateMihomoTemplateRejectsLegacyLoopbackDNSResolvers(t *testing.T) {
	for _, endpoint := range []string{"127.0.0.1:6053", "127.0.0.1:6054", "[::1]:6053", "[::1]:6054"} {
		t.Run(endpoint, func(t *testing.T) {
			yml := strings.Replace(defaultMihomoTemplate, "https://dns.alidns.com/dns-query", endpoint, 1)
			if err := validateMihomoTemplate(yml); err == nil {
				t.Fatalf("legacy local DNS resolver %q unexpectedly passed", endpoint)
			}
		})
	}
}

func TestValidateMihomoTemplateRejectsUntrustedLocalDNSListeners(t *testing.T) {
	for _, endpoint := range []string{"0.0.0.0:6053", "192.168.1.2:6053", "127.0.0.1:53", "127.0.0.1:5353"} {
		t.Run(endpoint, func(t *testing.T) {
			yml := strings.Replace(defaultMihomoTemplate, "https://dns.alidns.com/dns-query", endpoint, 1)
			if err := validateMihomoTemplate(yml); err == nil {
				t.Fatalf("untrusted local DNS endpoint %q unexpectedly passed", endpoint)
			}
		})
	}
}


func TestValidateMihomoTemplateRejectsIndirectDirectProxyGroups(t *testing.T) {
	cases := []struct {
		name string
		groups string
	}{
		{
			name: "direct nested in select group",
			groups: "proxy-groups:\n  - name: OUTER\n    type: select\n    proxies: [INNER]\n  - name: INNER\n    type: fallback\n    proxies: [proxy-a, DIRECT]\n",
		},
		{
			name: "direct nested in url-test group",
			groups: "proxy-groups:\n  - name: OUTER\n    type: select\n    proxies: [INNER]\n  - name: INNER\n    type: url-test\n    proxies: [DIRECT]\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			yml := strings.Replace(defaultMihomoTemplate, "proxy-groups: []\n", tc.groups, 1)
			if err := validateMihomoTemplate(yml); err == nil {
				t.Fatal("proxy group that can select DIRECT unexpectedly passed validation")
			}
		})
	}
}

func TestValidateMihomoTemplateAllowsProxyGroupsWithoutDirect(t *testing.T) {
	yml := strings.Replace(defaultMihomoTemplate, "proxy-groups: []\n",
		"proxy-groups:\n  - name: OUTBOUND\n    type: select\n    proxies: [proxy-a, proxy-b]\n", 1)
	if err := validateMihomoTemplate(yml); err != nil {
		t.Fatalf("safe proxy group should pass: %v", err)
	}
}



func TestGetNodeTemplateStatusLoadsNodeConfigsInOneBatch(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	var databaseName, schemaName, bindingRelation string
	var migrationCount, backendPID int
	if err := a.store.db.QueryRow(`
		SELECT current_database(), current_schema(),
		       COALESCE(to_regclass('public.node_template_bindings')::text, '<missing>'),
		       (SELECT COUNT(*) FROM schema_migrations), pg_backend_pid()
	`).Scan(&databaseName, &schemaName, &bindingRelation, &migrationCount, &backendPID); err != nil {
		t.Fatalf("read template status test database diagnostics: %v", err)
	}
	fmt.Printf("S5M_TEMPLATE_DB_DIAG test=%s database=%s schema=%s binding=%s migrations=%d backend_pid=%d\n", t.Name(), databaseName, schemaName, bindingRelation, migrationCount, backendPID)
	if _, err := a.store.db.Exec(`
		INSERT INTO settings(key,value) VALUES
			('mihomo_template_current_version','2'),
			('agent_machine_node-b','dedicated')
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
	`); err != nil {
		t.Fatalf("seed template version and second Agent: %v", err)
	}
	if _, err := a.store.db.Exec(`
		INSERT INTO node_template_bindings(machine_code,template_version,config_sha256,source,updated_at)
		VALUES
			('node-a',2,?,'template',CURRENT_TIMESTAMP),
			('node-b',2,?,'template',CURRENT_TIMESTAMP)
	`, hashConfig("same-yaml"), hashConfig("original-yaml")); err != nil {
		t.Fatalf("seed template bindings: %v", err)
	}
	if _, err := a.store.db.Exec(`
		INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES
			('node-a','same-yaml',CURRENT_TIMESTAMP),
			('node-b','changed-yaml',CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed node configs: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/template/status", nil)
	rec := httptest.NewRecorder()
	a.handleGetNodeTemplateStatus(rec, req)
	if rec.Code != http.StatusOK {
		var currentDatabase, currentSchema, currentBinding string
		var currentMigrations, currentPID int
		diagnosticErr := a.store.db.QueryRow(`
			SELECT current_database(), current_schema(),
			       COALESCE(to_regclass('public.node_template_bindings')::text, '<missing>'),
			       (SELECT COUNT(*) FROM schema_migrations), pg_backend_pid()
		`).Scan(&currentDatabase, &currentSchema, &currentBinding, &currentMigrations, &currentPID)
		t.Fatalf("status = %d, want 200; body=%s; db=%s schema=%s binding=%s migrations=%d backend_pid=%d diagnostic_err=%v",
			rec.Code, rec.Body.String(), currentDatabase, currentSchema, currentBinding, currentMigrations, currentPID, diagnosticErr)
	}
	var payload struct {
		Nodes []struct {
			MachineCode string `json:"machine_code"`
			TemplateID  string `json:"template_id"`
			Status      string `json:"status"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode template status response: %v", err)
	}
	if len(payload.Nodes) != 2 {
		t.Fatalf("node count = %d, want 2; payload=%s", len(payload.Nodes), rec.Body.String())
	}
	if payload.Nodes[0].MachineCode != "node-a" || payload.Nodes[0].Status != "current" {
		t.Fatalf("node-a status = %+v, want current", payload.Nodes[0])
	}
	if payload.Nodes[0].TemplateID != "" || payload.Nodes[1].TemplateID != "" {
		t.Fatalf("legacy bindings without template identity must decode as empty template IDs: %+v", payload.Nodes)
	}
	if payload.Nodes[1].MachineCode != "node-b" || payload.Nodes[1].Status != "drifted" {
		t.Fatalf("node-b status = %+v, want drifted", payload.Nodes[1])
	}
}
