package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

func websocketTestApp(t *testing.T) (*App, string, string) {
	t.Helper()
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "agent-ws.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.db.Close() })

	const code = "ws_node_01"
	const secret = "ws-dedicated-secret"
	app := &App{store: store, jwtKey: []byte("test-ws-signing-key")}
	receivedAt := time.Now().Unix()
	statusJSON, err := json.Marshal(map[string]any{
		"agent_lifecycle_state_known": true,
		"agent_lifecycle_mode": "bootstrap_direct",
		"agent_lifecycle_generation": uint64(0),
		"agent_lifecycle_applied_generation": uint64(0),
		"agent_lifecycle_acknowledged_generation": uint64(0),
		"agent_lifecycle_activated_generation": uint64(0),
		"agent_failed_apply_generation": uint64(0),
		"agent_failed_apply_receipt_pending": false,
		"runtime_platform": "linux_container",
		"tun_supported": true,
		"received_at": receivedAt,
	})
	if err != nil { t.Fatalf("marshal Agent lifecycle fixture: %v", err) }
	if err := store.UpdateSettings(map[string]string{
		"agent_token":           "global-secret",
		"agent_machine_" + code: secret,
		"agent_lastseen_" + code: strconv.FormatInt(receivedAt, 10),
		"agent_status_" + code: string(statusJSON),
	}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	// websocketTestApp models a fully enrolled Agent. Tests that exercise
	// pre-registration behavior must explicitly clear registered_at.
	if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
		t.Fatalf("EnsureAgentIdentity: %v", err)
	}
	if _, err := store.db.Exec(
		"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?",
		code,
	); err != nil {
		t.Fatalf("mark test Agent registered: %v", err)
	}
	sum := sha256.Sum256([]byte(secret))
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": code, "role": "agent", "ver": hex.EncodeToString(sum[:]),
	}).SignedString(app.jwtKey)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return app, code, token
}


// clearAgentHeartbeatFixture removes the lifecycle seed for tests whose
// contract is that a rejected heartbeat must leave an initially empty status.
func clearAgentHeartbeatFixture(t *testing.T, app *App, machineCode string) {
	t.Helper()
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + machineCode: "",
		"agent_lastseen_" + machineCode: "",
	}); err != nil {
		t.Fatalf("clear Agent heartbeat fixture: %v", err)
	}
}

// floatMap converts JSON-number-like test payloads to float64 values, matching
// encoding/json's decoding behavior on the server.
func floatMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		switch number := value.(type) {
		case int:
			out[key] = float64(number)
		case int64:
			out[key] = float64(number)
		default:
			out[key] = value
		}
	}
	return out
}

func acknowledgeTestAgentConfig(t *testing.T, conn *websocket.Conn, response map[string]any) {
	t.Helper()
	requestID, _ := response["id"].(string)
	generation, ok := response["config_generation"].(float64)
	policyHash, _ := response["sha256"].(string)
	if requestID == "" || !ok || generation <= 0 || len(policyHash) != 64 {
		t.Fatalf("cannot ACK malformed generation-aware config response: %#v", response)
	}
	applyState := "applied"
	if response["type"] == "config.unchanged" { applyState = "unchanged" }
	if err := conn.WriteJSON(map[string]any{
		"type":"config.ack","id":requestID,"config_generation":uint64(generation),
		"apply_state":applyState,"applied_sha256":policyHash,
		"rollback_state":"none",
		"message":"test fixture durably applied config",
	}); err != nil { t.Fatalf("send config ACK for %s: %v",requestID,err) }
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil { t.Fatalf("read config ACK for %s: %v",requestID,err) }
	if ack["type"]!="config.acknowledged" || ack["id"]!=requestID || ack["ok"]!=true {
		t.Fatalf("invalid config ACK for %s: %#v",requestID,ack)
	}
	// An unchanged response confirms the already-active immutable generation.
	// It is not a new Apply transaction and must not emit an Activated receipt
	// using its fresh request ID. Only a newly applied snapshot can be activated.
	if response["type"] == "config.unchanged" {
		return
	}
	if response["type"] != "config.sync" {
		t.Fatalf("unexpected config response type for activation: %#v", response["type"])
	}
	if err := conn.WriteJSON(map[string]any{
		"type":"config.activated","id":requestID,"config_generation":uint64(generation),
		"applied_sha256":policyHash,
	}); err != nil { t.Fatalf("send Activated receipt for %s: %v",requestID,err) }
	var activated map[string]any
	if err := conn.ReadJSON(&activated); err != nil { t.Fatalf("read Activated ACK for %s: %v",requestID,err) }
	if activated["type"]!="config.activated.acknowledged" || activated["id"]!=requestID || activated["ok"]!=true {
		t.Fatalf("invalid Activated ACK for %s: %#v",requestID,activated)
	}
}

func TestAgentWebSocketRejectsUnauthorizedHandshake(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	_, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	if err == nil {
		t.Fatal("unauthorized WebSocket handshake unexpectedly succeeded")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("handshake response = %#v, want HTTP 401", response)
	}
}

func TestAgentWebSocketAcceptsHeartbeatAndPersistsStatus(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if welcome["type"] != "welcome" {
		t.Fatalf("welcome type = %#v", welcome["type"])
	}

	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"runtime_platform": "routeros_container",
		"tun_supported": false,
		"upload_total":   12,
		"download_total": 34,
		"upload_speed":   1,
		"download_speed": 2,
		"connections":    3,
		"config_sha256":  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"last_error":     "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-1", "status": floatMap(status)}); err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read heartbeat ACK: %v", err)
	}
	if ack["type"] != "heartbeat.ack" || ack["id"] != "hb-1" || ack["ok"] != true {
		t.Fatalf("unexpected ACK: %#v", ack)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &saved); err != nil {
		t.Fatalf("decode persisted status: %v", err)
	}
	if saved["mihomo_version"] != "v1.19.3" || saved["received_at"] == nil {
		t.Fatalf("unexpected persisted status: %#v", saved)
	}
	if saved["runtime_platform"] != "routeros_container" || saved["tun_supported"] != false {
		t.Fatalf("runtime capabilities were not persisted: %#v", saved)
	}
	if settings["agent_lastseen_"+code] == "" {
		t.Fatal("heartbeat did not persist last-seen timestamp")
	}
}

func TestAgentWebSocketSupersededConnectionCannotOverwriteStatus(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatalf("dial authenticated WebSocket: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil {
			conn.Close()
			t.Fatalf("read welcome: %v", err)
		}
		if welcome["type"] != "welcome" {
			conn.Close()
			t.Fatalf("welcome type = %#v", welcome["type"])
		}
		return conn
	}

	oldConn := dial()
	defer oldConn.Close()
	newConn := dial()
	defer newConn.Close()

	status := map[string]any{
		"mihomo_version": "stale-connection",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	if err := oldConn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-old", "status": floatMap(status)}); err != nil {
		t.Fatalf("send heartbeat on superseded connection: %v", err)
	}
	if _, _, err := oldConn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("superseded connection should close cleanly, got %v", err)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatalf("superseded connection persisted status: %#v", settings)
	}

	freshStatus := map[string]any{}
	for k, v := range status {
		freshStatus[k] = v
	}
	freshStatus["mihomo_version"] = "current-connection"
	if err := newConn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-new", "status": floatMap(freshStatus)}); err != nil {
		t.Fatalf("send heartbeat on current connection: %v", err)
	}
	var response map[string]any
	if err := newConn.ReadJSON(&response); err != nil {
		t.Fatalf("read current connection ACK: %v", err)
	}
	if response["type"] != "heartbeat.ack" || response["id"] != "hb-new" {
		t.Fatalf("unexpected current connection response: %#v", response)
	}
	settings, err = app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings after current heartbeat: %v", err)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &saved); err != nil {
		t.Fatalf("decode current status: %v", err)
	}
	if saved["mihomo_version"] != "current-connection" {
		t.Fatalf("status overwritten by stale connection: %#v", saved)
	}
}

func TestAgentWebSocketStaleConnectionCannotMutateAfterReconnect(t *testing.T) {
	app, _, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatalf("dial authenticated WebSocket: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil {
			conn.Close()
			t.Fatalf("read welcome: %v", err)
		}
		return conn
	}

	oldConn := dial()
	defer oldConn.Close()
	middleConn := dial()
	middleConn.Close()
	latestConn := dial()
	defer latestConn.Close()

	status := map[string]any{
		"mihomo_version": "stale-connection",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	if err := oldConn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-aba", "status": floatMap(status)}); err != nil {
		t.Fatalf("send heartbeat on stale connection: %v", err)
	}
	if _, _, err := oldConn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("stale connection should close cleanly, got %v", err)
	}
}

