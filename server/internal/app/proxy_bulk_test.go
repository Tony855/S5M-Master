package app

import (
	"context"
	"path/filepath"
	"time"
	"testing"
)

func seedBulkProxy(t *testing.T, store *Store, name, machineCode string) int64 {
	t.Helper()
	p := &Proxy{Name: name, Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", MachineCode: machineCode, Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(p); err != nil { t.Fatalf("CreateProxy(%q): %v", name, err) }
	return p.ID
}

func TestBindProxiesToMachineUpdatesOnlySelectedRows(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-bind.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-a", "")
	second := seedBulkProxy(t, store, "proxy-b", "__GLOBAL__")
	other := seedBulkProxy(t, store, "proxy-c", "node-other")

	if err := store.BindProxiesToMachine([]int64{first, second}, "node-target"); err != nil {
		t.Fatalf("BindProxiesToMachine: %v", err)
	}
	for id, want := range map[int64]string{first:"node-target", second:"node-target", other:"node-other"} {
		got, err := store.GetProxy(id)
		if err != nil { t.Fatalf("GetProxy(%d): %v", id, err) }
		if got.MachineCode != want { t.Errorf("proxy %d machine_code=%q, want %q", id, got.MachineCode, want) }
	}
}

func TestBindProxiesToMachineRollsBackOnMissingProxy(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-bind-rollback.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.BindProxiesToMachine([]int64{id, 999999}, "node-target"); err == nil {
		t.Fatal("expected missing proxy to abort the batch")
	}
	got, err := store.GetProxy(id)
	if err != nil { t.Fatalf("GetProxy: %v", err) }
	if got.MachineCode != "" { t.Fatalf("partial association committed: machine_code=%q", got.MachineCode) }
}

func TestDeleteProxiesDeletesSelectedRowsOnly(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-delete.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-a", "")
	second := seedBulkProxy(t, store, "proxy-b", "node-b")
	keep := seedBulkProxy(t, store, "proxy-keep", "node-keep")

	if err := store.DeleteProxies([]int64{first, second}); err != nil {
		t.Fatalf("DeleteProxies: %v", err)
	}
	if _, err := store.GetProxy(first); err == nil { t.Fatal("first selected proxy still exists") }
	if _, err := store.GetProxy(second); err == nil { t.Fatal("second selected proxy still exists") }
	if got, err := store.GetProxy(keep); err != nil || got.Name != "proxy-keep" {
		t.Fatalf("unselected proxy changed: got=%#v err=%v", got, err)
	}
}


func TestDeleteProxiesRollsBackWhenAnyProxyIsMissing(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-delete-rollback.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.DeleteProxies([]int64{first, 999999}); err == nil {
		t.Fatal("expected missing proxy to abort the batch")
	}
	if got, err := store.GetProxy(first); err != nil || got.Name != "proxy-a" {
		t.Fatalf("partial deletion committed: got=%#v err=%v", got, err)
	}
}

func TestDeleteProxiesRejectsDuplicateIDsWithoutDeleting(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-delete-duplicate.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.DeleteProxies([]int64{id, id}); err == nil {
		t.Fatal("expected duplicate IDs to be rejected")
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-a" {
		t.Fatalf("duplicate request deleted proxy: got=%#v err=%v", got, err)
	}
}

func TestDeleteProxiesRejectsInvalidIDsBeforeMutation(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-delete-invalid.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.DeleteProxies([]int64{id, 0}); err == nil {
		t.Fatal("expected invalid ID to be rejected")
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-a" {
		t.Fatalf("invalid ID request deleted proxy: got=%#v err=%v", got, err)
	}
}


func TestBindProxiesToMachineRejectsDuplicateIDsWithoutMutation(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-bind-duplicate.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.BindProxiesToMachine([]int64{id, id}, "node-target"); err == nil {
		t.Fatal("expected duplicate IDs to be rejected")
	}
	got, err := store.GetProxy(id)
	if err != nil { t.Fatalf("GetProxy: %v", err) }
	if got.MachineCode != "" { t.Fatalf("duplicate request mutated proxy: machine_code=%q", got.MachineCode) }
}

func TestBindProxiesToMachineRejectsInvalidIDsBeforeMutation(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-bind-invalid.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	if err := store.BindProxiesToMachine([]int64{id, 0}, "node-target"); err == nil {
		t.Fatal("expected invalid ID to be rejected")
	}
	got, err := store.GetProxy(id)
	if err != nil { t.Fatalf("GetProxy: %v", err) }
	if got.MachineCode != "" { t.Fatalf("invalid ID request mutated proxy: machine_code=%q", got.MachineCode) }
}

func TestBindProxiesToMachineRejectsInvalidMachineCode(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-bulk-bind-machine-code.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a", "")
	for _, code := range []string{"", "__GLOBAL__", "bad code", "x/y"} {
		if err := store.BindProxiesToMachine([]int64{id}, code); err == nil {
			t.Errorf("expected machine code %q to be rejected", code)
		}
	}
	got, err := store.GetProxy(id)
	if err != nil { t.Fatalf("GetProxy: %v", err) }
	if got.MachineCode != "" { t.Fatalf("invalid machine code mutated proxy: machine_code=%q", got.MachineCode) }
}


func TestUpdateProxyAndDeleteProxyRejectMissingIDs(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-crud-missing.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	p := &Proxy{Name: "proxy-a", Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(p); err != nil { t.Fatalf("CreateProxy: %v", err) }

	missing := *p
	missing.ID = p.ID + 999
	missing.Name = "missing-proxy"
	if err := store.UpdateProxy(&missing); err == nil {
		t.Fatal("UpdateProxy should reject a missing ID")
	}
	if err := store.DeleteProxy(p.ID + 999); err == nil {
		t.Fatal("DeleteProxy should reject a missing ID")
	}
	got, err := store.GetProxy(p.ID)
	if err != nil || got.Name != "proxy-a" {
		t.Fatalf("existing proxy unexpectedly changed: got=%#v err=%v", got, err)
	}
}


func TestProxyGrantReassignmentAtomicallyQueuesOldAgentRevocation(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-grant-revocation.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-reassign", "node-old")
	ctx := context.Background()
	var oldAgentID, newAgentID string
	if err := store.db.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code=?`, "node-old").Scan(&oldAgentID); err != nil {
		t.Fatalf("read old Agent identity: %v", err)
	}
	if err := store.BindProxiesToMachine([]int64{id}, "node-new"); err != nil {
		t.Fatalf("reassign proxy grant: %v", err)
	}
	if err := store.db.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code=?`, "node-new").Scan(&newAgentID); err != nil {
		t.Fatalf("read new Agent identity: %v", err)
	}
	var oldState string
	if err := store.db.QueryRow(`SELECT state FROM proxy_agent_bindings WHERE proxy_id=? AND agent_id=?::uuid`, id, oldAgentID).Scan(&oldState); err != nil {
		t.Fatalf("read old binding state: %v", err)
	}
	if oldState != "revoked" { t.Fatalf("old binding state=%q, want revoked", oldState) }
	var newState string
	if err := store.db.QueryRow(`SELECT state FROM proxy_agent_bindings WHERE proxy_id=? AND agent_id=?::uuid`, id, newAgentID).Scan(&newState); err != nil {
		t.Fatalf("read new binding state: %v", err)
	}
	if newState != "active" { t.Fatalf("new binding state=%q, want active", newState) }
	var revision int64
	if err := store.db.QueryRow(`SELECT authorization_revision FROM agent_identities WHERE agent_id=?::uuid`, oldAgentID).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if revision != 2 { t.Fatalf("old Agent authorization revision=%d, want 2", revision) }
	events, err := store.ClaimAgentAuthorizationRevocations(ctx, "node-old", 1, 30*time.Second)
	if err != nil { t.Fatal(err) }
	if len(events) != 1 || events[0].AuthorizationRevision != 2 ||
		len(events[0].RevokedProxyIDs) != 1 || events[0].RevokedProxyIDs[0] != id {
		t.Fatalf("reassignment did not atomically queue exact old grant revocation: %+v", events)
	}
}


func TestGlobalProxyGrantSnapshotIncludesOnlyAlreadyRegisteredAgents(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "proxy-global-grant-snapshot.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	ctx := context.Background()
	if _, err := store.EnsureAgentIdentity(ctx, "registered-a"); err != nil { t.Fatal(err) }
	if _, err := store.MarkAgentIdentityRegistered(ctx, "registered-a"); err != nil { t.Fatal(err) }
	first := seedBulkProxy(t, store, "global-before-b", "__GLOBAL__")
	if _, err := store.EnsureAgentIdentity(ctx, "registered-b"); err != nil { t.Fatal(err) }
	if _, err := store.MarkAgentIdentityRegistered(ctx, "registered-b"); err != nil { t.Fatal(err) }
	var countA, countB int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM proxy_agent_bindings b JOIN agent_identities a USING(agent_id) WHERE b.proxy_id=? AND b.state='active' AND a.machine_code=?`, first, "registered-a").Scan(&countA); err != nil { t.Fatal(err) }
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM proxy_agent_bindings b JOIN agent_identities a USING(agent_id) WHERE b.proxy_id=? AND b.state='active' AND a.machine_code=?`, first, "registered-b").Scan(&countB); err != nil { t.Fatal(err) }
	if countA != 1 || countB != 0 { t.Fatalf("legacy GLOBAL snapshot changed after later registration: Agent A=%d Agent B=%d", countA, countB) }
	second := seedBulkProxy(t, store, "global-after-b", "__GLOBAL__")
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM proxy_agent_bindings b JOIN agent_identities a USING(agent_id) WHERE b.proxy_id=? AND b.state='active'`, second).Scan(&countA); err != nil { t.Fatal(err) }
	if countA != 2 { t.Fatalf("new GLOBAL proxy should snapshot both registered Agents, got %d", countA) }
}
