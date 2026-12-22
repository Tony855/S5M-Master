package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUserJSONNeverExposesAuthenticationSecrets(t *testing.T) {
	payload, err := json.Marshal(User{ID: 7, Username: "operator", PasswordHash: "secret-hash", AuthVersion: 9, Role: "admin", Enabled: true})
	if err != nil { t.Fatal(err) }
	text := string(payload)
	if strings.Contains(text, "secret-hash") || strings.Contains(text, "AuthVersion") || strings.Contains(text, "auth_version") {
		t.Fatalf("user JSON exposed internal authentication state: %s", text)
	}
	if !strings.Contains(text, "`id`") && !strings.Contains(text, "\"id\"") {
		t.Fatalf("user JSON missing public ID: %s", text)
	}
}

func TestProxyJSONHidesInternalMode(t *testing.T) {
	payload, err := json.Marshal(Proxy{ID: 1, Name: "edge", Mode: "rule", Type: "socks5", Server: "192.0.2.1", Port: 1080, MachineCodes: []string{"node-a"}})
	if err != nil { t.Fatal(err) }
	text := string(payload)
	if strings.Contains(text, "\"mode\"") || !strings.Contains(text, "\"machine_codes\"") {
		t.Fatalf("proxy JSON contract changed unexpectedly: %s", text)
	}
}