func TestHTTPAgentHeartbeatRejectsInvalidTelemetry(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(-1),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatal("invalid HTTP heartbeat must not be persisted")
	}
}

func TestAgentWebSocketHeartbeatRecoversAfterControllerStateReset(t *testing.T) {
	app, code, token := websocketTestApp(t)
	oldStatus := `{"mihomo_version":"old","mihomo_healthy":true,"upload_total":1,"download_total":2,"upload_speed":0,"download_speed":0,"connections":0,"config_sha256":"","last_error":"","received_at":1}`
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + code:   oldStatus,
		"agent_lastseen_" + code: "1",
	}); err != nil {
		t.Fatalf("seed persisted status: %v", err)
	}

	// Simulate a controller restart: persisted settings survive, but in-memory
	// connection generations and heartbeat ordering timestamps do not.
	app.agentHeartbeatAt = nil
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}

	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-recovery", "status": floatMap(status)}); err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read heartbeat ack: %v", err)
	}
	if ack["type"] != "heartbeat.ack" || ack["id"] != "hb-recovery" || ack["ok"] != true {
		t.Fatalf("unexpected heartbeat ack: %#v", ack)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode persisted status: %v", err)
	}
	if persisted["mihomo_version"] != "v1.19.3" {
		t.Fatalf("persisted status was not recovered after state reset: %#v", persisted)
	}
	lastSeen, err := strconv.ParseInt(settings["agent_lastseen_"+code], 10, 64)
	if err != nil || lastSeen <= 1 {
		t.Fatalf("lastseen = %q, want fresh timestamp; err=%v", settings["agent_lastseen_"+code], err)
	}
}

func TestHTTPAgentHeartbeatAcceptsAfterControllerStateReset(t *testing.T) {
	app, code, token := websocketTestApp(t)
	oldStatus := `{"mihomo_version":"old","mihomo_healthy":true,"upload_total":1,"download_total":2,"upload_speed":0,"download_speed":0,"connections":0,"config_sha256":"","last_error":"","received_at":1}`
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + code:   oldStatus,
		"agent_lastseen_" + code: "1",
	}); err != nil {
		t.Fatalf("seed persisted status: %v", err)
	}

	// A controller restart clears in-memory heartbeat ordering state while the
	// persisted node status remains. The first valid heartbeat must recover it.
	app.agentHeartbeatAt = nil
	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode persisted status: %v", err)
	}
	if persisted["mihomo_version"] != "v1.19.3" {
		t.Fatalf("persisted status was not recovered after state reset: %#v", persisted)
	}
	lastSeen, err := strconv.ParseInt(settings["agent_lastseen_"+code], 10, 64)
	if err != nil || lastSeen <= 1 {
		t.Fatalf("lastseen = %q, want fresh timestamp; err=%v", settings["agent_lastseen_"+code], err)
	}
}

func TestHTTPAgentHeartbeatDoesNotOverwriteNewerHeartbeat(t *testing.T) {
	app, code, token := websocketTestApp(t)
	newerStatus := `{"mihomo_version":"newer","mihomo_healthy":true,"upload_total":12,"download_total":34,"upload_speed":1,"download_speed":2,"connections":3,"config_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","last_error":"","received_at":123}`
	if err := app.store.UpdateSettings(map[string]string{
		"agent_status_" + code:   newerStatus,
		"agent_lastseen_" + code: "123",
	}); err != nil {
		t.Fatalf("seed newer status: %v", err)
	}
	app.agentHeartbeatAt = map[string]int64{code: time.Now().Add(time.Minute).UnixNano()}

	status := map[string]any{
		"mihomo_version": "older",
		"mihomo_healthy": true,
		"upload_total":   float64(1),
		"download_total": float64(2),
		"upload_speed":   float64(3),
		"download_speed": float64(4),
		"connections":    float64(1),
		"config_sha256":  strings.Repeat("b", 64),
		"last_error":     "",
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != newerStatus || settings["agent_lastseen_"+code] != "123" {
		t.Fatalf("stale heartbeat overwrote newer status: %#v", settings)
	}
}

func TestAgentWebSocketRejectsHeartbeatMissingRequiredFields(t *testing.T) {
	app, _, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "heartbeat", "id": "hb-bad", "status": map[string]any{"mihomo_version": "v1.0.0"},
	}); err != nil {
		t.Fatalf("send invalid heartbeat: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read validation response: %v", err)
	}
	if response["type"] != "error" || response["id"] != "hb-bad" {
		t.Fatalf("unexpected validation response: %#v", response)
	}
}

