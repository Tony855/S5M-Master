package app

import (
	"net/http"
	"encoding/json"
	"fmt"
	"time"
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
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":false}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Unix()),
	}); err != nil { t.Fatal(err) }

	get := httptest.NewRecorder()
	app.handleGetAgentHostIsolation(get, hostIsolationRequest(http.MethodGet, code, ""))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"sync_status":"not_configured"`) {
		t.Fatalf("initial GET status=%d body=%s", get.Code, get.Body.String())
	}

	put := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(put, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10","198.51.100.0/24"],"ipv6":["2001:db8::10/128"]}}}`))
	if put.Code != http.StatusAccepted || !strings.Contains(put.Body.String(), `"generation":1`) ||
		!strings.Contains(put.Body.String(), `"sync_status":"pending"`) {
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
	var queued map[string]any
	if err := json.Unmarshal([]byte(settings["agent_command_"+code]), &queued); err != nil {
		t.Fatalf("decode queued Host Isolation command: %v", err)
	}
	if queued["type"] != "host_isolation.apply" || queued["generation"] != float64(1) {
		t.Fatalf("unexpected queued Host Isolation command: %#v", queued)
	}
	var desired struct { SHA256 string `json:"sha256"` }
	if err := json.Unmarshal([]byte(raw), &desired); err != nil { t.Fatal(err) }
	evidence := `{"generation":1,"sha256":"`+desired.SHA256+`","verified":true,"scope":"linux-docker-host"}`
	if err := app.ackAgentWSCommand(code, queued["id"].(string), "success", "verified", evidence); err != nil {
		t.Fatalf("persist Host Isolation ACK: %v", err)
	}
	applied := httptest.NewRecorder()
	app.handleGetAgentHostIsolation(applied, hostIsolationRequest(http.MethodGet, code, ""))
	if applied.Code != http.StatusOK || !strings.Contains(applied.Body.String(), `"sync_status":"applied"`) ||
		!strings.Contains(applied.Body.String(), `"applied_generation":1`) {
		t.Fatalf("GET after verified ACK status=%d body=%s", applied.Code, applied.Body.String())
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

func TestAgentHostIsolationRejectsRouterOSAndStaleCapabilities(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	for name, status := range map[string]string{
		"RouterOS": `{"runtime_platform":"routeros_container","tun_supported":false}`,
		"unknown": `{"runtime_platform":"unknown","tun_supported":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := app.store.UpdateSettings(map[string]string{
				"agent_status_"+code: status,
				"agent_lastseen_"+code: fmt.Sprint(time.Now().Unix()),
			}); err != nil { t.Fatal(err) }
			recorder := httptest.NewRecorder()
			app.handleSaveAgentHostIsolation(recorder, hostIsolationRequest(http.MethodPut, code,
				`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
			if recorder.Code != http.StatusConflict { t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String()) }
		})
	}
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":true}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Add(-2*time.Minute).Unix()),
	}); err != nil { t.Fatal(err) }
	recorder := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(recorder, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
	if recorder.Code != http.StatusConflict { t.Fatalf("stale capability status=%d body=%s", recorder.Code, recorder.Body.String()) }
}
