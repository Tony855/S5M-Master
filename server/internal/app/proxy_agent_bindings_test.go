package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestProxyAgentBindingsReplaceAtomicallyAndRevokeHistory(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-agent-bindings.db"))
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
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "dedicated-token-" + code}); err != nil {
			t.Fatalf("insert Agent credential %s: %v", code, err)
		}
		if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
			t.Fatalf("register Agent identity %s: %v", code, err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent registration complete: %v", err)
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

func TestFilterProxiesForAgentUsesOnlyExplicitIDs(t *testing.T) {
	proxies := []Proxy{
		{ID: 1, Name: "legacy-a", MachineCode: "agent-a"},
		{ID: 2, Name: "legacy-global", MachineCode: "__GLOBAL__"},
		{ID: 3, Name: "legacy-b", MachineCode: "agent-b"},
	}
	got := filterProxiesForAgent(proxies, []int64{2, 3}, "agent-a")
	if len(got) != 2 {
		t.Fatalf("filtered proxy count = %d, want 2", len(got))
	}
	if got[0].ID != 2 || got[1].ID != 3 {
		t.Fatalf("filtered proxy IDs = [%d %d], want [2 3]", got[0].ID, got[1].ID)
	}
	for _, proxy := range got {
		if proxy.MachineCode != "agent-a" {
			t.Fatalf("renderer machine_code = %q, want normalized agent-a", proxy.MachineCode)
		}
	}
	if proxies[1].MachineCode != "__GLOBAL__" {
		t.Fatal("filter mutated source proxy rows")
	}
}


func grantProxyToAgentForTest(t *testing.T, store *Store, machineCode string, proxyID int64) {
	t.Helper()
	settings, err := store.GetSettings()
	if err != nil {
		t.Fatalf("read Agent credentials: %v", err)
	}
	if settings["agent_machine_"+machineCode] == "" {
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "test-token-" + machineCode}); err != nil {
			t.Fatalf("insert Agent credential %s: %v", machineCode, err)
		}
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), machineCode); err != nil {
		t.Fatalf("register Agent identity %s: %v", machineCode, err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	if err := store.ReplaceProxyAgentBindings(proxyID, []string{machineCode}); err != nil {
		t.Fatalf("ReplaceProxyAgentBindings(%s, %d): %v", machineCode, proxyID, err)
	}
}


func TestReplaceProxyAgentBindingsBatchIsAtomicAcrossProxies(t *testing.T) {
 store,err:=openTestStore(t, filepath.Join(t.TempDir(),"proxy-agent-batch.db"))
 if err!=nil { t.Fatalf("OpenStore: %v",err) }
 defer store.db.Close()
 proxies:=[]*Proxy{
  {Name:"batch-a",Type:"socks5",Server:"127.0.0.1",Port:1080,SourceCIDR:"0.0.0.0/0",Extra:map[string]any{},Enabled:true},
  {Name:"batch-b",Type:"socks5",Server:"127.0.0.2",Port:1081,SourceCIDR:"0.0.0.0/0",Extra:map[string]any{},Enabled:true},
 }
 for _,p:=range proxies { if err:=store.CreateProxy(p); err!=nil { t.Fatalf("CreateProxy: %v",err) } }
 for _,code:=range []string{"batch-agent-a","batch-agent-b"} {
  if err:=store.UpdateSettings(map[string]string{"agent_machine_"+code:"dedicated-token-"+code}); err!=nil { t.Fatalf("seed Agent credential %s: %v",code,err) }
  if _,err:=store.EnsureAgentIdentity(context.Background(),code); err!=nil { t.Fatalf("register identity %s: %v",code,err) }
  if _,err:=store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?",code); err!=nil { t.Fatalf("mark Agent registration complete: %v",err) }
 }
 ids:=[]int64{proxies[0].ID,proxies[1].ID}
 if err:=store.ReplaceProxyAgentBindingsBatch(ids,[]string{"batch-agent-a","batch-agent-b"}); err!=nil { t.Fatalf("initial batch replace: %v",err) }
 for _,code:=range []string{"batch-agent-a","batch-agent-b"} {
  got,err:=store.ListActiveProxyIDsForAgent(code)
  if err!=nil || len(got)!=2 { t.Fatalf("active IDs for %s = %v, err=%v; want both proxies",code,got,err) }
 }
 if err:=store.ReplaceProxyAgentBindingsBatch(ids,[]string{"batch-agent-b","missing-agent"}); err==nil { t.Fatal("unknown Agent accepted in batch") }
 got,err:=store.ListActiveProxyIDsForAgent("batch-agent-a")
 if err!=nil || len(got)!=2 { t.Fatalf("failed batch partially revoked prior grants: ids=%v err=%v",got,err) }
 if err:=store.ReplaceProxyAgentBindingsBatch(ids,[]string{"batch-agent-b"}); err!=nil { t.Fatalf("revoke batch: %v",err) }
 got,err=store.ListActiveProxyIDsForAgent("batch-agent-a")
 if err!=nil || len(got)!=0 { t.Fatalf("Agent A still has batch grants: ids=%v err=%v",got,err) }
 got,err=store.ListActiveProxyIDsForAgent("batch-agent-b")
 if err!=nil || len(got)!=2 { t.Fatalf("Agent B grants = %v, err=%v; want both proxies",got,err) }
}

func TestNormalizeProxyAgentCodesRejectsGlobalAndDuplicates(t *testing.T) {
	if _, err := normalizeProxyAgentCodes([]string{"agent-a", "__GLOBAL__"}); err == nil {
		t.Fatal("expected __GLOBAL__ to be rejected as a new grant")
	}
	if _, err := normalizeProxyAgentCodes([]string{"agent-a", "agent-a"}); err == nil {
		t.Fatal("expected duplicate Agent codes to be rejected")
	}
	if _, err := normalizeProxyAgentCodes([]string{"invalid code"}); err == nil {
		t.Fatal("expected malformed Agent code to be rejected")
	}
	got, err := normalizeProxyAgentCodes([]string{"agent-b", "agent-a"})
	if err != nil { t.Fatalf("normalize valid codes: %v", err) }
	if len(got) != 2 || got[0] != "agent-a" || got[1] != "agent-b" {
		t.Fatalf("expected sorted normalized codes, got %#v", got)
	}
}

func TestListProxiesWithAgentBindingsUsesOnlyActiveExplicitGrants(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-agent-list.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	legacy := &Proxy{Name:"legacy-global",Type:"socks5",Server:"127.0.0.1",Port:1080,SourceCIDR:"0.0.0.0/0",MachineCode:"__GLOBAL__",Extra:map[string]any{},Enabled:true}
	if err := store.CreateProxy(legacy); err != nil { t.Fatalf("CreateProxy legacy: %v", err) }
	bound := &Proxy{Name:"explicit-bound",Type:"socks5",Server:"127.0.0.2",Port:1081,SourceCIDR:"0.0.0.0/0",Extra:map[string]any{},Enabled:true}
	if err := store.CreateProxy(bound); err != nil { t.Fatalf("CreateProxy bound: %v", err) }
	for _, code := range []string{"list-agent-a", "list-agent-b"} {
		if err := store.UpdateSettings(map[string]string{"agent_machine_"+code:"token-"+code}); err != nil { t.Fatal(err) }
		if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil { t.Fatal(err) }
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent registration complete: %v", err)
		}
	}
	if err := store.ReplaceProxyAgentBindings(bound.ID, []string{"list-agent-b", "list-agent-a"}); err != nil { t.Fatalf("grant: %v", err) }
	if err := store.ReplaceProxyAgentBindings(bound.ID, []string{"list-agent-b"}); err != nil { t.Fatalf("revoke one: %v", err) }
	got, err := store.ListProxiesWithAgentBindings()
	if err != nil { t.Fatalf("ListProxiesWithAgentBindings: %v", err) }
	if len(got) != 2 { t.Fatalf("proxy count=%d, want 2", len(got)) }
	if len(got[0].MachineCodes) != 0 { t.Fatalf("legacy GLOBAL metadata inferred grants: %#v", got[0].MachineCodes) }
	if len(got[1].MachineCodes) != 1 || got[1].MachineCodes[0] != "list-agent-b" { t.Fatalf("active grant read model=%#v, want [list-agent-b]", got[1].MachineCodes) }
}


