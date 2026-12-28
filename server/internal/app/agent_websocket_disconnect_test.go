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

// A peer disconnect does not reliably cancel the HTTP request context after
// WebSocket upgrade. Verify the bounded heartbeat DB operation still releases
// the per-Agent lock so a later lifecycle operation cannot remain blocked.
func TestAgentWebSocketDisconnectDuringDatabaseWaitReleasesAgentLock(t *testing.T) {
	app, code, token := websocketTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
	if err != nil {
		t.Fatalf("dial authenticated Agent WebSocket: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil || welcome["type"] != "welcome" {
		t.Fatalf("read welcome: payload=%#v err=%v", welcome, err)
	}

	app.store.db.SetMaxOpenConns(1)
	waitCountBefore := app.store.db.Stats().WaitCount
	tx, err := app.store.db.Begin()
	if err != nil {
		t.Fatalf("hold the only database connection: %v", err)
	}
	defer tx.Rollback()

	status := map[string]any{
		"mihomo_version": "disconnect-db-wait-test",
		"mihomo_healthy": true,
		"upload_total": float64(1),
		"download_total": float64(2),
		"upload_speed": float64(3),
		"download_speed": float64(4),
		"connections": float64(1),
		"config_sha256": strings.Repeat("a", 64),
		"last_error": "",
		"traffic_error": "",
		"connections_error": "",
	}
	if err := conn.WriteJSON(map[string]any{"type": "heartbeat", "id": "disconnect-db-wait", "status": status}); err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}

	waitDeadline := time.Now().Add(2 * time.Second)
	for app.store.db.Stats().WaitCount <= waitCountBefore {
		if time.Now().After(waitDeadline) {
			t.Fatal("heartbeat did not enter the blocked database-pool wait")
		}
		time.Sleep(time.Millisecond)
	}

	// Closing the peer while the handler is blocked is the condition under test.
	_ = conn.Close()

	// The handler's 10-second DB deadline must release the per-Agent lock even
	// when the upgraded request context is not cancelled by the peer close.
	unlockCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	unlock, err := app.lockAgentWSCommandContext(unlockCtx, code)
	if err != nil {
		t.Fatalf("Agent lock remained held after disconnected heartbeat DB timeout: %v", err)
	}
	unlock()

	if err := tx.Rollback(); err != nil {
		t.Fatalf("release held database connection: %v", err)
	}
}


// Closing or superseding an upgraded Agent socket must cancel its session
// context as well as closing the network connection. This interrupts bounded
// PostgreSQL work that otherwise outlives a peer disconnect.
func TestCloseWebSocketsCancelsAgentSessionContext(t *testing.T) {
	app := &App{}
	ctx, cancel := context.WithCancel(context.Background())
	app.agentWSPending = map[*agentWSConnection]struct{}{
		{cancel: cancel, machineCode: "agent-test"}: {},
	}
	app.CloseWebSockets("test shutdown")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("Agent WebSocket session context was not cancelled")
	}
}


// A WebSocket that has upgraded but is still waiting for the per-Agent command
// lock must be included in shutdown cancellation and release its lock waiter.
func TestCloseWebSocketsCancelsPendingAgentSessionWaitingForCommandLock(t *testing.T) {
	app, code, token := websocketTestApp(t)
	unlock := app.lockAgentWSCommand(code)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()
	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
	if err != nil { unlock(); t.Fatalf("dial Agent WebSocket: %v", err) }
	defer conn.Close()

	deadline := time.Now().Add(2 * time.Second)
	for {
		app.agentWSMu.Lock()
		pending := len(app.agentWSPending)
		app.agentWSMu.Unlock()
		if pending > 0 { break }
		if time.Now().After(deadline) {
			unlock()
			t.Fatal("upgraded Agent connection was not registered as pending")
		}
		time.Sleep(time.Millisecond)
	}

	app.CloseWebSockets("test shutdown while waiting for Agent lock")
	unlock()
	deadline = time.Now().Add(2 * time.Second)
	for {
		app.agentWSMu.Lock()
		pending := len(app.agentWSPending)
		active := len(app.agentWSConnections)
		app.agentWSMu.Unlock()
		if pending == 0 && active == 0 { break }
		if time.Now().After(deadline) {
			t.Fatalf("pending Agent session did not exit: pending=%d active=%d", pending, active)
		}
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	unlockAgain, err := app.lockAgentWSCommandContext(ctx, code)
	if err != nil { t.Fatalf("cancelled pending session retained per-Agent command lock: %v", err) }
	unlockAgain()
}


func TestAgentWebSocketClosesUpgradeRegisteredDuringRestore(t *testing.T) {
	app, _, token := websocketTestApp(t)
	// The router's initial gate check has already passed in the race being
	// modeled. Restore raises its flag after that check but before the upgraded
	// socket is inserted into the pending-session registry.
	app.storeRestoreInProgress.Store(true)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
	if err != nil {
		t.Fatalf("upgrade racing restore: response=%v err=%v", response, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("Agent WebSocket remained open after the restore gate was raised during registration")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		app.agentWSMu.Lock()
		pending, active := len(app.agentWSPending), len(app.agentWSConnections)
		app.agentWSMu.Unlock()
		if pending == 0 && active == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	app.agentWSMu.Lock()
	defer app.agentWSMu.Unlock()
	t.Fatalf("restore-racing Agent session was not cleaned up: pending=%d active=%d", len(app.agentWSPending), len(app.agentWSConnections))
}


func TestAgentWebSocketClosesUpgradeRegisteredDuringShutdown(t *testing.T) {
	app, _, token := websocketTestApp(t)
	// Model a shutdown signal arriving after the router admitted the request
	// but before the upgraded connection enters the pending-session registry.
	app.webSocketsClosing.Store(true)
	server := httptest.NewServer(http.HandlerFunc(app.handleAgentWebSocket))
	defer server.Close()

	header := http.Header{}
	header.Set("Authorization", "Bearer "+token)
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), header)
	if err != nil {
		t.Fatalf("upgrade racing shutdown: response=%v err=%v", response, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("Agent WebSocket remained open after shutdown admission was closed")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		app.agentWSMu.Lock()
		pending, active := len(app.agentWSPending), len(app.agentWSConnections)
		app.agentWSMu.Unlock()
		if pending == 0 && active == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	app.agentWSMu.Lock()
	defer app.agentWSMu.Unlock()
	t.Fatalf("shutdown-racing Agent session was not cleaned up: pending=%d active=%d", len(app.agentWSPending), len(app.agentWSConnections))
}
