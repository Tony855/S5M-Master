package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentRegisterTokenAuthenticatesAndIsRevokedAfterRotation(t *testing.T) {
	app, code, _ := websocketTestApp(t)
	const dedicatedSecret = "ws-dedicated-secret"
	if _, err := app.store.db.Exec("UPDATE agent_identities SET registered_at=NULL WHERE machine_code=$1", code); err != nil {
		t.Fatalf("reset registration marker before registration request: %v", err)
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
		RecoveryTicket string `json:"recovery_ticket"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode registration response: %v", err)
	}
	if strings.TrimSpace(response.Token) == "" {
		t.Fatal("registration succeeded without returning an Agent token")
	}
	if strings.TrimSpace(response.RecoveryTicket) == "" {
		t.Fatal("registration succeeded without returning an independent recovery ticket")
	}
	if _, gotCode, err := app.store.lookupAgentRecoveryTicket(context.Background(), response.RecoveryTicket); err != nil || gotCode != code {
		t.Fatalf("registration recovery ticket lookup = machine_code %q, err %v; want %q", gotCode, err, code)
	}

	var stableAgentID string
	var registeredAt sql.NullTime
	if err := app.store.db.QueryRow(`SELECT agent_id::text, registered_at FROM agent_identities WHERE machine_code=$1`, code).Scan(&stableAgentID, &registeredAt); err != nil || strings.TrimSpace(stableAgentID) == "" || !registeredAt.Valid {
		t.Fatalf("successful registration did not persist a registered stable Agent identity: id=%q registered_at=%v err=%v", stableAgentID, registeredAt, err)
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
	if err := app.store.DeleteAgentBinding(code); err != nil {
		t.Fatalf("delete Agent binding: %v", err)
	}
	var afterDelete sql.NullTime
	if err := app.store.db.QueryRow(`SELECT registered_at FROM agent_identities WHERE machine_code=$1`, code).Scan(&afterDelete); err != nil || afterDelete.Valid {
		t.Fatalf("Agent deletion must clear registration proof while retaining identity: registered_at=%v err=%v", afterDelete, err)
	}
}
