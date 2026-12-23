package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAgentRegisterTokenAuthenticatesAndIsRevokedAfterRotation(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	const dedicatedSecret = "ws-dedicated-secret"
	if _, err := app.store.db.Exec("UPDATE agent_identities SET registered_at=NULL WHERE machine_code=?", code); err != nil {
		t.Fatalf("reset registration state: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/register",
		strings.NewReader(`{"machine_code":"ws_node_01","secret":"ws-dedicated-secret"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.handleAgentRegister(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("registration status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var response struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if strings.TrimSpace(response.Token) == "" {
		t.Fatal("registration succeeded without returning an Agent token")
	}
	var registered bool
	if err := app.store.db.QueryRow("SELECT registered_at IS NOT NULL FROM agent_identities WHERE machine_code=?", code).Scan(&registered); err != nil {
		t.Fatalf("read persisted registration state: %v", err)
	}
	if !registered {
		t.Fatal("successful Agent registration did not persist registered_at")
	}
	if err := app.store.ValidateProxyAgentCodes([]string{code}); err != nil {
		t.Fatalf("successfully registered Agent cannot pass proxy authorization validation: %v", err)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/api/v1/agent/config", nil)
	authReq.Header.Set("Authorization", "Bearer "+response.Token)
	gotCode, err := app.agentMachineFromRequest(authReq)
	if err != nil || gotCode != code {
		t.Fatalf("registered token authorization = %q, %v; want %q, nil", gotCode, err, code)
	}

	if err := app.store.UpdateSettings(map[string]string{
		"agent_machine_" + code: dedicatedSecret + "-rotated",
	}); err != nil {
		t.Fatalf("rotate dedicated token: %v", err)
	}
	if _, err := app.agentMachineFromRequest(authReq); err == nil {
		t.Fatal("registration token remained valid after dedicated credential rotation")
	}
}

func TestAgentRegistrationSerializesWithGlobalTokenRotation(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	const dedicatedSecret = "registration-global-rotation-secret"
	if err := app.store.UpdateSettings(map[string]string{"agent_machine_" + code: dedicatedSecret}); err != nil {
		t.Fatalf("set dedicated credential: %v", err)
	}
	if _, err := app.store.db.Exec("UPDATE agent_identities SET registered_at=NULL WHERE machine_code=?", code); err != nil {
		t.Fatalf("reset registration state: %v", err)
	}

	// Hold the global-token row lock while changing it to the currently
	// allocated dedicated credential. Registration must wait, then observe the
	// committed value and reject the now-global credential.
	tx, err := app.store.db.Beginx()
	if err != nil {
		t.Fatalf("begin global token rotation: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE settings SET value=? WHERE key='agent_token'", dedicatedSecret); err != nil {
		t.Fatalf("stage global token rotation: %v", err)
	}

	result := make(chan error, 1)
	go func() {
		result <- app.store.CompleteAgentRegistration(context.Background(), code, dedicatedSecret)
	}()
	select {
	case err := <-result:
		t.Fatalf("registration completed before concurrent global-token rotation committed: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit global token rotation: %v", err)
	}
	if err := <-result; !errors.Is(err, ErrAgentRegistrationCredentialInvalid) {
		t.Fatalf("registration after token rotation error = %v, want invalid dedicated credential", err)
	}
	var registered bool
	if err := app.store.db.QueryRow("SELECT registered_at IS NOT NULL FROM agent_identities WHERE machine_code=?", code).Scan(&registered); err != nil {
		t.Fatalf("read registration state: %v", err)
	}
	if registered {
		t.Fatal("credential that became the global token was persisted as a registered Agent")
	}
}