func TestValidateAgentWSStatusRejectsInvalidValues(t *testing.T) {
	valid := func() map[string]any {
		return map[string]any{
			"mihomo_version": "v1.19.3",
			"mihomo_healthy": true,
			"upload_total":   float64(12),
			"download_total": float64(34),
			"upload_speed":   float64(1),
			"download_speed": float64(2),
			"connections":    float64(3),
			"config_sha256":  strings.Repeat("a", 64),
			"last_error":     "",
		}
	}
	tests := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr bool
	}{
		{name: "valid", mutate: func(map[string]any) {}},
		{name: "empty hash allowed", mutate: func(s map[string]any) { s["config_sha256"] = "" }},
		{name: "healthy without version", mutate: func(s map[string]any) { s["mihomo_version"] = "" }, wantErr: true},
		{name: "wrong healthy type", mutate: func(s map[string]any) { s["mihomo_healthy"] = "true" }, wantErr: true},
		{name: "negative counter", mutate: func(s map[string]any) { s["upload_total"] = float64(-1) }, wantErr: true},
		{name: "fractional counter", mutate: func(s map[string]any) { s["download_total"] = float64(1.5) }, wantErr: true},
		{name: "wrong connections type", mutate: func(s map[string]any) { s["connections"] = "many" }, wantErr: true},
		{name: "invalid hash", mutate: func(s map[string]any) { s["config_sha256"] = "abc" }, wantErr: true},
		{name: "oversized error", mutate: func(s map[string]any) { s["last_error"] = strings.Repeat("x", agentWSMaxErrorBytes+1) }, wantErr: true},
		{name: "missing field", mutate: func(s map[string]any) { delete(s, "connections") }, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := valid()
			tt.mutate(status)
			err := validateAgentWSStatus(status)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateAgentWSStatus() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestAgentWebSocketDoesNotPersistInvalidStatus(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    "many",
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-invalid", "status": status}); err != nil {
		t.Fatalf("send invalid heartbeat: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read validation response: %v", err)
	}
	if response["type"] != "error" || response["id"] != "hb-invalid" {
		t.Fatalf("unexpected validation response: %#v", response)
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatal("invalid heartbeat must not be persisted")
	}
}

func TestHTTPAgentHeartbeatRejectsMissingRequiredFields(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	body := strings.NewReader(`{"mihomo_version":"v1.19.3","mihomo_healthy":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "心跳缺少必需字段") {
		t.Fatalf("response should explain missing heartbeat field, got %s", rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatal("invalid HTTP heartbeat must not be persisted")
	}
}

func TestHTTPAgentHeartbeatAcceptsCompleteTelemetry(t *testing.T) {
	app, code, token := websocketTestApp(t)
	status := map[string]any{
		"hostname":       "edge-node-01",
		"os":             "linux",
		"arch":           "amd64",
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode persisted status: %v", err)
	}
	if persisted["received_at"] == nil || persisted["mihomo_version"] != "v1.19.3" {
		t.Fatalf("complete heartbeat not persisted correctly: %#v", persisted)
	}
}

// TestAgentTelemetrySequenceClearedWhenOfflineBindingIsRevoked verifies that
// sequence state is removed even when the Agent has no active WebSocket session.
func TestAgentTelemetrySequenceClearedWhenOfflineBindingIsRevoked(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	app.agentTelemetrySeq = map[string]uint64{code: 42}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}
	if _, ok := app.agentTelemetrySeq[code]; ok {
		t.Fatalf("offline Agent telemetry sequence was retained after revocation: %#v", app.agentTelemetrySeq)
	}
	if _, ok := app.agentWSConnections[code]; ok {
		t.Fatal("offline Agent unexpectedly had an active WebSocket session")
	}
}

// TestAgentWebSocketCannotPersistHeartbeatAfterAuthorizationRevocation verifies
// that deleting an Agent binding invalidates its already-open WebSocket session.
func TestAgentWebSocketCannotPersistHeartbeatAfterAuthorizationRevocation(t *testing.T) {
	app, code, token := websocketTestApp(t)
	app.agentTelemetryPersistAt = map[string]time.Time{code: time.Now()}
	app.agentTelemetryLogAt = map[string]time.Time{code: time.Now()}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-revoked", "status": status}); err != nil {
		t.Fatalf("send heartbeat after revocation: %v", err)
	}
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("revoked WebSocket should close cleanly, got %v", err)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatalf("revoked Agent heartbeat was persisted: %#v", settings)
	}
	if _, ok := app.agentTelemetryPersistAt[code]; ok {
		t.Fatal("revoked Agent telemetry persistence timestamp was retained")
	}
	if _, ok := app.agentTelemetryLogAt[code]; ok {
		t.Fatal("revoked Agent telemetry log timestamp was retained")
	}
}

// TestHTTPAgentHeartbeatRejectsRevokedAuthorization verifies that a previously
// issued token cannot continue writing telemetry after its machine binding is removed.
func TestHTTPAgentHeartbeatRejectsRevokedAuthorization(t *testing.T) {
	app, code, token := websocketTestApp(t)
	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	status := map[string]any{
		"mihomo_version": "v1.19.3",
		"mihomo_healthy": true,
		"upload_total":   float64(12),
		"download_total": float64(34),
		"upload_speed":   float64(1),
		"download_speed": float64(2),
		"connections":    float64(3),
		"config_sha256":  strings.Repeat("a", 64),
		"last_error":     "",
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	app.handleAgentHeartbeat(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("heartbeat status = %d, want 401; body=%s", rec.Code, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatalf("revoked HTTP heartbeat was persisted: %#v", settings)
	}
}

func TestAgentWebSocketCommandRequestReturnsNoneWhenQueueEmpty(t *testing.T) {
	app, _, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "command.request", "id": "cmd-poll-1"}); err != nil {
		t.Fatalf("request command: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read command response: %v", err)
	}
	if response["type"] != "command.none" || response["id"] != "cmd-poll-1" {
		t.Fatalf("unexpected command response: %#v", response)
	}
}

func TestAgentWebSocketDeliversAndAcknowledgesPendingCommand(t *testing.T) {
	app, code, token := websocketTestApp(t)
	pending := map[string]string{
		"id":   "cmd-test-1",
		"type": "update_mihomo",
	}
	raw, err := json.Marshal(pending)
	if err != nil {
		t.Fatalf("marshal pending command: %v", err)
	}
	if err := app.store.UpdateSettings(map[string]string{"agent_command_" + code: string(raw)}); err != nil {
		t.Fatalf("queue pending command: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))

	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "command.request", "id": "poll-1"}); err != nil {
		t.Fatalf("request command: %v", err)
	}
	var delivered map[string]any
	if err := conn.ReadJSON(&delivered); err != nil {
		t.Fatalf("read delivered command: %v", err)
	}
	if delivered["type"] != "command.deliver" || delivered["id"] != "poll-1" {
		t.Fatalf("unexpected command envelope: %#v", delivered)
	}
	command, ok := delivered["command"].(map[string]any)
	if !ok || command["id"] != "cmd-test-1" || command["type"] != "update_mihomo" {
		t.Fatalf("unexpected delivered command: %#v", delivered["command"])
	}

	if err := conn.WriteJSON(map[string]any{
		"type": "command.ack", "id": "cmd-test-1",
		"command_status": "success", "message": "test completed",
	}); err != nil {
		t.Fatalf("send command ACK: %v", err)
	}
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read ACK confirmation: %v", err)
	}
	if ack["type"] != "command.acknowledged" || ack["id"] != "cmd-test-1" || ack["ok"] != true {
		t.Fatalf("unexpected ACK confirmation: %#v", ack)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read persisted command result: %v", err)
	}
	if settings["agent_command_"+code] != "" {
		t.Fatalf("acknowledged command remains queued: %s", settings["agent_command_"+code])
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(settings["agent_command_result_"+code]), &result); err != nil {
		t.Fatalf("decode persisted command result: %v", err)
	}
	if result["id"] != "cmd-test-1" || result["status"] != "success" || result["message"] != "test completed" {
		t.Fatalf("unexpected persisted command result: %#v", result)
	}
}

func TestAgentWebSocketCannotReadConfigAfterAuthorizationRevocation(t *testing.T) {
	app, code, token := websocketTestApp(t)
	const configYAML = "mixed-port: 7890\nsecret: retained-secret\n"
	if err := app.store.SaveNodeConfig(code, configYAML); err != nil {
		t.Fatalf("save node config: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	if err := conn.WriteJSON(map[string]any{"type": "config.request", "id": "cfg-after-revoke"}); err != nil {
		t.Fatalf("send config request after revocation: %v", err)
	}
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("revoked Agent connection should close before config delivery, got %v", err)
	}
}

func TestAgentWebSocketSupersededConnectionCannotReadPendingCommand(t *testing.T) {
	app, code, token := websocketTestApp(t)
	pending := `{"id":"cmd-current","type":"update_mihomo"}`
	if err := app.store.UpdateSettings(map[string]string{"agent_command_" + code: pending}); err != nil {
		t.Fatalf("seed pending command: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatalf("dial authenticated WebSocket: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil {
			conn.Close()
			t.Fatalf("read welcome: %v", err)
		}
		return conn
	}
	oldConn := dial()
	defer oldConn.Close()
	newConn := dial()
	defer newConn.Close()

	if err := oldConn.WriteJSON(map[string]any{"type": "command.request", "id": "old-connection"}); err != nil {
		t.Fatalf("send command request on superseded connection: %v", err)
	}
	if _, _, err := oldConn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("superseded connection should close before command delivery, got %v", err)
	}
}

// TestAgentWebSocketHeartbeatRevalidatesAuthorizationAfterBindingRemoval covers
// the in-flight handshake/revocation window: the socket generation still matches,
// but the Agent binding has already been removed.
func TestLegacyHTTPAgentEndpointsRejectRevokedBinding(t *testing.T) {
	app, code, token := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{
		"agent_command_" + code: `{"id":"cmd-after-revoke","type":"update_mihomo"}`,
	}); err != nil {
		t.Fatalf("seed pending command: %v", err)
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "config", handler: app.handleAgentConfig},
		{name: "command", handler: app.handleAgentCommand},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/"+tc.name, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			tc.handler(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_lastseen_"+code] != "" || settings["agent_command_"+code] != "" {
		t.Fatalf("revoked Agent state was recreated or command remained: %#v", settings)
	}
}

// TestAgentWebSocketSupportsMultipleRuntimeOperationsOnOneSession protects the
// persistent-session contract: heartbeat, config sync, command delivery, and ACK
// must work sequentially without opening a replacement connection.
func TestQueueAgentMihomoUpdateValidatesAndPersistsCommand(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	sha := strings.Repeat("a", 64)
	if err := app.queueAgentMihomoUpdate("ws_node_01", "v1.19.33", sha); err != nil {
		t.Fatalf("queueAgentMihomoUpdate: %v", err)
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	var command map[string]string
	if err := json.Unmarshal([]byte(settings["agent_command_ws_node_01"]), &command); err != nil {
		t.Fatalf("decode persisted command: %v", err)
	}
	if command["type"] != "update_mihomo" || command["version"] != "v1.19.33" || command["sha256"] != sha || command["id"] == "" {
		t.Fatalf("unexpected persisted command: %#v", command)
	}
	if err := app.queueAgentMihomoUpdate("ws_node_01", "v1.19.33", sha); err == nil || !strings.Contains(err.Error(), "已有待执行命令") {
		t.Fatalf("expected duplicate pending command rejection, got %v", err)
	}
}

func TestQueueAgentMihomoUpdateRejectsInvalidInputAndUnknownAgent(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	cases := []struct {
		name, machineCode, version, sha string
	}{
		{name: "bad machine code", machineCode: "bad code", version: "v1.19.33", sha: strings.Repeat("a", 64)},
		{name: "bad version", machineCode: "ws_node_01", version: "latest", sha: strings.Repeat("a", 64)},
		{name: "bad sha", machineCode: "ws_node_01", version: "v1.19.33", sha: "deadbeef"},
		{name: "unknown agent", machineCode: "unknown", version: "v1.19.33", sha: strings.Repeat("a", 64)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := app.queueAgentMihomoUpdate(tc.machineCode, tc.version, tc.sha); err == nil {
				t.Fatal("expected invalid command to be rejected")
			}
		})
	}
}

// TestAgentWebSocketHeartbeatTTLAllowsLongKernelUpdate guards against the server
// closing an Agent session while a bounded Mihomo download/restart/health check is
// still running and the Agent cannot send another heartbeat until it finishes.
func TestSafeAgentWebSocketErrorRedactsSensitiveDetails(t *testing.T) {
	err := fmt.Errorf("open /opt/s5m-agent/data/config.yaml failed: token=abc123 secret: xyz789: YAML syntax error")
	got := safeAgentWebSocketError("读取节点配置", err)
	if !strings.Contains(got, "读取节点配置失败") || !strings.Contains(got, "YAML syntax error") {
		t.Fatalf("diagnostic lost useful error details: %q", got)
	}
	for _, secret := range []string{"abc123", "xyz789", "/opt/s5m-agent"} {
		if strings.Contains(got, secret) {
			t.Fatalf("diagnostic leaked sensitive value %q: %q", secret, got)
		}
	}
}

func TestSafeAgentWebSocketErrorHandlesEmptyErrorAndBoundsLength(t *testing.T) {
	if got := safeAgentWebSocketError("读取节点配置", nil); got != "读取节点配置失败: 未知错误" {
		t.Fatalf("empty error diagnostic = %q", got)
	}
	got := safeAgentWebSocketError("读取节点配置", fmt.Errorf("%s", strings.Repeat("x", 1000)))
	if len(got) > 650 {
		t.Fatalf("diagnostic exceeds safe bound: %d bytes", len(got))
	}
}

func TestAgentWebSocketHeartbeatTTLAllowsLongKernelUpdate(t *testing.T) {
	if agentWSHeartbeatTTL < 5*time.Minute {
		t.Fatalf("agent WebSocket heartbeat TTL = %s; want at least 5 minutes for kernel updates", agentWSHeartbeatTTL)
	}
}

func TestAckAgentWSCommandRedactsSensitiveResultBeforePersisting(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	pending := `{"id":"cmd-redact","type":"update_mihomo"}`
	if err := app.store.UpdateSettings(map[string]string{"agent_command_" + code: pending}); err != nil {
		t.Fatalf("queue pending command: %v", err)
	}
	message := "token=super-secret failed at /tmp/private/config.yaml"
	if err := app.ackAgentWSCommand(code, "cmd-redact", "failed", message, ""); err != nil {
		t.Fatalf("ack command: %v", err)
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read command result: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(settings["agent_command_result_"+code]), &result); err != nil {
		t.Fatalf("decode command result: %v", err)
	}
	got, _ := result["message"].(string)
	if strings.Contains(got, "super-secret") || strings.Contains(got, "/tmp/private/config.yaml") {
		t.Fatalf("sensitive command result was persisted unredacted: %q", got)
	}
	if !strings.Contains(got, "[已隐藏]") || !strings.Contains(got, "[路径已隐藏]") {
		t.Fatalf("command result lost redaction markers: %q", got)
	}
}

func TestSanitizeAgentWebSocketTextRedactsJSONCredentialsAndBearerTokens(t *testing.T) {
	input := `{"token":"json-secret","api_key":"key-secret"} Authorization: Bearer bearer-secret`
	got := sanitizeAgentWebSocketText(input)
	for _, secret := range []string{"json-secret", "key-secret", "bearer-secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("sensitive value %q remained in sanitized text: %q", secret, got)
		}
	}
	if strings.Count(got, "[已隐藏]") < 3 {
		t.Fatalf("expected JSON credentials and bearer token to be redacted: %q", got)
	}
}

func TestSanitizeAgentWebSocketTextRedactsQuotedCredentialsWithSpacesAndEscapes(t *testing.T) {
	input := `{"token":"secret with spaces","password":"value with \"quote\"","api_key": "key with spaces"} token='plain value with spaces' Authorization: Bearer bearer-secret`
	got := sanitizeAgentWebSocketText(input)
	for _, secret := range []string{"secret with spaces", "value with", "quote", "key with spaces", "plain value with spaces", "bearer-secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("sensitive value %q remained in sanitized text: %q", secret, got)
		}
	}
	if strings.Count(got, "[已隐藏]") < 4 {
		t.Fatalf("expected quoted JSON credentials and bearer token to be redacted: %q", got)
	}
}

func TestAgentWebSocketPersistsConfigSyncErrorInHeartbeat(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	if welcome["type"] != "welcome" {
		t.Fatalf("unexpected welcome: %#v", welcome)
	}

	const reportedError = "Agent 配置同步失败: Mihomo reload rejected config"
	status := map[string]any{
		"mihomo_version": "v1.19.33", "mihomo_healthy": true,
		"upload_total": float64(12), "download_total": float64(34),
		"upload_speed": float64(1), "download_speed": float64(2),
		"connections": float64(3), "config_sha256": strings.Repeat("a", 64),
		"last_error": reportedError,
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-config-error", "status": status}); err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}
	var ack map[string]any
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read heartbeat ACK: %v", err)
	}
	if ack["type"] != "heartbeat.ack" || ack["id"] != "hb-config-error" || ack["ok"] != true {
		t.Fatalf("unexpected heartbeat ACK: %#v", ack)
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read persisted Agent settings: %v", err)
	}
	var persisted map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode persisted Agent status: %v", err)
	}
	if got, _ := persisted["last_error"].(string); got != reportedError {
		t.Fatalf("persisted last_error = %q, want %q", got, reportedError)
	}
	if settings["agent_lastseen_"+code] == "" {
		t.Fatal("heartbeat timestamp was not persisted with error status")
	}

	// A later healthy heartbeat must replace the stale error, not leave the
	// previous failure visible indefinitely in the console.
	recoveredStatus := map[string]any{
		"mihomo_version": "v1.19.33", "mihomo_healthy": true,
		"upload_total": float64(15), "download_total": float64(40),
		"upload_speed": float64(2), "download_speed": float64(3),
		"connections": float64(2), "config_sha256": strings.Repeat("b", 64),
		"last_error": "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "hb-config-recovered", "status": recoveredStatus}); err != nil {
		t.Fatalf("send recovered heartbeat: %v", err)
	}
	ack = nil
	if err := conn.ReadJSON(&ack); err != nil {
		t.Fatalf("read recovered heartbeat ACK: %v", err)
	}
	if ack["type"] != "heartbeat.ack" || ack["id"] != "hb-config-recovered" || ack["ok"] != true {
		t.Fatalf("unexpected recovered heartbeat ACK: %#v", ack)
	}
	settings, err = app.store.GetSettings()
	if err != nil {
		t.Fatalf("read recovered Agent settings: %v", err)
	}
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &persisted); err != nil {
		t.Fatalf("decode recovered Agent status: %v", err)
	}
	if got, _ := persisted["last_error"].(string); got != "" {
		t.Fatalf("stale last_error remained after recovery: %q", got)
	}
}

func TestAgentWebSocketIsClosedImmediatelyAfterAuthorizationRevocation(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+code, nil)
	revokeRec := httptest.NewRecorder()
	app.handleDeleteAgent(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", revokeRec.Code, revokeRec.Body.String())
	}

	// No heartbeat or further request is sent: revocation itself must close
	// the idle socket rather than waiting for the next message/TTL timeout.
	_, _, err = conn.ReadMessage()
	if err == nil {
		t.Fatal("revoked idle WebSocket remained open")
	}
	if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		t.Fatalf("unexpected WebSocket close error: %v", err)
	}
}


func TestNewAgentCommandIDUsesUniqueHexadecimalIdentifiers(t *testing.T) {
	seen := make(map[string]struct{}, 256)
	for i := 0; i < 256; i++ {
		id, err := newAgentCommandID()
		if err != nil {
			t.Fatalf("newAgentCommandID: %v", err)
		}
		if len(id) != 32 {
			t.Fatalf("command ID length = %d, want 32", len(id))
		}
		if _, err := hex.DecodeString(id); err != nil {
			t.Fatalf("command ID is not hexadecimal: %q: %v", id, err)
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate command ID generated: %q", id)
		}
		seen[id] = struct{}{}
	}
}


func TestLegacyHTTPAgentConfigETagTracksPersistedConfigChanges(t *testing.T) {
	app, code, token := websocketTestApp(t)
	firstYAML := "allow-lan: true\nmixed-port: 7890\nsecret: first-secret\ntun:\n  enable: false\n"
	if err := app.store.SaveNodeConfig(code, firstYAML); err != nil {
		t.Fatalf("save initial node config: %v", err)
	}

	request := func(etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/config", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		rec := httptest.NewRecorder()
		app.handleAgentConfig(rec, req)
		return rec
	}

	first := request("")
	if first.Code != http.StatusOK {
		t.Fatalf("initial config status = %d, want 200; body=%s", first.Code, first.Body.String())
	}
	firstETag := first.Header().Get("ETag")
	if firstETag == "" || first.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("missing cache validators: ETag=%q Cache-Control=%q", firstETag, first.Header().Get("Cache-Control"))
	}
	if !strings.Contains(first.Body.String(), "first-secret") {
		t.Fatalf("initial response did not contain first config: %s", first.Body.String())
	}

	unchanged := request(firstETag)
	if unchanged.Code != http.StatusNotModified || unchanged.Body.Len() != 0 {
		t.Fatalf("unchanged config response = status %d body %q, want empty 304", unchanged.Code, unchanged.Body.String())
	}
	if unchanged.Header().Get("ETag") != firstETag {
		t.Fatalf("304 ETag = %q, want %q", unchanged.Header().Get("ETag"), firstETag)
	}

	for _, validator := range []struct {
		name string
		value string
		wantStatus int
	}{
		{name: "wildcard", value: "*", wantStatus: http.StatusNotModified},
		{name: "weak", value: "W/" + firstETag, wantStatus: http.StatusNotModified},
		{name: "list", value: `"some-other-config", ` + firstETag, wantStatus: http.StatusNotModified},
		{name: "quoted-comma-does-not-match", value: `"some,other-config"`, wantStatus: http.StatusOK},
		{name: "quoted-comma-before-match", value: `"some,other-config", ` + firstETag, wantStatus: http.StatusNotModified},
		{name: "malformed-tag-does-not-match", value: `W/not-an-etag`, wantStatus: http.StatusOK},
	} {
		t.Run("if-none-match-"+validator.name, func(t *testing.T) {
			response := request(validator.value)
			if response.Code != validator.wantStatus {
				t.Fatalf("validator %q response status = %d, want %d; body=%q", validator.value, response.Code, validator.wantStatus, response.Body.String())
			}
			if validator.wantStatus == http.StatusNotModified && response.Body.Len() != 0 {
				t.Fatalf("validator %q returned a non-empty 304 body: %q", validator.value, response.Body.String())
			}
		})
	}

	secondYAML := strings.Replace(firstYAML, "first-secret", "second-secret", 1)
	if err := app.store.SaveNodeConfig(code, secondYAML); err != nil {
		t.Fatalf("save changed node config: %v", err)
	}
	changed := request(firstETag)
	if changed.Code != http.StatusOK {
		t.Fatalf("changed config status = %d, want 200; body=%s", changed.Code, changed.Body.String())
	}
	secondETag := changed.Header().Get("ETag")
	if secondETag == "" || secondETag == firstETag {
		t.Fatalf("config change did not change ETag: old=%q new=%q", firstETag, secondETag)
	}
	if !strings.Contains(changed.Body.String(), "second-secret") || strings.Contains(changed.Body.String(), "first-secret") {
		t.Fatalf("changed response did not deliver the latest config: %s", changed.Body.String())
	}

	latestUnchanged := request(secondETag)
	if latestUnchanged.Code != http.StatusNotModified || latestUnchanged.Body.Len() != 0 {
		t.Fatalf("latest unchanged response = status %d body %q, want empty 304", latestUnchanged.Code, latestUnchanged.Body.String())
	}
}


func TestBrowserEventsWebSocketMessageLimitExceedsNodeYAMLAndKeepsAgentLimit(t *testing.T) {
	if browserEventsMaxMessageBytes != 4<<20 {
		t.Fatalf("browser WebSocket message limit = %d, want 4 MiB", browserEventsMaxMessageBytes)
	}
	if agentWSMaxMessageBytes != 16<<10 {
		t.Fatalf("Agent WebSocket message limit = %d, want 16 KiB", agentWSMaxMessageBytes)
	}
	if browserEventsMaxMessageBytes <= agentWSMaxMessageBytes {
		t.Fatalf("browser WebSocket limit (%d) must exceed Agent limit (%d)", browserEventsMaxMessageBytes, agentWSMaxMessageBytes)
	}
}


func TestBrowserEventsWebSocketAcceptsLargeMessageAndStaysConnected(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	if err := app.store.CreateUser("browser-ws-admin", "test-hash", "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	const ticket = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	app.browserTickets = map[string]browserWSTicket{
		ticket: {Username: "browser-ws-admin", ExpiresAt: time.Now().Add(time.Minute)},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
	if err != nil {
		t.Fatalf("dial browser WebSocket: err=%v response=%v", err, response)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "connected" {
		t.Fatalf("read connected event: payload=%#v err=%v", welcome, err)
	}

	largePayload := strings.Repeat("x", 64<<10) // 64 KiB, four times the former limit.
	if err := conn.WriteJSON(browserControlMessage{Type: "unsupported.smoke", RequestID: "large", ConfigYAML: largePayload}); err != nil {
		t.Fatalf("write 64 KiB browser message: %v", err)
	}
	var largeResult map[string]any
	if err := conn.ReadJSON(&largeResult); err != nil {
		t.Fatalf("read response to 64 KiB message (connection likely closed by read limit): %v", err)
	}
	if largeResult["type"] != "request.result" || largeResult["request_id"] != "large" {
		t.Fatalf("unexpected large-message response: %#v", largeResult)
	}

	if err := conn.WriteJSON(browserControlMessage{Type: "unsupported.smoke", RequestID: "after-large"}); err != nil {
		t.Fatalf("write follow-up message after large message: %v", err)
	}
	var followup map[string]any
	if err := conn.ReadJSON(&followup); err != nil {
		t.Fatalf("WebSocket did not remain connected after large message: %v", err)
	}
	if followup["type"] != "request.result" || followup["request_id"] != "after-large" {
		t.Fatalf("unexpected follow-up response: %#v", followup)
	}
}


func TestBrowserEventsWebSocketConnectionLimitAndCleanup(t *testing.T) {
	if got := len(browserEventsConnectionSlots); got != 0 {
		t.Fatalf("browser connection slots before test = %d, want 0", got)
	}
	app, _, _ := websocketTestApp(t)
	const connections = browserEventsMaxConnections
	for i := 0; i < connections+1; i++ {
		username := fmt.Sprintf("browser-cap-admin-%03d", i)
		if err := app.store.CreateUser(username, "test-hash", "admin"); err != nil {
			t.Fatalf("create browser user %d: %v", i, err)
		}
		user, err := app.store.UserByUsername(username)
		if err != nil || user == nil {
			t.Fatalf("load browser user %d: user=%#v err=%v", i, user, err)
		}
		ticket := fmt.Sprintf("%064x", i+1)
		if app.browserTickets == nil {
			app.browserTickets = make(map[string]browserWSTicket)
		}
		app.browserTickets[ticket] = browserWSTicket{
			Username: username, AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(time.Minute),
		}
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()
	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	clients := make([]*websocket.Conn, 0, connections)
	for i := 0; i < connections; i++ {
		ticket := fmt.Sprintf("%064x", i+1)
		conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
		if err != nil {
			for _, established := range clients { _ = established.Close() }
			t.Fatalf("dial browser connection %d/%d: err=%v response=%v", i+1, connections, err, response)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		var connected map[string]any
		if err := conn.ReadJSON(&connected); err != nil || connected["type"] != "connected" {
			_ = conn.Close()
			for _, established := range clients { _ = established.Close() }
			t.Fatalf("read connected frame for client %d: frame=%#v err=%v", i, connected, err)
		}
		clients = append(clients, conn)
	}
	if got := len(browserEventsConnectionSlots); got != connections {
		t.Fatalf("active browser connection slots = %d, want %d", got, connections)
	}
	app.browserWSMu.Lock()
	activeClients := len(app.browserWSClients)
	app.browserWSMu.Unlock()
	if activeClients != connections {
		t.Fatalf("registered browser clients = %d, want %d", activeClients, connections)
	}

	// The next valid ticket must be rejected by the global admission cap.
	extraTicket := fmt.Sprintf("%064x", connections+1)
	extraConn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+extraTicket, header)
	if err == nil {
		_ = extraConn.Close()
		t.Fatal("browser connection beyond the configured cap was accepted")
	}
	if response == nil || response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("connection-cap response = %v, want HTTP 503; dial error=%v", response, err)
	}

	for _, conn := range clients { _ = conn.Close() }
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.browserWSMu.Lock()
		activeClients = len(app.browserWSClients)
		app.browserWSMu.Unlock()
		if activeClients == 0 && len(browserEventsConnectionSlots) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	app.browserWSMu.Lock()
	activeClients = len(app.browserWSClients)
	app.browserWSMu.Unlock()
	t.Fatalf("browser connections did not fully clean up: clients=%d slots=%d", activeClients, len(browserEventsConnectionSlots))
}

func TestShouldLogAgentTelemetryRateLimitsPerNode(t *testing.T) {
	base := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	if !shouldLogAgentTelemetry(base, time.Time{}, time.Minute) {
		t.Fatal("first telemetry frame should be logged")
	}
	if shouldLogAgentTelemetry(base.Add(59*time.Second), base, time.Minute) {
		t.Fatal("telemetry log should be suppressed inside the interval")
	}
	if !shouldLogAgentTelemetry(base.Add(time.Minute), base, time.Minute) {
		t.Fatal("telemetry log should resume at the interval boundary")
	}
	if shouldLogAgentTelemetry(base.Add(time.Hour), base, 0) {
		t.Fatal("non-positive interval must disable logging")
	}
}



func TestAgentWebSocketHandshakeRevalidatesBindingAfterUpgrade(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	// Hold the per-Agent operation lock so the handler completes its initial
	// JWT check and HTTP upgrade, then blocks before credential revalidation.
	// Production revocation takes this same lock; the global mutex is not the
	// serialization boundary for database authorization checks.
	unlockAgent := app.lockAgentWSCommand(code)
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		unlockAgent()
		t.Fatalf("dial authenticated WebSocket: err=%v response=%v", err, response)
	}
	defer conn.Close()

	// Model revocation winning the per-Agent lock race after the first
	// authentication check but before the upgraded socket can register.
	if err := app.store.DeleteAgentBinding(code); err != nil {
		unlockAgent()
		t.Fatalf("revoke binding during handshake: %v", err)
	}
	unlockAgent()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err == nil {
		t.Fatalf("revoked Agent unexpectedly received WebSocket frame: %#v", welcome)
	}

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if settings["agent_lastseen_"+code] != "" || settings["agent_status_"+code] != "" {
		t.Fatalf("revoked handshake mutated Agent state: lastseen=%q status=%q", settings["agent_lastseen_"+code], settings["agent_status_"+code])
	}
}


func TestAgentWebSocketRegistrationWaitsForInFlightCommand(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	dial := func() (*websocket.Conn, error) {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		return conn, err
	}
	oldConn, err := dial()
	if err != nil { t.Fatalf("dial original Agent socket: %v", err) }
	defer oldConn.Close()
	_ = oldConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := oldConn.ReadJSON(&welcome); err != nil { t.Fatalf("read original welcome: %v", err) }

	// Hold the per-Agent command lock to model a command send/ACK already past
	// its authorization check. A replacement session must wait for that operation.
	unlockCommand := app.lockAgentWSCommand(code)
	newConnCh := make(chan *websocket.Conn, 1)
	errCh := make(chan error, 1)
	go func() {
		conn, err := dial()
		if err != nil { errCh <- err; return }
		newConnCh <- conn
	}()

	deadline := time.Now().Add(2 * time.Second)
	waiting := false
	for time.Now().Before(deadline) {
		app.agentWSCommandMu.Lock()
		lock := app.agentWSCommandLocks[code]
		waiting = lock != nil && lock.refs >= 2
		app.agentWSCommandMu.Unlock()
		if waiting { break }
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		unlockCommand()
		t.Fatal("replacement WebSocket did not wait on the in-flight per-Agent command lock")
	}
	app.agentWSMu.Lock()
	originalSession := app.agentWSConnections[code]
	app.agentWSMu.Unlock()
	if originalSession == nil {
		unlockCommand()
		t.Fatal("original Agent session disappeared while replacement waited for the per-Agent command lock")
	}

	unlockCommand()
	var newConn *websocket.Conn
	select {
	case err := <-errCh:
		t.Fatalf("dial replacement Agent socket: %v", err)
	case newConn = <-newConnCh:
	case <-time.After(2 * time.Second):
		t.Fatal("replacement Agent socket did not register after command lock release")
	}
	defer newConn.Close()
	_ = newConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := newConn.ReadJSON(&welcome); err != nil { t.Fatalf("read replacement welcome: %v", err) }
	app.agentWSMu.Lock()
	replacementSession := app.agentWSConnections[code]
	app.agentWSMu.Unlock()
	if replacementSession == nil || replacementSession == originalSession {
		t.Fatal("replacement connection did not install a distinct current session identity")
	}
}

func TestAgentWebSocketConfigRequestDoesNotHoldGlobalLockDuringDatabaseIO(t *testing.T) {
	app, code, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(code, "mixed-port: 7890\n"); err != nil {
		t.Fatalf("save node config: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil { t.Fatalf("dial authenticated WebSocket: %v", err) }
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: payload=%#v err=%v", welcome, err)
	}

	if _, err := app.createAgentApplySnapshot(context.Background(), code, "blocked-config"); err != nil {
		t.Fatalf("prepare explicit Apply snapshot: %v", err)
	}
	// Limit this test's pool to one PostgreSQL connection so the config request blocks in its
	// credential/config read after entering the per-Agent critical section.
	app.store.db.SetMaxOpenConns(1)
	waitCountBefore := app.store.db.Stats().WaitCount
	tx, err := app.store.db.Begin()
	if err != nil { t.Fatalf("begin blocking transaction: %v", err) }
	if err := conn.WriteJSON(map[string]any{"type":"config.request", "id":"blocked-config", "config_sha256":""}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("send config request: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		app.agentWSCommandMu.Lock()
		lock := app.agentWSCommandLocks[code]
		refs := 0
		if lock != nil { refs = lock.refs }
		app.agentWSCommandMu.Unlock()
		if refs > 0 && app.store.db.Stats().WaitCount > waitCountBefore { break }
		if time.Now().After(deadline) { _ = tx.Rollback(); t.Fatal("config request did not block on PostgreSQL inside per-Agent critical section") }
		time.Sleep(time.Millisecond)
	}

	globalLockAcquired := make(chan struct{})
	go func() { app.agentWSMu.Lock(); close(globalLockAcquired); app.agentWSMu.Unlock() }()
	select {
	case <-globalLockAcquired:
		// PostgreSQL is blocked, but unrelated Agent session state remains available.
	case <-time.After(250*time.Millisecond):
		_ = tx.Rollback()
		t.Fatal("config request held agentWSMu while blocked on PostgreSQL")
	}
	if err := tx.Rollback(); err != nil { t.Fatalf("release blocking transaction: %v", err) }
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil { t.Fatalf("read config response: %v", err) }
	if response["type"] != "config.sync" || response["id"] != "blocked-config" {
		t.Fatalf("unexpected config response: %#v", response)
	}
}


func TestAgentWebSocketDatabaseWaitIsBounded(t *testing.T) {
	for _, messageType := range []string{"heartbeat", "telemetry"} {
		t.Run(messageType, func(t *testing.T) {
			app, code, token := websocketTestApp(t)
			server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
			defer server.Close()

			header := http.Header{}
			header.Set("Authorization", "Bearer "+token)
			conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
			if err != nil { t.Fatalf("dial authenticated WebSocket: %v", err) }
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
			var welcome map[string]any
			if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
				t.Fatalf("read welcome: payload=%#v err=%v", welcome, err)
			}

			// Hold the only pool connection so the WebSocket persistence call
			// waits for a connection while retaining the per-Agent lock.
			app.store.db.SetMaxOpenConns(1)
			waitCountBefore := app.store.db.Stats().WaitCount
			tx, err := app.store.db.Begin()
			if err != nil { t.Fatalf("begin blocking transaction: %v", err) }
			defer tx.Rollback()

			status := map[string]any{
				"mihomo_version": "db-wait-test",
				"mihomo_healthy": true,
				"upload_total": float64(12),
				"download_total": float64(34),
				"upload_speed": float64(1),
				"download_speed": float64(2),
				"connections": float64(3),
				"config_sha256": strings.Repeat("a", 64),
				"last_error": "",
				"traffic_error": "",
				"connections_error": "",
			}
			if err := conn.WriteJSON(map[string]any{"type": messageType, "id": "db-wait-"+messageType, "status": status}); err != nil {
				t.Fatalf("send %s frame: %v", messageType, err)
			}

			deadline := time.Now().Add(2 * time.Second)
			for app.store.db.Stats().WaitCount <= waitCountBefore {
				if time.Now().After(deadline) { t.Fatal("WebSocket persistence did not block on the occupied database pool") }
				time.Sleep(time.Millisecond)
			}

			// The HTTP request context is not guaranteed to be cancelled by a
			// WebSocket peer close after Upgrade. The explicit 10-second DB timeout
			// must nevertheless release the per-Agent lock.
			unlockCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			unlock, err := app.lockAgentWSCommandContext(unlockCtx, code)
			if err != nil {
				t.Fatalf("Agent lock was not released after bounded database wait: %v", err)
			}
			unlock()
		})
	}
}

func TestDecodeAgentWSMessageRejectsAmbiguousJSONMembers(t *testing.T) {
	valid := []byte(`{"type":"heartbeat","status":{"nested":[{"name":"one"},{"name":"two"}]}}`)
	if _, err := decodeAgentWSMessage(valid); err != nil {
		t.Fatalf("same member names in separate nested objects must be accepted: %v", err)
	}
	cases := []struct {
		name string
		data string
	}{
		{name: "duplicate root member", data: `{"type":"heartbeat","type":"heartbeat","status":{}}`},
		{name: "duplicate nested status member", data: `{"type":"heartbeat","status":{"mihomo_healthy":true,"mihomo_healthy":false}}`},
		{name: "case-fold alias", data: `{"type":"heartbeat","TYPE":"heartbeat","status":{}}`},
		{name: "non snake case member", data: `{"type":"heartbeat","status":{"MihomoHealthy":true}}`},
		{name: "multiple JSON values", data: `{"type":"heartbeat","status":{}} {"type":"heartbeat","status":{}}`},
		{name: "non object root", data: `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeAgentWSMessage([]byte(tc.data)); err == nil {
				t.Fatal("ambiguous or non-contract JSON was accepted")
			}
		})
	}
}

