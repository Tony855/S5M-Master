package app

import (
	"encoding/json"
	"strings"
	"testing"
	"net/http"
	"net/http/httptest"

	"github.com/gorilla/websocket"
	"time"
)

func validAgentTelemetry() map[string]any {
	return map[string]any{
		"upload_speed": float64(1024),
		"download_speed": float64(2048),
		"upload_total": float64(10000),
		"download_total": float64(20000),
		"connections": float64(7),
		"traffic_error": "",
		"connections_error": "",
	}
}

func TestValidateAgentWSStatusLifecycleAndFenceFields(t *testing.T) {
	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total": float64(10),
		"download_total": float64(20),
		"upload_speed": float64(1),
		"download_speed": float64(2),
		"connections": float64(3),
		"config_sha256": "",
		"last_error": "",
		"agent_lifecycle_state_known": true,
		"agent_lifecycle_mode": "locked",
		"agent_lifecycle_generation": float64(9),
		"agent_lifecycle_applied_generation": float64(8),
		"agent_lifecycle_acknowledged_generation": float64(8),
		"agent_lifecycle_activated_generation": float64(8),
		"agent_failed_apply_receipt_pending": true,
		"agent_revocation_fence_known": true,
		"agent_revocation_fence_active": true,
		"agent_revocation_active_epoch": float64(4),
		"agent_revocation_clear_watermark_epoch": float64(3),
	}
	if err := validateAgentWSStatus(status); err != nil {
		t.Fatalf("valid lifecycle/Fence telemetry rejected: %v", err)
	}
	cases := []struct {
		name string
		key string
		value any
	}{
		{"unknown lifecycle mode", "agent_lifecycle_mode", "running"},
		{"fractional generation", "agent_lifecycle_generation", float64(1.5)},
		{"negative revoke epoch", "agent_revocation_active_epoch", float64(-1)},
		{"string fence flag", "agent_revocation_fence_active", "true"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := make(map[string]any, len(status))
			for key, value := range status { candidate[key] = value }
			candidate[tc.key] = tc.value
			if err := validateAgentWSStatus(candidate); err == nil {
				t.Fatalf("malformed %s was accepted", tc.key)
			}
		})
	}
}

func TestSanitizeAgentWSStatusDiagnosticsRedactsSecretsAndPaths(t *testing.T) {
	status := map[string]any{
		"last_error": "token=agent-secret failed at /opt/s5m-agent/data/config.yaml",
		"traffic_error": "password=proxy-secret",
		"connections_error": "Authorization: Bearer bearer-secret",
	}
	sanitizeAgentStatusDiagnostics(status)
	for _, key := range []string{"last_error", "traffic_error", "connections_error"} {
		value, ok := status[key].(string)
		if !ok {
			t.Fatalf("%s was not retained as a string: %#v", key, status[key])
		}
		for _, secret := range []string{"agent-secret", "proxy-secret", "bearer-secret", "/opt/s5m-agent/data"} {
			if strings.Contains(value, secret) {
				t.Fatalf("%s leaked %q after sanitization: %q", key, secret, value)
			}
		}
	}
}

func TestValidateAgentWSTelemetryRejectsMalformedMetrics(t *testing.T) {
	if err := validateAgentWSTelemetry(validAgentTelemetry()); err != nil {
		t.Fatalf("valid telemetry rejected: %v", err)
	}
	cases := []struct {
		name string
		change func(map[string]any)
	}{
		{"negative speed", func(v map[string]any) { v["upload_speed"] = float64(-1) }},
		{"fractional connections", func(v map[string]any) { v["connections"] = float64(1.5) }},
		{"string counter", func(v map[string]any) { v["download_total"] = "200" }},
		{"oversized diagnostic", func(v map[string]any) { v["traffic_error"] = strings.Repeat("x", 513) }},
		{"missing field", func(v map[string]any) { delete(v, "connections") }},
		{"invalid stale flag", func(v map[string]any) { v["telemetry_stale"] = "true" }},
		{"fractional sample timestamp", func(v map[string]any) { v["telemetry_sampled_at_ms"] = float64(1.5) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := validAgentTelemetry()
			tc.change(value)
			if err := validateAgentWSTelemetry(value); err == nil {
				t.Fatal("malformed telemetry unexpectedly accepted")
			}
		})
	}
}

