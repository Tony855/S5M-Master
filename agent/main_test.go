package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"gopkg.in/yaml.v3"
)

func TestAgentControlPlaneResolverUsesSystemDNSByDefaultOnRouterOS(t *testing.T) {
	t.Setenv("S5M_ROUTEROS", "1")
	t.Setenv("S5M_ROUTEROS_CONTROL_DNS", "")
	if got := agentControlPlaneResolver(); got != net.DefaultResolver {
		t.Fatal("RouterOS control-plane DNS must retain its system resolver when no explicit DNS override is configured")
	}
}

func TestAgentControlPlaneResolverHonorsIndependentExplicitDNSOnRouterOS(t *testing.T) {
	listener, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	t.Setenv("S5M_ROUTEROS", "1")
	t.Setenv("S5M_ROUTEROS_CONTROL_DNS", listener.LocalAddr().String())

	resolver := agentControlPlaneResolver()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := resolver.Dial(ctx, "udp", "192.0.2.53:53")
	if err != nil {
		t.Fatalf("RouterOS resolver did not use the explicit independent DNS endpoint: %v", err)
	}
	defer conn.Close()
	if got, want := conn.RemoteAddr().String(), listener.LocalAddr().String(); got != want {
		t.Fatalf("DNS destination = %q, want explicit endpoint %q", got, want)
	}
}

func TestAgentControlPlaneResolverUsesBoundSystemDNSOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux socket binding is only used by standard Linux Agent images")
	}
	t.Setenv("S5M_ROUTEROS", "0")
	t.Setenv("S5M_ROUTEROS_CONTROL_DNS", "")

	resolver := agentControlPlaneResolver()
	if resolver == net.DefaultResolver || !resolver.PreferGo || resolver.Dial == nil {
		t.Fatal("standard Linux Agent must use the Go system-config resolver with an explicitly bound DNS dial path")
	}

	oldSetter := setAgentControlPlaneSocketDevice
	oldOverride := agentControlPlaneInterfaceOverrideForTest
	var boundDevice string
	setAgentControlPlaneSocketDevice = func(_ int, device string) error {
		boundDevice = device
		return nil
	}
	agentControlPlaneInterfaceOverrideForTest = ""
	t.Cleanup(func() {
		setAgentControlPlaneSocketDevice = oldSetter
		agentControlPlaneInterfaceOverrideForTest = oldOverride
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := resolver.Dial(ctx, "udp", "109.176.19.70:53")
	if err != nil {
		t.Fatalf("dial through control-plane resolver: %v", err)
	}
	_ = conn.Close()
	if boundDevice != "eth0" {
		t.Fatalf("control-plane DNS socket bound to %q, want eth0", boundDevice)
	}
}

func TestAgentControlPlaneSocketControlSkipsRouterOSAndLoopback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux socket binding is only used by standard Linux Agent images")
	}
	oldSetter := setAgentControlPlaneSocketDevice
	oldOverride := agentControlPlaneInterfaceOverrideForTest
	calls := 0
	setAgentControlPlaneSocketDevice = func(_ int, _ string) error {
		calls++
		return nil
	}
	t.Cleanup(func() {
		setAgentControlPlaneSocketDevice = oldSetter
		agentControlPlaneInterfaceOverrideForTest = oldOverride
	})

	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	raw, err := listener.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("S5M_ROUTEROS", "1")
	agentControlPlaneInterfaceOverrideForTest = ""
	if err := agentControlPlaneSocketControl("tcp", "109.176.19.70:443", raw); err != nil {
		t.Fatalf("RouterOS socket control: %v", err)
	}
	if calls != 0 {
		t.Fatal("RouterOS must not inherit the Linux eth0 binding")
	}

	t.Setenv("S5M_ROUTEROS", "0")
	if err := agentControlPlaneSocketControl("tcp", "127.0.0.1:8080", raw); err != nil {
		t.Fatalf("loopback socket control: %v", err)
	}
	if calls != 0 {
		t.Fatal("loopback sockets must remain on loopback")
	}
}

func TestAgentHTTPClientDoesNotUseEnvironmentProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:3128")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:3128")
	client := newAgentHTTPClient(5 * time.Second)
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected HTTP transport type: %T", client.Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("control-plane HTTP must not inherit environment proxy settings")
	}
	if newAgentWebSocketDialer().Proxy != nil {
		t.Fatal("control-plane WebSocket must not use an environment proxy")
	}
}

func TestAgentBindRequestsAreSerialized(t *testing.T) {
	var active atomic.Int32
	var maximum atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := lockAgentBind()
			defer unlock()
			current := active.Add(1)
			for {
				previous := maximum.Load()
				if current <= previous || maximum.CompareAndSwap(previous, current) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			active.Add(-1)
		}()
	}
	wg.Wait()
	if got := maximum.Load(); got != 1 {
		t.Fatalf("maximum concurrent bind operations = %d, want 1", got)
	}
}

func TestAgentWebSocketRejectsStaleBindingGeneration(t *testing.T) {
	previous := agentBindingGeneration.Load()
	agentBindingGeneration.Store(previous + 1)
	t.Cleanup(func() { agentBindingGeneration.Store(previous) })

	if setAgentActiveWebSocket(nil, previous) {
		t.Fatal("websocket with stale binding generation must not become active")
	}
}

func TestStaleAgentSessionCleanupDoesNotClearNewSession(t *testing.T) {
	previousGeneration := agentBindingGeneration.Load()
	previousConnected := agentConnected.Load()
	oldConn := &websocket.Conn{}
	newConn := &websocket.Conn{}
	agentBindingGeneration.Store(previousGeneration + 1)
	agentConnected.Store(false)
	agentActiveWSMu.Lock()
	agentActiveWSConn = oldConn
	agentActiveWSMu.Unlock()
	t.Cleanup(func() {
		agentActiveWSMu.Lock()
		agentActiveWSConn = nil
		agentActiveWSMu.Unlock()
		agentBindingGeneration.Store(previousGeneration)
		agentConnected.Store(previousConnected)
	})

	generation := agentBindingGeneration.Load()
	if !setAgentActiveWebSocket(newConn, generation) {
		t.Fatal("new session should become active")
	}
	if !markAgentWebSocketConnected(newConn, generation) {
		t.Fatal("new session should become connected")
	}
	clearAgentActiveWebSocket(oldConn)
	if !agentConnected.Load() {
		t.Fatal("stale session cleanup must not clear the new session connected state")
	}
	agentActiveWSMu.Lock()
	active := agentActiveWSConn
	agentActiveWSMu.Unlock()
	if active != newConn {
		t.Fatal("stale session cleanup must not replace the active websocket")
	}
	clearAgentActiveWebSocket(newConn)
	if agentConnected.Load() {
		t.Fatal("cleanup of the current session must clear connected state")
	}
}

func TestAgentConnectedRequiresCurrentActiveWebSocket(t *testing.T) {
	previousGeneration := agentBindingGeneration.Load()
	previousConnected := agentConnected.Load()
	agentBindingGeneration.Store(previousGeneration + 1)
	agentConnected.Store(false)
	t.Cleanup(func() {
		agentActiveWSMu.Lock()
		agentActiveWSConn = nil
		agentActiveWSMu.Unlock()
		agentBindingGeneration.Store(previousGeneration)
		agentConnected.Store(previousConnected)
	})

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			defer conn.Close()
			_, _, _ = conn.ReadMessage()
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial test websocket: %v", err)
	}
	defer conn.Close()

	generation := agentBindingGeneration.Load()
	if !setAgentActiveWebSocket(conn, generation) {
		t.Fatal("expected current websocket to become active")
	}
	if !markAgentWebSocketConnected(conn, generation) {
		t.Fatal("expected active websocket to mark agent connected")
	}
	if !agentConnected.Load() {
		t.Fatal("agentConnected must be true for the active session")
	}
	if markAgentWebSocketConnected(conn, generation-1) {
		t.Fatal("stale binding generation must not mark agent connected")
	}
	if !agentConnected.Load() {
		t.Fatal("rejected stale activation must not clear the current session state")
	}
	agentBindingGeneration.Add(1)
	closeAgentActiveWebSocketForRebind()
	if markAgentWebSocketConnected(conn, generation) {
		t.Fatal("rebound credentials must reject activation of the old socket")
	}
	if agentConnected.Load() {
		t.Fatal("rebind must immediately clear the old session connected state")
	}
}

func TestCloseAgentWebSocketForRebind(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	serverRead := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			serverRead <- err
			return
		}
		defer conn.Close()
		_, _, err = conn.ReadMessage()
		serverRead <- err
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial test websocket: %v", err)
	}
	generation := agentBindingGeneration.Load()
	if !setAgentActiveWebSocket(conn, generation) {
		t.Fatal("expected current binding generation to register websocket")
	}
	closeAgentActiveWebSocketForRebind()
	clearAgentActiveWebSocket(conn)

	select {
	case readErr := <-serverRead:
		closeErr, ok := readErr.(*websocket.CloseError)
		if !ok || closeErr.Code != websocket.CloseNormalClosure {
			t.Fatalf("server read error = %v, want normal websocket close", readErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("active websocket was not closed after rebind")
	}
}

func TestAgentRegistrationClientDoesNotFollowRedirectWithSecretBody(t *testing.T) {
	var redirectTargetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirectTargetHits.Add(1)
	}))
	defer target.Close()

	const secret = "one-time-registration-secret"
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read registration body: %v", err)
			return
		}
		if !strings.Contains(string(body), secret) {
			t.Errorf("origin did not receive expected registration secret")
		}
		w.Header().Set("Location", target.URL+"/capture")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	resp, err := newAgentRegistrationHTTPClient().Post(origin.URL, "application/json", strings.NewReader(`{"secret":"`+secret+`"}`))
	if err != nil {
		t.Fatalf("registration POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("registration status = %d, want %d", resp.StatusCode, http.StatusTemporaryRedirect)
	}
	if got := redirectTargetHits.Load(); got != 0 {
		t.Fatalf("registration secret was forwarded to redirect target %d times", got)
	}
}

func TestControllerWebSocketResponseErrorPreservesDetails(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		message   string
		want      string
	}{
		{name: "config error", operation: "配置请求", message: "读取节点配置失败", want: "服务器配置请求失败: 读取节点配置失败"},
		{name: "command error", operation: "命令请求", message: "读取待执行命令失败", want: "服务器命令请求失败: 读取待执行命令失败"},
		{name: "empty message", operation: "配置请求", message: "  ", want: "服务器配置请求失败: 服务器未提供错误详情"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := controllerWebSocketResponseError(tt.operation, tt.message)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("controllerWebSocketResponseError() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestControllerConfigHashUsesExactPayloadBytes(t *testing.T) {
	payload := []byte("mixed-port: 7890\nsecret: test-secret\n\n")
	want := fmt.Sprintf("%x", sha256.Sum256(payload))
	if got := controllerConfigHash(payload); got != want {
		t.Fatalf("controllerConfigHash() = %q, want exact-byte hash %q", got, want)
	}
	trimmedHash := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.TrimSpace(string(payload)))))
	if controllerConfigHash(payload) == trimmedHash {
		t.Fatal("trailing whitespace must remain part of the exact payload hash")
	}
}

func TestAtomicWriteFileReplacesFileWithSyncedPrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "controller-config.yaml")
	if err := os.WriteFile(path, []byte("secret: old\n"), 0644); err != nil {
		t.Fatal(err)
	}
	want := []byte("secret: new\ntun:\n  enable: true\n")
	if err := atomicWriteFile(path, want, 0600); err != nil {
		t.Fatalf("atomicWriteFile() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("file = %q, want %q", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "controller-config.yaml" {
		t.Fatalf("unexpected temporary files after atomic write: %#v", entries)
	}
}

func TestControllerConfigNeedsApplyAfterInterruptedCommit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	payload := []byte("mixed-port: 7890\nsecret: local-secret\n")
	if err := os.WriteFile(mihomoConfigPath(), payload, 0600); err != nil {
		t.Fatal(err)
	}
	if !controllerConfigNeedsApply(payload) {
		t.Fatal("missing controller hash must require reload even when runtime YAML matches")
	}
	if err := writeControllerConfig(payload); err != nil {
		t.Fatal(err)
	}
	if controllerConfigNeedsApply(payload) {
		t.Fatal("matching committed controller payload must not require reload")
	}
	changed := []byte("mixed-port: 7891\nsecret: local-secret\n")
	if !controllerConfigNeedsApply(changed) {
		t.Fatal("different controller payload must require reload")
	}
}

