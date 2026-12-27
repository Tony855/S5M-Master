package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		"draft_yaml": defaultMihomoTemplate,
	})
	if err != nil { t.Fatalf("marshal create request: %v", err) }
	created := callTemplateProfileHandler(t, a.handleCreateMihomoTemplateProfile, http.MethodPost,
		"/api/v1/mihomo/templates", string(createBody), "")
	if created.Code != http.StatusCreated {
		t.Fatalf("create status=%d, want %d; body=%s", created.Code, http.StatusCreated, created.Body.String())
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

func mustJSONQuote(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil { t.Fatalf("marshal JSON string: %v", err) }
	return string(data)
}