func TestProxyAgentGrantRequiresCompletedRegistration(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-agent-registration.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	proxy := &Proxy{
		Name: "registration-gate-test", Type: "socks5", Server: "127.0.0.1",
		Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	const code = "preallocated-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "preallocated-token"}); err != nil {
		t.Fatalf("seed preallocated credential: %v", err)
	}
	if _, err := store.db.Exec("INSERT INTO agent_identities(machine_code) VALUES (?) ON CONFLICT(machine_code) DO NOTHING", code); err != nil {
		t.Fatalf("seed preallocated identity without registration proof: %v", err)
	}
	if err := store.ValidateProxyAgentCodes([]string{code}); err == nil {
		t.Fatal("preallocated-only credential unexpectedly passed Agent grant validation")
	}
	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{code}); err == nil {
		t.Fatal("preallocated-only identity unexpectedly received proxy authorization")
	}
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{code}); err == nil {
		t.Fatal("preallocated-only identity unexpectedly received batch proxy authorization")
	}
	if _, err := store.PrepareAgentApplySnapshot(context.Background(), code, "unregistered-apply", "mixed-port: 7890\n"); err == nil {
		t.Fatal("unregistered Agent unexpectedly received an Apply snapshot")
	}

	if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
		t.Fatalf("complete Agent registration: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{code}); err != nil {
		t.Fatalf("registered Agent was not eligible for proxy authorization: %v", err)
	}
	active, err := store.PrepareAgentApplySnapshot(context.Background(), code, "revoke-active-apply", "mixed-port: 7888\n")
	if err != nil || active == nil { t.Fatalf("prepare active snapshot before revoke: active=%+v err=%v", active, err) }
	if err := store.AckAgentApply(context.Background(), code, active.RequestID, active.Generation, "applied", active.SHA256, "none", "active before revoke"); err != nil {
		t.Fatalf("ACK active snapshot before revoke: %v", err)
	}
	if err := store.ActivateAgentApply(context.Background(), code, active.RequestID, active.Generation, active.SHA256); err != nil {
		t.Fatalf("activate snapshot before revoke: %v", err)
	}
	pending, err := store.PrepareAgentApplySnapshot(context.Background(), code, "revoke-pending-apply", "mixed-port: 7890\n")
	if err != nil || pending == nil {
		t.Fatalf("prepare pending snapshot before revoke: pending=%+v err=%v", pending, err)
	}
	if err := store.DeleteAgentBinding(code); err != nil {
		t.Fatalf("revoke Agent binding: %v", err)
	}
	if pendingAfterRevoke, err := store.PendingAgentApplySnapshot(context.Background(), code); err != nil || pendingAfterRevoke != nil {
		t.Fatalf("revoked Agent retained pending Apply: pending=%+v err=%v", pendingAfterRevoke, err)
	}
	var terminalState string
	if err := store.db.QueryRow(`SELECT apply_state FROM agent_apply_transactions WHERE request_id=?`, "revoke-pending-apply").Scan(&terminalState); err != nil || terminalState != "failed" {
		t.Fatalf("revocation did not preserve pending Apply as failed audit history: state=%q err=%v", terminalState, err)
	}
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "reallocated-token"}); err != nil {
		t.Fatalf("preallocate replacement credential: %v", err)
	}
	if err := store.ValidateProxyAgentCodes([]string{code}); err == nil {
		t.Fatal("reallocated token was grantable before the Agent completed registration again")
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
		t.Fatalf("re-register Agent: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	if err := store.ValidateProxyAgentCodes([]string{code}); err != nil {
		t.Fatalf("re-registered Agent remained ineligible for grants: %v", err)
	}
	if latest, err := store.LatestAcknowledgedAgentApplySnapshot(context.Background(), code); err != nil || latest != nil {
		t.Fatalf("previous registration's activated snapshot became active after re-registration: latest=%+v err=%v", latest, err)
	}
	if stale, err := store.AgentApplyTransactionByRequestID(context.Background(), code, "revoke-active-apply"); err != nil || stale != nil {
		t.Fatalf("previous registration's transaction remained visible to the new registration: stale=%+v err=%v", stale, err)
	}
	next, err := store.PrepareAgentApplySnapshot(context.Background(), code, "post-reregister-apply", "mixed-port: 7892\n")
	if err != nil || next == nil || next.Generation <= pending.Generation {
		t.Fatalf("new registration could not create a fresh generation: next=%+v err=%v", next, err)
	}
}