func TestHTTPAgentHeartbeatRedactsSensitiveDiagnosticsBeforePersistence(t *testing.T) {
	app, code, token := websocketTestApp(t)
	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total": float64(1),
		"download_total": float64(2),
		"upload_speed": float64(3),
		"download_speed": float64(4),
		"connections": float64(1),
		"config_sha256": "",
		"last_error": "token=http-secret failed at /opt/s5m-agent/data/config.yaml",
	}
	body, err := json.Marshal(status)
	if err != nil { t.Fatal(err) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil { t.Fatal(err) }
	var persisted map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode persisted status: %v", err)
	}
	got, _ := persisted["last_error"].(string)
	for _, secret := range []string{"http-secret", "/opt/s5m-agent/data"} {
		if strings.Contains(got, secret) {
			t.Fatalf("HTTP heartbeat persisted sensitive diagnostic %q: %q", secret, got)
		}
	}
}

func TestAgentWebSocketPersistsThrottledTelemetrySnapshot(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial Agent WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil { t.Fatalf("read welcome: %v", err) }

	telemetry := validAgentTelemetry()
	telemetry["traffic_error"] = "token=ws-traffic-secret"
	telemetry["connections_error"] = "Authorization: Bearer ws-bearer-secret"
	telemetry["telemetry_stale"] = true
	telemetry["telemetry_sampled_at_ms"] = float64(1793520000000)
	if err := conn.WriteJSON(map[string]any{"type": "telemetry", "status": telemetry}); err != nil {
		t.Fatalf("send telemetry: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		settings, readErr := app.store.GetSettings()
		if readErr != nil { t.Fatalf("read settings: %v", readErr) }
		var saved map[string]any
		_ = json.Unmarshal([]byte(settings["agent_status_"+code]), &saved)
		if saved["upload_speed"] == float64(1024) && saved["connections"] == float64(7) {
			if saved["telemetry_received_at_ms"] == nil { t.Fatal("telemetry timestamp was not persisted") }
			if saved["telemetry_stale"] != true { t.Fatalf("stale flag was not forwarded: %#v", saved["telemetry_stale"]) }
			if saved["telemetry_sampled_at_ms"] != float64(1793520000000) { t.Fatalf("sample timestamp was not forwarded: %#v", saved["telemetry_sampled_at_ms"]) }
			for _, key := range []string{"traffic_error", "connections_error"} {
				value, _ := saved[key].(string)
				for _, secret := range []string{"ws-traffic-secret", "ws-bearer-secret"} {
					if strings.Contains(value, secret) { t.Fatalf("%s leaked %q: %q", key, secret, value) }
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("telemetry snapshot was not persisted")
}


func TestAgentWebSocketInvalidTelemetryDoesNotConsumeNextControlResponse(t *testing.T) {
	app, _, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial Agent WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil { t.Fatalf("read welcome: %v", err) }
	if welcome["type"] != "welcome" { t.Fatalf("unexpected welcome: %#v", welcome) }

	invalidTelemetry := validAgentTelemetry()
	invalidTelemetry["upload_speed"] = float64(-1)
	if err := conn.WriteJSON(map[string]any{"type": "telemetry", "status": invalidTelemetry}); err != nil {
		t.Fatalf("send invalid telemetry: %v", err)
	}

	heartbeatStatus := map[string]any{
		"mihomo_version": "v1.19.3", "mihomo_healthy": true,
		"upload_total": float64(10), "download_total": float64(20),
		"upload_speed": float64(1), "download_speed": float64(2),
		"connections": float64(3), "config_sha256": "", "last_error": "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-after-invalid-telemetry", "status": heartbeatStatus}); err != nil {
		t.Fatalf("send heartbeat after invalid telemetry: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read heartbeat ACK after invalid telemetry: %v", err)
	}
	if response["type"] != "heartbeat.ack" || response["id"] != "hb-after-invalid-telemetry" || response["ok"] != true {
		t.Fatalf("invalid telemetry polluted the next control response: %#v", response)
	}
}
