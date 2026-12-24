package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hostIsolationRequest(method, code, body string) *http.Request {
	req := httptest.NewRequest(method, "/api/v1/agents/"+code+"/host-isolation", strings.NewReader(body))
	req.SetPathValue("code", code)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestAgentHostIsolationDesiredPolicyIsPerNodeAndGenerationFenced(t *testing.T) {
	app, code, _ := websocketTestApp(t)

	get := httptest.NewRecorder()
	app.handleGetAgentHostIsolation(get, hostIsolationRequest(http.MethodGet, code, ""))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"sync_status":"not_configured"`) {
		t.Fatalf("initial GET status=%d body=%s", get.Code, get.Body.String())
	}

	put := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(put, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10","198.51.100.0/24"],"ipv6":["2001:db8::10/128"]}}}`))
	if put.Code != http.StatusAccepted || !strings.Contains(put.Body.String(), `"generation":1`) ||
		!strings.Contains(put.Body.String(), `"sync_status":"pending_agent_protocol"`) {
		t.Fatalf("PUT status=%d body=%s", put.Code, put.Body.String())
	}

	stale := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(stale, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale PUT status=%d body=%s, want 409", stale.Code, stale.Body.String())
	}

	settings, err := app.store.GetSettings()
	if err != nil { t.Fatal(err) }
	raw := settings[hostIsolationSettingKey(code)]
	if !strings.Contains(raw, `"198.51.100.0/24"`) || !strings.Contains(raw, `"2001:db8::10/128"`) {
		t.Fatalf("saved per-Agent policy missing entries: %s", raw)
	}
}

func TestAgentHostIsolationRejectsDefaultRouteAndUnboundAgent(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	invalid := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(invalid, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["0.0.0.0/0"],"ipv6":[]}}}`))
	if invalid.Code != http.StatusBadRequest { t.Fatalf("invalid policy status=%d body=%s", invalid.Code, invalid.Body.String()) }

	unbound := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(unbound, hostIsolationRequest(http.MethodPut, "unknown_node",
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
	if unbound.Code != http.StatusNotFound { t.Fatalf("unbound Agent status=%d body=%s", unbound.Code, unbound.Body.String()) }
}

func TestHostIsolationSettingIsHiddenFromGenericSettings(t *testing.T) {
	if !isInternalSettingKey(hostIsolationSettingPrefix+"ws_node_01") {
		t.Fatal("Host Isolation desired policy must not be exposed by generic settings")
	}
}
