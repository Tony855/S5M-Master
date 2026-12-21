package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"gopkg.in/yaml.v3"
)

func issueDeviceSubscriptionTokenForTest(t *testing.T, app *App, machineCode string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/"+machineCode+"/subscription-token", nil)
	req.SetPathValue("code", machineCode)
	req = req.WithContext(context.WithValue(req.Context(), userKey, &User{Role: "admin"}))
	rec := httptest.NewRecorder()
	app.handleRotateAgentSubscriptionToken(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate subscription token for %s: status=%d body=%s", machineCode, rec.Code, rec.Body.String())
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode subscription token response: %v", err)
	}
	if payload.Token == "" {
		t.Fatal("subscription token response was empty")
	}
	return payload.Token
}

func requestDeviceSubscriptionForTest(app *App, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/subscribe?"+url.Values{"token": []string{token}}.Encode(), nil)
	rec := httptest.NewRecorder()
	app.handleSubscribe(rec, req)
	return rec
}

func TestDeviceSubscriptionIsScopedRotatableAndRevoked(t *testing.T) {
	app, machineA, _ := websocketTestApp(t)
	const machineB = "ws_node_02"

	proxyA := Proxy{Name: "subscription-a", Type: "socks5", Server: "192.0.2.10", Port: 1080, SourceCIDR: "0.0.0.0/0", Enabled: true, Extra: map[string]any{}}
	proxyB := Proxy{Name: "subscription-b", Type: "socks5", Server: "192.0.2.20", Port: 1080, SourceCIDR: "0.0.0.0/0", Enabled: true, Extra: map[string]any{}}
	for _, proxy := range []*Proxy{&proxyA, &proxyB} {
		if err := app.store.CreateProxy(proxy); err != nil {
			t.Fatalf("create proxy: %v", err)
		}
	}
	grantProxyToAgentForTest(t, app.store, machineA, proxyA.ID)
	grantProxyToAgentForTest(t, app.store, machineB, proxyB.ID)

	tokenA := issueDeviceSubscriptionTokenForTest(t, app, machineA)
	tokenB := issueDeviceSubscriptionTokenForTest(t, app, machineB)
	sumA := sha256.Sum256([]byte(tokenA))
	storedHash, err := app.store.GetSetting("agent_subscription_token_hash_" + machineA)
	if err != nil || storedHash != hex.EncodeToString(sumA[:]) || storedHash == tokenA {
		t.Fatalf("subscription credential was not stored as a SHA-256 digest: stored=%q err=%v", storedHash, err)
	}

	for _, tc := range []struct {
		machineCode string
		token       string
		wantName    string
	}{
		{machineA, tokenA, proxyA.Name},
		{machineB, tokenB, proxyB.Name},
	} {
		rec := requestDeviceSubscriptionForTest(app, tc.token)
		if rec.Code != http.StatusOK {
			t.Fatalf("subscription for %s returned %d: %s", tc.machineCode, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("subscription response missing privacy headers: %v", rec.Header())
		}
		var payload struct {
			Proxies []map[string]any `yaml:"proxies"`
		}
		if err := yaml.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode subscription YAML: %v", err)
		}
		if len(payload.Proxies) != 1 || payload.Proxies[0]["name"] != tc.wantName {
			t.Fatalf("subscription for %s exposed proxies %#v; want only %q", tc.machineCode, payload.Proxies, tc.wantName)
		}
	}

	rotatedTokenA := issueDeviceSubscriptionTokenForTest(t, app, machineA)
	if rec := requestDeviceSubscriptionForTest(app, tokenA); rec.Code != http.StatusForbidden {
		t.Fatalf("old token remained valid after rotation: status=%d", rec.Code)
	}
	if rec := requestDeviceSubscriptionForTest(app, rotatedTokenA); rec.Code != http.StatusOK {
		t.Fatalf("rotated token rejected: status=%d body=%s", rec.Code, rec.Body.String())
	}

	if err := app.store.DeleteAgentBinding(machineA); err != nil {
		t.Fatalf("revoke Agent binding: %v", err)
	}
	if rec := requestDeviceSubscriptionForTest(app, rotatedTokenA); rec.Code != http.StatusForbidden {
		t.Fatalf("subscription token remained valid after Agent revocation: status=%d", rec.Code)
	}
	if rec := requestDeviceSubscriptionForTest(app, tokenB); rec.Code != http.StatusOK {
		t.Fatalf("revoking Agent A affected Agent B subscription: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDeviceSubscriptionTokenDigestIsInternalSetting(t *testing.T) {
	if !isInternalSettingKey("agent_subscription_token_hash_ws_node_01") || !isInternalSettingKey("sub_token") {
		t.Fatal("subscription credential digest or retired global token is exposed as a public setting")
	}
}

func TestDeviceSubscriptionRejectsLegacyGlobalTokenAndUnregisteredAgent(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	if err := app.store.UpdateSettings(map[string]string{"sub_token": "legacy-global-token"}); err != nil {
		t.Fatal(err)
	}
	if rec := requestDeviceSubscriptionForTest(app, "legacy-global-token"); rec.Code != http.StatusForbidden {
		t.Fatalf("legacy global subscription token accepted: status=%d", rec.Code)
	}

	const pendingCode = "subscription_pending"
	if err := app.store.UpdateSettings(map[string]string{"agent_machine_" + pendingCode: "pending-secret"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.EnsureAgentIdentity(context.Background(), pendingCode); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/"+pendingCode+"/subscription-token", nil)
	req.SetPathValue("code", pendingCode)
	req = req.WithContext(context.WithValue(req.Context(), userKey, &User{Role: "admin"}))
	rec := httptest.NewRecorder()
	app.handleRotateAgentSubscriptionToken(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("unregistered Agent %s received a subscription token", pendingCode)
	}

}
