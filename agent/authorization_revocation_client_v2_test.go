package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestEnsureAuthorizationRevocationFenceV2IdentityIsDurableAndImmutable(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	identity := authorizationRevocationV2Identity{
		AgentID: "123e4567-e89b-42d3-a456-426614174100",
		MachineCode: "router-001",
	}
	if err := ensureAuthorizationRevocationFenceV2Identity(identity); err != nil {
		t.Fatal(err)
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil {
		t.Fatal(err)
	}
	if state.Identity != identity || state.ActiveFence != nil || state.ClearWatermark.RevokeEpoch != 0 {
		t.Fatalf("unexpected initial revocation state: %+v", state)
	}
	if err := ensureAuthorizationRevocationFenceV2Identity(identity); err != nil {
		t.Fatalf("same identity must be idempotent: %v", err)
	}
	other := identity
	other.AgentID = "123e4567-e89b-42d3-a456-426614174101"
	if err := ensureAuthorizationRevocationFenceV2Identity(other); err == nil {
		t.Fatal("different stable Agent identity replaced the persisted identity")
	}
}

func TestPersistAgentAuthorizationRevocationIdentityBindsCurrentToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token", MachineCode: "router-001"}
	data, err := json.Marshal(cfg)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(home, "agent.json"), data, 0600); err != nil { t.Fatal(err) }
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(77)
	defer agentBindingGeneration.Store(previous)
	identity := authorizationRevocationV2Identity{AgentID: "123e4567-e89b-42d3-a456-426614174100", MachineCode: "router-001"}
	if err := persistAgentAuthorizationRevocationIdentity(&cfg, 77, identity); err != nil { t.Fatal(err) }
	if cfg.AgentID != identity.AgentID || cfg.MachineCode != identity.MachineCode { t.Fatalf("config identity not updated: %+v", cfg) }
	persisted, err := os.ReadFile(filepath.Join(home, "agent.json"))
	if err != nil { t.Fatal(err) }
	var got Config
	if err := json.Unmarshal(persisted, &got); err != nil { t.Fatal(err) }
	if got.AgentID != identity.AgentID || got.MachineCode != identity.MachineCode || got.Token != cfg.Token {
		t.Fatalf("unexpected persisted binding: %+v", got)
	}
}

func TestCurrentAgentAuthorizationRevocationIdentityRejectsSymlink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	target := filepath.Join(home, "target.json")
	data, _ := json.Marshal(Config{CentralURL:"https://master.invalid",Token:"signed-token",AgentID:"123e4567-e89b-42d3-a456-426614174100",MachineCode:"router-001"})
	if err := os.WriteFile(target, data, 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, filepath.Join(home, "agent.json")); err != nil { t.Fatal(err) }
	if _, _, err := currentAgentAuthorizationRevocationIdentity(); err == nil {
		t.Fatal("symlinked Agent binding was accepted")
	}
}


func TestPersistInitialAuthorizationRevocationIdentityRecoversInterruptedCommit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	machineCode, err := getMachineID()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token", MachineCode: machineCode}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agent.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	identity := authorizationRevocationV2Identity{
		AgentID: "123e4567-e89b-42d3-a456-426614174100",
		MachineCode: machineCode,
	}
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(177)
	defer agentBindingGeneration.Store(previous)

	// Model a process stop after the binding write but before Fence creation.
	if err := persistAgentAuthorizationRevocationIdentity(&cfg, 177, identity); err != nil {
		t.Fatal(err)
	}
	if err := validateAuthorizationRevocationFenceV2BeforeDataPlaneStart(); err == nil {
		t.Fatal("data plane must remain fail-closed while the Fence commit is incomplete")
	}

	// The next authenticated poll completes the missing Fence without changing
	// the pinned identity or replacing the token.
	if err := persistInitialAuthorizationRevocationIdentity(&cfg, 177, identity); err != nil {
		t.Fatal(err)
	}
	if err := validateAuthorizationRevocationFenceV2BeforeDataPlaneStart(); err != nil {
		t.Fatalf("recovered identity/Fence pair should pass the Fence guard: %v", err)
	}
	persisted, err := os.ReadFile(filepath.Join(home, "agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got Config
	if err := json.Unmarshal(persisted, &got); err != nil {
		t.Fatal(err)
	}
	if got.AgentID != identity.AgentID || got.MachineCode != machineCode || got.Token != "signed-token" {
		t.Fatalf("recovery changed the wrong binding fields: %+v", got)
	}
}

func TestPersistInitialAuthorizationRevocationIdentityRejectsFenceMismatchBeforeBindingWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	machineCode, err := getMachineID()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token", MachineCode: machineCode}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agent.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	pinned := authorizationRevocationV2Identity{
		AgentID: "123e4567-e89b-42d3-a456-426614174100",
		MachineCode: machineCode,
	}
	if err := ensureAuthorizationRevocationFenceV2Identity(pinned); err != nil {
		t.Fatal(err)
	}
	other := pinned
	other.AgentID = "123e4567-e89b-42d3-a456-426614174101"
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(178)
	defer agentBindingGeneration.Store(previous)
	if err := persistInitialAuthorizationRevocationIdentity(&cfg, 178, other); err == nil {
		t.Fatal("mismatched Master identity must be rejected")
	}
	if cfg.AgentID != "" {
		t.Fatal("mismatched identity was written to agent.json")
	}
}

