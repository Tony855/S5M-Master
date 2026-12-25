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
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"sync_status":"not_configured"`) || !strings.Contains(get.Body.String(), `"enabled":false`) {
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
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`))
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


func TestAgentHostIsolationCannotEnableWithEmptyAllowlist(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":false}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Unix()),
	}); err != nil { t.Fatal(err) }
	recorder := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(recorder, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "白名单为空时不能启用") {
		t.Fatalf("empty allowlist enable status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil { t.Fatal(err) }
	if settings[hostIsolationSettingKey(code)] != "" || settings["agent_command_"+code] != "" {
		t.Fatalf("empty allowlist must not persist desired state or queue a command: %#v", settings)
	}
}

func TestAgentHostIsolationDisableWaitsForVerifiedAgentAck(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":false}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Unix()),
	}); err != nil { t.Fatal(err) }

	enable := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(enable, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`))
	if enable.Code != http.StatusAccepted { t.Fatalf("enable status=%d body=%s", enable.Code, enable.Body.String()) }

	settings, err := app.store.GetSettings()
	if err != nil { t.Fatal(err) }
	var enabledState hostStateTestEnvelope
	if err := json.Unmarshal([]byte(settings[hostIsolationSettingKey(code)]), &enabledState); err != nil { t.Fatal(err) }
	var enableCommand map[string]any
	if err := json.Unmarshal([]byte(settings["agent_command_"+code]), &enableCommand); err != nil { t.Fatal(err) }
	enableEvidence := fmt.Sprintf(`{"generation":%d,"sha256":"%s","verified":true,"scope":"linux-docker-host"}`,
		enabledState.Generation, enabledState.SHA256)
	if err := app.ackAgentWSCommand(code, enableCommand["id"].(string), "success", "verified", enableEvidence); err != nil { t.Fatal(err) }

	disable := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(disable, hostIsolationRequest(http.MethodPut, code,
		fmt.Sprintf(`{"expected_generation":%d,"enabled":false,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`, enabledState.Generation)))
	if disable.Code != http.StatusAccepted || !strings.Contains(disable.Body.String(), `"enabled":false`) {
		t.Fatalf("disable status=%d body=%s", disable.Code, disable.Body.String())
	}

	settings, err = app.store.GetSettings()
	if err != nil { t.Fatal(err) }
	var disabledState hostStateTestEnvelope
	if err := json.Unmarshal([]byte(settings[hostIsolationSettingKey(code)]), &disabledState); err != nil { t.Fatal(err) }
	var disableCommand map[string]any
	if err := json.Unmarshal([]byte(settings["agent_command_"+code]), &disableCommand); err != nil { t.Fatal(err) }
	if disableCommand["type"] != "host_isolation.apply" || disableCommand["enabled"] != false {
		t.Fatalf("unexpected disable command: %#v", disableCommand)
	}

	beforeAck := httptest.NewRecorder()
	app.handleGetAgentHostIsolation(beforeAck, hostIsolationRequest(http.MethodGet, code, ""))
	if !strings.Contains(beforeAck.Body.String(), `"enabled":false`) ||
		!strings.Contains(beforeAck.Body.String(), `"sync_status":"pending"`) {
		t.Fatalf("disable must remain pending before Agent ACK: %s", beforeAck.Body.String())
	}
	disableEvidence := fmt.Sprintf(`{"generation":%d,"sha256":"%s","verified":true,"scope":"linux-docker-host","disabled":true}`,
		disabledState.Generation, disabledState.SHA256)
	if err := app.ackAgentWSCommand(code, disableCommand["id"].(string), "success", "disabled", disableEvidence); err != nil { t.Fatal(err) }

	afterAck := httptest.NewRecorder()
	app.handleGetAgentHostIsolation(afterAck, hostIsolationRequest(http.MethodGet, code, ""))
	if !strings.Contains(afterAck.Body.String(), `"enabled":false`) ||
		!strings.Contains(afterAck.Body.String(), `"sync_status":"applied"`) ||
		!strings.Contains(afterAck.Body.String(), fmt.Sprintf(`"applied_generation":%d`, disabledState.Generation)) {
		t.Fatalf("verified disable ACK was not reflected: %s", afterAck.Body.String())
	}
}

type hostStateTestEnvelope struct {
	Generation uint64 `json:"generation"`
	SHA256 string `json:"sha256"`
}

func TestAgentHostIsolationRejectsDefaultRouteAndUnboundAgent(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":false}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Unix()),
	}); err != nil { t.Fatal(err) }
	emptyEnabled := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(emptyEnabled, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`))
	if emptyEnabled.Code != http.StatusBadRequest {
		t.Fatalf("enabled empty allowlist status=%d body=%s", emptyEnabled.Code, emptyEnabled.Body.String())
	}
	invalid := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(invalid, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["0.0.0.0/0"],"ipv6":[]}}}`))
	if invalid.Code != http.StatusBadRequest { t.Fatalf("invalid policy status=%d body=%s", invalid.Code, invalid.Body.String()) }

	unbound := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(unbound, hostIsolationRequest(http.MethodPut, "unknown_node",
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`))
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
				`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`))
			if recorder.Code != http.StatusConflict { t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String()) }
		})
	}
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_"+code: `{"runtime_platform":"linux_container","tun_supported":true}`,
		"agent_lastseen_"+code: fmt.Sprint(time.Now().Add(-2*time.Minute).Unix()),
	}); err != nil { t.Fatal(err) }
	recorder := httptest.NewRecorder()
	app.handleSaveAgentHostIsolation(recorder, hostIsolationRequest(http.MethodPut, code,
		`{"expected_generation":0,"enabled":true,"policy":{"version":1,"trusted_sources":{"ipv4":["192.0.2.10"],"ipv6":[]}}}`))
	if recorder.Code != http.StatusConflict { t.Fatalf("stale capability status=%d body=%s", recorder.Code, recorder.Body.String()) }
}
