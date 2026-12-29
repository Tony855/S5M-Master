package app

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func seedBulkProxy(t *testing.T, store *Store, name string) int64 {
	t.Helper()
	p := &Proxy{Name: name, Type: "socks5", Server: "127.0.0.1", Port: 1080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(p); err != nil { t.Fatalf("CreateProxy(%q): %v", name, err) }
	return p.ID
}

func TestDeleteProxiesDeletesSelectedRowsOnly(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-bulk-delete.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-a")
	second := seedBulkProxy(t, store, "proxy-b")
	keep := seedBulkProxy(t, store, "proxy-keep")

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
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-bulk-delete-rollback.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-a")
	if err := store.DeleteProxies([]int64{first, 999999}); err == nil {
		t.Fatal("expected missing proxy to abort the batch")
	}
	if got, err := store.GetProxy(first); err != nil || got.Name != "proxy-a" {
		t.Fatalf("partial deletion committed: got=%#v err=%v", got, err)
	}
}

func TestDeleteProxiesRejectsDuplicateIDsWithoutDeleting(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-bulk-delete-duplicate.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a")
	if err := store.DeleteProxies([]int64{id, id}); err == nil {
		t.Fatal("expected duplicate IDs to be rejected")
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-a" {
		t.Fatalf("duplicate request deleted proxy: got=%#v err=%v", got, err)
	}
}

func TestDeleteProxiesRejectsInvalidIDsBeforeMutation(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-bulk-delete-invalid.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-a")
	if err := store.DeleteProxies([]int64{id, 0}); err == nil {
		t.Fatal("expected invalid ID to be rejected")
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-a" {
		t.Fatalf("invalid ID request deleted proxy: got=%#v err=%v", got, err)
	}
}


func TestUpdateProxyAndDeleteProxyRejectMissingIDs(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-crud-missing.db"))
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


func TestDeleteProxyContextHonorsCancellation(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-delete-cancel.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-cancel")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := store.DeleteProxyContext(ctx, id); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteProxyContext error = %v, want context.Canceled", err)
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-cancel" {
		t.Fatalf("cancelled delete changed proxy: got=%#v err=%v", got, err)
	}
}


func TestValidateExistingProxyIDsContextPreservesValidationAndCancellation(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-id-validation.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	first := seedBulkProxy(t, store, "proxy-validation-a")
	second := seedBulkProxy(t, store, "proxy-validation-b")
	if err := store.ValidateExistingProxyIDsContext(context.Background(), []int64{first, second}); err != nil {
		t.Fatalf("valid proxy IDs rejected: %v", err)
	}
	if err := store.ValidateExistingProxyIDsContext(context.Background(), []int64{first, first}); err == nil {
		t.Fatal("duplicate proxy IDs must be rejected")
	}
	if err := store.ValidateExistingProxyIDsContext(context.Background(), []int64{first, 0}); err == nil {
		t.Fatal("non-positive proxy ID must be rejected")
	}
	if err := store.ValidateExistingProxyIDsContext(context.Background(), []int64{first, second + 99999}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing proxy error = %v, want sql.ErrNoRows", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.ValidateExistingProxyIDsContext(ctx, []int64{first}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled validation error = %v, want context.Canceled", err)
	}
}


func TestDeleteProxiesContextHonorsCancellation(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "proxy-bulk-delete-cancel.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	id := seedBulkProxy(t, store, "proxy-delete-cancel")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.DeleteProxiesContext(ctx, []int64{id}); !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteProxiesContext error = %v, want context.Canceled", err)
	}
	if got, err := store.GetProxy(id); err != nil || got.Name != "proxy-delete-cancel" {
		t.Fatalf("cancelled bulk delete changed proxy: got=%#v err=%v", got, err)
	}
}