func TestAgentApplyWaitsForActivatedReceiptBeforeNextGeneration(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "agent-apply-activation-gate.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	const code = "activation-gate-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "dedicated-token"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
		t.Fatalf("register Agent identity: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
		t.Fatalf("mark Agent registration complete: %v", err)
	}
	first, err := store.PrepareAgentApplySnapshot(context.Background(), code, "activation-gate-generation-1", "mixed-port: 7890\n")
	if err != nil { t.Fatalf("prepare first generation: %v", err) }
	if err := store.AckAgentApply(context.Background(), code, first.RequestID, first.Generation, "applied", first.SHA256, "none", "test applied"); err != nil {
		t.Fatalf("persist first generation ACK: %v", err)
	}
	if _, err := store.PrepareAgentApplySnapshot(context.Background(), code, "activation-gate-generation-2", "mixed-port: 7891\n"); err == nil {
		t.Fatal("next Apply generation was created before the first generation Activated receipt")
	}
	if err := store.ActivateAgentApply(context.Background(), code, first.RequestID, first.Generation, first.SHA256); err != nil {
		t.Fatalf("persist first generation Activated receipt: %v", err)
	}
	second, err := store.PrepareAgentApplySnapshot(context.Background(), code, "activation-gate-generation-2", "mixed-port: 7891\n")
	if err != nil { t.Fatalf("prepare next generation after activation: %v", err) }
	if second.Generation != first.Generation+1 {
		t.Fatalf("generation sequence = first %d, second %d; want strict next generation", first.Generation, second.Generation)
	}
}