func TestPersistControllerConfigAfterReloadOnlyCommitsAfterSuccess(t *testing.T) {
	payload := []byte("mixed-port: 7890\nsecret: test-secret\n")
	persisted := false
	reloadErr := errors.New("simulated Mihomo reload failure")
	err := persistControllerConfigAfterReload(payload, func() error {
		return reloadErr
	}, func([]byte) error {
		persisted = true
		return nil
	})
	if !errors.Is(err, reloadErr) {
		t.Fatalf("error = %v, want reload error", err)
	}
	if persisted {
		t.Fatal("controller config hash must not be committed when reload fails")
	}

	err = persistControllerConfigAfterReload(payload, func() error {
		return nil
	}, func(got []byte) error {
		persisted = true
		if string(got) != string(payload) {
			t.Fatalf("persisted payload = %q, want exact bytes %q", got, payload)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("persistControllerConfigAfterReload() error = %v", err)
	}
	if !persisted {
		t.Fatal("controller config hash was not committed after successful reload")
	}
}

func TestCentralHostname(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"https://foodflow.v2net.cc", "foodflow.v2net.cc"},
		{"https://foodflow.v2net.cc:8443/path", "foodflow.v2net.cc"},
		{"https://[2001:db8::1]:8443", "2001:db8::1"},
		{"not a url", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := centralHostname(tt.input); got != tt.want {
			t.Errorf("centralHostname(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestAddCentralRouteExclusionsWithIPLiteral(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	cfg := map[string]interface{}{
		"tun": map[string]interface{}{
			"enable":                true,
			"route-exclude-address": []interface{}{"192.0.2.7/32"},
		},
	}
	changed, err := addCentralRouteExclusions(cfg, "https://198.51.100.10")
	if err != nil {
		t.Fatalf("addCentralRouteExclusions() error = %v", err)
	}
	if !changed {
		t.Fatal("expected a new controller IP exclusion")
	}
	tun := cfg["tun"].(map[string]interface{})
	got := tun["route-exclude-address"].([]interface{})
	want := []string{"192.0.2.7/32", "198.51.100.10/32"}
	if len(got) != len(want) {
		t.Fatalf("route exclusions = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("route exclusions = %#v, want %#v", got, want)
		}
	}
	changed, err = addCentralRouteExclusions(cfg, "https://198.51.100.10")
	if err != nil {
		t.Fatalf("idempotent addCentralRouteExclusions() error = %v", err)
	}
	if changed {
		t.Fatal("repeated controller IP should not create duplicate exclusion")
	}
}

func TestSetCentralRouteExclusionsRemovesStaleManagedCIDRs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := writeManagedRouteCIDRs([]string{"198.51.100.10/32"}); err != nil {
		t.Fatalf("write managed route CIDRs: %v", err)
	}
	cfg := map[string]interface{}{
		"tun": map[string]interface{}{
			"enable": true,
			"route-exclude-address": []interface{}{
				"198.51.100.10/32",
				"192.0.2.7/32",
			},
		},
	}
	cidrs, changed, err := setCentralRouteExclusions(cfg, "https://203.0.113.20")
	if err != nil {
		t.Fatalf("setCentralRouteExclusions() error = %v", err)
	}
	if !changed {
		t.Fatal("expected stale managed CIDR to be replaced")
	}
	if len(cidrs) != 1 || cidrs[0] != "203.0.113.20/32" {
		t.Fatalf("managed CIDRs = %#v, want current controller IP", cidrs)
	}
	got := cfg["tun"].(map[string]interface{})["route-exclude-address"].([]interface{})
	want := []interface{}{"192.0.2.7/32", "203.0.113.20/32"}
	if len(got) != len(want) {
		t.Fatalf("route exclusions = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("route exclusions = %#v, want %#v", got, want)
		}
	}
}

func TestResolvedCentralRouteCIDRsRejectsInvalidURL(t *testing.T) {
	if _, err := resolvedCentralRouteCIDRs("not a url"); err == nil {
		t.Fatal("expected invalid controller URL to be rejected")
	}
}

func TestExpectedMihomoRules(t *testing.T) {
	config := []byte("rules:\n  - GEOIP,CN,DIRECT\n  - DOMAIN-SUFFIX,example.com,Proxy\n  - IP-CIDR,192.0.2.0/24,DIRECT,no-resolve\n  - MATCH,Proxy\n")
	got, err := expectedMihomoRules(config)
	if err != nil {
		t.Fatalf("expectedMihomoRules() error = %v", err)
	}
	want := []mihomoRuntimeRule{
		{Type: "GEOIP", Payload: "CN", Proxy: "DIRECT"},
		{Type: "DOMAIN-SUFFIX", Payload: "example.com", Proxy: "Proxy"},
		{Type: "IP-CIDR", Payload: "192.0.2.0/24", Proxy: "DIRECT"},
		{Type: "MATCH", Payload: "", Proxy: "Proxy"},
	}
	if len(got) != len(want) {
		t.Fatalf("rules = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rule[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
	if _, err := expectedMihomoRules([]byte("rules: []\n")); err == nil {
		t.Fatal("expected empty rules to be rejected")
	}
	if _, err := expectedMihomoRules([]byte("rules:\n  - invalid\n")); err == nil {
		t.Fatal("expected malformed rule to be rejected")
	}
}

func TestNormalizeMihomoRuleType(t *testing.T) {
	cases := map[string]string{
		"DOMAIN-SUFFIX":  "domainsuffix",
		"DomainSuffix":   "domainsuffix",
		"IP-CIDR":        "ipcidr",
		"IpCidr":         "ipcidr",
		"DOMAIN_KEYWORD": "domainkeyword",
		"DomainKeyword":  "domainkeyword",
		" MATCH ":        "match",
	}
	for input, want := range cases {
		if got := normalizeMihomoRuleType(input); got != want {
			t.Errorf("normalizeMihomoRuleType(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCompareMihomoRuntimeRulesAcceptsMihomoAPITypeNames(t *testing.T) {
	expected := []mihomoRuntimeRule{
		{Type: "DOMAIN-SUFFIX", Payload: "v2net.cc", Proxy: "DIRECT"},
		{Type: "IP-CIDR", Payload: "192.0.2.1/32", Proxy: "DIRECT"},
		{Type: "MATCH", Proxy: "Proxy"},
	}
	actual := []mihomoRuntimeRule{
		{Type: "DomainSuffix", Payload: "v2net.cc", Proxy: "DIRECT"},
		{Type: "IpCidr", Payload: "192.0.2.1/32", Proxy: "DIRECT"},
		{Type: "Match", Proxy: "Proxy"},
	}
	if err := compareMihomoRuntimeRules(expected, actual); err != nil {
		t.Fatalf("equivalent API rule names rejected: %v", err)
	}
}

func TestCompareMihomoRuntimeRules(t *testing.T) {
	baseRules := []mihomoRuntimeRule{
		{Type: "GEOIP", Payload: "CN", Proxy: "DIRECT"},
		{Type: "GEOIP", Payload: "US", Proxy: "Proxy"},
	}

	tests := []struct {
		name            string
		expected        []mihomoRuntimeRule
		actual          []mihomoRuntimeRule
		wantErrContains string
	}{
		{
			name:     "accepts case-insensitive GEOIP country codes and API rule types",
			expected: baseRules,
			actual: []mihomoRuntimeRule{
				{Type: "GeoIP", Payload: "cn", Proxy: "DIRECT"},
				{Type: "geoip", Payload: "us", Proxy: "Proxy"},
			},
		},
		{
			name: "rejects a different GEOIP country code",
			expected: []mihomoRuntimeRule{
				{Type: "GEOIP", Payload: "CN", Proxy: "DIRECT"},
			},
			actual: []mihomoRuntimeRule{
				{Type: "GeoIP", Payload: "US", Proxy: "DIRECT"},
			},
			wantErrContains: "不匹配",
		},
		{
			name: "keeps non-GEOIP payloads case-sensitive",
			expected: []mihomoRuntimeRule{
				{Type: "DOMAIN", Payload: "Example.COM", Proxy: "DIRECT"},
			},
			actual: []mihomoRuntimeRule{
				{Type: "Domain", Payload: "example.com", Proxy: "DIRECT"},
			},
			wantErrContains: "不匹配",
		},
		{
			name: "keeps proxy policy names case-sensitive",
			expected: []mihomoRuntimeRule{
				{Type: "GEOIP", Payload: "CN", Proxy: "Proxy"},
			},
			actual: []mihomoRuntimeRule{
				{Type: "GeoIP", Payload: "cn", Proxy: "proxy"},
			},
			wantErrContains: "不匹配",
		},
		{
			name:            "rejects rules in a different order",
			expected:        baseRules,
			actual:          []mihomoRuntimeRule{baseRules[1], baseRules[0]},
			wantErrContains: "不匹配",
		},
		{
			name:            "rejects a different rule count",
			expected:        baseRules,
			actual:          baseRules[:1],
			wantErrContains: "数量不匹配",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := compareMihomoRuntimeRules(tt.expected, tt.actual)
			if tt.wantErrContains == "" {
				if err != nil {
					t.Fatalf("compareMihomoRuntimeRules() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("compareMihomoRuntimeRules() error = nil, want error containing %q", tt.wantErrContains)
			}
			if !strings.Contains(err.Error(), tt.wantErrContains) {
				t.Fatalf("compareMihomoRuntimeRules() error = %q, want it to contain %q", err, tt.wantErrContains)
			}
		})
	}
}

func TestCompareMihomoRuntimeRulesKeepsOtherPayloadsCaseSensitive(t *testing.T) {
	expected := []mihomoRuntimeRule{
		{Type: "DOMAIN", Payload: "Example.COM", Proxy: "DIRECT"},
	}
	actual := []mihomoRuntimeRule{
		{Type: "Domain", Payload: "example.com", Proxy: "DIRECT"},
	}
	if err := compareMihomoRuntimeRules(expected, actual); err == nil {
		t.Fatal("non-GEOIP payload case differences must remain detectable")
	}
}

func TestCompareMihomoRuntimeRulesRejectsDifferentGeoIPCountryCodes(t *testing.T) {
	expected := []mihomoRuntimeRule{{Type: "GEOIP", Payload: "CN", Proxy: "DIRECT"}}
	actual := []mihomoRuntimeRule{{Type: "GeoIP", Payload: "US", Proxy: "DIRECT"}}
	if err := compareMihomoRuntimeRules(expected, actual); err == nil {
		t.Fatal("different GEOIP country codes must not be treated as equivalent")
	}
}

func TestCompareMihomoRuntimeRulesKeepsProxyNamesCaseSensitive(t *testing.T) {
	expected := []mihomoRuntimeRule{{Type: "GEOIP", Payload: "CN", Proxy: "Proxy"}}
	actual := []mihomoRuntimeRule{{Type: "GeoIP", Payload: "cn", Proxy: "proxy"}}
	if err := compareMihomoRuntimeRules(expected, actual); err == nil {
		t.Fatal("proxy policy names must remain case-sensitive")
	}
}

func TestCompareMihomoRuntimeRulesStillRequiresSameOrderAndCount(t *testing.T) {
	expected := []mihomoRuntimeRule{
		{Type: "GEOIP", Payload: "CN", Proxy: "DIRECT"},
		{Type: "GEOIP", Payload: "US", Proxy: "DIRECT"},
	}
	reversed := []mihomoRuntimeRule{expected[1], expected[0]}
	if err := compareMihomoRuntimeRules(expected, reversed); err == nil {
		t.Fatal("rule order differences must remain detectable")
	}
	if err := compareMihomoRuntimeRules(expected, expected[:1]); err == nil {
		t.Fatal("rule count differences must remain detectable")
	}
}

func TestPersistControllerConfigAfterReload(t *testing.T) {
	config := []byte("candidate-config")
	t.Run("reload failure does not persist hash", func(t *testing.T) {
		persistCalled := false
		wantErr := errors.New("runtime rules mismatch")
		err := persistControllerConfigAfterReload(config, func() error { return wantErr }, func([]byte) error {
			persistCalled = true
			return nil
		})
		if !errors.Is(err, wantErr) {
			t.Fatalf("error = %v, want %v", err, wantErr)
		}
		if persistCalled {
			t.Fatal("controller config hash persisted after failed runtime verification")
		}
	})
	t.Run("successful reload persists exact config", func(t *testing.T) {
		var persisted []byte
		err := persistControllerConfigAfterReload(config, func() error { return nil }, func(got []byte) error {
			persisted = append([]byte(nil), got...)
			return nil
		})
		if err != nil {
			t.Fatalf("persist: %v", err)
		}
		if string(persisted) != string(config) {
			t.Fatalf("persisted = %q, want %q", persisted, config)
		}
	})
}

func TestVerifyMihomoRuntimeRules(t *testing.T) {
	config := []byte("rules:\n  - GEOIP,CN,DIRECT\n  - MATCH,Proxy\n")
	tests := []struct {
		name     string
		status   int
		body     string
		wantErr  bool
		wantAuth bool
	}{
		{name: "exact active rules", status: http.StatusOK, body: `{"rules":[{"type":"GEOIP","payload":"CN","proxy":"DIRECT"},{"type":"MATCH","payload":"","proxy":"Proxy"}]}`},
		{name: "disabled managed rule", status: http.StatusOK, body: `{"rules":[{"type":"GEOIP","payload":"CN","proxy":"DIRECT","extra":{"disabled":true}},{"type":"MATCH","payload":"","proxy":"Proxy"}]}`, wantErr: true},
		{name: "wrong order", status: http.StatusOK, body: `{"rules":[{"type":"MATCH","payload":"","proxy":"Proxy"},{"type":"GEOIP","payload":"CN","proxy":"DIRECT"}]}`, wantErr: true},
		{name: "wrong target", status: http.StatusOK, body: `{"rules":[{"type":"GEOIP","payload":"CN","proxy":"DIRECT"},{"type":"MATCH","payload":"","proxy":"DIRECT"}]}`, wantErr: true},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"message":"Unauthorized"}`, wantErr: true, wantAuth: true},
		{name: "malformed response", status: http.StatusOK, body: `not-json`, wantErr: true},
		{name: "missing rules", status: http.StatusOK, body: `{}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/rules" || r.Method != http.MethodGet {
					t.Errorf("request = %s %s, want GET /rules", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			err := verifyMihomoRuntimeRules(server.Client(), server.URL, "test-secret", config)
			if (err != nil) != tt.wantErr {
				t.Fatalf("verifyMihomoRuntimeRules() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestVerifyMihomoRuntimeRuleProviders(t *testing.T) {
	config := []byte("rule-providers:\n  google:\n    type: inline\n    behavior: domain\n    payload:\n      - google.com\n  private:\n    type: file\n    behavior: classical\n    path: ./private.yaml\nrules:\n  - RULE-SET,google,Proxy\n  - RULE-SET,private,Proxy\n")
	validProviders := `{"providers":{"google":{"name":"google","type":"Rule","ruleCount":1},"private":{"name":"private","type":"Rule","ruleCount":4}}}`
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{name: "all configured providers initialized", status: http.StatusOK, body: validProviders},
		{name: "missing configured provider", status: http.StatusOK, body: `{"providers":{"google":{"name":"google","type":"Rule","ruleCount":1}}}`, wantErr: true},
		{name: "null provider metadata", status: http.StatusOK, body: `{"providers":{"google":null,"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "array provider metadata", status: http.StatusOK, body: `{"providers":{"google":[],"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "string provider metadata", status: http.StatusOK, body: `{"providers":{"google":"loaded","private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "missing rule count", status: http.StatusOK, body: `{"providers":{"google":{"name":"google","type":"Rule"},"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "negative rule count", status: http.StatusOK, body: `{"providers":{"google":{"name":"google","type":"Rule","ruleCount":-1},"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "provider name mismatch", status: http.StatusOK, body: `{"providers":{"google":{"name":"other","type":"Rule","ruleCount":1},"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "wrong provider type", status: http.StatusOK, body: `{"providers":{"google":{"name":"google","type":"Proxy","ruleCount":1},"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "referenced provider has no loaded rules", status: http.StatusOK, body: `{"providers":{"google":{"name":"google","type":"Rule","ruleCount":0},"private":{"name":"private","type":"Rule","ruleCount":4}}}`, wantErr: true},
		{name: "missing providers map", status: http.StatusOK, body: `{}`, wantErr: true},
		{name: "malformed response", status: http.StatusOK, body: `not-json`, wantErr: true},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"message":"Unauthorized"}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/providers/rules" || r.Method != http.MethodGet {
					t.Errorf("request = %s %s, want GET /providers/rules", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			err := verifyMihomoRuntimeRuleProviders(server.Client(), server.URL, "test-secret", config)
			if (err != nil) != tt.wantErr {
				t.Fatalf("verifyMihomoRuntimeRuleProviders() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestVerifyMihomoRuntimeRuleProvidersAllowsUnusedEmptyProvider(t *testing.T) {
	config := []byte("rule-providers:\n  unused:\n    type: inline\n    behavior: domain\n    payload: []\nrules:\n  - MATCH,DIRECT\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"providers":{"unused":{"name":"unused","type":"Rule","ruleCount":0}}}`)
	}))
	defer server.Close()
	if err := verifyMihomoRuntimeRuleProviders(server.Client(), server.URL, "test-secret", config); err != nil {
		t.Fatalf("unused empty provider returned error: %v", err)
	}
}

func TestVerifyMihomoRuntimeRuleProvidersSkipsEmptyConfig(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer server.Close()
	if err := verifyMihomoRuntimeRuleProviders(server.Client(), server.URL, "test-secret", []byte("rules:\n  - MATCH,DIRECT\n")); err != nil {
		t.Fatalf("provider-free config returned error: %v", err)
	}
	if called {
		t.Fatal("provider-free config must not request /providers/rules")
	}
}

func TestMihomoSecretCandidates(t *testing.T) {
	dir := t.TempDir()
	configPath := dir + "/config.yaml"
	previousPath := configPath + ".previous"

	if err := os.WriteFile(previousPath, []byte("secret: old-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("secret: \"new-secret\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := mihomoSecretCandidates(configPath)
	if err != nil {
		t.Fatalf("mihomoSecretCandidates() error = %v", err)
	}
	if len(got) != 2 || got[0] != "old-secret" || got[1] != "new-secret" {
		t.Fatalf("secret candidates = %#v, want previous then current", got)
	}

	if err := os.WriteFile(previousPath, []byte("secret: same-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("secret: same-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = mihomoSecretCandidates(configPath)
	if err != nil {
		t.Fatalf("deduplicated candidates returned error: %v", err)
	}
	if len(got) != 1 || got[0] != "same-secret" {
		t.Fatalf("duplicate secret candidates = %#v, want one unique secret", got)
	}

	if err := os.WriteFile(configPath, []byte("secret: \"\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(previousPath); err != nil {
		t.Fatal(err)
	}
	if _, err := mihomoSecretCandidates(configPath); err == nil {
		t.Fatal("expected error when no valid secret exists")
	}
}

func TestHostnameHandler(t *testing.T) {
	t.Setenv("S5M_HOSTNAME", "edge-node-01")
	req := httptest.NewRequest(http.MethodGet, "/api/hostname", nil)
	rec := httptest.NewRecorder()
	hostnameHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/hostname status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode hostname response: %v", err)
	}
	if payload["hostname"] != "edge-node-01" {
		t.Fatalf("hostname = %q, want configured host hostname", payload["hostname"])
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}

	post := httptest.NewRequest(http.MethodPost, "/api/hostname", nil)
	postRec := httptest.NewRecorder()
	hostnameHandler(postRec, post)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/hostname status = %d, want %d", postRec.Code, http.StatusMethodNotAllowed)
	}
	if got := postRec.Header().Get("Allow"); got != http.MethodGet {
		t.Fatalf("Allow = %q, want GET", got)
	}
}

func TestValidateCentralURL(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		want      string
		ok        bool
		allowHTTP bool
	}{
		{name: "https", in: " https://controller.example.com/ ", want: "https://controller.example.com", ok: true},
		{name: "http rejected by default", in: "http://192.0.2.10:8080", ok: false},
		{name: "http explicit trusted-network opt-in", in: "http://192.0.2.10:8080", want: "http://192.0.2.10:8080", ok: true, allowHTTP: true},
		{name: "missing scheme", in: "controller.example.com", ok: false},
		{name: "unsupported scheme", in: "ftp://controller.example.com", ok: false},
		{name: "missing host", in: "https://", ok: false},
		{name: "userinfo", in: "https://user:pass@controller.example.com", ok: false},
		{name: "query", in: "https://controller.example.com?token=x", ok: false},
		{name: "fragment", in: "https://controller.example.com#fragment", ok: false},
		{name: "newline", in: "https://controller.example.com\r\nX-Injected: yes", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("S5M_ALLOW_INSECURE_HTTP", "")
			if tt.allowHTTP {
				t.Setenv("S5M_ALLOW_INSECURE_HTTP", "1")
			}
			got, err := validateCentralURL(tt.in)
			if tt.ok {
				if err != nil {
					t.Fatalf("expected valid URL, got error: %v", err)
				}
				if got != tt.want {
					t.Fatalf("URL = %q, want %q", got, tt.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected invalid URL %q to be rejected; got %q", tt.in, got)
			}
		})
	}
}

func TestNormalizeCentralURLInputDefaultsBareHostToHTTPS(t *testing.T) {
	t.Setenv("S5M_ALLOW_INSECURE_HTTP", "")
	tests := []struct {
		name string
		in   string
		want string
		ok   bool
	}{
		{name: "bare domain", in: "controller.example.com", want: "https://controller.example.com", ok: true},
		{name: "bare IPv4 with port", in: "192.0.2.10:8443", want: "https://192.0.2.10:8443", ok: true},
		{name: "explicit HTTPS", in: "https://controller.example.com/", want: "https://controller.example.com", ok: true},
		{name: "HTTP rejected without opt-in", in: "http://controller.example.com", ok: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeCentralURLInput(tc.in)
			if tc.ok {
				if err != nil || got != tc.want {
					t.Fatalf("normalizeCentralURLInput(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
				}
				return
			}
			if err == nil {
				t.Fatalf("normalizeCentralURLInput(%q) should reject HTTP without opt-in", tc.in)
			}
		})
	}
}

func TestValidateKernelUpdateCommand(t *testing.T) {
	tests := []struct {
		name    string
		version string
		sha256  string
		wantErr bool
	}{
		{name: "valid", version: "v1.19.35", sha256: strings.Repeat("a", 64)},
		{name: "missing v prefix", version: "1.19.35", sha256: strings.Repeat("a", 64), wantErr: true},
		{name: "version injection", version: "v1.19.35/../../latest", sha256: strings.Repeat("a", 64), wantErr: true},
		{name: "prerelease unsupported", version: "v1.19.35-rc.1", sha256: strings.Repeat("a", 64), wantErr: true},
		{name: "short checksum", version: "v1.19.35", sha256: "abcd", wantErr: true},
		{name: "non hex checksum", version: "v1.19.35", sha256: strings.Repeat("z", 64), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateKernelUpdateCommand(agentCommand{Version: tt.version, SHA256: tt.sha256})
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateKernelUpdateCommand() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateMihomoConfigYAML(t *testing.T) {
	valid := []byte("mixed-port: 7890\nsecret: test-secret\ntun:\n  enable: false\ndns:\n  enable: true\n  nameserver:\n    - 1.1.1.1\n")
	tests := []struct {
		name    string
		data    []byte
		wantErr bool
	}{
		{name: "valid full config", data: valid},
		{name: "empty", data: []byte(""), wantErr: true},
		{name: "malformed yaml", data: []byte("tun: ["), wantErr: true},
		{name: "empty document", data: []byte("---\n"), wantErr: true},
		{name: "missing secret", data: []byte("tun: {}\ndns: {}\n"), wantErr: true},
		{name: "blank secret", data: []byte("secret: '  '\ntun: {}\ndns: {}\n"), wantErr: true},
		{name: "missing tun", data: []byte("secret: test\ndns: {}\n"), wantErr: true},
		{name: "tun wrong type", data: []byte("secret: test\ntun: false\ndns: {}\n"), wantErr: true},
		{name: "missing dns", data: []byte("secret: test\ntun: {}\n"), wantErr: true},
		{name: "dns wrong type", data: []byte("secret: test\ntun: {}\ndns: true\n"), wantErr: true},
		{name: "YAML merge key", data: []byte("defaults: &defaults\n  secret: hidden\n  tun: {}\n  dns: {}\n<<: *defaults\n"), wantErr: true},
		{name: "over size limit", data: append(valid, []byte(strings.Repeat(" ", 2*1024*1024))...), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := validateMihomoConfigYAML(tt.data)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateMihomoConfigYAML() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewMihomoRestartRequest(t *testing.T) {
	req, err := newMihomoRestartRequest("test-secret")
	if err != nil {
		t.Fatalf("newMihomoRestartRequest() error = %v", err)
	}
	if req.Method != http.MethodPost {
		t.Fatalf("restart method = %q, want %q", req.Method, http.MethodPost)
	}
	if req.URL.String() != "http://127.0.0.1:8088/restart" {
		t.Fatalf("restart URL = %q", req.URL.String())
	}
	if got := req.Header.Get("Authorization"); got != "Bearer test-secret" {
		t.Fatalf("Authorization = %q, want bearer secret", got)
	}
}

func TestMihomoVersionMatches(t *testing.T) {
	tests := []struct {
		name, actual, expected string
		want                   bool
	}{
		{name: "exact", actual: "1.19.35", expected: "1.19.35", want: true},
		{name: "prefix v", actual: "v1.19.35", expected: "1.19.35", want: true},
		{name: "both prefix v", actual: "v1.19.35", expected: "v1.19.35", want: true},
		{name: "different version", actual: "1.19.30", expected: "1.19.35"},
		{name: "empty actual", actual: "", expected: "1.19.35"},
		{name: "empty expected", actual: "1.19.35", expected: ""},
		{name: "suffix mismatch", actual: "1.19.35-dev", expected: "1.19.35"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mihomoVersionMatches(tt.actual, tt.expected); got != tt.want {
				t.Fatalf("mihomoVersionMatches(%q, %q) = %v, want %v", tt.actual, tt.expected, got, tt.want)
			}
		})
	}
}

func TestInstallMihomoKernelFiles(t *testing.T) {
	t.Run("atomically installs candidate without creating a previous binary", func(t *testing.T) {
		dir := t.TempDir()
		binaryPath := filepath.Join(dir, "mihomo")
		newPath := filepath.Join(dir, "mihomo.new")
		if err := os.WriteFile(binaryPath, []byte("old-good-binary"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(newPath, []byte("new-binary"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := installMihomoKernelFiles(newPath, binaryPath); err != nil {
			t.Fatalf("installMihomoKernelFiles() error = %v", err)
		}
		got, err := os.ReadFile(binaryPath)
		if err != nil || string(got) != "new-binary" {
			t.Fatalf("installed binary = %q, error = %v", got, err)
		}
		if _, err := os.Stat(binaryPath + ".previous"); !os.IsNotExist(err) {
			t.Fatalf("update must not create a previous-binary recovery copy: %v", err)
		}
		if _, err := os.Stat(newPath); !os.IsNotExist(err) {
			t.Fatalf("candidate source should be renamed into place, stat error = %v", err)
		}
	})

	t.Run("missing candidate leaves current binary untouched", func(t *testing.T) {
		dir := t.TempDir()
		binaryPath := filepath.Join(dir, "mihomo")
		if err := os.WriteFile(binaryPath, []byte("current-good-binary"), 0755); err != nil {
			t.Fatal(err)
		}
		err := installMihomoKernelFiles(filepath.Join(dir, "missing.new"), binaryPath)
		if err == nil {
			t.Fatal("expected missing candidate error")
		}
		got, readErr := os.ReadFile(binaryPath)
		if readErr != nil || string(got) != "current-good-binary" {
			t.Fatalf("current binary was not preserved: content=%q error=%v", got, readErr)
		}
	})
}

func TestVerifyKernelUpgrade(t *testing.T) {
	restartFailure := errors.New("restart connection closed")
	healthFailure := errors.New("version health check timed out")
	tests := []struct {
		name       string
		restartErr error
		healthErr  error
		wantErr    bool
	}{
		{name: "restart transport error but candidate becomes healthy", restartErr: restartFailure},
		{name: "health failure is terminal", healthErr: healthFailure, wantErr: true},
		{name: "restart and health both fail", restartErr: restartFailure, healthErr: healthFailure, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restarts, healthChecks := 0, 0
			err := verifyKernelUpgrade(
				func() error { restarts++; return tt.restartErr },
				func() error { healthChecks++; return tt.healthErr },
			)
			if (err != nil) != tt.wantErr {
				t.Fatalf("verifyKernelUpgrade() error = %v, wantErr %v", err, tt.wantErr)
			}
			if restarts != 1 || healthChecks != 1 {
				t.Fatalf("restarts=%d healthChecks=%d, want 1 each", restarts, healthChecks)
			}
			if tt.wantErr && !strings.Contains(err.Error(), "保留候选内核并停止更新") {
				t.Fatalf("failure must be explicit fail-stop diagnostic, got %v", err)
			}
		})
	}
}

func TestCalculateMihomoSpeeds(t *testing.T) {
	mihomoSpeedMu.Lock()
	mihomoSpeedLastTime = time.Time{}
	mihomoSpeedLastUpload = 0
	mihomoSpeedLastDownload = 0
	mihomoSpeedMu.Unlock()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	up, down := calculateMihomoSpeeds(100, 200, start)
	if up != 0 || down != 0 {
		t.Fatalf("first sample should have zero speed, got up=%d down=%d", up, down)
	}
	up, down = calculateMihomoSpeeds(500, 800, start.Add(2*time.Second))
	if up != 200 || down != 300 {
		t.Fatalf("speed = up:%d down:%d, want up:200 down:300", up, down)
	}
	up, down = calculateMihomoSpeeds(10, 20, start.Add(4*time.Second))
	if up != 0 || down != 0 {
		t.Fatalf("counter reset should not report negative speed, got up=%d down=%d", up, down)
	}
}

func TestTrafficCounter(t *testing.T) {
	if got, ok := trafficCounter(float64(123)); !ok || got != 123 {
		t.Fatalf("trafficCounter(float64(123)) = %d, %v", got, ok)
	}
	if _, ok := trafficCounter("123"); ok {
		t.Fatal("trafficCounter should reject string counters")
	}
}
func TestPreserveMihomoSecret(t *testing.T) {
	incoming := map[string]interface{}{"secret": "controller-supplied", "mode": "rule"}
	current := map[string]interface{}{"secret": "local-secret"}
	if err := preserveMihomoSecret(current, incoming); err != nil {
		t.Fatalf("preserveMihomoSecret() error = %v", err)
	}
	if incoming["secret"] != "local-secret" {
		t.Fatalf("incoming secret = %#v, want local secret", incoming["secret"])
	}

	for name, config := range map[string]map[string]interface{}{
		"missing":    {},
		"blank":      {"secret": "  "},
		"wrong type": {"secret": true},
	} {
		t.Run(name, func(t *testing.T) {
			if err := preserveMihomoSecret(config, map[string]interface{}{}); err == nil {
				t.Fatal("missing or invalid local secret should be rejected")
			}
		})
	}
}

func TestNormalizeMachineID(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{name: "valid id", data: []byte("0123456789abcdef0123456789abcdef\n"), want: "0123456789a"},
		{name: "valid legacy id", data: []byte("abc123def456"), want: "abc123def45"},
		{name: "empty", data: []byte(""), want: ""},
		{name: "too short", data: []byte("abc123"), want: ""},
		{name: "invalid characters", data: []byte("0123456789gabcdef0123456789abcde"), want: ""},
		{name: "all zero", data: []byte("00000000000000000000000000000000"), want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMachineID(tt.data)
			if len(got) > 11 {
				got = got[:11]
			}
			if got != tt.want {
				t.Fatalf("normalizeMachineID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadSystemMachineID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "machine-id")
	if _, err := readSystemMachineID(path); err == nil {
		t.Fatal("missing file should fail")
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSystemMachineID(path); err == nil {
		t.Fatal("empty file should fail")
	}
	if err := os.WriteFile(path, []byte("fedcba98765\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSystemMachineID(path); err == nil {
		t.Fatal("short system machine ID should fail")
	}
	if err := os.WriteFile(path, []byte("fedcba9876543210fedcba9876543210\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := readSystemMachineID(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != "fedcba9876543210" {
		t.Fatalf("readSystemMachineID() = %q", got)
	}
}

func TestLoadOrCreateMachineIDFallbackIsStableAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	systemPath := filepath.Join(dir, "missing-machine-id")
	storagePath := filepath.Join(dir, "persistent-data", "machine-id")
	first, err := loadOrCreateMachineID(systemPath, storagePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 16 {
		t.Fatalf("machine ID length = %d, want 16", len(first))
	}
	info, err := os.Stat(storagePath)
	if err != nil {
		t.Fatalf("fallback was not persisted: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("fallback permissions = %o, want 600", info.Mode().Perm())
	}
	// A second invocation simulates restart while /data stays mounted.
	second, err := loadOrCreateMachineID(systemPath, storagePath)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("machine ID changed after restart: %q != %q", first, second)
	}
}

func TestLoadOrCreateMachineIDReplacesEmptyPersistedFallback(t *testing.T) {
	dir := t.TempDir()
	systemPath := filepath.Join(dir, "missing-machine-id")
	storagePath := filepath.Join(dir, "data", "machine-id")
	if err := os.MkdirAll(filepath.Dir(storagePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storagePath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	id, err := loadOrCreateMachineID(systemPath, storagePath)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(storagePath)
	if err != nil {
		t.Fatal(err)
	}
	if validStoredFallbackMachineID(data) == "" {
		t.Fatal("empty persisted fallback was not replaced by a valid ID")
	}
	if id != string(data[:16]) {
		t.Fatalf("returned machine ID %q does not match persisted ID", id)
	}
}

func TestLoadOrCreateMachineIDRejectsUnwritableStorage(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := loadOrCreateMachineID(filepath.Join(dir, "missing"), filepath.Join(blocker, "machine-id"))
	if err == nil {
		t.Fatal("expected a clear storage error")
	}
}

func TestMachineIDHandler(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/api/machine-id", nil)
	rec := httptest.NewRecorder()
	machineIDHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result["machine_id"]) != 16 {
		t.Fatalf("unexpected response: %#v", result)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/machine-id", nil)
	rec = httptest.NewRecorder()
	machineIDHandler(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
}

func TestGetMachineIDPreservesExistingBoundIdentity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	cfg := Config{CentralURL: "https://controller.example", Token: "existing-agent-token", MachineCode: "82841ad5d5f"}
	data, err := json.Marshal(cfg)
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), data, 0600); err != nil { t.Fatal(err) }
	got, err := getMachineID()
	if err != nil { t.Fatal(err) }
	if got != cfg.MachineCode {
		t.Fatalf("getMachineID() = %q, want preserved legacy identity %q", got, cfg.MachineCode)
	}
}

func TestMihomoBinaryPathForRouterOS(t *testing.T) {
	t.Setenv("S5M_ROUTEROS", "1")
	t.Setenv("MIHOMO_HOME", "/routeros-persist")
	if got, want := mihomoBinaryPath(), "/routeros-persist/bin/mihomo"; got != want {
		t.Fatalf("RouterOS mihomoBinaryPath() = %q, want %q", got, want)
	}
	t.Setenv("S5M_ROUTEROS", "0")
	if got, want := mihomoBinaryPath(), "/usr/local/bin/mihomo"; got != want {
		t.Fatalf("default mihomoBinaryPath() = %q, want %q", got, want)
	}
}

func TestReportHeartbeatWebSocketSuccess(t *testing.T) {
	// WebSocket must be selected by default, without an opt-in environment variable.
	var httpFallbackCalled bool
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/ws":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("WebSocket Authorization header = %q", r.Header.Get("Authorization"))
			}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				t.Errorf("upgrade websocket: %v", err)
				return
			}
			defer conn.Close()
			if err := conn.WriteJSON(map[string]any{"type": "welcome"}); err != nil {
				t.Errorf("write welcome: %v", err)
				return
			}
			var msg struct {
				Type   string         `json:"type"`
				ID     string         `json:"id"`
				Status map[string]any `json:"status"`
			}
			if err := conn.ReadJSON(&msg); err != nil {
				t.Errorf("read heartbeat: %v", err)
				return
			}
			if msg.Type != "heartbeat" || msg.ID == "" || msg.Status["mihomo_version"] != "test-version" {
				t.Errorf("unexpected heartbeat payload: %#v", msg)
				return
			}
			if err := conn.WriteJSON(map[string]any{"type": "heartbeat.ack", "id": msg.ID, "ok": true}); err != nil {
				t.Errorf("write ack: %v", err)
			}
		case "/api/v1/agent/heartbeat":
			httpFallbackCalled = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := reportHeartbeat(Config{CentralURL: server.URL, Token: "test-token"}, map[string]any{
		"mihomo_version": "test-version",
	})
	if err != nil {
		t.Fatalf("reportHeartbeat() error = %v", err)
	}
	if httpFallbackCalled {
		t.Fatal("HTTP fallback was called even though WebSocket heartbeat succeeded")
	}
}

func TestReportHeartbeatDoesNotFallBackToHTTPWhenWebSocketFails(t *testing.T) {
	t.Setenv("S5M_AGENT_WEBSOCKET", "1")
	var httpCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/heartbeat" {
			http.NotFound(w, r)
			return
		}
		httpCalled = true
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("HTTP Authorization header = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := reportHeartbeat(Config{CentralURL: server.URL, Token: "test-token"}, map[string]any{"mihomo_version": "test-version"})
	if err == nil {
		t.Fatal("reportHeartbeat() should return the WebSocket failure")
	}
	if httpCalled {
		t.Fatal("runtime heartbeat must not fall back to HTTP")
	}
}

func TestReportHeartbeatDoesNotFallBackWhenWebSocketIsUnauthorized(t *testing.T) {
	t.Setenv("S5M_AGENT_WEBSOCKET", "1")
	var httpCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/ws":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("WebSocket Authorization header = %q", r.Header.Get("Authorization"))
			}
			http.Error(w, "websocket endpoint not enabled", http.StatusUnauthorized)
		case "/api/v1/agent/heartbeat":
			httpCalled = true
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("HTTP Authorization header = %q", r.Header.Get("Authorization"))
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := reportHeartbeat(Config{CentralURL: server.URL, Token: "test-token"}, map[string]any{"mihomo_version": "test-version"})
	if err == nil {
		t.Fatal("reportHeartbeat() should return the WebSocket authorization failure")
	}
	if httpCalled {
		t.Fatal("runtime heartbeat must not fall back to HTTP")
	}
}

func TestReportHeartbeatDoesNotFallBackWhenWebSocketAckIDDoesNotMatch(t *testing.T) {
	t.Setenv("S5M_AGENT_WEBSOCKET", "1")
	var httpCalled bool
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				t.Errorf("upgrade websocket: %v", err)
				return
			}
			defer conn.Close()
			if err := conn.WriteJSON(map[string]any{"type": "welcome"}); err != nil {
				t.Errorf("write welcome: %v", err)
				return
			}
			var msg map[string]any
			if err := conn.ReadJSON(&msg); err != nil {
				t.Errorf("read heartbeat: %v", err)
				return
			}
			if err := conn.WriteJSON(map[string]any{"type": "heartbeat.ack", "id": "wrong-id", "ok": true}); err != nil {
				t.Errorf("write ack: %v", err)
			}
		case "/api/v1/agent/heartbeat":
			httpCalled = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	err := reportHeartbeat(Config{CentralURL: server.URL, Token: "test-token"}, map[string]any{"mihomo_version": "test-version"})
	if err == nil {
		t.Fatal("reportHeartbeat() should reject mismatched WebSocket ACK ID")
	}
	if httpCalled {
		t.Fatal("runtime heartbeat must not fall back to HTTP")
	}
}

func TestReportHeartbeatDoesNotFallBackWhenWebSocketAckIsInvalid(t *testing.T) {
	for _, ack := range []struct {
		name string
		msg  map[string]any
	}{
		{name: "wrong message type", msg: map[string]any{"type": "welcome", "id": "ignored", "ok": true}},
		{name: "negative acknowledgement", msg: map[string]any{"type": "heartbeat.ack", "id": "matching-id", "ok": false}},
	} {
		t.Run(ack.name, func(t *testing.T) {
			t.Setenv("S5M_AGENT_WEBSOCKET", "1")
			httpCalled := false
			upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/agent/ws":
					conn, err := upgrader.Upgrade(w, r, nil)
					if err != nil {
						t.Errorf("upgrade websocket: %v", err)
						return
					}
					defer conn.Close()
					if err := conn.WriteJSON(map[string]any{"type": "welcome"}); err != nil {
						t.Errorf("write welcome: %v", err)
						return
					}
					var heartbeat map[string]any
					if err := conn.ReadJSON(&heartbeat); err != nil {
						t.Errorf("read heartbeat: %v", err)
						return
					}
					response := map[string]any{}
					for k, v := range ack.msg {
						response[k] = v
					}
					if ack.name == "negative acknowledgement" {
						response["id"] = heartbeat["id"]
					}
					if err := conn.WriteJSON(response); err != nil {
						t.Errorf("write ack: %v", err)
					}
				case "/api/v1/agent/heartbeat":
					httpCalled = true
					w.WriteHeader(http.StatusNoContent)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			err := reportHeartbeat(Config{CentralURL: server.URL, Token: "test-token"}, map[string]any{"mihomo_version": "test-version"})
			if err == nil {
				t.Fatal("reportHeartbeat() should reject invalid WebSocket ACK")
			}
			if httpCalled {
				t.Fatal("runtime heartbeat must not fall back to HTTP")
			}
		})
	}
}

func TestReportHeartbeatWebSocketPreservesCentralBasePath(t *testing.T) {
	t.Setenv("S5M_AGENT_WEBSOCKET", "1")
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gateway/api/v1/agent/ws" {
			http.NotFound(w, r)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		defer conn.Close()
		if err := conn.WriteJSON(map[string]any{"type": "welcome"}); err != nil {
			t.Errorf("write welcome: %v", err)
			return
		}
		var msg struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		if err := conn.ReadJSON(&msg); err != nil {
			t.Errorf("read heartbeat: %v", err)
			return
		}
		if err := conn.WriteJSON(map[string]any{"type": "heartbeat.ack", "id": msg.ID, "ok": true}); err != nil {
			t.Errorf("write ack: %v", err)
		}
	}))
	defer server.Close()

	cfg := Config{CentralURL: server.URL + "/gateway", Token: "test-token"}
	if err := reportHeartbeatWebSocket(cfg, map[string]any{"mihomo_version": "test-version"}); err != nil {
		t.Fatalf("reportHeartbeatWebSocket() error = %v", err)
	}
}

func TestProbeControllerHTTPOnlyChecksReachability(t *testing.T) {
	called := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called <- struct{}{}
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/health" {
			t.Errorf("unexpected probe request: %s %s", r.Method, r.URL.Path)
		}
		// A 503 still proves the controller is reachable; this probe must not
		// become an application-data or HTTP fallback channel.
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	if err := probeControllerHTTP(Config{CentralURL: server.URL}); err != nil {
		t.Fatalf("probeControllerHTTP() error = %v", err)
	}
	select {
	case <-called:
	default:
		t.Fatal("controller reachability endpoint was not called")
	}
}

func TestProbeControllerHTTPFailsWhenNetworkUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := server.URL
	server.Close()

	if err := probeControllerHTTP(Config{CentralURL: url}); err == nil {
		t.Fatal("expected network error after controller listener closed")
	}
}

func TestNextReconnectDelayCapsAtSixtySeconds(t *testing.T) {
	cases := []struct {
		current time.Duration
		want    time.Duration
	}{
		{0, 2 * time.Second},
		{2 * time.Second, 4 * time.Second},
		{30 * time.Second, 60 * time.Second},
		{60 * time.Second, 60 * time.Second},
	}
	for _, tc := range cases {
		if got := nextReconnectDelay(tc.current); got != tc.want {
			t.Errorf("nextReconnectDelay(%s) = %s, want %s", tc.current, got, tc.want)
		}
	}
}

func TestAgentConfigHandlerDistinguishesBindingFromConnection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte(`{"central_url":"https://controller.example","token":"saved-token"}`), 0600); err != nil {
		t.Fatal(err)
	}
	previous := agentConnected.Load()
	previousError := agentConnectionFailed.Load()
	previousAuthorization := agentAuthorizationConfirmed.Load()
	defer agentConnected.Store(previous)
	defer agentConnectionFailed.Store(previousError)
	defer agentAuthorizationConfirmed.Store(previousAuthorization)

	cases := []struct {
		name      string
		connected bool
		failed    bool
		wantState string
		authorized bool
	}{
		{name: "bound but connecting", connected: false, failed: false, wantState: "connecting", authorized: false},
		{name: "connection retrying before first authentication", connected: false, failed: true, wantState: "reconnecting", authorized: false},
		{name: "previously authorized while reconnecting", connected: false, failed: true, wantState: "reconnecting", authorized: true},
		{name: "authenticated heartbeat acknowledged", connected: true, failed: false, wantState: "online", authorized: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			agentConnected.Store(tc.connected)
			agentConnectionFailed.Store(tc.failed)
			agentAuthorizationConfirmed.Store(tc.authorized)
			req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
			rec := httptest.NewRecorder()
			agentConfigHandler(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got["has_token"] != true {
				t.Fatalf("has_token = %#v, want true", got["has_token"])
			}
			if got["connected"] != tc.connected {
				t.Fatalf("connected = %#v, want %v", got["connected"], tc.connected)
			}
			if got["connection_state"] != tc.wantState {
				t.Fatalf("connection_state = %#v, want %q", got["connection_state"], tc.wantState)
			}
			wantAuthorization := "pending"
			if tc.authorized { wantAuthorization = "authorized" }
			if got["authorization_state"] != wantAuthorization {
				t.Fatalf("authorization_state = %#v, want %q", got["authorization_state"], wantAuthorization)
			}
			if got["central_url"] != "https://controller.example" {
				t.Fatalf("central_url = %#v", got["central_url"])
			}
		})
	}
}

func TestAgentConfigHandlerReportsMissingAndInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	previous := agentConnected.Load()
	defer agentConnected.Store(previous)
	agentConnected.Store(false)

	readConfig := func() map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		agentConfigHandler(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return got
	}

	got := readConfig()
	if got["config_exists"] != false || got["config_readable"] != true || got["config_valid"] != true || got["has_token"] != false {
		t.Fatalf("unexpected missing-config status: %#v", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "agent.json"), []byte("{invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	got = readConfig()
	if got["config_exists"] != true || got["config_valid"] != false || got["has_token"] != false {
		t.Fatalf("unexpected invalid-config status: %#v", got)
	}
}

func TestReconnectDelayWithJitterStaysWithinExpectedBounds(t *testing.T) {
	cases := []struct {
		name    string
		current time.Duration
		min     time.Duration
		max     time.Duration
	}{
		{"initial", 0, 2 * time.Second, 3 * time.Second},
		{"normal", 8 * time.Second, 8 * time.Second, 12 * time.Second},
		{"capped", 90 * time.Second, 60 * time.Second, 90 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i := 0; i < 100; i++ {
				got := reconnectDelayWithJitter(tc.current)
				if got < tc.min || got >= tc.max {
					t.Fatalf("reconnectDelayWithJitter(%s) = %s, want >= %s and < %s",
						tc.current, got, tc.min, tc.max)
				}
			}
		})
	}
}

func TestAgentWebSocketHelpersRefreshExpiredDeadlines(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		defer conn.Close()

		var request map[string]string
		if err := conn.ReadJSON(&request); err != nil {
			t.Errorf("read websocket request: %v", err)
			return
		}
		if request["type"] != "command.ack" {
			t.Errorf("request type = %q, want command.ack", request["type"])
			return
		}
		if err := conn.WriteJSON(map[string]any{
			"type": "command.acknowledged",
			"id":   request["id"],
			"ok":   true,
		}); err != nil {
			t.Errorf("write websocket acknowledgement: %v", err)
		}
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close()

	// Simulate a command that outlived the deadlines configured at connection
	// startup. The helpers must set fresh deadlines for the ACK exchange.
	if err := conn.SetWriteDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := writeAgentWSJSON(conn, map[string]string{
		"type": "command.ack",
		"id":   "command-123",
	}); err != nil {
		t.Fatalf("writeAgentWSJSON should refresh an expired deadline: %v", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	var ack struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		OK   bool   `json:"ok"`
	}
	if err := readAgentWSJSON(conn, &ack, 2*time.Second); err != nil {
		t.Fatalf("readAgentWSJSON should refresh an expired deadline: %v", err)
	}
	if ack.Type != "command.acknowledged" || ack.ID != "command-123" || !ack.OK {
		t.Fatalf("unexpected acknowledgement: %+v", ack)
	}
}

func TestSafeMihomoValidationDiagnosticRedactsSecretsAndPaths(t *testing.T) {
	got := safeMihomoValidationDiagnostic([]byte("error loading /opt/s5m-agent/data/config.yaml secret: abc123\ncan't download MMDB: EOF"))
	if strings.Contains(got, "/opt/s5m-agent") || strings.Contains(got, "abc123") {
		t.Fatalf("diagnostic leaked a path or secret: %q", got)
	}
	if !strings.Contains(got, "can't download MMDB: EOF") {
		t.Fatalf("diagnostic lost useful validation detail: %q", got)
	}
}

func TestSetCentralRouteExclusionsKeepsCurrentManagedCIDRWithoutChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := writeManagedRouteCIDRs([]string{"198.51.100.10/32"}); err != nil {
		t.Fatalf("write managed route CIDRs: %v", err)
	}
	cfg := map[string]interface{}{
		"dns": map[string]interface{}{
			"respect-rules": true,
			"default-nameserver": []interface{}{"223.5.5.5", "223.6.6.6"},
			"proxy-server-nameserver": []interface{}{"223.5.5.5", "223.6.6.6"},
			"fake-ip-filter-mode": "blacklist",
			"fake-ip-filter": []interface{}{"+.v2net.cc"},
		},
		"rules": []interface{}{
			"DOMAIN-SUFFIX,v2net.cc,DIRECT",
			"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve",
			"IP-CIDR,223.6.6.6/32,DIRECT,no-resolve",
			"MATCH,Proxy",
		},
		"tun": map[string]interface{}{
			"enable": true,
			"route-exclude-address": []interface{}{
				"192.0.2.7/32",
				"198.51.100.10/32",
			},
		},
	}
	cidrs, changed, err := setCentralRouteExclusions(cfg, "https://198.51.100.10")
	if err != nil {
		t.Fatalf("setCentralRouteExclusions() error = %v", err)
	}
	if changed {
		t.Fatal("unchanged managed controller CIDR must not trigger a config reload")
	}
	if len(cidrs) != 1 || cidrs[0] != "198.51.100.10/32" {
		t.Fatalf("managed CIDRs = %#v, want current controller IP", cidrs)
	}
	got := cfg["tun"].(map[string]interface{})["route-exclude-address"].([]interface{})
	want := []interface{}{"192.0.2.7/32", "198.51.100.10/32"}
	if len(got) != len(want) {
		t.Fatalf("route exclusions = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("route exclusions = %#v, want %#v", got, want)
		}
	}
}

func TestApplyAgentControlErrorReportsConfigFailureWithoutLosingMihomoError(t *testing.T) {
	status := map[string]any{"last_error": "读取 Mihomo 版本失败: HTTP 503"}
	applyAgentControlError(status, "主控配置应用失败: YAML 无效")
	got, ok := status["last_error"].(string)
	if !ok || !strings.Contains(got, "主控配置应用失败") || !strings.Contains(got, "读取 Mihomo 版本失败") {
		t.Fatalf("last_error = %#v; want both config and Mihomo errors", status["last_error"])
	}
	if strings.Contains(got, "/opt/s5m-agent") {
		t.Fatalf("last_error must not expose local filesystem paths: %q", got)
	}
}

func TestApplyAgentControlErrorNoopWhenEmpty(t *testing.T) {
	status := map[string]any{"last_error": "existing diagnostic"}
	applyAgentControlError(status, "  ")
	if status["last_error"] != "existing diagnostic" {
		t.Fatalf("empty control error changed existing diagnostic: %#v", status["last_error"])
	}
}

func TestEnsureV2NetDirectRuleNormalizesToOneSuffixRule(t *testing.T) {
	cfg := map[string]interface{}{"rules": []interface{}{
		"DOMAIN,bind.v2net.cc,DIRECT",
		"DOMAIN,v2net.cc,DIRECT",
		"DOMAIN-SUFFIX,foo.v2net.cc,DIRECT",
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"DOMAIN,example.com,DIRECT",
		"MATCH,REJECT",
	}}
	if !ensureV2NetDirectRule(cfg, "bind.v2net.cc") {
		t.Fatal("expected legacy v2net direct rules to be normalized")
	}
	rules := cfg["rules"].([]interface{})
	want := []interface{}{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"DOMAIN,example.com,DIRECT",
		"MATCH,REJECT",
	}
	if fmt.Sprint(rules) != fmt.Sprint(want) {
		t.Fatalf("unexpected normalized rules: got %#v want %#v", rules, want)
	}
	if ensureV2NetDirectRule(cfg, "other.example") {
		t.Fatal("v2net DIRECT normalization must be idempotent")
	}
}

func TestEnsureV2NetDirectRuleAddsSingleSuffixWhenMissing(t *testing.T) {
	cfg := map[string]interface{}{}
	if !ensureV2NetDirectRule(cfg) {
		t.Fatal("expected v2net suffix rule to be added")
	}
	rules, ok := cfg["rules"].([]interface{})
	want := []interface{}{"DOMAIN-SUFFIX,v2net.cc,DIRECT"}
	if !ok || fmt.Sprint(rules) != fmt.Sprint(want) {
		t.Fatalf("unexpected rules: %#v", cfg["rules"])
	}
}

func TestEnsureV2NetDNSBootstrapNormalizesFakeIPFilterAndPolicy(t *testing.T) {
	cfg := map[string]interface{}{
		"dns": map[string]interface{}{
			"respect-rules": true,
			"fake-ip-filter-mode": "blacklist",
			"fake-ip-filter": []interface{}{
				"*.lan", "v2net.cc", "*.v2net.cc", "+.v2net.cc",
				"bind.v2net.cc", "api.v2net.cc", "geosite:private",
			},
			"nameserver-policy": map[string]interface{}{
				"v2net.cc": "1.1.1.1",
				"*.v2net.cc": "1.1.1.1",
				"+.v2net.cc": "1.1.1.1",
				"bind.v2net.cc": "1.1.1.1",
				"geosite:cn": "1.1.1.1",
			},
		},
		"rules": []interface{}{
			"DOMAIN,bind.v2net.cc,DIRECT",
			"DOMAIN-SUFFIX,v2net.cc,DIRECT",
			"MATCH,REJECT",
		},
	}
	if !ensureV2NetDirectRule(cfg, "bind.v2net.cc") {
		t.Fatal("expected legacy v2net direct rules to be normalized")
	}
	changed, err := ensureV2NetDNSBootstrap(cfg, "bind.v2net.cc")
	if err != nil || !changed {
		t.Fatalf("expected legacy DNS policy migration: changed=%v err=%v", changed, err)
	}

	dns := cfg["dns"].(map[string]interface{})
	filter, ok := dns["fake-ip-filter"].([]interface{})
	if !ok {
		t.Fatalf("fake-ip-filter is not an array: %#v", dns["fake-ip-filter"])
	}
	wantFilter := []interface{}{"*.lan", "+.v2net.cc", "geosite:private"}
	if fmt.Sprint(filter) != fmt.Sprint(wantFilter) {
		t.Fatalf("unexpected Fake-IP filter: got %#v want %#v", filter, wantFilter)
	}
	policy, ok := dns["nameserver-policy"].(map[string]interface{})
	if !ok {
		t.Fatalf("nameserver-policy is not a mapping: %#v", dns["nameserver-policy"])
	}
	for key := range policy {
		if isV2NetDomainPattern(key) {
			t.Fatalf("v2net must not have a dedicated nameserver policy: %#v", policy)
		}
	}
	if policy["geosite:cn"] != "1.1.1.1" {
		t.Fatalf("unrelated DNS policy was not preserved: %#v", policy)
	}

	rules := cfg["rules"].([]interface{})
	if len(rules) == 0 || rules[0] != "DOMAIN-SUFFIX,v2net.cc,DIRECT" {
		t.Fatalf("the sole v2net DIRECT rule must be first: %#v", rules)
	}
	v2netDirectCount := 0
	for _, raw := range rules {
		if value, ok := raw.(string); ok {
			parts := strings.Split(value, ",")
			if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") &&
				(strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN") || strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN-SUFFIX")) &&
				isV2NetDomainPattern(parts[1]) {
				v2netDirectCount++
			}
		}
	}
	if v2netDirectCount != 1 {
		t.Fatalf("expected exactly one v2net DIRECT rule, got %d: %#v", v2netDirectCount, rules)
	}
	if changed, err := ensureV2NetDNSBootstrap(cfg); err != nil || changed {
		t.Fatalf("DNS normalization must be idempotent: changed=%v err=%v", changed, err)
	}
	if ensureV2NetDirectRule(cfg) {
		t.Fatal("DIRECT normalization must be idempotent")
	}
}

func TestEnsureV2NetDNSBootstrapPreservesExistingDataPlaneDNSPolicy(t *testing.T) {
	cfg := map[string]interface{}{
		"dns": map[string]interface{}{
			"nameserver-policy": map[string]interface{}{
				"geosite:cn": "1.1.1.1",
			},
			"fake-ip-filter": []interface{}{"*.lan", "geosite:private"},
		},
		"rules": []interface{}{"MATCH,REJECT"},
	}
	if _, err := ensureV2NetDNSBootstrap(cfg); err != nil {
		t.Fatalf("ensureV2NetDNSBootstrap: %v", err)
	}
	dns := cfg["dns"].(map[string]interface{})
	filter := dns["fake-ip-filter"].([]interface{})
	if !testContainsStringValue(filter, "+.v2net.cc") {
		t.Fatalf("canonical v2net Fake-IP exception missing: %#v", filter)
	}
	for _, unwanted := range []string{"v2net.cc", "*.v2net.cc", "bind.v2net.cc", "api.v2net.cc"} {
		if testContainsStringValue(filter, unwanted) {
			t.Fatalf("legacy v2net Fake-IP entry %q survived: %#v", unwanted, filter)
		}
	}
}
func TestSetCentralRouteExclusionsInstallsDNSBootstrapBeforeLookup(t *testing.T) {
	cfg := map[string]interface{}{
		"rules": []interface{}{"MATCH,REJECT"},
		"tun": map[string]interface{}{
			"enable": true,
			"route-exclude-address": []interface{}{},
		},
	}
	_, _, err := setCentralRouteExclusions(cfg, "not a valid controller URL")
	if err == nil {
		t.Fatal("expected invalid controller URL to fail resolution")
	}
	dns, ok := cfg["dns"].(map[string]interface{})
	if !ok {
		t.Fatalf("DNS bootstrap must be installed before controller DNS lookup: %#v", cfg["dns"])
	}
	policy, ok := dns["nameserver-policy"].(map[string]interface{})
	if ok {
		if _, exists := policy["bind.v2net.cc"]; exists {
			t.Fatalf("controller hostname must not have a dedicated DNS policy: %#v", policy)
		}
	}
	proxyBootstrap, ok := dns["proxy-server-nameserver"].([]interface{})
	if !ok || fmt.Sprint(proxyBootstrap) != fmt.Sprint([]interface{}{"223.5.5.5", "223.6.6.6"}) {
		t.Fatalf("proxy hostname bootstrap resolvers missing after controller lookup failure: %#v", dns["proxy-server-nameserver"])
	}
	rules := cfg["rules"].([]interface{})
	for _, required := range []string{
		"DOMAIN-SUFFIX,v2net.cc,DIRECT",
		"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve",
		"IP-CIDR,223.6.6.6/32,DIRECT,no-resolve",
	} {
		found := false
		for _, raw := range rules {
			if raw == required {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("required controller bootstrap rule missing after DNS lookup failure: %s; rules=%#v", required, rules)
		}
	}
}

func TestAgentSyncErrorsPersistAcrossWebSocketSessions(t *testing.T) {
	clearAgentConfigSyncError()
	setAgentRouteSyncError("")
	t.Cleanup(func() {
		clearAgentConfigSyncError()
		setAgentRouteSyncError("")
	})

	configErr := errors.New("配置 SHA-256 不匹配")
	if got := recordAgentConfigSyncFailure(configErr); !errors.Is(got, configErr) {
		t.Fatalf("recordAgentConfigSyncFailure() = %v, want original error", got)
	}
	setAgentRouteSyncError("主控直连路由更新失败: DNS timeout")

	// A new WebSocket session reads the same process-level error state.
	configState, routeState := agentControlSyncErrors()
	if !strings.Contains(configState, "配置 SHA-256 不匹配") {
		t.Fatalf("config error was lost across reconnect: %q", configState)
	}
	if !strings.Contains(routeState, "DNS timeout") {
		t.Fatalf("route error was lost across reconnect: %q", routeState)
	}

	clearAgentConfigSyncError()
	configState, routeState = agentControlSyncErrors()
	if configState != "" {
		t.Fatalf("config error was not cleared after successful sync: %q", configState)
	}
	if routeState == "" {
		t.Fatal("clearing config error must not clear independent route error")
	}
	setAgentRouteSyncError("")
	configState, routeState = agentControlSyncErrors()
	if configState != "" || routeState != "" {
		t.Fatalf("sync errors remain after independent recovery: config=%q route=%q", configState, routeState)
	}
}

func TestApplyAgentControlErrorPreservesMihomoDiagnosticAndBoundsOutput(t *testing.T) {
	status := map[string]any{"last_error": "Mihomo API unavailable at /opt/s5m/data/config.yaml"}
	applyAgentControlError(status, "主控配置同步失败: token=private-token rejected by controller")
	got, ok := status["last_error"].(string)
	if !ok {
		t.Fatalf("last_error has unexpected type: %#v", status["last_error"])
	}
	if !strings.Contains(got, "主控配置同步失败") || !strings.Contains(got, "Mihomo:") {
		t.Fatalf("combined diagnostic lost one error source: %q", got)
	}
	for _, secret := range []string{"private-token", "/opt/s5m"} {
		if strings.Contains(got, secret) {
			t.Fatalf("combined diagnostic leaked %q: %q", secret, got)
		}
	}

	largeStatus := map[string]any{"last_error": strings.Repeat("M", 700)}
	applyAgentControlError(largeStatus, strings.Repeat("C", 700))
	bounded, _ := largeStatus["last_error"].(string)
	if len(bounded) > 704 {
		t.Fatalf("combined diagnostic exceeds safe 700-byte bound: %d", len(bounded))
	}
}

func TestSafeMihomoValidationDiagnosticRedactsQuotedCredentialsAndBearerTokens(t *testing.T) {
	input := `{"token":"secret with spaces","password":"value with \"quote\"","api_key":"key with spaces"} Authorization: Bearer bearer-secret`
	got := safeMihomoValidationDiagnostic([]byte(input))
	for _, secret := range []string{"secret with spaces", "value with", "quote", "key with spaces", "bearer-secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("diagnostic leaked sensitive value %q: %q", secret, got)
		}
	}
	if strings.Count(got, "[已隐藏]") < 4 {
		t.Fatalf("expected credential values and bearer token to be redacted: %q", got)
	}
}


func TestIsAgentAuthorizationRevoked(t *testing.T) {
	if isAgentAuthorizationRevoked(&agentCredentialRejectedError{statusCode: http.StatusUnauthorized}) {
		t.Fatal("credential rejection/rotation is not proof of an authorization-revocation event")
	}
	if !isAgentAuthorizationRevoked(fmt.Errorf("websocket: close 1000 (normal): Agent authorization revoked")) {
		t.Fatal("explicit controller revocation close reason must be recognized")
	}
	if isAgentAuthorizationRevoked(fmt.Errorf("dial tcp: i/o timeout")) {
		t.Fatal("transient network errors must not be treated as revoked credentials")
	}
}

func TestAgentCredentialRejectedErrorClassification(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		err := &agentCredentialRejectedError{statusCode: status}
		if !isAgentCredentialRejected(err) {
			t.Fatalf("HTTP %d credential rejection was not classified", status)
		}
		if isAgentAuthorizationRevoked(err) {
			t.Fatalf("HTTP %d credential rejection was misclassified as revocation", status)
		}
	}
	if isAgentCredentialRejected(fmt.Errorf("Master internal error")) {
		t.Fatal("Master internal errors must not be classified as credential rejection")
	}
}

func TestRunAgentWebSocketSessionClassifiesCredentialAndServerErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		rejected bool
	}{
		{http.StatusUnauthorized, true},
		{http.StatusForbidden, true},
		{http.StatusInternalServerError, false},
	} {
		t.Run(fmt.Sprintf("HTTP_%d", tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			err := runAgentWebSocketSession(Config{CentralURL: server.URL, Token: "test-token"}, agentBindingGeneration.Load())
			if err == nil {
				t.Fatal("failed handshake unexpectedly succeeded")
			}
			if got := isAgentCredentialRejected(err); got != tc.rejected {
				t.Fatalf("credential rejection classification = %v, want %v; error=%v", got, tc.rejected, err)
			}
			if isAgentAuthorizationRevoked(err) {
				t.Fatalf("HTTP %d handshake must not be classified as an explicit revocation event", tc.status)
			}
		})
	}
}

func TestLockAgentAfterCredentialRejectionPreservesBindingAndLockedReason(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	previousAuthorization := agentAuthorizationConfirmed.Load()
	defer agentAuthorizationConfirmed.Store(previousAuthorization)
	agentAuthorizationConfirmed.Store(true)
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	called := false
	stop := func() error { called = true; return nil }
	if err := lockAgentAfterCredentialRejection(stop); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("Mihomo stop callback was not called")
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeLocked {
		t.Fatalf("runtime mode = %q, want Locked", state.Mode)
	}
	if agentAuthorizationConfirmed.Load() {
		t.Fatal("rejected credentials must clear the last authenticated authorization confirmation")
	}
	state.LockReason = "existing failed-Apply receipt must remain authoritative"
	if err := writeAgentRuntimeLifecycleState(state); err != nil {
		t.Fatal(err)
	}
	called = false
	if err := lockAgentAfterCredentialRejection(stop); err != nil {
		t.Fatal(err)
	}
	state, err = readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.LockReason != "existing failed-Apply receipt must remain authoritative" {
		t.Fatalf("existing Locked reason was overwritten: %q", state.LockReason)
	}
	if !called {
		t.Fatal("Mihomo stop callback was not called for an already-Locked runtime")
	}
}

func TestClearRevokedAgentBindingRemovesOnlyLocalCredential(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	configPath := filepath.Join(home, "agent.json")
	if err := os.WriteFile(configPath, []byte(`{"central_url":"https://controller.example","token":"revoked-token"}`), 0600); err != nil {
		t.Fatal(err)
	}
	previousGeneration := agentBindingGeneration.Load()
	previousFailed := agentConnectionFailed.Load()
	agentConnectionFailed.Store(true)
	t.Cleanup(func() {
		agentBindingGeneration.Store(previousGeneration)
		agentConnectionFailed.Store(previousFailed)
	})
	if err := clearRevokedAgentBinding(); err != nil {
		t.Fatalf("clear revoked binding: %v", err)
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("revoked credential file still exists, stat error = %v", err)
	}
	if agentBindingGeneration.Load() != previousGeneration+1 {
		t.Fatal("clearing revoked credentials must invalidate in-flight sessions")
	}
	if agentConnectionFailed.Load() {
		t.Fatal("connection error state must reset after revocation")
	}
}

func TestSafeAgentRegistrationFailureDiagnostics(t *testing.T) {
	tests := []struct { name string; status int; body string; want string }{
		{name:"dedicated token mismatch", status:http.StatusForbidden, body:"机器码或专属 Token 不匹配", want:"设备尚未授权"},
		{name:"global token not initialized", status:http.StatusInternalServerError, body:"主控台未初始化全局 Token", want:"尚未初始化 Agent 全局授权配置"},
		{name:"invalid machine code", status:http.StatusBadRequest, body:"机器码格式错误", want:"机器码格式无效"},
		{name:"unknown upstream body is not leaked", status:http.StatusForbidden, body:"secret=do-not-leak", want:"具体原因暂时无法确认"},
		{name:"not found", status:http.StatusNotFound, body:"", want:"HTTP 404"},
		{name:"rate limited", status:http.StatusTooManyRequests, body:"Agent 注册请求过于频繁", want:"Retry-After"},
	}
	for _, tt := range tests { t.Run(tt.name, func(t *testing.T) {
		got := safeAgentRegistrationFailure(tt.status, []byte(tt.body))
		if !strings.Contains(got, tt.want) { t.Fatalf("diagnostic %q does not contain %q", got, tt.want) }
		if strings.Contains(got, "do-not-leak") { t.Fatalf("upstream body leaked: %q", got) }
	}) }
	mismatch := safeAgentRegistrationFailure(http.StatusForbidden, []byte("机器码或专属 Token 不匹配"))
	if mismatch != "设备尚未授权，请联系管理员完成设备授权后重试。" {
		t.Fatalf("known credential mismatch message = %q", mismatch)
	}
	for _, forbidden := range []string{"Token", "机器码", "专属注册密钥", "全局"} {
		if strings.Contains(mismatch, forbidden) {
			t.Fatalf("known credential mismatch leaked internal binding detail %q: %q", forbidden, mismatch)
		}
	}
}

func readRegistrationPageSource(t *testing.T) []byte {
	t.Helper()
	page, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read registration page: %v", err)
	}
	for _, assetPath := range []string{"assets/registration.css", "assets/registration.js"} {
		asset, err := os.ReadFile(assetPath)
		if err != nil {
			t.Fatalf("read registration asset %s: %v", assetPath, err)
		}
		page = append(page, '\n')
		page = append(page, asset...)
	}
	return page
}

func TestRegistrationPageUsesExternalAssets(t *testing.T) {
	page, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read registration page: %v", err)
	}
	for _, required := range []string{
		`<link rel="stylesheet" href="/assets/registration.css">`,
		`<script defer src="/assets/registration.js"></script>`,
	} {
		if !strings.Contains(string(page), required) {
			t.Fatalf("registration page missing external asset reference %q", required)
		}
	}
	for _, assetPath := range []string{"assets/registration.css", "assets/registration.js"} {
		info, err := os.Stat(assetPath)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Fatalf("registration asset %s is missing or empty: info=%v err=%v", assetPath, info, err)
		}
	}
}

func TestAgentAssetsAreServedWithoutCaching(t *testing.T) {
	handler := newAgentAssetsHandler("assets")
	for _, assetPath := range []string{"/assets/registration.css", "/assets/registration.js"} {
		req := httptest.NewRequest(http.MethodGet, assetPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want %d", assetPath, rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store, no-cache, must-revalidate, max-age=0" {
			t.Fatalf("GET %s Cache-Control = %q", assetPath, got)
		}
		if rec.Body.Len() == 0 {
			t.Fatalf("GET %s returned an empty body", assetPath)
		}
	}
}

func TestRegistrationPageAllowsAllSafeControllerDiagnostics(t *testing.T) {
	page := readRegistrationPageSource(t)
	// safeAgentRegistrationFailure returns controlled, non-secret messages.
	// Keep all controller-originated diagnostics visible instead of rewriting
	// machine-code, initialization, or missing-endpoint errors as network timeouts.
	for _, want := range []string{
		"设备尚未授权|具体原因暂时无法确认|机器码格式|服务器|HTTP [1-5][0-9]{2}|HTTPS|TLS|连接服务器",
	} {
		if !strings.Contains(string(page), want) {
			t.Fatalf("registration page diagnostic allowlist is missing %q", want)
		}
	}
}

func TestRegistrationPageIgnoresStaleBindingStatusResponses(t *testing.T) {
	page := readRegistrationPageSource(t)
		content := string(page)
	for _, required := range []string{"let bindingStatusRevision = 0;", "const requestRevision = bindingStatusRevision;", "if (requestRevision !== bindingStatusRevision) return;", "bindingStatusRefreshQueued = true;", "bindingStatusRevision++;"} {
		if !strings.Contains(content, required) { t.Fatalf("registration page missing stale-response guard %q", required) }
	}
}

func TestRegistrationPageShowsConnectingImmediatelyAfterBind(t *testing.T) {
	page := readRegistrationPageSource(t)
	if !strings.Contains(string(page), "setStatus('', '绑定信息已保存，正在等待服务器确认。')") {
		t.Fatal("successful local bind must show that credentials were saved while awaiting server confirmation")
	}
}

func TestRegistrationPageDisablesCaching(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	serveAgentRegistrationPage(rec, req)
	if got := rec.Header().Get("Cache-Control"); got != "no-store, no-cache, must-revalidate, max-age=0" { t.Fatalf("Cache-Control = %q", got) }
	if got := rec.Header().Get("Pragma"); got != "no-cache" { t.Fatalf("Pragma = %q", got) }
	if got := rec.Header().Get("Expires"); got != "0" { t.Fatalf("Expires = %q", got) }
}


func TestReadManagedRouteCIDRsRejectsUntrustedJournalState(t *testing.T) {
	t.Run("accepts only canonical host routes", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MIHOMO_HOME", dir)
		if err := writeManagedRouteCIDRs([]string{"198.51.100.10/32", "2001:db8::10/128"}); err != nil {
			t.Fatalf("writeManagedRouteCIDRs: %v", err)
		}
		got := readManagedRouteCIDRs()
		if len(got) != 2 || !got["198.51.100.10/32"] || !got["2001:db8::10/128"] {
			t.Fatalf("readManagedRouteCIDRs() = %#v, want canonical IPv4 and IPv6 host routes", got)
		}
	})

	t.Run("rejects broad route", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MIHOMO_HOME", dir)
		path := managedRouteCIDRsPath()
		if err := os.WriteFile(path, []byte(`["0.0.0.0/0"]`), 0600); err != nil {
			t.Fatal(err)
		}
		if got := readManagedRouteCIDRs(); len(got) != 0 {
			t.Fatalf("broad route journal must be ignored, got %#v", got)
		}
	})

	t.Run("rejects symlink", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MIHOMO_HOME", dir)
		target := filepath.Join(dir, "outside.json")
		if err := os.WriteFile(target, []byte(`["198.51.100.10/32"]`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, managedRouteCIDRsPath()); err != nil {
			t.Fatal(err)
		}
		if got := readManagedRouteCIDRs(); len(got) != 0 {
			t.Fatalf("symlink journal must be ignored, got %#v", got)
		}
	})

	t.Run("rejects oversized journal", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MIHOMO_HOME", dir)
		data := []byte("[" + strings.Repeat(" ", managedRouteCIDRsMaxBytes) + "]")
		if err := os.WriteFile(managedRouteCIDRsPath(), data, 0600); err != nil {
			t.Fatal(err)
		}
		if got := readManagedRouteCIDRs(); len(got) != 0 {
			t.Fatalf("oversized journal must be ignored, got %#v", got)
		}
	})

	t.Run("rejects overly permissive file mode", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("MIHOMO_HOME", dir)
		path := managedRouteCIDRsPath()
		if err := os.WriteFile(path, []byte(`["198.51.100.10/32"]`), 0644); err != nil {
			t.Fatal(err)
		}
		if got := readManagedRouteCIDRs(); len(got) != 0 {
			t.Fatalf("overly permissive journal must be ignored, got %#v", got)
		}
	})
}


func TestWriteManagedRouteCIDRsRejectsUnboundedOrBroadRoutes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MIHOMO_HOME", dir)
	if err := writeManagedRouteCIDRs([]string{"0.0.0.0/0"}); err == nil {
		t.Fatal("writer must reject a broad route")
	}
	values := make([]string, managedRouteCIDRsMaxEntries+1)
	for i := range values {
		values[i] = fmt.Sprintf("198.51.100.%d/32", i+1)
	}
	if err := writeManagedRouteCIDRs(values); err == nil {
		t.Fatal("writer must reject more than the bounded number of host routes")
	}
}


func TestAgentHTTPServerHasBoundedTimeoutsAndHeaders(t *testing.T) {
	server := newAgentHTTPServer(http.NewServeMux())
	if server.Addr != "0.0.0.0:80" {
		t.Fatalf("Agent HTTP server bind address = %q, want 0.0.0.0:80", server.Addr)
	}
	if server.ReadHeaderTimeout <= 0 || server.ReadTimeout <= 0 ||
		server.WriteTimeout <= 0 || server.IdleTimeout <= 0 || server.MaxHeaderBytes <= 0 {
		t.Fatalf("Agent HTTP server limits are not configured: %#v", server)
	}
	if server.ReadHeaderTimeout != 5*time.Second || server.ReadTimeout != 15*time.Second ||
		server.WriteTimeout != 20*time.Second || server.IdleTimeout != 60*time.Second ||
		server.MaxHeaderBytes != 16<<10 {
		t.Fatalf("Agent HTTP server limits changed unexpectedly: %#v", server)
	}
}

func TestRunAgentConnectionAttemptDoesNotGateWebSocketOnHTTPProbe(t *testing.T) {
	generation := agentBindingGeneration.Load()
	probeErr := fmt.Errorf("health endpoint temporarily unavailable")
	websocketErr := fmt.Errorf("websocket handshake failed")
	probeCalled := false
	sessionCalled := false
	attempted, err := runAgentConnectionAttempt(
		Config{CentralURL: "https://controller.example", Token: "test-token"},
		generation,
		func(Config) error {
			if !sessionCalled {
				t.Fatal("HTTP health probe must not run before the WebSocket attempt")
			}
			probeCalled = true
			return probeErr
		},
		func(cfg Config, gotGeneration uint64) error {
			sessionCalled = true
			if cfg.CentralURL != "https://controller.example" || cfg.Token != "test-token" {
				t.Fatalf("session received unexpected config: %#v", cfg)
			}
			if gotGeneration != generation {
				t.Fatalf("session generation = %d, want %d", gotGeneration, generation)
			}
			return websocketErr
		},
	)
	if !attempted {
		t.Fatal("current binding generation must attempt WebSocket")
	}
	if !errors.Is(err, websocketErr) {
		t.Fatalf("returned error = %v, want WebSocket error %v", err, websocketErr)
	}
	if !sessionCalled || !probeCalled {
		t.Fatalf("sessionCalled=%v probeCalled=%v, want both true", sessionCalled, probeCalled)
	}
}


func TestRunAgentConnectionAttemptIgnoresFailureFromSupersededBinding(t *testing.T) {
	previousGeneration := agentBindingGeneration.Load()
	agentBindingGeneration.Store(previousGeneration + 1)
	generation := agentBindingGeneration.Load()
	t.Cleanup(func() { agentBindingGeneration.Store(previousGeneration) })
	probeCalled := false
	attempted, err := runAgentConnectionAttempt(
		Config{CentralURL: "https://old-controller.example", Token: "old-token"},
		generation,
		func(Config) error {
			probeCalled = true
			return fmt.Errorf("old binding probe failure")
		},
		func(Config, uint64) error {
			// Simulate a rebind closing this in-flight session.
			agentBindingGeneration.Add(1)
			return fmt.Errorf("old WebSocket session closed during rebind")
		},
	)
	if attempted || err != nil {
		t.Fatalf("superseded session result = attempted:%v err:%v, want false,nil", attempted, err)
	}
	if probeCalled {
		t.Fatal("superseded session must not run diagnostics against old credentials")
	}
}

func TestMarkAgentBindingCommittedClearsStaleConnectionFailure(t *testing.T) {
	previousGeneration := agentBindingGeneration.Load()
	previousFailed := agentConnectionFailed.Load()
	previousConnected := agentConnected.Load()
	agentActiveWSMu.Lock()
	previousConn := agentActiveWSConn
	agentActiveWSConn = nil
	agentActiveWSMu.Unlock()
	agentConnectionFailed.Store(true)
	t.Cleanup(func() {
		agentBindingGeneration.Store(previousGeneration)
		agentConnectionFailed.Store(previousFailed)
		agentConnected.Store(previousConnected)
		agentActiveWSMu.Lock()
		agentActiveWSConn = previousConn
		agentActiveWSMu.Unlock()
	})
	markAgentBindingCommitted()
	if agentBindingGeneration.Load() != previousGeneration+1 {
		t.Fatal("committing a new binding must invalidate previous connection attempts")
	}
	if agentConnectionFailed.Load() {
		t.Fatal("committing a new binding must clear stale connection failure state")
	}
	if agentConnected.Load() {
		t.Fatal("new binding must not be reported connected before WebSocket welcome")
	}
	if markAgentConnectionFailed(previousGeneration) {
		t.Fatal("failure from the superseded binding must not overwrite the new binding state")
	}
	if agentConnectionFailed.Load() {
		t.Fatal("stale session failure unexpectedly marked the new binding offline")
	}
	currentGeneration := agentBindingGeneration.Load()
	if !markAgentConnectionFailed(currentGeneration) || !agentConnectionFailed.Load() {
		t.Fatal("failure from the current binding must remain visible")
	}
}

func TestTryLockAgentBindRejectsConcurrentRequests(t *testing.T) {
	unlock, ok := tryLockAgentBind()
	if !ok {
		t.Fatal("first bind lock acquisition failed")
	}
	defer unlock()
	if _, ok := tryLockAgentBind(); ok {
		t.Fatal("concurrent bind lock acquisition should be rejected")
	}
}

func TestLoadOrCreateMachineIDRejectsSymlinkedFallback(t *testing.T) {
	dir := t.TempDir()
	systemPath := filepath.Join(dir, "missing-machine-id")
	target := filepath.Join(dir, "outside-id")
	storagePath := filepath.Join(dir, "data", "machine-id")
	if err := os.MkdirAll(filepath.Dir(storagePath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, storagePath); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOrCreateMachineID(systemPath, storagePath); err == nil {
		t.Fatal("expected symlinked fallback machine ID to be rejected")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "0123456789abcdef0123456789abcdef\n" {
		t.Fatalf("symlink target was unexpectedly changed: %q", got)
	}
}

func TestLoadOrCreateMachineIDFallbackConcurrentCallersShareIdentity(t *testing.T) {
	dir := t.TempDir()
	systemPath := filepath.Join(dir, "missing-machine-id")
	storagePath := filepath.Join(dir, "data", "machine-id")
	const callers = 24
	ids := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			ids[index], errs[index] = loadOrCreateMachineID(systemPath, storagePath)
		}(i)
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("caller %d failed: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("concurrent caller %d received machine ID %q, first caller received %q", i, ids[i], ids[0])
		}
	}
	data, err := os.ReadFile(storagePath)
	if err != nil {
		t.Fatal(err)
	}
	if ids[0] != string(data[:16]) {
		t.Fatalf("returned ID %q does not match persisted identity %q", ids[0], data)
	}
}


func TestCommitRouteConfigDetectsPostRenameDurabilityFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	candidate := []byte("tun:\\n  route-exclude-address: [198.51.100.20/32]\\n")
	injected := errors.New("injected directory fsync failure after rename")
	committed, err := commitRouteConfig(path, candidate, func(path string, data []byte, mode os.FileMode) error {
		if err := os.WriteFile(path, data, mode); err != nil {
			return err
		}
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("expected injected durability error, got %v", err)
	}
	if !committed {
		t.Fatal("visible candidate after rename must be reported as committed so caller can roll back")
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || string(got) != string(candidate) {
		t.Fatalf("candidate file = %q, err=%v", got, readErr)
	}
}

func TestCommitRouteConfigReportsPreRenameFailureAsNotCommitted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	old := []byte("old-config")
	candidate := []byte("new-config")
	if err := os.WriteFile(path, old, 0600); err != nil { t.Fatal(err) }
	injected := errors.New("injected temporary-file write failure")
	committed, err := commitRouteConfig(path, candidate, func(string, []byte, os.FileMode) error {
		return injected
	})
	if !errors.Is(err, injected) { t.Fatalf("expected injected error, got %v", err) }
	if committed { t.Fatal("candidate must not be reported committed when old file remains visible") }
	got, readErr := os.ReadFile(path)
	if readErr != nil || string(got) != string(old) {
		t.Fatalf("original config changed after pre-rename failure: got=%q err=%v", got, readErr)
	}
}


func TestEnsureMihomoRuntimeVersionSkipsRestartWhenAlreadyHealthy(t *testing.T) {
	restarts, healthChecks := 0, 0
	err := ensureMihomoRuntimeVersion(
		func() error { return nil },
		func() error { restarts++; return nil },
		func() error { healthChecks++; return nil },
	)
	if err != nil || restarts != 0 || healthChecks != 0 {
		t.Fatalf("already healthy runtime: err=%v restarts=%d health=%d", err, restarts, healthChecks)
	}
}

func TestEnsureMihomoRuntimeVersionRestartsAfterInterruptedInstall(t *testing.T) {
	restarts, healthChecks := 0, 0
	err := ensureMihomoRuntimeVersion(
		func() error { return fmt.Errorf("running API still reports old version") },
		func() error { restarts++; return nil },
		func() error { healthChecks++; return nil },
	)
	if err != nil || restarts != 1 || healthChecks != 1 {
		t.Fatalf("interrupted install reconcile: err=%v restarts=%d health=%d", err, restarts, healthChecks)
	}
}

func TestEnsureMihomoRuntimeVersionDoesNotRestoreAfterHealthFailure(t *testing.T) {
	restarts, healthChecks := 0, 0
	healthFailure := errors.New("target version never became healthy")
	err := ensureMihomoRuntimeVersion(
		func() error { return fmt.Errorf("running API unavailable") },
		func() error { restarts++; return nil },
		func() error { healthChecks++; return healthFailure },
	)
	if !errors.Is(err, healthFailure) || restarts != 1 || healthChecks != 1 {
		t.Fatalf("failed reconcile: err=%v restarts=%d health=%d", err, restarts, healthChecks)
	}
	if !strings.Contains(err.Error(), "保留候选内核并停止更新") {
		t.Fatalf("failure must retain candidate and stop: %v", err)
	}
}

func TestDecodeAgentWSJSONStrictRejectsRetiredServiceContractFields(t *testing.T) {
	type configResponse struct {
		Type            string                              `json:"type"`
		ID              string                              `json:"id"`
	}
	tests := []struct {
		name string
		data string
	}{
		{
			name: "duplicate top-level type",
			data: `{"type":"config.sync","type":"config.unchanged","id":"cfg-1"}`,
		},
		{
			name: "duplicate nested readiness",
			data: `{"type":"config.sync","id":"cfg-1","ingress_contract":{"version":1,"ready":true,"ready":false,"ipv4_address":"172.31.10.2","ipv6_address":"","client_cidrs":["192.168.50.0/24"],"mappings":[]}}`,
		},
		{
			name: "case-insensitive alias for nested readiness",
			data: `{"type":"config.sync","id":"cfg-1","ingress_contract":{"version":1,"ready":true,"Ready":false,"ipv4_address":"172.31.10.2","ipv6_address":"","client_cidrs":["192.168.50.0/24"],"mappings":[]}}`,
		},
		{
			name: "Unicode case-fold alias for ingress contract",
			data: `{"type":"config.sync","id":"cfg-1","ingress_contract":{"version":1,"ready":true,"ipv4_address":"172.31.10.2","ipv6_address":"","client_cidrs":["192.168.50.0/24"],"mappings":[]},"ingre\u017Fs_contract":null}`,
		},
		{
			name: "noncanonical top-level field spelling",
			data: `{"Type":"config.sync","id":"cfg-1"}`,
		},
		{
			name: "unknown nested contract field",
			data: `{"type":"config.sync","id":"cfg-1","ingress_contract":{"version":1,"ready":true,"ipv4_address":"172.31.10.2","ipv6_address":"","client_cidrs":["192.168.50.0/24"],"mappings":[],"allow_public_dns":true}}`,
		},
		{
			name: "unknown nested mapping field",
			data: `{"type":"config.sync","id":"cfg-1","ingress_contract":{"version":1,"ready":true,"ipv4_address":"172.31.10.2","ipv6_address":"","client_cidrs":["192.168.50.0/24"],"mappings":[{"client_cidr":"192.168.50.0/24","proxy_name":"proxy-a","listener_name":"retired-dns-16001","listener_address":"127.0.0.1","listener_port":16001,"public_bind":true}]}}`,
		},
		{
			name: "unknown top-level instruction field",
			data: `{"type":"config.sync","id":"cfg-1","skip_ingress_attestation":true}`,
		},
		{
			name: "retired service config digest",
			data: `{"type":"config.sync","id":"cfg-1","retired_service_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
		},
		{
			name: "retired service config payload",
			data: `{"type":"config.sync","id":"cfg-1","retired_service_config":"resolver 127.0.0.1:5354"}`,
		},
		{
			name: "retired service applied digest",
			data: `{"type":"config.sync","id":"cfg-1","retired_service_applied_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
		},
		{
			name: "trailing second JSON value",
			data: `{"type":"config.sync","id":"cfg-1"} {}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response configResponse
			if err := decodeAgentWSJSONStrict([]byte(tt.data), &response); err == nil {
				t.Fatal("strict WebSocket decoder accepted ambiguous or unknown instruction data")
			}
		})
	}
}

func TestDecodeAgentWSJSONStrictRejectsRemovedServiceCommandPayload(t *testing.T) {
	var envelope struct {
		Type    string        `json:"type"`
		ID      string        `json:"id"`
		Command *agentCommand `json:"command"`
	}
	data := []byte(`{"type":"command.deliver","id":"poll-1","command":{"id":"cmd-1","type":"configure_retired_service","config":"resolver 127.0.0.1:5354","unexpected_runtime_override":true}}`)
	if err := decodeAgentWSJSONStrict(data, &envelope); err == nil {
		t.Fatal("strict WebSocket decoder accepted an unknown command instruction field")
	}
}



func TestMihomoReleaseRedirectPolicy(t *testing.T) {
	allowed := []string{
		"https://github.com/MetaCubeX/mihomo/releases/download/v1.19.20/asset.gz",
		"https://release-assets.githubusercontent.com/asset",
		"https://objects.githubusercontent.com/asset",
		"https://release-assets.githubusercontent.com:443/asset",
	}
	for _, target := range allowed {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := mihomoReleaseRedirectPolicy(req, []*http.Request{{}}); err != nil {
			t.Errorf("allowed redirect %q rejected: %v", target, err)
		}
	}
	rejected := []string{
		"http://release-assets.githubusercontent.com/asset",
		"https://evil.example/asset",
		"https://user@release-assets.githubusercontent.com/asset",
		"https://release-assets.githubusercontent.com:444/asset",
		"https://release-assets.githubusercontent.com/asset#fragment",
	}
	for _, target := range rejected {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := mihomoReleaseRedirectPolicy(req, []*http.Request{{}}); err == nil {
			t.Errorf("unsafe redirect %q accepted", target)
		}
	}
	req, err := http.NewRequest(http.MethodGet, allowed[1], nil)
	if err != nil {
		t.Fatal(err)
	}
	via := make([]*http.Request, 5)
	if err := mihomoReleaseRedirectPolicy(req, via); err == nil {
		t.Fatal("redirect chain beyond five requests must be rejected")
	}
}

func TestDownloadMihomoAssetRetriesEOF(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return nil, io.EOF
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("complete-asset")), Request: req}, nil
	})}
	var delays []time.Duration
	data, err := downloadMihomoAsset(client, newMihomoDownloadTestRequest(t), 3, func(d time.Duration) { delays = append(delays, d) })
	if err != nil {
		t.Fatalf("downloadMihomoAsset() error = %v", err)
	}
	if string(data) != "complete-asset" {
		t.Fatalf("downloaded bytes = %q", data)
	}
	if calls.Load() != 2 || len(delays) != 1 || delays[0] != time.Second {
		t.Fatalf("calls=%d delays=%v, want 2 calls and 1s backoff", calls.Load(), delays)
	}
}

func TestDownloadMihomoAssetRetriesPartialBodyEOF(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &errorAfterReader{reader: strings.NewReader("partial"), err: io.ErrUnexpectedEOF}, Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("complete")), Request: req}, nil
	})}
	data, err := downloadMihomoAsset(client, newMihomoDownloadTestRequest(t), 2, func(time.Duration) {})
	if err != nil {
		t.Fatalf("downloadMihomoAsset() error = %v", err)
	}
	if string(data) != "complete" || calls.Load() != 2 {
		t.Fatalf("data=%q calls=%d, want complete body after retry", data, calls.Load())
	}
}

func TestDownloadMihomoAssetRetries429AndHonorsRetryAfter(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			header := make(http.Header)
			header.Set("Retry-After", "3")
			return &http.Response{StatusCode: http.StatusTooManyRequests, Header: header, Body: io.NopCloser(strings.NewReader("rate limited")), Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("asset")), Request: req}, nil
	})}
	var delay time.Duration
	data, err := downloadMihomoAsset(client, newMihomoDownloadTestRequest(t), 2, func(d time.Duration) { delay = d })
	if err != nil {
		t.Fatalf("downloadMihomoAsset() error = %v", err)
	}
	if string(data) != "asset" || calls.Load() != 2 || delay != 3*time.Second {
		t.Fatalf("data=%q calls=%d delay=%s", data, calls.Load(), delay)
	}
}

func TestDownloadMihomoAssetDoesNotRetryPermanentHTTPError(t *testing.T) {
	var calls atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("not found")), Request: req}, nil
	})}
	_, err := downloadMihomoAsset(client, newMihomoDownloadTestRequest(t), 4, func(time.Duration) {})
	if err == nil || calls.Load() != 1 {
		t.Fatalf("error=%v calls=%d, want permanent HTTP error without retry", err, calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type errorAfterReader struct {
	reader io.Reader
	err error
}

func (r *errorAfterReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if err == io.EOF {
		return 0, r.err
	}
	return n, err
}

func (r *errorAfterReader) Close() error { return nil }

func newMihomoDownloadTestRequest(t *testing.T) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "https://example.invalid/asset", nil)
	if err != nil {
		t.Fatalf("create Mihomo download test request: %v", err)
	}
	return req
}

func TestMergeConfigWithCentralURLFailsClosedWhenRouteExclusionCannotBeResolved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	t.Setenv("S5M_ROUTEROS", "1")

	oldConfig := []byte(`secret: old-secret
tun:
  enable: true
dns:
  enable: true
rules:
  - MATCH,REJECT
`)
	newConfig := []byte(`secret: incoming-secret
tun:
  enable: true
dns:
  enable: true
rules:
  - MATCH,REJECT
`)
	mainPath := mihomoConfigPath()
	if err := os.WriteFile(mainPath, oldConfig, 0600); err != nil {
		t.Fatal(err)
	}

	changed, err := mergeConfigWithCentralURL(newConfig, "not a valid controller URL")
	if err == nil || changed {
		t.Fatalf("unresolvable controller route exclusion must fail closed: changed=%v err=%v", changed, err)
	}
	got, readErr := os.ReadFile(mainPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != string(oldConfig) {
		t.Fatalf("route exclusion failure replaced the active config:\\n%s", got)
	}
	if _, statErr := os.Stat(mainPath + ".tmp"); !os.IsNotExist(statErr) {
		t.Fatalf("route exclusion failure left a candidate file: stat err=%v", statErr)
	}
}

func TestMergeConfigWithCentralURLKeepsCandidateWhenManagedRouteRecordCommitFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil { t.Fatal(err) }
	fakeMihomo := filepath.Join(binDir, "mihomo")
	if err := os.WriteFile(fakeMihomo, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil { t.Fatal(err) }

	previousBinaryPathOverride := mihomoBinaryPathOverrideForTest
	mihomoBinaryPathOverrideForTest = func() string { return fakeMihomo }
	t.Cleanup(func() { mihomoBinaryPathOverrideForTest = previousBinaryPathOverride })

	oldConfig := []byte("secret: old-secret\ntun:\n  enable: true\n  route-exclude-address: []\ndns:\n  enable: true\nrules:\n  - MATCH,REJECT\n")
	newConfig := []byte("secret: incoming-secret\ntun:\n  enable: true\n  route-exclude-address: []\ndns:\n  enable: true\nrules:\n  - DOMAIN,example.test,REJECT\n  - MATCH,REJECT\n")
	mainPath := mihomoConfigPath()
	if err := os.WriteFile(mainPath, oldConfig, 0600); err != nil { t.Fatal(err) }
	if err := os.Mkdir(managedRouteCIDRsPath(), 0700); err != nil { t.Fatal(err) }

	changed, err := mergeConfigWithCentralURL(newConfig, "https://203.0.113.8")
	if err == nil || changed {
		t.Fatalf("managed route record commit failure must be reported: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(err.Error(), "保存动态主控地址记录失败") {
		t.Fatalf("unexpected error before managed route record commit: %v", err)
	}
	got, readErr := os.ReadFile(mainPath)
	if readErr != nil { t.Fatal(readErr) }
	if bytes.Equal(got, oldConfig) {
		t.Fatal("candidate config was automatically restored after managed route record failure")
	}
	if !bytes.Contains(got, []byte("DOMAIN,example.test,REJECT")) {
		t.Fatalf("candidate config was not retained: %s", got)
	}
	if _, statErr := os.Lstat(mainPath + ".previous"); !os.IsNotExist(statErr) {
		t.Fatalf("merge layer must not create previous-config restore files, stat err=%v", statErr)
	}
}

func TestMergeConfigFailsClosedWhenGeoIPBootstrapValidationFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	t.Setenv("S5M_ROUTEROS", "1")
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil { t.Fatal(err) }
	fakeMihomo := filepath.Join(binDir, "mihomo")
	script := "#!/bin/sh\necho \"can't initial GeoIP: can't download MMDB: EOF\" >&2\nexit 1\n"
	if err := os.WriteFile(fakeMihomo, []byte(script), 0700); err != nil { t.Fatal(err) }

	oldConfig := []byte(`secret: old-secret
tun:
  enable: true
dns:
  enable: true
rules:
  - MATCH,REJECT
`)
	newConfig := []byte(`secret: incoming-secret
tun:
  enable: true
dns:
  enable: true
fallback-filter:
  geoip: true
  geoip-code: CN
rules:
  - DOMAIN,example.test,REJECT
  - MATCH,REJECT
`)
	mainPath := mihomoConfigPath()
	if err := os.WriteFile(mainPath, oldConfig, 0600); err != nil { t.Fatal(err) }

	changed, err := mergeConfig(newConfig)
	if err == nil || changed {
		t.Fatalf("MMDB validation failure must fail closed: changed=%v err=%v", changed, err)
	}
	got, readErr := os.ReadFile(mainPath)
	if readErr != nil { t.Fatal(readErr) }
	if string(got) != string(oldConfig) {
		t.Fatalf("failed validation replaced the active config:\n%s", got)
	}
	if _, statErr := os.Stat(mainPath + ".tmp"); !os.IsNotExist(statErr) {
		t.Fatalf("failed validation left a candidate file: stat err=%v", statErr)
	}
}

func TestAgentConfigNotApprovedKeepsControlSessionNonFatal(t *testing.T) {
	cases := []struct {
		responseType string
		wantNonFatal bool
	}{
		{responseType: "config.not_approved", wantNonFatal: true},
		{responseType: "config.unchanged", wantNonFatal: false},
		{responseType: "config.sync", wantNonFatal: false},
		{responseType: "error", wantNonFatal: false},
	}
	for _, tc := range cases {
		t.Run(tc.responseType, func(t *testing.T) {
			if got := agentConfigResponseIsNonFatal(tc.responseType); got != tc.wantNonFatal {
				t.Fatalf("agentConfigResponseIsNonFatal(%q) = %v, want %v", tc.responseType, got, tc.wantNonFatal)
			}
		})
	}
}


func TestRunAgentWebSocketSessionKeepsSocketAfterConfigNotApproved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)

	machineCode, err := getMachineID()
	if err != nil {
		t.Fatalf("get machine ID: %v", err)
	}
	cfg := Config{
		CentralURL:  "http://127.0.0.1:1",
		Token:       "websocket-session-test-token",
		MachineCode: machineCode,
		AgentID:     "123e4567-e89b-42d3-a456-426614174100",
	}
	configBytes, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agent.json"), configBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatalf("initialize lifecycle state: %v", err)
	}

	previousGeneration := agentBindingGeneration.Load()
	previousConnected := agentConnected.Load()
	previousFailed := agentConnectionFailed.Load()
	previousAuthorized := agentAuthorizationConfirmed.Load()
	const generation = uint64(57401)
	agentBindingGeneration.Store(generation)
	agentConnected.Store(false)
	agentConnectionFailed.Store(false)
	agentAuthorizationConfirmed.Store(false)
	t.Cleanup(func() {
		agentBindingGeneration.Store(previousGeneration)
		agentConnected.Store(previousConnected)
		agentConnectionFailed.Store(previousFailed)
		agentAuthorizationConfirmed.Store(previousAuthorized)
	})

	var upgrades atomic.Int32
	var heartbeats atomic.Int32
	var commandRequests atomic.Int32
	var revocationPolls atomic.Int32
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/ws" {
			http.NotFound(w, r)
			return
		}
		upgrades.Add(1)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade websocket: %v", err)
			return
		}
		defer conn.Close()

		// The Agent publishes telemetry concurrently on this same socket.
		// Ignore telemetry frames while asserting the ordered control protocol.
		readControlMessage := func(target any) error {
			for {
				var raw map[string]json.RawMessage
				if err := conn.ReadJSON(&raw); err != nil {
					return err
				}
				var messageType string
				if err := json.Unmarshal(raw["type"], &messageType); err != nil {
					return err
				}
				if messageType == "telemetry" {
					continue
				}
				data, err := json.Marshal(raw)
				if err != nil {
					return err
				}
				return json.Unmarshal(data, target)
			}
		}

		if err := conn.WriteJSON(map[string]any{
			"type": "welcome", "protocol": 1, "heartbeat_interval_sec": 5,
		}); err != nil {
			t.Errorf("write welcome: %v", err)
			return
		}

		for cycle := 0; cycle < 2; cycle++ {
			var heartbeat struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			}
			if err := readControlMessage(&heartbeat); err != nil {
				t.Errorf("read heartbeat cycle %d: %v", cycle+1, err)
				return
			}
			if heartbeat.Type != "heartbeat" || heartbeat.ID == "" {
				t.Errorf("unexpected heartbeat: %+v", heartbeat)
				return
			}
			heartbeats.Add(1)
			if err := conn.WriteJSON(map[string]any{
				"type": "heartbeat.ack", "id": heartbeat.ID, "ok": true,
			}); err != nil {
				t.Errorf("write heartbeat ack: %v", err)
				return
			}

			var configRequest struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			}
			if err := readControlMessage(&configRequest); err != nil {
				t.Errorf("read config request cycle %d: %v", cycle+1, err)
				return
			}
			if configRequest.Type != "config.request" || configRequest.ID == "" {
				t.Errorf("unexpected config request: %+v", configRequest)
				return
			}
			if err := conn.WriteJSON(map[string]any{
				"type": "config.not_approved", "id": configRequest.ID,
				"code": "apply_required", "message": "No approved policy is available",
			}); err != nil {
				t.Errorf("write config.not_approved: %v", err)
				return
			}

			var commandRequest struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			}
			if err := readControlMessage(&commandRequest); err != nil {
				t.Errorf("read command request cycle %d: %v", cycle+1, err)
				return
			}
			if commandRequest.Type != "command.request" || commandRequest.ID == "" {
				t.Errorf("unexpected command request: %+v", commandRequest)
				return
			}
			commandRequests.Add(1)
			if err := conn.WriteJSON(map[string]any{
				"type": "command.none", "id": commandRequest.ID,
			}); err != nil {
				t.Errorf("write command.none: %v", err)
				return
			}

			var poll struct {
				Type            string `json:"type"`
				ProtocolVersion int    `json:"protocol_version"`
				ID              string `json:"id"`
			}
			if err := readControlMessage(&poll); err != nil {
				t.Errorf("read revocation poll cycle %d: %v", cycle+1, err)
				return
			}
			if poll.Type != "authorization_revocation.poll" || poll.ProtocolVersion != 2 || poll.ID == "" {
				t.Errorf("unexpected revocation poll: %+v", poll)
				return
			}
			revocationPolls.Add(1)
			if err := conn.WriteJSON(map[string]any{
				"type": "authorization_revocation.none", "protocol_version": 2,
				"id": poll.ID, "agent_id": cfg.AgentID, "machine_code": machineCode,
			}); err != nil {
				t.Errorf("write revocation poll response: %v", err)
				return
			}
		}
	}))
	defer server.Close()

	cfg.CentralURL = server.URL
	// Keep the persisted binding URL identical to the live session URL: the
	// authenticated revocation poll verifies this binding before persisting identity.
	configBytes, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "agent.json"), configBytes, 0600); err != nil {
		t.Fatal(err)
	}
	sessionErr := runAgentWebSocketSession(cfg, generation)
	if sessionErr == nil {
		t.Fatal("session should stop after the test server closes the socket")
	}
	if got := upgrades.Load(); got != 1 {
		t.Fatalf("WebSocket upgrades = %d, want exactly 1 persistent connection", got)
	}
	if got := heartbeats.Load(); got != 2 {
		t.Fatalf("heartbeats = %d, want 2 on the same socket", got)
	}
	if got := commandRequests.Load(); got != 2 {
		t.Fatalf("command requests = %d, want 2 after config.not_approved", got)
	}
	if got := revocationPolls.Load(); got != 2 {
		t.Fatalf("revocation polls = %d, want 2 after config.not_approved", got)
	}
	if !agentAuthorizationConfirmed.Load() {
		t.Fatal("successful heartbeat acknowledgements must preserve authorization confirmation")
	}
}
func testContainsStringValue(values []interface{}, want string) bool {
	for _, value := range values {
		if text, ok := value.(string); ok && text == want {
			return true
		}
	}
	return false
}


func TestRouterOSRouteNormalizationDoesNotResolveControllerForDisabledTUN(t *testing.T) {
	t.Setenv("S5M_ROUTEROS", "1")
	t.Setenv("MIHOMO_HOME", t.TempDir())

	cfg := map[string]interface{}{
		"rules": []interface{}{"MATCH,REJECT"},
		"dns":   map[string]interface{}{},
		"tun": map[string]interface{}{
			"enable": false,
			"route-exclude-address":  []interface{}{"192.0.2.10/32"},
			"route-exclude-address6": []interface{}{"2001:db8::10/128"},
		},
	}
	// An invalid controller URL would fail immediately if the Linux-only
	// automatic-route exclusion path attempted to resolve it. RouterOS keeps
	// Mihomo auto-route disabled and leaves control-plane egress on the VETH.
	cidrs, changed, err := setCentralRouteExclusions(cfg, "not a valid controller URL")
	if err != nil {
		t.Fatalf("RouterOS normalization unexpectedly required controller DNS: %v", err)
	}
	if len(cidrs) != 0 {
		t.Fatalf("RouterOS managed controller CIDRs = %#v, want none", cidrs)
	}
	if !changed {
		t.Fatal("stale RouterOS TUN route exclusions should be removed")
	}
	tun := cfg["tun"].(map[string]interface{})
	for _, key := range []string{"route-exclude-address", "route-exclude-address6"} {
		if _, exists := tun[key]; exists {
			t.Fatalf("RouterOS config retained Linux-only %s: %#v", key, tun[key])
		}
	}
	if got := readManagedRouteCIDRs(); len(got) != 0 {
		t.Fatalf("RouterOS route journal = %#v, want empty", got)
	}
}


func TestMihomoConfigValidationHonorsContextCancellation(t *testing.T) {
	original := runMihomoBinaryCommandContext
	runMihomoBinaryCommandContext = func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return []byte("validation cancelled"), ctx.Err()
	}
	defer func() { runMihomoBinaryCommandContext = original }()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := validateMihomoConfigWithContext(ctx, "/bin/false", "/tmp/candidate.yaml")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("validation error = %v, want context deadline exceeded", err)
	}
}

func TestMihomoConfigApplyLockWaitCanBeCancelled(t *testing.T) {
	mihomoConfigApplyMu.Lock()
	defer mihomoConfigApplyMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := lockMihomoConfigApply(ctx)
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lock wait error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Mihomo config lock wait did not honor cancellation")
	}
}

func TestAgentRouteRefreshLoopExitsWhenSessionContextIsCancelled(t *testing.T) {
	mihomoConfigApplyMu.Lock()
	defer mihomoConfigApplyMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAgentRouteRefreshLoop(ctx, "https://controller.invalid", time.Hour)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("route refresh goroutine did not exit after session cancellation while waiting for the config lock")
	}
}


func TestEnsureV2NetDNSBootstrapMigratesEncryptedUpstreamsFailClosed(t *testing.T) {
	cases := []struct {
		name string
		dns map[string]interface{}
	}{
		{name:"ordinary DoH",dns:map[string]interface{}{"nameserver":[]interface{}{"https://dns.example/dns-query"}}},
		{name:"policy DoT",dns:map[string]interface{}{"nameserver-policy":map[string]interface{}{"geosite:cn":[]interface{}{"tls://1.1.1.1"}}}},
		{name:"bootstrap DoT",dns:map[string]interface{}{"default-nameserver":[]interface{}{"tls://223.5.5.5"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			cfg:=map[string]interface{}{"dns":tc.dns}
			changed,err:=ensureV2NetDNSBootstrap(cfg)
			if err!=nil{t.Fatalf("legacy encrypted DNS must be normalized without blocking startup: %v",err)}
			if !changed{t.Fatal("legacy encrypted DNS should trigger a migration")}
			encoded,err:=yaml.Marshal(cfg)
			if err!=nil{t.Fatal(err)}
			for _,scheme:=range []string{"https://","tls://","quic://"}{
				if strings.Contains(string(encoded),scheme){t.Fatalf("encrypted DNS remained after migration: %s",encoded)}
			}
			dns:=cfg["dns"].(map[string]interface{})
			if got:=fmt.Sprint(dns["default-nameserver"]);got!="[223.5.5.5 223.6.6.6]"{t.Fatalf("plaintext bootstrap defaults=%s",got)}
			if got:=fmt.Sprint(dns["proxy-server-nameserver"]);got!="[223.5.5.5 223.6.6.6]"{t.Fatalf("plaintext proxy bootstrap defaults=%s",got)}
		})
	}
}
