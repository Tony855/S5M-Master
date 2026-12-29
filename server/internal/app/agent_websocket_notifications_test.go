package app

import (
	"context"
	"errors"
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


func TestAgentWSConfigNotificationLoopRecoversAfterTransientDatabaseFailure(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	app.agentWSMu.Lock()
	if app.agentWSConnections == nil {
		app.agentWSConnections = make(map[string]*agentWSConnection)
	}
	app.agentWSMu.Unlock()
	if err := app.store.SaveNodeConfig(machineCode, "mixed-port: 7890\n"); err != nil {
		t.Fatalf("save approved Agent config: %v", err)
	}
	snapshot, err := app.createAgentApplySnapshot(context.Background(), machineCode, "notify-periodic-retry")
	if err != nil { t.Fatalf("create immutable Apply snapshot: %v", err) }

	serverConnCh := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverConn, upgradeErr := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if upgradeErr != nil { return }
		serverConnCh <- serverConn
		defer serverConn.Close()
		<-r.Context().Done()
	}))
	defer server.Close()
	wsURL := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil { t.Fatalf("dial notification test socket: %v", err) }
	defer conn.Close()
	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("notification test server did not expose its WebSocket connection")
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	ready := make(chan struct{})
	close(ready)
	session := &agentWSConnection{conn: serverConn, machineCode: machineCode, configWake: make(chan struct{}, 1), heartbeatReady: ready}
	app.agentWSMu.Lock()
	app.agentWSConnections[machineCode] = session
	app.agentWSMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	attempts := make(chan int, 4)
	attempt := 0
	notify := func(notifyCtx context.Context, current *agentWSConnection) error {
		attempt++
		attempts <- attempt
		if attempt == 1 {
			if _, err := app.store.db.Exec("ALTER TABLE agent_apply_transactions RENAME TO agent_apply_transactions_notification_fault"); err != nil {
				return err
			}
			_, notifyErr := app.sendAgentWSConfigAvailable(notifyCtx, current)
			_, restoreErr := app.store.db.Exec("ALTER TABLE agent_apply_transactions_notification_fault RENAME TO agent_apply_transactions")
			if restoreErr != nil {
				return restoreErr
			}
			if notifyErr == nil {
				return errors.New("expected transient PostgreSQL snapshot lookup failure")
			}
			return notifyErr
		}
		return app.sendAgentWSConfigAvailable(notifyCtx, current)
	}
	go func() {
		defer close(done)
		app.runAgentWSConfigNotificationLoopWithNotifier(ctx, session, 25*time.Millisecond, notify)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second): t.Fatal("notification retry worker did not stop")
		}
	}()

	session.configWake <- struct{}{}
	for want := 1; want <= 2; want++ {
		select {
		case got := <-attempts:
			if got != want {
				t.Fatalf("notification attempt = %d, want %d", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("notification attempt %d did not occur after transient database failure", want)
		}
	}
	for i := 0; i < 1; i++ {
		var hint struct {
			Type string `json:"type"`
			RequestID string `json:"request_id"`
			Generation uint64 `json:"config_generation"`
			SHA256 string `json:"sha256"`
		}
		if err := conn.ReadJSON(&hint); err != nil { t.Fatalf("read notification %d: %v", i+1, err) }
		if hint.Type != "config.available" || hint.RequestID != snapshot.RequestID ||
			hint.Generation != snapshot.Generation || hint.SHA256 != snapshot.SHA256 {
			t.Fatalf("retry notification %d does not match durable snapshot: %#v", i+1, hint)
		}
	}
}

func TestAgentWSConfigNotificationRejectsSupersededSession(t *testing.T) {
	app, machineCode, _ := websocketTestApp(t)
	app.agentWSMu.Lock()
	if app.agentWSConnections == nil {
		app.agentWSConnections = make(map[string]*agentWSConnection)
	}
	app.agentWSMu.Unlock()
	serverConnCh := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverConn, upgradeErr := (&websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}).Upgrade(w, r, nil)
		if upgradeErr != nil { return }
		serverConnCh <- serverConn
		defer serverConn.Close()
		<-r.Context().Done()
	}))
	defer server.Close()
	wsURL := "ws" + server.URL[len("http"):]
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil { t.Fatalf("dial stale-session test socket: %v", err) }
	defer conn.Close()
	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("stale-session test server did not expose its WebSocket connection")
	}

	stale := &agentWSConnection{conn: serverConn, machineCode: machineCode}
	current := &agentWSConnection{machineCode: machineCode}
	app.agentWSMu.Lock()
	app.agentWSConnections[machineCode] = current
	app.agentWSMu.Unlock()

	err = app.sendAgentWSConfigAvailable(context.Background(), stale)
	if err == nil || !strings.Contains(err.Error(), "superseded") {
		t.Fatalf("stale session should be fenced before notification, got %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, _, readErr := conn.ReadMessage(); readErr == nil {
		t.Fatal("superseded session unexpectedly received a notification")
	}
}
