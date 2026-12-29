package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestStoreContextAPIsHonorCancellation(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "store-context-api.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.db.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assertCancelled := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%s error = %v, want context.Canceled", name, err)
		}
	}

	if _, err := store.CountUsersContext(ctx); err == nil {
		t.Error("CountUsersContext unexpectedly succeeded")
	} else {
		assertCancelled("CountUsersContext", err)
	}
	if _, err := store.CountEnabledAdminsContext(ctx); err == nil {
		t.Error("CountEnabledAdminsContext unexpectedly succeeded")
	} else {
		assertCancelled("CountEnabledAdminsContext", err)
	}
	assertCancelled("CreateUserContext", store.CreateUserContext(ctx, "cancelled-user", "hash", "admin"))
	assertCancelled("CreateInitialAdminContext", store.CreateInitialAdminContext(ctx, "cancelled-initial-admin", "hash"))
	assertCancelled("DeleteSettingsContext", store.DeleteSettingsContext(ctx, []string{"cancelled-setting"}))

	assertCancelled("SaveNodeConfigContext", store.SaveNodeConfigContext(ctx, "cancelled-node", "mode: rule\n"))
	assertCancelled("SaveNodeConfigsContext", store.SaveNodeConfigsContext(ctx, map[string]string{"cancelled-node": "mode: rule\n"}))
	assertCancelled("SaveNodeConfigsIfUnchangedContext", store.SaveNodeConfigsIfUnchangedContext(
		ctx,
		map[string]string{"cancelled-node": ""},
		map[string]string{"cancelled-node": "mode: rule\n"},
	))
	assertCancelled("SaveNodeConfigIfEmptyContext", store.SaveNodeConfigIfEmptyContext(ctx, "cancelled-node", "mode: rule\n"))

	if _, err := store.GetProxyContext(ctx, 1); err == nil {
		t.Error("GetProxyContext unexpectedly succeeded")
	} else {
		assertCancelled("GetProxyContext", err)
	}
	proxy := &Proxy{Name: "cancelled-proxy", Type: "socks5", Server: "127.0.0.1", Port: 1080, Enabled: true, Extra: map[string]any{}}
	assertCancelled("CreateProxyContext", store.CreateProxyContext(ctx, proxy))
	assertCancelled("UpdateProxyContext", store.UpdateProxyContext(ctx, proxy))
}
