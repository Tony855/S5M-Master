package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentRegisterRejectsWhitespaceOnlyDedicatedToken(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{
		"agent_machine_" + code: " \t\n ",
	}); err != nil {
		t.Fatalf("set whitespace-only dedicated token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
		strings.NewReader(`{"machine_code":"ws_node_01","secret":"placeholder-secret"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("registration returned a token for a whitespace-only credential: %s", rec.Body.String())
	}
}

func TestAgentRegisterRejectsGlobalTokenAsDedicatedCredential(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
		strings.NewReader(`{"machine_code":"ws_node_01","secret":"global-secret"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("registration returned a token for the global credential: %s", rec.Body.String())
	}
}

func TestAgentRegisterRejectsOversizedUnauthenticatedRequest(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	body := `{"machine_code":"ws_node_01","secret":"` + strings.Repeat("x", 9<<10) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
}


func TestAgentRegisterRateLimitsRepeatedRequestsPerClient(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	for i := 0; i < agentRegistrationAttemptLimit; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
			strings.NewReader(`{"machine_code":"ws_node_01","secret":"wrong-secret"}`))
		req.RemoteAddr = "198.51.100.77:12345"
		rec := httptest.NewRecorder()
		app.handleAgentRegister(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("attempt %d status = %d, want %d; body=%s", i+1, rec.Code, http.StatusForbidden, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
		strings.NewReader(`{"machine_code":"ws_node_01","secret":"wrong-secret"}`))
	req.RemoteAddr = "198.51.100.77:12345"
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("attempt after limit status = %d, want %d; body=%s", rec.Code, http.StatusTooManyRequests, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited response omitted Retry-After")
	}
}


func TestGenerateAgentTokenRejectsReservedGlobalMachineCode(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/generate",
		strings.NewReader(`{"machine_code":"__GLOBAL__"}`))
	req = req.WithContext(context.WithValue(req.Context(), userKey, &User{Role: "admin"}))
	rec := httptest.NewRecorder()
	app.handleGenerateAgentToken(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	settings, err := app.store.GetSettings()
	if err != nil {
		t.Fatalf("read settings after rejected generation: %v", err)
	}
	if settings["agent_machine___GLOBAL__"] != "" {
		t.Fatal("reserved global machine code received a dedicated credential")
	}
}


func TestAgentRegisterDoesNotMarkIdentityForInvalidCredential(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	if _, err := app.store.db.Exec("UPDATE agent_identities SET registered_at=NULL WHERE machine_code=?", code); err != nil {
		t.Fatalf("reset registration state: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
		strings.NewReader(`{"machine_code":"ws_node_01","secret":"wrong-secret"}`))
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
	var registered bool
	if err := app.store.db.QueryRow("SELECT registered_at IS NOT NULL FROM agent_identities WHERE machine_code=?", code).Scan(&registered); err != nil {
		t.Fatalf("read registration state: %v", err)
	}
	if registered {
		t.Fatal("invalid registration credential marked the Agent as registered")
	}
}
