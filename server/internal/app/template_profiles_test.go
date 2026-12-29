package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	postgresstore "s5m-server/internal/persistence/postgres"

)

func callTemplateProfileHandler(t *testing.T, handler http.HandlerFunc, method, path, body, templateID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if templateID != "" { req.SetPathValue("templateID", templateID) }
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestMihomoTemplateProfileHTTPHandlersLifecycle(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()

	const id = "linux-standard"
	createBody, err := json.Marshal(map[string]string{
		"template_id": id,
		"display_name": "Linux 标准模板",
		"platform_scope": "linux_container",
		"draft_yaml": "",
	})
	if err != nil { t.Fatalf("marshal create request: %v", err) }
	created := callTemplateProfileHandler(t, a.handleCreateMihomoTemplateProfile, http.MethodPost,
		"/api/v1/mihomo/templates", string(createBody), "")
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d, want %d; body=%s", created.Code, http.StatusCreated, created.Body.String())
	}
	createdProfile := callTemplateProfileHandler(t, a.handleGetMihomoTemplateProfile, http.MethodGet,
		"/api/v1/mihomo/templates/"+id, "", id)
	if createdProfile.Code != http.StatusOK ||
		!strings.Contains(createdProfile.Body.String(), "nameserver:") ||
		!strings.Contains(createdProfile.Body.String(), "proxies: []") ||
		!strings.Contains(createdProfile.Body.String(), "proxy-groups: []") ||
		!strings.Contains(createdProfile.Body.String(), "MATCH,REJECT") {
		t.Fatalf("new profile should be initialized with the fail-closed starter template; status=%d body=%s", createdProfile.Code, createdProfile.Body.String())
	}

	listed := callTemplateProfileHandler(t, a.handleListMihomoTemplateProfiles, http.MethodGet,
		"/api/v1/mihomo/templates", "", "")
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), id) || !strings.Contains(listed.Body.String(), "default") {
		t.Fatalf("list status=%d body=%s", listed.Code, listed.Body.String())
	}

	updated := callTemplateProfileHandler(t, a.handleUpdateMihomoTemplateProfile, http.MethodPut,
		"/api/v1/mihomo/templates/"+id, `{"display_name":"Linux 标准模板 v2","platform_scope":"linux_container"}`, id)
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), "Linux 标准模板 v2") {
		t.Fatalf("update status=%d body=%s", updated.Code, updated.Body.String())
	}

	saved := callTemplateProfileHandler(t, a.handleSaveMihomoTemplateProfileDraft, http.MethodPut,
		"/api/v1/mihomo/templates/"+id+"/draft", `{"yaml":`+mustJSONQuote(t, defaultMihomoTemplate)+`}`, id)
	if saved.Code != http.StatusOK {
		t.Fatalf("save draft status=%d body=%s", saved.Code, saved.Body.String())
	}

	published := callTemplateProfileHandler(t, a.handlePublishMihomoTemplateProfile, http.MethodPost,
		"/api/v1/mihomo/templates/"+id+"/publish", `{"note":"initial"}`, id)
	if published.Code != http.StatusCreated || !strings.Contains(published.Body.String(), `"version":1`) {
		t.Fatalf("publish status=%d body=%s", published.Code, published.Body.String())
	}
	versions := callTemplateProfileHandler(t, a.handleListMihomoTemplateProfileVersions, http.MethodGet,
		"/api/v1/mihomo/templates/"+id+"/versions", "", id)
	if versions.Code != http.StatusOK || !strings.Contains(versions.Body.String(), `"version":1`) {
		t.Fatalf("list versions status=%d body=%s", versions.Code, versions.Body.String())
	}

	saved = callTemplateProfileHandler(t, a.handleSaveMihomoTemplateProfileDraft, http.MethodPut,
		"/api/v1/mihomo/templates/"+id+"/draft", `{"yaml":`+mustJSONQuote(t, strings.Replace(defaultMihomoTemplate, "log-level: info", "log-level: warning", 1))+ `}`, id)
	if saved.Code != http.StatusOK { t.Fatalf("save second draft status=%d body=%s", saved.Code, saved.Body.String()) }
	published = callTemplateProfileHandler(t, a.handlePublishMihomoTemplateProfile, http.MethodPost,
		"/api/v1/mihomo/templates/"+id+"/publish", `{"note":"second"}`, id)
	if published.Code != http.StatusCreated || !strings.Contains(published.Body.String(), `"version":2`) {
		t.Fatalf("publish second version status=%d body=%s", published.Code, published.Body.String())
	}

	// The Apply transaction must lock profile metadata and load the exact
	// immutable version through its caller-owned transaction.
	tx, err := a.store.db.BeginTx(context.Background(), nil)
	if err != nil { t.Fatalf("begin profile version read transaction: %v", err) }
	profile, version, err := a.store.TemplateProfiles().GetVersionTx(context.Background(), tx, id, 2)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("GetVersionTx: %v", err)
	}
	if profile.TemplateID != id || profile.PlatformScope != "linux_container" ||
		version.TemplateID != id || version.Version != 2 ||
		!strings.Contains(version.YAML, "log-level: warning") {
		_ = tx.Rollback()
		t.Fatalf("locked profile/version mismatch: profile=%+v version=%+v", profile, version)
	}
	if err := tx.Rollback(); err != nil { t.Fatalf("rollback profile version read transaction: %v", err) }

	deletedVersionRequest := httptest.NewRequest(http.MethodDelete, "/api/v1/mihomo/templates/"+id+"/versions/1", nil)
	deletedVersionRequest.SetPathValue("templateID", id)
	deletedVersionRequest.SetPathValue("version", "1")
	deletedVersion := httptest.NewRecorder()
	a.handleDeleteMihomoTemplateProfileVersion(deletedVersion, deletedVersionRequest)
	if deletedVersion.Code != http.StatusOK {
		t.Fatalf("delete historical version status=%d body=%s", deletedVersion.Code, deletedVersion.Body.String())
	}

	defaultDelete := callTemplateProfileHandler(t, a.handleDeleteMihomoTemplateProfile, http.MethodDelete,
		"/api/v1/mihomo/templates/default", "", "default")
	if defaultDelete.Code != http.StatusConflict {
		t.Fatalf("delete default status=%d, want conflict; body=%s", defaultDelete.Code, defaultDelete.Body.String())
	}
	deleted := callTemplateProfileHandler(t, a.handleDeleteMihomoTemplateProfile, http.MethodDelete,
		"/api/v1/mihomo/templates/"+id, "", id)
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete profile status=%d body=%s", deleted.Code, deleted.Body.String())
	}
}