func TestAgentWebSocketRejectsDuplicateHeartbeatMembersBeforePersistence(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	payload := []byte(`{"type":"heartbeat","id":"hb-duplicate","status":{"mihomo_version":"v1.19.3","mihomo_healthy":true,"mihomo_healthy":false,"upload_total":12,"download_total":34,"upload_speed":1,"download_speed":2,"connections":3,"config_sha256":"","last_error":""}}`)
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		t.Fatalf("send duplicate-key heartbeat: %v", err)
	}
	_, _, readErr := conn.ReadMessage()
	if readErr == nil {
		t.Fatal("server must close a WebSocket carrying duplicate JSON members")
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatal("ambiguous heartbeat must not be persisted")
	}
}

func TestHTTPAgentHeartbeatRejectsDuplicateMembersBeforePersistence(t *testing.T) {
	app, code, token := websocketTestApp(t)
	clearAgentHeartbeatFixture(t, app, code)
	payload := `{"mihomo_version":"v1.19.3","mihomo_healthy":true,"mihomo_healthy":false,"upload_total":12,"download_total":34,"upload_speed":1,"download_speed":2,"connections":3,"config_sha256":"","last_error":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/heartbeat", strings.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+token)
	recorder := httptest.NewRecorder()
	app.handleAgentHeartbeat(recorder, req)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("HTTP heartbeat status = %d, want 400; body=%s", recorder.Code, recorder.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings["agent_status_"+code] != "" || settings["agent_lastseen_"+code] != "" {
		t.Fatal("ambiguous HTTP heartbeat must not be persisted")
	}
}


func TestBrowserEventsWebSocketIsClosedWhenAuthVersionIsRevoked(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	if err := app.store.CreateUser("browser-revoke-admin", "test-hash", "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := app.store.UserByUsername("browser-revoke-admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	const ticket = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	app.browserTickets = map[string]browserWSTicket{
		ticket: {Username: user.Username, AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(time.Minute)},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
	if err != nil {
		t.Fatalf("dial browser WebSocket: err=%v response=%v", err, response)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "connected" {
		t.Fatalf("read connected event: payload=%#v err=%v", welcome, err)
	}

	app.revokeBrowserEventSessions(user.Username)
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("browser WebSocket remained open after session revocation")
	}
}

func TestPasswordChangeOverBrowserWebSocketDeliversResultBeforeRevocation(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	oldHash, err := bcrypt.GenerateFromPassword([]byte("old-password-123"), bcrypt.MinCost)
	if err != nil { t.Fatalf("hash old password: %v", err) }
	if err := app.store.CreateUser("browser-password-admin", string(oldHash), "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := app.store.UserByUsername("browser-password-admin")
	if err != nil { t.Fatalf("UserByUsername: %v", err) }
	tickets := []string{
		"1111111111111111111111111111111111111111111111111111111111111111",
		"2222222222222222222222222222222222222222222222222222222222222222",
	}
	app.browserTickets = map[string]browserWSTicket{
		tickets[0]: {Username: user.Username, AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(time.Minute)},
		tickets[1]: {Username: user.Username, AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(time.Minute)},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()
	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	dial := func(ticket string) *websocket.Conn {
		conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
		if err != nil { t.Fatalf("dial browser WebSocket: err=%v response=%v", err, response) }
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "connected" {
			t.Fatalf("read connected event: payload=%#v err=%v", welcome, err)
		}
		return conn
	}
	initiating := dial(tickets[0])
	defer initiating.Close()
	other := dial(tickets[1])
	defer other.Close()
	if err := initiating.WriteJSON(browserControlMessage{
		Type: "auth.password.change", RequestID: "password-change",
		PasswordOld: "old-password-123", PasswordNew: "new-password-456",
	}); err != nil { t.Fatalf("send password change: %v", err) }
	var result map[string]any
	if err := initiating.ReadJSON(&result); err != nil {
		t.Fatalf("read password change result before close: %v", err)
	}
	if result["type"] != "request.result" || result["request_id"] != "password-change" || result["ok"] != true {
		t.Fatalf("unexpected password change result: %#v", result)
	}
	if _, _, err := initiating.ReadMessage(); err == nil {
		t.Fatal("initiating WebSocket remained open after password change")
	}
	if _, _, err := other.ReadMessage(); err == nil {
		t.Fatal("other browser session remained open after password change")
	}
	updated, err := app.store.UserByUsername(user.Username)
	if err != nil { t.Fatalf("read updated user: %v", err) }
	if updated.AuthVersion != user.AuthVersion+1 {
		t.Fatalf("auth version = %d, want %d", updated.AuthVersion, user.AuthVersion+1)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(updated.PasswordHash), []byte("new-password-456")); err != nil {
		t.Fatalf("new password was not persisted: %v", err)
	}
}

func TestBrowserEventsWebSocketRejectsStaleAuthVersionTicket(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	if err := app.store.CreateUser("browser-stale-ticket-admin", "test-hash", "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	const ticket = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	app.browserTickets = map[string]browserWSTicket{
		ticket: {Username: "browser-stale-ticket-admin", AuthVersion: 99, ExpiresAt: time.Now().Add(time.Minute)},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
	if err == nil {
		_ = conn.Close()
		t.Fatal("stale auth-version ticket unexpectedly established a WebSocket")
	}
	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stale ticket response = %v, want HTTP 401; err=%v", response, err)
	}
}


func TestBrowserEventsWebSocketRejectsDuplicateControlMembersBeforeMutation(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if err := app.store.CreateUser("browser-duplicate-admin", "test-hash", "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := app.store.UserByUsername("browser-duplicate-admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	const ticket = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	app.browserTickets = map[string]browserWSTicket{
		ticket: {Username: user.Username, AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(time.Minute)},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	origin := "http" + server.URL[len("http"):]
	header := http.Header{"Origin": []string{origin}}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/?ticket="+ticket, header)
	if err != nil {
		t.Fatalf("dial browser WebSocket: err=%v response=%v", err, response)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "connected" {
		t.Fatalf("read connected event: payload=%#v err=%v", welcome, err)
	}

	// The second type member would otherwise be silently selected by encoding/json.
	payload := []byte(`{"type":"monitor.overview.get","type":"agent.binding.revoke","request_id":"duplicate-type","machine_code":"ws_node_01"}`)
	if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		t.Fatalf("send duplicate-member message: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("browser WebSocket remained open after an ambiguous control message")
	}
	stored, err := app.store.GetSetting("agent_machine_" + code)
	if err != nil || stored == "" {
		t.Fatalf("ambiguous browser request revoked Agent binding: stored=%q err=%v", stored, err)
	}
}

func TestAgentWebSocketProjectsRouterOSCapabilitiesWithoutMutatingSavedYAML(t *testing.T) {
	app, code, token := websocketTestApp(t)
	configYAML := "allow-lan: true\nmixed-port: 7890\nsecret: test-secret\ntun:\n  enable: true\n  auto-route: true\n  dns-hijack:\n    - any:53\ndns:\n  enable: true\n"
	if err := app.store.SaveNodeConfig(code, configYAML); err != nil {
		t.Fatalf("save node config: %v", err)
	}
	receivedAt := time.Now().Unix()
	if err := app.store.UpdateSettings(map[string]string{
		"agent_lastseen_" + code: strconv.FormatInt(receivedAt, 10),
		"agent_status_" + code: fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false,"runtime_platform":"routeros_container","tun_supported":false,"received_at":%d}`, receivedAt),
	}); err != nil {
		t.Fatalf("save RouterOS runtime capabilities: %v", err)
	}
	if _, err := app.createAgentApplySnapshot(context.Background(), code, "routeros-capability-config"); err != nil {
		t.Fatalf("create explicit RouterOS Apply snapshot: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: %#v, err=%v", welcome, err)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "config.request", "id": "routeros-capability-config", "config_sha256": "",
	}); err != nil {
		t.Fatalf("request RouterOS config: %v", err)
	}
	var response map[string]any
	if err := conn.ReadJSON(&response); err != nil {
		t.Fatalf("read RouterOS config: %v", err)
	}
	delivered, ok := response["yaml"].(string)
	if !ok || response["type"] != "config.sync" {
		t.Fatalf("unexpected RouterOS config response: %#v", response)
	}
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(delivered), &decoded); err != nil {
		t.Fatalf("decode delivered RouterOS YAML: %v", err)
	}
	tun, ok := decoded["tun"].(map[string]any)
	if !ok || tun["enable"] != false {
		t.Fatalf("RouterOS runtime projection did not disable TUN: %#v", decoded["tun"])
	}
	if _, exists := tun["auto-route"]; exists {
		t.Fatalf("RouterOS runtime projection retained auto-route: %#v", tun)
	}
	if _, exists := tun["dns-hijack"]; exists {
		t.Fatalf("RouterOS runtime projection retained dns-hijack: %#v", tun)
	}
	sum := sha256.Sum256([]byte(delivered))
	if response["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("delivered config SHA-256 does not match payload: %#v", response["sha256"])
	}
	acknowledgeTestAgentConfig(t, conn, response)
	saved, err := app.store.GetNodeConfig(code)
	if err != nil {
		t.Fatalf("read saved node YAML: %v", err)
	}
	if saved == nil {
		t.Fatal("saved node YAML disappeared after runtime projection")
	}
	var savedConfig map[string]any
	if err := yaml.Unmarshal([]byte(saved.YAML), &savedConfig); err != nil {
		t.Fatalf("decode saved node YAML: %v", err)
	}
	savedTun, ok := savedConfig["tun"].(map[string]any)
	if !ok || savedTun["enable"] != true || savedTun["auto-route"] != true {
		t.Fatalf("RouterOS runtime projection overwrote the operator's saved TUN policy: %#v", savedConfig["tun"])
	}
	if _, exists := savedTun["dns-hijack"]; !exists {
		t.Fatalf("RouterOS runtime projection removed the operator's saved DNS policy: %#v", savedTun)
	}
	if err := conn.WriteJSON(map[string]any{
		"type": "config.request", "id": "routeros-capability-unchanged", "config_sha256": response["sha256"],
	}); err != nil {
		t.Fatalf("request unchanged RouterOS config: %v", err)
	}
	var unchanged map[string]any
	if err := conn.ReadJSON(&unchanged); err != nil {
		t.Fatalf("read unchanged RouterOS config response: %v", err)
	}
	if unchanged["type"] != "config.unchanged" || unchanged["sha256"] != response["sha256"] {
		t.Fatalf("RouterOS capability projection is not stable across sync: %#v", unchanged)
	}
	acknowledgeTestAgentConfig(t, conn, unchanged)
}