func TestMigrationRetiresLegacyProxyMachineCodeWithoutDroppingExplicitGrants(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-machine-code-retirement.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	const machineCode = "legacy-global-migration-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "dedicated-token"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), machineCode); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatal(err)
	}
	proxy := &Proxy{Name: "legacy-global-migration-proxy", Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", MachineCode: "__GLOBAL__", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("UPDATE proxies SET machine_code='__GLOBAL__' WHERE id=?", proxy.ID); err != nil {
		t.Fatalf("seed legacy global marker: %v", err)
	}
	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{machineCode}); err != nil {
		t.Fatal(err)
	}

	if _, err := store.db.Exec("DELETE FROM schema_migrations WHERE version=14"); err != nil {
		t.Fatalf("reset migration history: %v", err)
	}
	if err := store.migrate(); err != nil {
		t.Fatalf("apply migration 14: %v", err)
	}
	var legacyMachineCode string
	if err := store.db.QueryRow("SELECT machine_code FROM proxies WHERE id=?", proxy.ID).Scan(&legacyMachineCode); err != nil {
		t.Fatal(err)
	}
	if legacyMachineCode != "" {
		t.Fatalf("legacy machine_code = %q, want empty after retirement", legacyMachineCode)
	}
	ids, err := store.ListActiveProxyIDsForAgent(machineCode)
	if err != nil || len(ids) != 1 || ids[0] != proxy.ID {
		t.Fatalf("explicit grant was not preserved: ids=%v err=%v", ids, err)
	}
}

