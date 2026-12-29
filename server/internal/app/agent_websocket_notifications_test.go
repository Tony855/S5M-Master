package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSignalAgentWSConfigAvailableCoalescesPerCurrentSession(t *testing.T) {
	current := &agentWSConnection{configWake: make(chan struct{}, 1)}
	app := &App{agentWSConnections: map[string]*agentWSConnection{"node-a": current}}
	app.signalAgentWSConfigAvailable("node-a")
	app.signalAgentWSConfigAvailable("node-a")
	if got := len(current.configWake); got != 1 {
		t.Fatalf("config wake queue should coalesce duplicate hints; got %d", got)
	}
	app.signalAgentWSConfigAvailable("missing")
	if got := len(current.configWake); got != 1 {
		t.Fatalf("unknown Agent signal changed current session queue; got %d", got)
	}
}


func TestAgentWSConfigNotificationLoopStopsWhenSessionCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	session := &agentWSConnection{
		machineCode: "node-a",
		configWake: make(chan struct{}, 1),
		heartbeatReady: make(chan struct{}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		(&App{}).runAgentWSConfigNotificationLoop(ctx, session)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("config notification worker did not stop after session cancellation")
	}
}

func TestAgentWebSocketConfigAvailableAfterHeartbeatAndOnReconnect(t *testing.T) {
	app, machineCode, token := websocketTestApp(t)
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatalf("save approved Agent config: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	dial := func() *websocket.Conn {
		t.Helper()
		header := http.Header{}
		header.Set("Authorization", "Bearer "+token)
		conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], header)
		if err != nil { t.Fatalf("dial Agent control socket: %v", err) }
		_ = conn.SetReadDeadline(time.Now().Add(3*time.Second))
		var welcome map[string]any
		if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
			conn.Close()
			t.Fatalf("read Agent welcome: %#v err=%v", welcome, err)
		}
		return conn
	}
	sendHeartbeat := func(conn *websocket.Conn, id string) (map[string]any, map[string]any) {
		t.Helper()
		status := map[string]any{
			"mihomo_version":"v1.19.33", "mihomo_healthy":true,
			"upload_total":float64(12), "download_total":float64(34),
			"upload_speed":float64(1), "download_speed":float64(2),
			"connections":float64(3), "config_sha256":strings.Repeat("a",64), "last_error":"",
			"agent_lifecycle_state_known":true, "agent_lifecycle_mode":"bootstrap_direct",
			"agent_lifecycle_generation":uint64(0), "agent_lifecycle_applied_generation":uint64(0),
			"agent_lifecycle_acknowledged_generation":uint64(0), "agent_lifecycle_activated_generation":uint64(0),
			"agent_failed_apply_generation":uint64(0), "agent_failed_apply_receipt_pending":false,
			"runtime_platform":"linux_container", "tun_supported":true,
		}
		if err := conn.WriteJSON(map[string]any{"type":"heartbeat","id":id,"status":status}); err != nil {
			t.Fatalf("send first heartbeat: %v", err)
		}
		var earlyHint map[string]any
		for {
			var message map[string]any
			if err := conn.ReadJSON(&message); err != nil { t.Fatalf("read heartbeat exchange: %v", err) }
			if message["type"] == "heartbeat.ack" && message["id"] == id && message["ok"] == true {
				return message, earlyHint
			}
			if message["type"] == "error" {
				t.Fatalf("Master rejected first heartbeat: %#v", message)
			}
			if message["type"] == "config.available" {
				earlyHint = message
				continue
			}
			t.Fatalf("unexpected frame during heartbeat exchange: %#v", message)
		}
	}
	readHint := func(conn *websocket.Conn) map[string]any {
		t.Helper()
		var hint map[string]any
		if err := conn.ReadJSON(&hint); err != nil { t.Fatalf("read config.available hint: %v", err) }
		if hint["type"] != "config.available" || hint["yaml"] != nil {
			t.Fatalf("notification must be a lightweight hint without YAML: %#v", hint)
		}
		return hint
	}

	first := dial()
	// A prior session's fresh last-seen timestamp must not mark this replacement
	// socket ready before its own first heartbeat has been persisted.
	app.agentWSMu.Lock()
	firstSession := app.agentWSConnections[machineCode]
	app.agentWSMu.Unlock()
	if firstSession == nil { first.Close(); t.Fatal("authenticated Agent session was not registered") }
	select {
	case <-firstSession.heartbeatReady:
		first.Close()
		t.Fatal("replacement session became ready before its first heartbeat")
	default:
	}
	_, firstHint := sendHeartbeat(first, "notify-hb-1")
	select {
	case <-firstSession.heartbeatReady:
	case <-time.After(time.Second):
		first.Close()
		t.Fatal("session was not marked ready after durable heartbeat")
	}
	if firstHint != nil { first.Close(); t.Fatalf("unexpected hint before Apply snapshot creation: %#v", firstHint) }
	snapshot, err := app.createAgentApplySnapshot(context.Background(), machineCode, "notify-online-apply")
	if err != nil { first.Close(); t.Fatalf("create immutable Apply snapshot: %v", err) }
	app.signalAgentWSConfigAvailable(machineCode)
	hint := readHint(first)
	if hint["request_id"] != snapshot.RequestID || hint["config_generation"] != float64(snapshot.Generation) || hint["sha256"] != snapshot.SHA256 {
		first.Close()
		t.Fatalf("online notification does not match persisted snapshot: hint=%#v snapshot=%+v", hint, snapshot)
	}
	first.Close()

	second := dial()
	_, reconnectHint := sendHeartbeat(second, "notify-hb-2")
	if reconnectHint == nil { reconnectHint = readHint(second) }
	if reconnectHint["request_id"] != snapshot.RequestID || reconnectHint["config_generation"] != float64(snapshot.Generation) || reconnectHint["sha256"] != snapshot.SHA256 {
		second.Close()
		t.Fatalf("reconnect notification does not reconcile the pending snapshot: hint=%#v snapshot=%+v", reconnectHint, snapshot)
	}
	second.Close()
}