func TestSanitizeAgentStatusDropsLegacySubsystemTelemetry(t *testing.T) {
	status := map[string]any{
		"mihomo_healthy": true,
		"smartdns_available": true,
		"smartdns_dns_healthy": true,
		"smartdns_config_sha256": strings.Repeat("a", 64),
		"smartdns_last_error": "legacy error",
	}
	sanitizeAgentStatusDiagnostics(status)
	if status["mihomo_healthy"] != true { t.Fatalf("Mihomo status was not preserved: %#v", status) }
	for _, key := range []string{"smartdns_available", "smartdns_dns_healthy", "smartdns_config_sha256", "smartdns_last_error"} {
		if _, ok := status[key]; ok { t.Errorf("legacy status field %q was not discarded", key) }
	}
}


func TestAgentWebSocketProcessesHighFrequencyTelemetryBurst(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
	if err != nil {
		server.Close()
		t.Fatalf("dial authenticated WebSocket: %v", err)
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		conn.Close()
		server.Close()
		t.Fatalf("read welcome: %v", err)
	}
	if welcome["type"] != "welcome" {
		conn.Close()
		server.Close()
		t.Fatalf("welcome type = %#v", welcome["type"])
	}

	const frames = 64
	for i := 0; i < frames; i++ {
		status := map[string]any{
			"upload_speed": float64(i + 1),
			"download_speed": float64((i + 1) * 2),
			"connections": float64(i % 8),
			"upload_total": float64(1000 + i),
			"download_total": float64(2000 + i),
			"mihomo_version": "telemetry-burst-test",
			"mihomo_healthy": true,
			"config_sha256": strings.Repeat("a", 64),
			"last_error": "",
			"traffic_error": "",
			"connections_error": "",
		}
		if err := conn.WriteJSON(map[string]any{"type": "telemetry", "id": fmt.Sprintf("telemetry-%d", i), "status": status}); err != nil {
			conn.Close()
			server.Close()
			t.Fatalf("write telemetry frame %d: %v", i, err)
		}
	}
	// Wait until the server has consumed the entire burst before closing the
	// socket or httptest server. A successful WriteJSON only means the frame
	// reached the local network stack, not that the handler processed it.
	deadline := time.Now().Add(5 * time.Second)
	for {
		app.agentWSMu.Lock()
		gotSeq := app.agentTelemetrySeq[code]
		app.agentWSMu.Unlock()
		if gotSeq == frames {
			break
		}
		if time.Now().After(deadline) {
			conn.Close()
			server.Close()
			t.Fatalf("processed telemetry sequence = %d, want %d", gotSeq, frames)
		}
		time.Sleep(time.Millisecond)
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "test complete"), time.Now().Add(time.Second))
	_ = conn.Close()
	server.Close()

	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read persisted Agent status: %v", err)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(settings["agent_status_"+code]), &saved); err != nil {
		t.Fatalf("decode persisted Agent status: %v", err)
	}
	if saved["upload_speed"] != float64(1) || saved["download_speed"] != float64(2) {
		t.Fatalf("first persisted telemetry snapshot = %#v, want first frame values (persistence is throttled)", saved)
	}
}