func TestCreateAndUpdateProxyWithOptionalAgentBindingsUseSharedReplacement(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-agent-create-update.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	for _, code := range []string{"create-update-agent-a", "create-update-agent-b"} {
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + code: "dedicated-token-" + code}); err != nil {
			t.Fatalf("seed credential %s: %v", code, err)
		}
		if _, err := store.EnsureAgentIdentity(context.Background(), code); err != nil {
			t.Fatalf("EnsureAgentIdentity %s: %v", code, err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("mark Agent %s registered: %v", code, err)
		}
	}

	p := &Proxy{Name: "create-update-binding", Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxyWithAgentBindings(p, []string{"create-update-agent-a"}); err != nil {
		t.Fatalf("CreateProxyWithAgentBindings: %v", err)
	}
	active, err := store.ListActiveProxyIDsForAgent("create-update-agent-a")
	if err != nil || len(active) != 1 || active[0] != p.ID {
		t.Fatalf("created grant for Agent A=%v err=%v", active, err)
	}
	if _, err := store.PrepareAgentApplySnapshot(context.Background(), "create-update-agent-a", "create-update-single-revoke", "mixed-port: 7890\n"); err != nil {
		t.Fatalf("prepare pending Apply before single revoke: %v", err)
	}

	var before int64
	if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", "create-update-agent-a").Scan(&before); err != nil {
		t.Fatal(err)
	}
	p.Name = "create-update-binding-preserve"
	if err := store.UpdateProxyWithOptionalAgentBindings(p, nil); err != nil {
		t.Fatalf("update with nil bindings: %v", err)
	}
	active, err = store.ListActiveProxyIDsForAgent("create-update-agent-a")
	if err != nil || len(active) != 1 || active[0] != p.ID {
		t.Fatalf("nil update changed existing grant: %v err=%v", active, err)
	}
	var after int64
	if err := store.db.QueryRow("SELECT authorization_revision FROM agent_identities WHERE machine_code=?", "create-update-agent-a").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("nil update changed revision: before=%d after=%d", before, after)
	}

	selected := []string{"create-update-agent-b"}
	if err := store.UpdateProxyWithOptionalAgentBindings(p, &selected); err != nil {
		t.Fatalf("update with replacement bindings: %v", err)
	}
	active, err = store.ListActiveProxyIDsForAgent("create-update-agent-a")
	if err != nil || len(active) != 0 {
		t.Fatalf("Agent A grant remained active: %v err=%v", active, err)
	}
	active, err = store.ListActiveProxyIDsForAgent("create-update-agent-b")
	if err != nil || len(active) != 1 || active[0] != p.ID {
		t.Fatalf("Agent B replacement grant=%v err=%v", active, err)
	}

	var payload, resultMessage string
	if err := store.db.QueryRow(`
		SELECT o.revoked_proxy_ids::text, COALESCE(a.result_message, '')
		  FROM agent_authorization_revocation_outbox o
		  JOIN agent_identities i ON i.agent_id=o.agent_id
		  LEFT JOIN agent_apply_transactions a ON a.agent_id=i.agent_id
		 WHERE i.machine_code=?
		 ORDER BY o.created_at DESC LIMIT 1
	`, "create-update-agent-a").Scan(&payload, &resultMessage); err != nil {
		t.Fatalf("read single revoke event: %v", err)
	}
	if payload != fmt.Sprintf("[%d]", p.ID) {
		t.Fatalf("single revoke payload=%s want [%d]", payload, p.ID)
	}
	if resultMessage != "Agent proxy grant removed; pending Apply invalidated" {
		t.Fatalf("single revoke Apply result message=%q", resultMessage)
	}
}

func TestNoopProxyAgentBindingReplacementPreservesPendingApply(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-agent-noop-apply.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	proxy := &Proxy{
		Name: "noop-binding-test", Type: "socks5", Server: "127.0.0.1",
		Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true,
	}
	if err := store.CreateProxy(proxy); err != nil {
		t.Fatalf("CreateProxy: %v", err)
	}
	const machineCode = "noop-binding-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "dedicated-noop-token"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(context.Background(), machineCode); err != nil {
		t.Fatalf("EnsureAgentIdentity: %v", err)
	}
	if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", machineCode); err != nil {
		t.Fatalf("mark Agent registered: %v", err)
	}
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{machineCode}); err != nil {
		t.Fatalf("initial grant: %v", err)
	}

	beforeRevision, err := store.AgentAuthorizationRevision(context.Background(), machineCode)
	if err != nil {
		t.Fatalf("read authorization revision: %v", err)
	}
	pending, err := store.PrepareAgentApplySnapshot(context.Background(), machineCode, "noop-binding-pending-apply", "mixed-port: 7890\n")
	if err != nil || pending == nil {
		t.Fatalf("prepare pending Apply: snapshot=%+v err=%v", pending, err)
	}

	if err := store.ReplaceProxyAgentBindings(proxy.ID, []string{machineCode}); err != nil {
		t.Fatalf("repeat identical grant set: %v", err)
	}
	proxy.Name = "noop-binding-test-updated"
	sameCodes := []string{machineCode}
	if err := store.UpdateProxyWithOptionalAgentBindings(proxy, &sameCodes); err != nil {
		t.Fatalf("update proxy with unchanged grant set: %v", err)
	}
	afterRevision, err := store.AgentAuthorizationRevision(context.Background(), machineCode)
	if err != nil {
		t.Fatalf("read authorization revision after no-op: %v", err)
	}
	if afterRevision != beforeRevision {
		t.Fatalf("no-op replacement advanced authorization revision: before=%d after=%d", beforeRevision, afterRevision)
	}
	stillPending, err := store.PendingAgentApplySnapshot(context.Background(), machineCode)
	if err != nil || stillPending == nil {
		t.Fatalf("no-op replacement invalidated pending Apply: snapshot=%+v err=%v", stillPending, err)
	}
	if stillPending.RequestID != pending.RequestID || stillPending.Generation != pending.Generation {
		t.Fatalf("pending Apply changed after no-op replacement: before=%+v after=%+v", pending, stillPending)
	}
}


