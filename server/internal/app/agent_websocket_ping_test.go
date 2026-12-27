package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWebSocketHeartbeatWindowBoundsStaleSessions(t *testing.T) {
	if agentWSPingInterval != 30*time.Second {
		t.Fatalf("Agent WebSocket ping interval=%s, want 30s", agentWSPingInterval)
	}
	if agentWSHeartbeatTTL < 4*agentWSPingInterval || agentWSHeartbeatTTL > 5*agentWSPingInterval {
		t.Fatalf("Agent WebSocket heartbeat TTL=%s, want 4–5 ping intervals", agentWSHeartbeatTTL)
	}
}

func TestAgentWebSocketPingLoopSendsPingAndStopsOnCancellation(t *testing.T) {
	pingReceived := make(chan struct{}, 1)
	serverConnReady := make(chan *websocket.Conn, 1)
	serverLoopDone := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := agentWSUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnReady <- conn
		<-ctx.Done()
		_ = conn.Close()
	}))
	defer server.Close()

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer clientConn.Close()
	serverConn := <-serverConnReady

	clientConn.SetPingHandler(func(string) error {
		select {
		case pingReceived <- struct{}{}:
		default:
		}
		return nil
	})
	go func() {
		runAgentWSPingLoop(ctx, serverConn, "ping-test", 10*time.Millisecond)
		close(serverLoopDone)
	}()
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		_ = clientConn.SetReadDeadline(time.Now().Add(time.Second))
		for {
			if _, _, readErr := clientConn.ReadMessage(); readErr != nil {
				return
			}
		}
	}()

	select {
	case <-pingReceived:
	case <-time.After(time.Second):
		t.Fatal("Agent WebSocket ping was not received")
	}

	cancel()
	select {
	case <-serverLoopDone:
	case <-time.After(time.Second):
		t.Fatal("Agent WebSocket ping loop did not stop after cancellation")
	}
	select {
	case <-readerDone:
	case <-time.After(time.Second):
		t.Fatal("test WebSocket reader did not stop after peer close")
	}
}