func TestBrowserEventsWebSocketRejectsForcedPasswordChange(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "browser-ws-forced-password.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.CreateInitialAdmin("first-admin", "unused-hash"); err != nil { t.Fatalf("create initial admin: %v", err) }
	u, err := store.UserByUsername("first-admin")
	if err != nil { t.Fatalf("read initial admin: %v", err) }
	const ticket = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	a := &App{
		store: store,
		browserTickets: map[string]browserWSTicket{
			ticket: {Username: u.Username, AuthVersion: u.AuthVersion, ExpiresAt: time.Now().Add(time.Minute)},
		},
	}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/events/ws?ticket="+ticket, nil)
	a.handleBrowserEventsWebSocket(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("forced-change WebSocket ticket returned HTTP %d, want %d", response.Code, http.StatusUnauthorized)
	}
}


func TestAgentWebSocketSessionRegistryReclaimsDisconnectedSessions(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	for attempt := 0; attempt < 32; attempt++ {
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil {
			t.Fatalf("dial Agent session %d: %v", attempt+1, err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
			_ = conn.Close()
			t.Fatalf("read Agent session %d welcome: payload=%#v err=%v", attempt+1, welcome, err)
		}
		app.agentWSMu.Lock()
		session := app.agentWSConnections[code]
		app.agentWSMu.Unlock()
		if session == nil {
			_ = conn.Close()
			t.Fatalf("session %d was not registered", attempt+1)
		}
		_ = conn.Close()

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			app.agentWSMu.Lock()
			_, active := app.agentWSConnections[code]
			pending := len(app.agentWSPending)
			app.agentWSMu.Unlock()
			if !active && pending == 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		app.agentWSMu.Lock()
		_, active := app.agentWSConnections[code]
		pending := len(app.agentWSPending)
		app.agentWSMu.Unlock()
		if active || pending != 0 {
			t.Fatalf("session %d was not reclaimed: active=%v pending=%d", attempt+1, active, pending)
		}
	}
}