func TestProcessAgentAuthorizationRevocationV2PinsIdentityFromAuthenticatedPoll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	machineCode, err := getMachineID()
	if err != nil { t.Fatal(err) }
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token", MachineCode: machineCode}
	data, err := json.Marshal(cfg)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(home, "agent.json"), data, 0600); err != nil { t.Fatal(err) }
	identity := authorizationRevocationV2Identity{AgentID: "123e4567-e89b-42d3-a456-426614174100", MachineCode: machineCode}
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(88)
	defer agentBindingGeneration.Store(previous)

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil { t.Errorf("upgrade WebSocket: %v", err); return }
		defer conn.Close()
		var request struct { Type string `json:"type"`; ProtocolVersion int `json:"protocol_version"`; ID string `json:"id"` }
		if err := conn.ReadJSON(&request); err != nil { t.Errorf("read poll request: %v", err); return }
		if request.Type != "authorization_revocation.poll" || request.ProtocolVersion != 2 || request.ID == "" {
			t.Errorf("unexpected poll request: %+v", request)
			return
		}
		if err := conn.WriteJSON(map[string]any{
			"type": "authorization_revocation.none",
			"protocol_version": 2,
			"id": request.ID,
			"agent_id": identity.AgentID,
			"machine_code": identity.MachineCode,
		}); err != nil { t.Errorf("write poll response: %v", err) }
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	if err := processAgentAuthorizationRevocationV2(conn, &cfg, 88); err != nil { t.Fatal(err) }
	if cfg.AgentID != identity.AgentID || cfg.MachineCode != identity.MachineCode {
		t.Fatalf("Agent config identity was not pinned: %+v", cfg)
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil { t.Fatal(err) }
	if state.Identity != identity || state.ActiveFence != nil {
		t.Fatalf("unexpected initial revocation state: %+v", state)
	}
}

func TestProcessAgentAuthorizationRevocationV2RejectsUnsupportedWireVersion(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	cfg := Config{CentralURL: "https://master.invalid", Token: "signed-token"}
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(99)
	defer agentBindingGeneration.Store(previous)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil { t.Errorf("upgrade WebSocket: %v", err); return }
		defer conn.Close()
		var request struct { ID string `json:"id"` }
		if err := conn.ReadJSON(&request); err != nil { t.Errorf("read poll request: %v", err); return }
		if err := conn.WriteJSON(map[string]any{
			"type": "authorization_revocation.none",
			"protocol_version": 1,
			"id": request.ID,
		}); err != nil { t.Errorf("write unsupported-version response: %v", err) }
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	if err := processAgentAuthorizationRevocationV2(conn, &cfg, 99); err == nil {
		t.Fatal("unsupported revocation protocol version was accepted")
	}
	if _, err := readAuthorizationRevocationFenceV2State(); !os.IsNotExist(err) {
		t.Fatalf("unsupported version must not create durable identity state: %v", err)
	}
}

func TestAuthorizationRevocationV2ClearRequiresExactActivatedApply(t *testing.T) {
	auth := validAuthorizationRevocationV2Clear()
	state := agentRuntimeLifecycleState{
		Mode: agentRuntimeManaged, PolicyActivated: true, EverManaged: true,
		Generation: auth.ApplyGeneration, AppliedGeneration: auth.ApplyGeneration,
		AcknowledgedGeneration: auth.ApplyGeneration, ActivatedGeneration: auth.ApplyGeneration,
		LastKnownGoodGeneration: auth.ApplyGeneration, LastActivatedRequestID: auth.ApplyRequestID,
		PolicySHA256: strings.Repeat("a", 64), AppliedSHA256: strings.Repeat("a", 64),
		LastKnownGoodSHA256: strings.Repeat("a", 64),
	}
	if err := validateAuthorizationRevocationV2ClearApplyBinding(auth, state); err != nil { t.Fatalf("valid activated Apply rejected: %v", err) }
	cases := []struct{name string; mutate func(*agentRuntimeLifecycleState)}{
		{"wrong generation", func(s *agentRuntimeLifecycleState){s.ActivatedGeneration++}},
		{"wrong transaction", func(s *agentRuntimeLifecycleState){s.LastActivatedRequestID = "123e4567-e89b-42d3-a456-426614174099"}},
		{"not managed", func(s *agentRuntimeLifecycleState){s.Mode = agentRuntimeLocked}},
		{"activation receipt pending", func(s *agentRuntimeLifecycleState){s.ActivationReceiptPending = true}},
		{"not acknowledged", func(s *agentRuntimeLifecycleState){s.AcknowledgedGeneration = 0}},
		{"digest mismatch", func(s *agentRuntimeLifecycleState){s.AppliedSHA256 = strings.Repeat("b", 64)}},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T){ got:=state; tc.mutate(&got); if err:=validateAuthorizationRevocationV2ClearApplyBinding(auth,got); err==nil { t.Fatal("invalid Apply binding accepted") } }) }
}
