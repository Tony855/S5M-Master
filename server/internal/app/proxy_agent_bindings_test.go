package app

import (
	"path/filepath"
	"testing"
)

func TestProxyAgentBindingsReplaceAtomicallyAndRevokeHistory(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-agent-bindings.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	proxy := &Proxy{
		Name: "binding-test", Type: "socks5", Server: "127.0.0.1",
		Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	for _, code := range []string{"agent-a", "agent-b"} {
		if _, err := store.db.Exec(`
			INSERT INTO agent_identities(machine_code) VALUES (?)
			ON CONFLICT(machine_code) DO NOTHING
		`, code); err != nil {
			t.Fatalf("insert Agent identity %s: %v", code, err)
		}
	}

	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{"agent-a", "agent-b"}); err != nil {
		t.Fatalf("ReplaceProxyAgentBindings initial: %v", err)
	}
	for _, code := range []string{"agent-a", "agent-b"} {
		ids, err := store.ListActiveProxyIDsForAgent(code)
		if err != nil || len(ids) != 1 || ids[0] != proxy.ID {
			t.Fatalf("active proxy IDs for %s = %v, err=%v; want [%d]", code, ids, err, proxy.ID)
		}
	}

	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{"agent-b"}); err != nil {
		t.Fatalf("ReplaceProxyAgentBindings revoke agent-a: %v", err)
	}
	bindings, err := store.ListProxyAgentBindings(proxy.ID)
	if err != nil {
		t.Fatalf("ListProxyAgentBindings: %v", err)
	}
	states := make(map[string]string, len(bindings))
	for _, binding := range bindings {
		states[binding.MachineCode] = binding.State
		if binding.State == "revoked" && binding.RevokedAt == nil {
			t.Fatalf("revoked binding for %s has no revoked_at", binding.MachineCode)
		}
	}
	if states["agent-a"] != "revoked" || states["agent-b"] != "active" {
		t.Fatalf("binding states = %#v; want agent-a revoked and agent-b active", states)
	}
	ids, err := store.ListActiveProxyIDsForAgent("agent-a")
	if err != nil || len(ids) != 0 {
		t.Fatalf("revoked Agent still sees proxy: ids=%v err=%v", ids, err)
	}

	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{"agent-b", "not-registered"}); err == nil {
		t.Fatal("unknown Agent identity unexpectedly received authorization")
	}
	ids, err = store.ListActiveProxyIDsForAgent("agent-b")
	if err != nil || len(ids) != 1 || ids[0] != proxy.ID {
		t.Fatalf("failed replacement was not atomic: ids=%v err=%v", ids, err)
	}
	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{"agent-b", "agent-b"}); err == nil {
		t.Fatal("duplicate Agent identities unexpectedly accepted")
	}
	if err := store.ReplaceProxyAgentBindings(proxy.ID, nil); err != nil {
		t.Fatalf("ReplaceProxyAgentBindings revoke all: %v", err)
	}
	ids, err = store.ListActiveProxyIDsForAgent("agent-b")
	if err != nil || len(ids) != 0 {
		t.Fatalf("empty replacement did not revoke all: ids=%v err=%v", ids, err)
	}
}