func TestGetMihomoTemplateProfileNodesIncludesRuntimePlatform(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()

	runtimeStatus := `{"runtime_platform":"routeros_container","received_at":1234567890}`
	if err := a.store.UpdateSettings(map[string]string{
		"agent_token": "global-token",
		"agent_machine_router-node": "router-node-token",
		"agent_status_router-node": runtimeStatus,
	}); err != nil {
		t.Fatalf("seed Agent settings: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/templates/default/nodes", nil)
	req.SetPathValue("templateID", "default")
	rec := httptest.NewRecorder()
	a.handleGetMihomoTemplateProfileNodes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		TemplateID string `json:"template_id"`
		PlatformScope string `json:"platform_scope"`
		Nodes []struct {
			MachineCode string `json:"machine_code"`
			RuntimePlatform string `json:"runtime_platform"`
			Status string `json:"status"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode nodes response: %v", err)
	}
	if response.TemplateID != "default" || len(response.Nodes) != 2 {
		t.Fatalf("unexpected profile nodes response: %+v", response)
	}
	foundRouterNode := false
	for _, node := range response.Nodes {
		if node.MachineCode == "router-node" {
			foundRouterNode = node.RuntimePlatform == "routeros_container"
		}
	}
	if !foundRouterNode {
		t.Fatalf("RouterOS runtime platform missing from profile nodes response: %+v", response.Nodes)
	}
}

func mustJSONQuote(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil { t.Fatalf("marshal JSON string: %v", err) }
	return string(data)
}


func TestTemplateProfileApplyConfigTxCommitsAndRollsBackAsOneUnit(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()
	ctx := context.Background()
	repo := a.store.TemplateProfiles()
	const templateID = "atomic-profile"
	if err := repo.Create(ctx, postgresstore.TemplateProfile{
		TemplateID: templateID, DisplayName: "Atomic Profile",
		PlatformScope: "linux_container", DraftYAML: defaultMihomoTemplate,
	}); err != nil { t.Fatalf("create profile: %v", err) }
	published, err := repo.PublishDraft(ctx, templateID, defaultMihomoTemplate, "test")
	if err != nil { t.Fatalf("publish profile: %v", err) }
	const machineCode = "node-a"
	oldYAML := strings.Replace(defaultMihomoTemplate, "log-level: info", "log-level: warning", 1)
	newYAML := strings.Replace(defaultMihomoTemplate, "log-level: info", "log-level: debug", 1)
	if _, err := a.store.db.ExecContext(ctx,
		"INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES($1,$2,CURRENT_TIMESTAMP)",
		machineCode, oldYAML); err != nil { t.Fatalf("seed approved node config: %v", err) }

	t.Run("rollback", func(t *testing.T) {
		tx, err := a.store.db.BeginTx(ctx, nil)
		if err != nil { t.Fatalf("begin rollback transaction: %v", err) }
		if _, _, err := repo.GetVersionTx(ctx, tx, templateID, published.Version); err != nil {
			_ = tx.Rollback()
			t.Fatalf("lock profile version: %v", err)
		}
		if err := repo.ApplyConfigTx(ctx, tx, machineCode, templateID, published.Version, oldYAML, newYAML); err != nil {
			_ = tx.Rollback()
			t.Fatalf("apply profile config in transaction: %v", err)
		}
		if err := tx.Rollback(); err != nil { t.Fatalf("rollback transaction: %v", err) }
		var got string
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT yaml_text FROM node_configs WHERE machine_code=$1", machineCode).Scan(&got); err != nil {
			t.Fatalf("read config after rollback: %v", err)
		}
		if got != oldYAML { t.Fatalf("config after rollback changed: got %q", got) }
		var bindings, history int
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM node_template_bindings WHERE machine_code=$1", machineCode).Scan(&bindings); err != nil { t.Fatal(err) }
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM node_template_history WHERE machine_code=$1", machineCode).Scan(&history); err != nil { t.Fatal(err) }
		if bindings != 0 || history != 0 { t.Fatalf("rollback left binding=%d history=%d", bindings, history) }
	})

	t.Run("stale approved config is rejected", func(t *testing.T) {
		tx, err := a.store.db.BeginTx(ctx, nil)
		if err != nil { t.Fatalf("begin stale-config transaction: %v", err) }
		if _, _, err := repo.GetVersionTx(ctx, tx, templateID, published.Version); err != nil {
			_ = tx.Rollback()
			t.Fatalf("lock profile version: %v", err)
		}
		if err := repo.ApplyConfigTx(ctx, tx, machineCode, templateID, published.Version, oldYAML+"stale", newYAML); err == nil {
			_ = tx.Rollback()
			t.Fatal("stale approved YAML was accepted")
		}
		if err := tx.Rollback(); err != nil { t.Fatalf("rollback stale-config transaction: %v", err) }
		var got string
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT yaml_text FROM node_configs WHERE machine_code=$1", machineCode).Scan(&got); err != nil { t.Fatal(err) }
		if got != oldYAML { t.Fatalf("stale-config attempt changed node YAML: %q", got) }
	})

	t.Run("commit", func(t *testing.T) {
		tx, err := a.store.db.BeginTx(ctx, nil)
		if err != nil { t.Fatalf("begin commit transaction: %v", err) }
		if _, _, err := repo.GetVersionTx(ctx, tx, templateID, published.Version); err != nil {
			_ = tx.Rollback()
			t.Fatalf("lock profile version: %v", err)
		}
		if err := repo.ApplyConfigTx(ctx, tx, machineCode, templateID, published.Version, oldYAML, newYAML); err != nil {
			_ = tx.Rollback()
			t.Fatalf("apply profile config in transaction: %v", err)
		}
		if err := tx.Commit(); err != nil { t.Fatalf("commit transaction: %v", err) }
		var got string
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT yaml_text FROM node_configs WHERE machine_code=$1", machineCode).Scan(&got); err != nil {
			t.Fatalf("read committed config: %v", err)
		}
		if got != newYAML { t.Fatalf("committed config = %q, want candidate", got) }
		var templateIDGot, source string
		var version int
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT template_id,template_version,source FROM node_template_bindings WHERE machine_code=$1", machineCode).
			Scan(&templateIDGot, &version, &source); err != nil { t.Fatalf("read committed binding: %v", err) }
		if templateIDGot != templateID || version != published.Version || source != "template" {
			t.Fatalf("binding=(%q,%d,%q), want (%q,%d,template)", templateIDGot, version, source, templateID, published.Version)
		}
		var history int
		if err := a.store.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM node_template_history WHERE machine_code=$1", machineCode).Scan(&history); err != nil { t.Fatal(err) }
		if history != 1 { t.Fatalf("history rows=%d, want 1", history) }
	})
}
