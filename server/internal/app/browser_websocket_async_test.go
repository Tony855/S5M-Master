package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestBrowserRPCDispatchKeepsWebSocketReadLoopResponsive(t *testing.T) {
	serverConnReady := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := browserEventsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnReady <- conn
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer server.Close()

	origin := "http" + server.URL[len("http"):]
	clientConn, response, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):]+"/", http.Header{"Origin": []string{origin}})
	if err != nil {
		t.Fatalf("dial test WebSocket: response=%v err=%v", response, err)
	}
	defer clientConn.Close()
	serverConn := <-serverConnReady
	defer serverConn.Close()

	pongReceived := make(chan struct{}, 1)
	clientConn.SetPongHandler(func(string) error {
		select {
		case pongReceived <- struct{}{}:
		default:
		}
		return nil
	})
	resultReceived := make(chan map[string]any, 1)
	readErrors := make(chan error, 1)
	go func() {
		for {
			_, payload, readErr := clientConn.ReadMessage()
			if readErr != nil {
				readErrors <- readErr
				return
			}
			var result map[string]any
			if json.Unmarshal(payload, &result) == nil && result["type"] == "request.result" {
				resultReceived <- result
				return
			}
		}
	}()

	started := make(chan struct{})
	release := make(chan struct{})
	slots := make(chan struct{}, 1)
	dispatchStarted := time.Now()
	rpcCtx, cancelRPC := context.WithCancel(context.Background())
	defer cancelRPC()
	serverClient := &browserEventClient{
		conn: serverConn, username: "test-admin", ctx: rpcCtx,
		rpcQueue: make(chan browserRPCJob, 8),
	}
	app := &App{}
	go app.runBrowserRPCWorker(serverClient, slots)
	app.enqueueBrowserRPC(serverClient, "slow-rpc", "monitor.overview.get", func(ctx context.Context) {
		close(started)
		<-release
		_ = serverClient.writeJSON(map[string]any{
			"type": "request.result", "request_id": "slow-rpc", "ok": true,
			"data": map[string]string{"state": "ready"},
		})
	})
	secondStarted := make(chan struct{})
	app.enqueueBrowserRPC(serverClient, "next-rpc", "agents.list.get", func(ctx context.Context) {
		close(secondStarted)
	})
	if elapsed := time.Since(dispatchStarted); elapsed > 100*time.Millisecond {
		t.Fatalf("dispatch blocked for %s; want immediate return", elapsed)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("snapshot handler did not start")
	}

	select {
	case <-secondStarted:
		t.Fatal("per-connection RPC worker ran a later request before the active request finished")
	case <-time.After(50 * time.Millisecond):
		// Later RPC remains queued while the active handler is blocked.
	}

	if err := clientConn.WriteControl(websocket.PingMessage, []byte("probe"), time.Now().Add(time.Second)); err != nil {
		t.Fatalf("send ping while snapshot is blocked: %v", err)
	}
	select {
	case <-pongReceived:
		// The socket read side can continue processing control frames.
	case err := <-readErrors:
		t.Fatalf("read WebSocket while snapshot is blocked: %v", err)
	case <-time.After(time.Second):
		t.Fatal("Pong was not received while the snapshot handler was blocked")
	}

	close(release)
	select {
	case result := <-resultReceived:
		if result["request_id"] != "slow-rpc" || result["ok"] != true {
			t.Fatalf("unexpected snapshot response: %#v", result)
		}
	case err := <-readErrors:
		t.Fatalf("read snapshot result: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("snapshot result was not delivered")
	}
	select {
	case <-secondStarted:
		// The next request starts after the first result has been written.
	case <-time.After(time.Second):
		t.Fatal("queued request did not start after the previous request completed")
	}
}

func TestBrowserRPCWorkerCancelsActiveAndDropsQueuedWorkOnDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := &browserEventClient{
		ctx: ctx,
		rpcQueue: make(chan browserRPCJob, 8),
	}
	app := &App{}
	slots := make(chan struct{}, 1)
	started := make(chan struct{})
	activeCanceled := make(chan struct{})
	queuedRan := make(chan struct{}, 1)

	app.enqueueBrowserRPC(client, "active", "system.logs.get", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(activeCanceled)
	})
	app.enqueueBrowserRPC(client, "queued", "agents.list.get", func(ctx context.Context) {
		queuedRan <- struct{}{}
	})
	go app.runBrowserRPCWorker(client, slots)

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("active RPC did not start")
	}
	cancel()
	select {
	case <-activeCanceled:
	case <-time.After(time.Second):
		t.Fatal("active RPC context was not cancelled after disconnect")
	}
	select {
	case <-queuedRan:
		t.Fatal("queued RPC ran after the connection was cancelled")
	case <-time.After(100 * time.Millisecond):
		// Queued work was discarded when the connection closed.
	}
}

func TestBrowserWebSocketConnectionSlotsAreBounded(t *testing.T) {
	slots := make(chan struct{}, 2)
	if !tryAcquireBrowserEventsConnectionSlot(slots) {
		t.Fatal("first WebSocket connection slot should be available")
	}
	if !tryAcquireBrowserEventsConnectionSlot(slots) {
		t.Fatal("second WebSocket connection slot should be available")
	}
	if tryAcquireBrowserEventsConnectionSlot(slots) {
		t.Fatal("connection slot acquisition should fail at the configured limit")
	}

	<-slots
	if !tryAcquireBrowserEventsConnectionSlot(slots) {
		t.Fatal("released WebSocket connection slot should be reusable")
	}
}