func TestSourceRoutingListsAndAllocatesOnlyActiveAuthorizedProxies(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "source-routing-authorization.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	bound := &Proxy{Name: "authorized-source-proxy", Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	unbound := &Proxy{Name: "unbound-source-proxy", Type: "socks5", Server: "127.0.0.2", Port: 1081, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(bound); err != nil { t.Fatalf("CreateProxy bound: %v", err) }
	if err := store.CreateProxy(unbound); err != nil { t.Fatalf("CreateProxy unbound: %v", err) }
	grantProxyToAgentForTest(t, store, "source-routing-agent", bound.ID)

	pool, err := store.CreateAgentSourceCIDRPoolContext(context.Background(), "source-routing-agent", "LAN", "192.168.44.0/24")
	if err != nil { t.Fatalf("CreateAgentSourceCIDRPoolContext: %v", err) }
	var agentID string
	if err := store.db.QueryRow("SELECT agent_id::text FROM agent_identities WHERE machine_code=?", "source-routing-agent").Scan(&agentID); err != nil { t.Fatalf("read Agent ID: %v", err) }
	if _, err := store.db.Exec("INSERT INTO agent_proxy_source_allocations(agent_id,pool_id,proxy_id,source_cidr,allocation_mode,state) VALUES(?::uuid,?,?,?::cidr,?,'active')", agentID, pool.ID, bound.ID, "192.168.44.2/32", "single"); err != nil {
		t.Fatalf("seed authorized source allocation: %v", err)
	}

	view, err := store.GetAgentSourceRoutingContext(context.Background(), "source-routing-agent")
	if err != nil { t.Fatalf("GetAgentSourceRoutingContext: %v", err) }
	if len(view.Proxies) != 1 || view.Proxies[0].ProxyID != bound.ID {
		t.Fatalf("source-routing proxy candidates = %#v; want only authorized proxy %d", view.Proxies, bound.ID)
	}
	if !view.Proxies[0].Selected || view.Proxies[0].SourceCIDR != "192.168.44.2/32" {
		t.Fatalf("selected allocation projection = %#v; want active allocation", view.Proxies[0])
	}

	if _, err := store.PreviewAgentSourceRoutingContext(context.Background(), "source-routing-agent", []SourceCIDRAssignmentRequest{{ProxyID: unbound.ID, PoolID: pool.ID, Mode: "single"}}); err == nil {
		t.Fatal("preview accepted an unbound proxy ID")
	}
	if _, err := store.ReplaceAgentSourceRoutingContext(context.Background(), "source-routing-agent", view.Revision, []SourceCIDRAssignmentRequest{{ProxyID: unbound.ID, PoolID: pool.ID, Mode: "single"}}); err == nil {
		t.Fatal("save accepted an unbound proxy ID")
	}
	activeIDs, err := store.ListActiveProxyIDsForAgent("source-routing-agent")
	if err != nil || len(activeIDs) != 1 || activeIDs[0] != bound.ID {
		t.Fatalf("source-routing save mutated proxy authorization: ids=%v err=%v", activeIDs, err)
	}

	if err := store.ReplaceProxyAgentBindings(bound.ID, nil); err != nil { t.Fatalf("revoke proxy grant: %v", err) }
	var allocationState string
	if err := store.db.QueryRow("SELECT state FROM agent_proxy_source_allocations WHERE agent_id=?::uuid AND proxy_id=?", agentID, bound.ID).Scan(&allocationState); err != nil {
		t.Fatalf("read allocation after grant revocation: %v", err)
	}
	if allocationState != "released" { t.Fatalf("allocation state after grant revocation = %q, want released", allocationState) }
	view, err = store.GetAgentSourceRoutingContext(context.Background(), "source-routing-agent")
	if err != nil { t.Fatalf("read view after grant revocation: %v", err) }
	if len(view.Proxies) != 0 { t.Fatalf("revoked proxy remains in source-routing candidates: %#v", view.Proxies) }
}
