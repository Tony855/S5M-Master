package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/bcrypt"
)

func TestBrowserRPCReadRequestsRunConcurrentlyAndKeepWebSocketReadLoopResponsive(t *testing.T) {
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
	deadlineSeen := make(chan time.Time, 1)
	slots := make(chan struct{}, 2)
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
		deadline, ok := ctx.Deadline()
		if !ok {
			deadlineSeen <- time.Time{}
		} else {
			deadlineSeen <- deadline
		}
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
	case deadline := <-deadlineSeen:
		remaining := time.Until(deadline)
		if deadline.IsZero() || remaining <= browserEventsRPCTimeout-time.Second || remaining > browserEventsRPCTimeout {
			t.Fatalf("browser RPC deadline remaining=%s, want a deadline within %s", remaining, browserEventsRPCTimeout)
		}
	case <-time.After(time.Second):
		t.Fatal("browser RPC did not expose its operation deadline")
	}

	select {
	case <-secondStarted:
		// A later explicitly read-only snapshot may run beside the active read.
	case err := <-readErrors:
		t.Fatalf("read WebSocket while snapshot is blocked: %v", err)
	case <-time.After(time.Second):
		t.Fatal("later read-only RPC was blocked behind an active read")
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
}

func TestBrowserRPCWritesFormBarriersBetweenConcurrentReads(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &browserEventClient{ctx: ctx, rpcQueue: make(chan browserRPCJob, 8)}
	app := &App{}
	slots := make(chan struct{}, 4)

	firstReadStarted := make(chan struct{})
	releaseFirstRead := make(chan struct{})
	writeStarted := make(chan struct{})
	releaseWrite := make(chan struct{})
	secondReadStarted := make(chan struct{})

	app.enqueueBrowserRPC(client, "read-before", "monitor.overview.get", func(context.Context) {
		close(firstReadStarted)
		<-releaseFirstRead
	})
	app.enqueueBrowserRPC(client, "write", "proxy.save", func(context.Context) {
		close(writeStarted)
		<-releaseWrite
	})
	app.enqueueBrowserRPC(client, "read-after", "agents.list.get", func(context.Context) {
		close(secondReadStarted)
	})
	go app.runBrowserRPCWorker(client, slots)

	select {
	case <-firstReadStarted:
	case <-time.After(time.Second):
		t.Fatal("first read did not start")
	}
	select {
	case <-writeStarted:
		t.Fatal("write crossed an earlier in-flight read")
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseFirstRead)
	select {
	case <-writeStarted:
	case <-time.After(time.Second):
		t.Fatal("write did not start after earlier reads completed")
	}
	select {
	case <-secondReadStarted:
		t.Fatal("later read crossed an in-flight write barrier")
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseWrite)
	select {
	case <-secondReadStarted:
	case <-time.After(time.Second):
		t.Fatal("later read did not start after the write completed")
	}
	cancel()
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
	app.enqueueBrowserRPC(client, "queued", "proxy.save", func(ctx context.Context) {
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

func TestBrowserRPCNeverReturningHandlersStayBoundedAndDisconnectConverges(t *testing.T) {
	readGlobalSlots := make(chan struct{}, 2)
	writeGlobalSlots := make(chan struct{}, 1)

	stuckCtx, cancelStuck := context.WithCancel(context.Background())
	stuckClient := &browserEventClient{ctx: stuckCtx, rpcQueue: make(chan browserRPCJob, 8)}
	stuckApp := &App{}
	var started atomic.Int32
	releaseHandlers := make(chan struct{})
	handlersReturned := make(chan struct{}, 2)
	handlerStarted := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		stuckApp.enqueueBrowserRPC(stuckClient, "stuck-"+string(rune('1'+i)), "monitor.overview.get", func(context.Context) {
			if started.Add(1) == 2 {
				close(handlerStarted)
			}
			<-releaseHandlers // Deliberately ignores context cancellation.
			handlersReturned <- struct{}{}
		})
	}
	sameClientWriteRan := make(chan struct{}, 1)
	stuckApp.enqueueBrowserRPC(stuckClient, "write-behind-stuck-reads", "proxy.save", func(context.Context) {
		sameClientWriteRan <- struct{}{}
	})
	stuckWorkerDone := make(chan struct{})
	go func() {
		stuckApp.runBrowserRPCWorkerWithSlots(stuckClient, readGlobalSlots, writeGlobalSlots)
		close(stuckWorkerDone)
	}()
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		cancelStuck()
		close(releaseHandlers)
		t.Fatal("the two admitted handlers did not start")
	}
	deadline := time.Now().Add(time.Second)
	for len(readGlobalSlots) != cap(readGlobalSlots) {
		if time.Now().After(deadline) {
			cancelStuck()
			close(releaseHandlers)
			t.Fatalf("global read pool occupancy=%d, want bounded capacity %d", len(readGlobalSlots), cap(readGlobalSlots))
		}
		time.Sleep(time.Millisecond)
	}

	// Connection-owned loops must stop promptly even though the handlers above
	// deliberately refuse to observe cancellation.
	backgroundExited := make(chan struct{})
	stuckClient.startBackground(func() {
		<-stuckCtx.Done()
		close(backgroundExited)
	})
	cancelStuck()
	select {
	case <-stuckWorkerDone:
	case <-time.After(time.Second):
		close(releaseHandlers)
		t.Fatal("RPC dispatcher did not exit after disconnect")
	}
	select {
	case <-backgroundExited:
	case <-time.After(time.Second):
		close(releaseHandlers)
		t.Fatal("connection-owned background loop did not exit after disconnect")
	}
	select {
	case <-sameClientWriteRan:
		close(releaseHandlers)
		t.Fatal("write RPC ran before its earlier permanently blocked reads completed")
	default:
	}
	backgroundWaited := make(chan struct{})
	go func() {
		stuckClient.backgroundWG.Wait()
		close(backgroundWaited)
	}()
	select {
	case <-backgroundWaited:
	case <-time.After(time.Second):
		close(releaseHandlers)
		t.Fatal("connection cleanup would be blocked by its own background loops")
	}

	if got := len(readGlobalSlots); got != 2 {
		close(releaseHandlers)
		t.Fatalf("uncooperative handlers released or exceeded their permits: occupied=%d, want exactly 2", got)
	}
	// A request still sitting in the per-connection queue must not start
	// after disconnect, even if its context was created before cancellation.
	queuedCtx, cancelQueued := context.WithCancel(context.Background())
	queuedClient := &browserEventClient{ctx: queuedCtx, rpcQueue: make(chan browserRPCJob, 1)}
	queuedRan := make(chan struct{}, 1)
	queuedJob := newBrowserRPCJob(queuedCtx, "queued-before-disconnect", "agents.list.get", time.Minute, func(context.Context) {
		queuedRan <- struct{}{}
	})
	queuedClient.rpcQueue <- queuedJob
	cancelQueued()
	queuedWorkerDone := make(chan struct{})
	go func() {
		otherApp := &App{}
		otherApp.runBrowserRPCWorkerWithSlots(queuedClient, readGlobalSlots, writeGlobalSlots)
		close(queuedWorkerDone)
	}()
	select {
	case <-queuedWorkerDone:
	case <-time.After(time.Second):
		close(releaseHandlers)
		t.Fatal("queued client's dispatcher did not exit after disconnect")
	}
	select {
	case <-queuedRan:
		close(releaseHandlers)
		t.Fatal("queued RPC started after its owning connection disconnected")
	default:
	}

	// A saturated read pool must not consume the independent write capacity.
	otherCtx, cancelOther := context.WithCancel(context.Background())
	otherClient := &browserEventClient{ctx: otherCtx, rpcQueue: make(chan browserRPCJob, 8)}
	otherApp := &App{}
	writeStarted := make(chan struct{})
	readStarted := make(chan struct{})
	otherApp.enqueueBrowserRPC(otherClient, "other-write", "proxy.save", func(context.Context) {
		close(writeStarted)
	})
	otherApp.enqueueBrowserRPC(otherClient, "other-read", "settings.get", func(context.Context) {
		close(readStarted)
	})
	otherWorkerDone := make(chan struct{})
	go func() {
		otherApp.runBrowserRPCWorkerWithSlots(otherClient, readGlobalSlots, writeGlobalSlots)
		close(otherWorkerDone)
	}()
	select {
	case <-writeStarted:
	case <-time.After(time.Second):
		cancelOther()
		close(releaseHandlers)
		t.Fatal("another client's write RPC was starved by permanently blocked read handlers")
	}
	select {
	case <-readStarted:
		t.Fatal("read RPC entered a fully occupied global read pool")
	case <-time.After(50 * time.Millisecond):
	}
	// The test owns the deliberately uncooperative handlers and releases them
	// explicitly; production Go code cannot forcibly terminate such goroutines.
	close(releaseHandlers)
	for i := 0; i < 2; i++ {
		select {
		case <-handlersReturned:
		case <-time.After(time.Second):
			cancelOther()
			t.Fatal("test handler did not return after its explicit release")
		}
	}
	select {
	case <-readStarted:
		// The other client's queued read can proceed once the stuck handlers exit.
	case <-time.After(time.Second):
		cancelOther()
		t.Fatal("another client's read RPC did not proceed after read capacity recovered")
	}
	cancelOther()
	select {
	case <-otherWorkerDone:
	case <-time.After(time.Second):
		t.Fatal("second client's dispatcher did not exit after disconnect")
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

func TestBrowserWebSocketEndToEndPingSurvivesBlockedSessionLookup(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "browser-ws.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	passwordHash, err := bcrypt.GenerateFromPassword([]byte("test-only-admin-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	if err := store.CreateUser("ws-admin", string(passwordHash), "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	app := &App{store: store, jwtKey: []byte("browser-ws-test-signing-key")}
	admin, err := store.UserByUsername("ws-admin")
	if err != nil || admin == nil {
		t.Fatalf("load admin: user=%v err=%v", admin, err)
	}
	token, err := app.signToken(admin)
	if err != nil {
		t.Fatalf("sign admin token: %v", err)
	}

	store.db.SetMaxOpenConns(1)
	server := httptest.NewServer(app.Router(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("test admin page")},
	}))
	defer server.Close()

	ticketRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/events/ticket", nil)
	if err != nil {
		t.Fatalf("create ticket request: %v", err)
	}
	ticketRequest.Header.Set("Authorization", "Bearer "+token)
	ticketResponse, err := http.DefaultClient.Do(ticketRequest)
	if err != nil {
		t.Fatalf("request WebSocket ticket: %v", err)
	}
	defer ticketResponse.Body.Close()
	if ticketResponse.StatusCode != http.StatusOK {
		t.Fatalf("ticket status=%d, want 200", ticketResponse.StatusCode)
	}
	var ticketPayload struct {
		Ticket string `json:"ticket"`
	}
	if err := json.NewDecoder(ticketResponse.Body).Decode(&ticketPayload); err != nil {
		t.Fatalf("decode WebSocket ticket: %v", err)
	}
	if len(ticketPayload.Ticket) != 64 {
		t.Fatalf("ticket length=%d, want 64", len(ticketPayload.Ticket))
	}

	origin := server.URL
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/events/ws?ticket=" + ticketPayload.Ticket
	conn, response, err := websocket.DefaultDialer.Dial(wsURL, http.Header{"Origin": []string{origin}})
	if err != nil {
		t.Fatalf("dial browser WebSocket: response=%v err=%v", response, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var connected map[string]any
	if err := conn.ReadJSON(&connected); err != nil {
		t.Fatalf("read connected event: %v", err)
	}
	if connected["type"] != "connected" {
		t.Fatalf("first event type=%v, want connected", connected["type"])
	}
	_ = conn.SetReadDeadline(time.Now().Add(70 * time.Second))

	// Hold the only database connection. The server-side RPC worker must block
	// while revalidating the administrator session, but the WebSocket read loop
	// must remain free to process a client Ping and return its Pong.
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatalf("begin database connection hold: %v", err)
	}
	waitCountBefore := store.db.Stats().WaitCount
	if err := conn.WriteJSON(map[string]any{
		"type": "settings.get", "request_id": "db-blocked-rpc",
	}); err != nil {
		_ = tx.Rollback()
		t.Fatalf("send RPC while database connection is held: %v", err)
	}
	waitDeadline := time.Now().Add(2 * time.Second)
	for store.db.Stats().WaitCount == waitCountBefore {
		if time.Now().After(waitDeadline) {
			_ = tx.Rollback()
			t.Fatal("RPC did not reach the blocked administrator session lookup")
		}
		time.Sleep(time.Millisecond)
	}

	pongReceived := make(chan struct{}, 1)
	serverPingReceived := make(chan string, 2)
	resultReceived := make(chan map[string]any, 1)
	readErrors := make(chan error, 1)
	conn.SetPingHandler(func(data string) error {
		select {
		case serverPingReceived <- data:
		default:
		}
		return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
	})
	conn.SetPongHandler(func(string) error {
		select {
		case pongReceived <- struct{}{}:
		default:
		}
		return nil
	})
	go func() {
		for {
			_, payload, readErr := conn.ReadMessage()
			if readErr != nil {
				readErrors <- readErr
				return
			}
			var envelope map[string]any
			if json.Unmarshal(payload, &envelope) == nil && envelope["type"] == "request.result" {
				resultReceived <- envelope
			}
		}
	}()

	if err := conn.WriteControl(websocket.PingMessage, []byte("db-blocked-probe"), time.Now().Add(time.Second)); err != nil {
		_ = tx.Rollback()
		t.Fatalf("send Ping while RPC is blocked: %v", err)
	}
	select {
	case <-pongReceived:
		// The real server handler read loop processed Ping while its RPC worker
		// was blocked on the database pool.
	case err := <-readErrors:
		_ = tx.Rollback()
		t.Fatalf("read WebSocket while session lookup was blocked: %v", err)
	case <-time.After(2 * time.Second):
		_ = tx.Rollback()
		t.Fatal("server did not return Pong while session lookup was blocked")
	}

	if err := tx.Rollback(); err != nil {
		t.Fatalf("release held database connection: %v", err)
	}
	select {
	case result := <-resultReceived:
		if result["type"] != "request.result" || result["request_id"] != "db-blocked-rpc" || result["ok"] != true {
			t.Fatalf("unexpected RPC response after database recovery: %#v", result)
		}
	case err := <-readErrors:
		t.Fatalf("read RPC response after database recovery: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("RPC did not complete after releasing the database connection")
	}

	// Keep the real authenticated browser connection open for two server
	// heartbeat cycles. The client answers both Ping frames, which must refresh
	// the server's 90-second read deadline rather than letting the socket expire.
	for i := 0; i < 2; i++ {
		select {
		case payload := <-serverPingReceived:
			if payload != "s5m" {
				t.Fatalf("server Ping payload=%q, want s5m", payload)
			}
		case readErr := <-readErrors:
			t.Fatalf("browser WebSocket closed before heartbeat %d: %v", i+1, readErr)
		case <-time.After(30 * time.Second):
			t.Fatalf("server heartbeat %d was not received", i+1)
		}
	}

	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "test complete"), time.Now().Add(time.Second))
	_ = conn.Close()
	cleanupDeadline := time.Now().Add(2 * time.Second)
	for {
		app.browserWSMu.Lock()
		activeConnections := len(app.browserWSClients)
		app.browserWSMu.Unlock()
		if activeConnections == 0 && len(browserEventsConnectionSlots) == 0 {
			break
		}
		if time.Now().After(cleanupDeadline) {
			t.Fatalf("browser WebSocket cleanup incomplete: clients=%d slots=%d", activeConnections, len(browserEventsConnectionSlots))
		}
		time.Sleep(5 * time.Millisecond)
	}
}


func TestPostgresBrowserRPCReadQueriesHonorContextCancellation(t *testing.T) {
	databaseURL := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
	if databaseURL == "" {
		t.Skip("PostgreSQL browser RPC cancellation test requires S5M_TEST_APP_DATABASE_URL")
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL test database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	store := &Store{db: &postgresDB{DB: db}}
	cancelledCtx, cancelImmediately := context.WithCancel(context.Background())
	cancelImmediately()
	cancelledReads := []struct {
		name string
		read func() error
	}{
		{"setting", func() error { _, err := store.GetSettingContext(cancelledCtx, "probe"); return err }},
		{"settings", func() error { _, err := store.GetSettingsContext(cancelledCtx); return err }},
		{"agent settings", func() error { _, err := store.GetAgentSettingsContext(cancelledCtx); return err }},
		{"node config batch", func() error { _, err := store.ListNodeConfigYAMLContext(cancelledCtx, []string{"probe"}); return err }},
		{"proxies", func() error { _, err := store.ListProxiesContext(cancelledCtx); return err }},
		{"registered Agents", func() error { _, err := store.ListRegisteredAgentMachineCodesContext(cancelledCtx); return err }},
		{"node config", func() error { _, err := store.GetNodeConfigContext(cancelledCtx, "probe"); return err }},
		{"proxy bindings", func() error { _, err := store.ListProxiesWithAgentBindingsContext(cancelledCtx); return err }},
		{"validate proxy Agent codes", func() error { return store.ValidateProxyAgentCodesContext(cancelledCtx, []string{"probe"}) }},
		{"proxy binding match", func() error { _, err := store.ProxyAgentBindingsMatchContext(cancelledCtx, []int64{1}, []string{"probe"}); return err }},
		{"active proxy IDs", func() error { _, err := store.ListActiveProxyIDsForAgentContext(cancelledCtx, "probe"); return err }},
		{"machine proxy mode", func() error { _, err := store.GetMachineProxyModeContext(cancelledCtx, "probe"); return err }},
		{"create setting", func() error { _, err := store.CreateSettingIfAbsentContext(cancelledCtx, "probe", "value"); return err }},
		{"Agent policy review", func() error { _, err := store.AgentPolicyReviewContext(cancelledCtx, "probe"); return err }},
		{"approved node config transaction", func() error { return store.SaveApprovedNodeConfigContext(cancelledCtx, "probe", "config", strings.Repeat("a", 64)) }},
		{"optimistic node config transaction", func() error { _, err := store.SaveNodeConfigIfUnchangedContext(cancelledCtx, "probe", "old", "new"); return err }},
		{"create proxy transaction", func() error { return store.CreateProxyWithAgentBindingsContext(cancelledCtx, &Proxy{}, []string{}) }},
		{"update proxy transaction", func() error { return store.UpdateProxyWithOptionalAgentBindingsContext(cancelledCtx, &Proxy{ID: 1}, nil) }},
		{"queue authorized Agent command transaction", func() error { return store.QueueAuthorizedAgentCommandContext(cancelledCtx, "probe", `{"id":"probe","type":"restart"}`) }},
		{"Agent command ACK transaction", func() error { _, _, err := store.AckAgentCommandWithConfigContext(cancelledCtx, "probe", "probe", "success", "test", "", 1); return err }},
		{"update settings transaction", func() error { return store.UpdateSettingsContext(cancelledCtx, map[string]string{"probe": "value"}) }},
		{"update password", func() error { return store.UpdatePasswordContext(cancelledCtx, 1, "old", "new") }},
		{"replace proxy Agent bindings batch", func() error { return store.ReplaceProxyAgentBindingsBatchContext(cancelledCtx, []int64{1}, []string{"probe"}) }},
		{"set Agent policy reviews", func() error { return store.SetAgentPolicyReviewsContext(cancelledCtx, map[string]string{"probe": "pending"}) }},
		{"delete Agent binding transaction", func() error { return store.DeleteAgentBindingContext(cancelledCtx, "probe") }},
		{"save Host Isolation policy transaction", func() error { return store.SaveAgentHostIsolationDesiredStateContext(cancelledCtx, "probe", "state", "{}", "test", "test-actor", 1, strings.Repeat("a", 64)) }},
		{"queue Host Isolation retry transaction", func() error { return store.QueueAgentHostIsolationRetryContext(cancelledCtx, "probe", "{}", "test", 1, strings.Repeat("a", 64), "{}") }},
	}
	for _, read := range cancelledReads {
		if err := read.read(); !errors.Is(err, context.Canceled) {
			t.Errorf("%s query error=%v, want context.Canceled", read.name, err)
		}
	}

	hold, err := db.Begin()
	if err != nil {
		t.Fatalf("hold the only PostgreSQL connection: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	queryDone := make(chan error, 1)
	waitCountBefore := db.Stats().WaitCount
	go func() {
		_, queryErr := store.GetSettingsContext(ctx)
		queryDone <- queryErr
	}()

	waitDeadline := time.Now().Add(2 * time.Second)
	for db.Stats().WaitCount == waitCountBefore {
		if time.Now().After(waitDeadline) {
			_ = hold.Rollback()
			cancel()
			t.Fatal("context-aware settings query did not wait for the held connection")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case queryErr := <-queryDone:
		if !errors.Is(queryErr, context.Canceled) {
			_ = hold.Rollback()
			t.Fatalf("cancelled settings query error=%v, want context.Canceled", queryErr)
		}
	case <-time.After(time.Second):
		_ = hold.Rollback()
		t.Fatal("cancelled settings query remained blocked waiting for a database connection")
	}
	if err := hold.Rollback(); err != nil {
		t.Fatalf("release held PostgreSQL connection: %v", err)
	}

	// Proxy write transactions must also stop while waiting for a pooled
	// connection; a disconnected browser must not pin an RPC worker here.
	for _, write := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"create proxy", func(ctx context.Context) error {
			return store.CreateProxyWithAgentBindingsContext(ctx, &Proxy{}, []string{})
		}},
		{"update proxy", func(ctx context.Context) error {
			return store.UpdateProxyWithOptionalAgentBindingsContext(ctx, &Proxy{ID: 1}, nil)
		}},
		{"save approved node config", func(ctx context.Context) error {
			return store.SaveApprovedNodeConfigContext(ctx, "probe", "config", strings.Repeat("a", 64))
		}},
		{"save normalized node config", func(ctx context.Context) error {
			_, err := store.SaveNodeConfigIfUnchangedContext(ctx, "probe", "old", "new")
			return err
		}},
		{"queue authorized Agent command", func(ctx context.Context) error {
			return store.QueueAuthorizedAgentCommandContext(ctx, "probe", `{"id":"probe","type":"restart"}`)
		}},
		{"Agent command ACK", func(ctx context.Context) error {
			_, _, err := store.AckAgentCommandWithConfigContext(ctx, "probe", "probe", "success", "test", "", 1)
			return err
		}},
		{"update settings", func(ctx context.Context) error {
			return store.UpdateSettingsContext(ctx, map[string]string{"probe": "value"})
		}},
		{"update password", func(ctx context.Context) error {
			return store.UpdatePasswordContext(ctx, 1, "old", "new")
		}},
		{"replace proxy Agent bindings batch", func(ctx context.Context) error {
			return store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{1}, []string{"probe"})
		}},
		{"set Agent policy reviews", func(ctx context.Context) error {
			return store.SetAgentPolicyReviewsContext(ctx, map[string]string{"probe": "pending"})
		}},
		{"delete Agent binding", func(ctx context.Context) error {
			return store.DeleteAgentBindingContext(ctx, "probe")
		}},
		{"save Host Isolation policy", func(ctx context.Context) error {
			return store.SaveAgentHostIsolationDesiredStateContext(ctx, "probe", "state", "{}", "test", "test-actor", 1, strings.Repeat("a", 64))
		}},
		{"queue Host Isolation retry", func(ctx context.Context) error {
			return store.QueueAgentHostIsolationRetryContext(ctx, "probe", "{}", "test", 1, strings.Repeat("a", 64), "{}")
		}},
	} {
		holdWrite, holdErr := db.Begin()
		if holdErr != nil {
			t.Fatalf("hold PostgreSQL connection for %s: %v", write.name, holdErr)
		}
		writeCtx, cancelWrite := context.WithCancel(context.Background())
		writeDone := make(chan error, 1)
		waitCountBefore := db.Stats().WaitCount
		go func() { writeDone <- write.run(writeCtx) }()
		waitDeadline := time.Now().Add(2 * time.Second)
		for db.Stats().WaitCount == waitCountBefore {
			if time.Now().After(waitDeadline) {
				_ = holdWrite.Rollback()
				cancelWrite()
				t.Fatalf("%s transaction did not wait for the held connection", write.name)
			}
			time.Sleep(time.Millisecond)
		}
		cancelWrite()
		select {
		case writeErr := <-writeDone:
			if !errors.Is(writeErr, context.Canceled) {
				_ = holdWrite.Rollback()
				t.Fatalf("%s transaction error=%v, want context.Canceled", write.name, writeErr)
			}
		case <-time.After(time.Second):
			_ = holdWrite.Rollback()
			t.Fatalf("cancelled %s transaction remained blocked waiting for a database connection", write.name)
		}
		if err := holdWrite.Rollback(); err != nil {
			t.Fatalf("release held PostgreSQL connection after %s: %v", write.name, err)
		}
	}

	// Also prove cancellation reaches a query after PostgreSQL has started it,
	// not only a query waiting in database/sql's connection pool.
	queryCtx, queryCancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer queryCancel()
	var result int
	err = db.QueryRowContext(queryCtx, "SELECT 1 FROM pg_sleep(10)").Scan(&result)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("running PostgreSQL query error=%v, want context.DeadlineExceeded", err)
	}
}

 
func TestBrowserEventQueueIsBoundedAndDisconnectsSlowClient(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &browserEventClient{
		ctx: ctx, cancel: cancel,
		eventQueue: make(chan map[string]any, 1),
	}
	if accepted, overflow := enqueueBrowserEvent(client, map[string]any{"type": "first"}); !accepted || overflow {
		t.Fatalf("first enqueue = (%v, %v), want accepted", accepted, overflow)
	}
	if accepted, overflow := enqueueBrowserEvent(client, map[string]any{"type": "second"}); accepted || !overflow {
		t.Fatalf("second enqueue = (%v, %v), want bounded-queue overflow", accepted, overflow)
	}
	if ctx.Err() == nil {
		t.Fatal("queue overflow did not cancel the slow browser client")
	}
}

func TestBrowserEventWriterPreservesPerClientQueueOrder(t *testing.T) {
	serverConnReady := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := browserEventsUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnReady <- conn
	}))
	defer server.Close()

	origin := server.URL
	clientConn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), http.Header{"Origin": []string{origin}})
	if err != nil {
		t.Fatalf("dial browser WebSocket: response=%v err=%v", response, err)
	}
	defer clientConn.Close()
	serverConn := <-serverConnReady
	defer serverConn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serverClient := &browserEventClient{
		conn: serverConn, ctx: ctx, cancel: cancel,
		eventQueue: make(chan map[string]any, 4),
	}
	go (&App{}).runBrowserEventWriter(serverClient)
	for _, eventType := range []string{"first", "second", "third"} {
		if accepted, overflow := enqueueBrowserEvent(serverClient, map[string]any{"type": eventType}); !accepted || overflow {
			t.Fatalf("enqueue %q = (%v, %v)", eventType, accepted, overflow)
		}
	}
	for _, want := range []string{"first", "second", "third"} {
		_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		var got map[string]any
		if err := clientConn.ReadJSON(&got); err != nil {
			t.Fatalf("read %q event: %v", want, err)
		}
		if got["type"] != want {
			t.Fatalf("event type = %v, want %q", got["type"], want)
		}
	}
}


func TestBrowserEventFanoutIsolatesSlowClientFromHealthyClients(t *testing.T) {
	slowCtx, cancelSlow := context.WithCancel(context.Background())
	defer cancelSlow()
	slowClient := &browserEventClient{
		username: "slow",
		ctx: slowCtx,
		cancel: cancelSlow,
		eventQueue: make(chan map[string]any, 1),
	}
	// Fill the slow client's bounded queue before publishing. Its overflow
	// must not prevent the same event from reaching any healthy client.
	slowClient.eventQueue <- map[string]any{"type": "already-queued"}

	healthyClients := []*browserEventClient{
		{username: "healthy-a", eventQueue: make(chan map[string]any, 1)},
		{username: "healthy-b", eventQueue: make(chan map[string]any, 1)},
	}
	app := &App{browserWSClients: map[*browserEventClient]struct{}{
		slowClient: {},
		healthyClients[0]: {},
		healthyClients[1]: {},
	}}

	app.publishBrowserEvent(map[string]any{"type": "agent.telemetry.updated"})

	if slowCtx.Err() == nil {
		t.Fatal("slow client was not cancelled after its event queue overflowed")
	}
	for _, client := range healthyClients {
		select {
		case event := <-client.eventQueue:
			if event["type"] != "agent.telemetry.updated" {
				t.Errorf("client %q received event type %v", client.username, event["type"])
			}
		default:
			t.Errorf("healthy client %q did not receive the published event", client.username)
		}
	}
	if got := len(slowClient.eventQueue); got != 1 {
		t.Errorf("slow client's queued event count=%d, want the original event only", got)
	}
}


type cancelAfterFirstContextCheck struct {
	context.Context
	checks atomic.Int32
	cancel context.CancelFunc
}

func (c *cancelAfterFirstContextCheck) Err() error {
	if c.checks.Add(1) == 1 {
		return nil
	}
	c.cancel()
	return context.Canceled
}

func TestRetryNodeConfigSyncUsesRequestContext(t *testing.T) {
	app, _, _ := websocketTestApp(t)
	baseCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &cancelAfterFirstContextCheck{Context: baseCtx, cancel: cancel}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/config-sync", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	app.handleRetryNodeConfigSync(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("retry config sync status = %d, want %d; body=%s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if !errors.Is(baseCtx.Err(), context.Canceled) {
		t.Fatalf("request context was not cancelled during the context-aware sync: %v", baseCtx.Err())
	}
}


// Disconnect cleanup must join the connection-owned event and heartbeat loops
// before the connection admission slot can be reused.
func TestBrowserEventBackgroundLoopsExitOnDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{
		ctx: ctx,
		rpcQueue: make(chan browserRPCJob, 1),
		eventQueue: make(chan map[string]any, 1),
	}
	stopPing := make(chan struct{})
	client.startBackground(func() { (&App{}).runBrowserEventWriter(client) })
	client.startBackground(func() { runBrowserPingLoop(client, stopPing) })

	cancel()
	close(stopPing)

	waited := make(chan struct{})
	go func() {
		client.backgroundWG.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("connection-owned WebSocket background loops did not exit after disconnect")
	}
}

func TestBrowserRPCReadSaturationDoesNotStarveWritesAcrossClients(t *testing.T) {
	readSlots := make(chan struct{}, 1)
	writeSlots := make(chan struct{}, 1)
	readSlots <- struct{}{} // Simulate every shared read permit being occupied.
	readCtx, cancelRead := context.WithCancel(context.Background())
	defer cancelRead()
	writeCtx, cancelWrite := context.WithCancel(context.Background())
	defer cancelWrite()
	readClient := &browserEventClient{ctx: readCtx, rpcQueue: make(chan browserRPCJob, 2)}
	writeClient := &browserEventClient{ctx: writeCtx, rpcQueue: make(chan browserRPCJob, 2)}
	app := &App{}
	readStarted := make(chan struct{}, 1)
	writeStarted := make(chan struct{}, 1)

	app.enqueueBrowserRPC(readClient, "blocked-read", "monitor.overview.get", func(context.Context) {
		readStarted <- struct{}{}
	})
	readWorkerDone := make(chan struct{})
	go func() {
		defer close(readWorkerDone)
		app.runBrowserRPCWorkerWithSlots(readClient, readSlots, writeSlots)
	}()
	select {
	case <-readStarted:
		t.Fatal("read handler started despite the shared read pool being saturated")
	case <-time.After(50 * time.Millisecond):
	}

	app.enqueueBrowserRPC(writeClient, "reserved-write", "proxy.save", func(context.Context) {
		writeStarted <- struct{}{}
	})
	writeWorkerDone := make(chan struct{})
	go func() {
		defer close(writeWorkerDone)
		app.runBrowserRPCWorkerWithSlots(writeClient, readSlots, writeSlots)
	}()
	select {
	case <-writeStarted:
		// The reserved write pool remains available while reads are saturated.
	case <-time.After(time.Second):
		t.Fatal("write RPC was starved by saturation of the read-only pool")
	}
	select {
	case <-readStarted:
		t.Fatal("blocked read unexpectedly ran without a read permit")
	default:
	}

	cancelRead()
	<-readSlots // Release the synthetic occupied read permit.
	cancelWrite()
	for name, done := range map[string]<-chan struct{}{"read": readWorkerDone, "write": writeWorkerDone} {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("%s RPC worker did not exit after client cancellation", name)
		}
	}
}



func TestBrowserRPCStoreLeaseOutlivesDispatcherOnDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{ctx: ctx, cancel: cancel, rpcQueue: make(chan browserRPCJob, 8)}
	app := &App{}
	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	handlerReturned := make(chan struct{})
	queuedWriteRan := make(chan struct{}, 1)

	app.enqueueBrowserRPC(client, "active-read", "monitor.overview.get", func(context.Context) {
		close(handlerStarted)
		<-releaseHandler // Simulate a downstream handler that returns after cancellation.
		close(handlerReturned)
	})
	app.enqueueBrowserRPC(client, "queued-write", "proxy.save", func(context.Context) {
		queuedWriteRan <- struct{}{}
	})

	dispatcherDone := make(chan struct{})
	go func() {
		app.runBrowserRPCWorkerWithSlots(client, make(chan struct{}, 2), make(chan struct{}, 1))
		close(dispatcherDone)
	}()
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("active browser RPC did not acquire its Store lease")
	}

	// Restore closes the socket and raises the gate while the RPC handler is
	// still executing. Its dispatcher may exit, but its Store read lease must
	// remain held until the actual handler returns.
	app.storeRestoreInProgress.Store(true)
	cancel()
	select {
	case <-dispatcherDone:
	case <-time.After(time.Second):
		close(releaseHandler)
		t.Fatal("browser RPC dispatcher did not stop after disconnect")
	}

	storeLockAcquired := make(chan struct{})
	go func() {
		app.storeAccessMu.Lock()
		close(storeLockAcquired)
		app.storeAccessMu.Unlock()
	}()
	select {
	case <-storeLockAcquired:
		close(releaseHandler)
		t.Fatal("restore acquired the exclusive Store lock while an RPC handler was still using the Store")
	case <-time.After(50 * time.Millisecond):
	}

	close(releaseHandler)
	select {
	case <-handlerReturned:
	case <-time.After(time.Second):
		t.Fatal("active RPC handler did not return after its downstream operation completed")
	}
	select {
	case <-storeLockAcquired:
	case <-time.After(time.Second):
		t.Fatal("restore did not acquire the Store lock after the active RPC released its lease")
	}
	select {
	case <-queuedWriteRan:
		t.Fatal("queued state-changing RPC ran after disconnect")
	default:
	}
}


func TestBrowserWebSocketRejectsTicketThatExpiresWhileWaitingForStoreLease(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "browser-ws-ticket-expiry.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.db.Close() })
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("test-admin-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	if err := store.CreateUser("admin", string(passwordHash), "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := store.UserByUsername("admin")
	if err != nil || user == nil {
		t.Fatalf("read admin user: user=%#v err=%v", user, err)
	}

	const ticket = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	expiresAt := time.Now().Add(250 * time.Millisecond)
	app := &App{
		store: store,
		browserTickets: map[string]browserWSTicket{
			ticket: {Username: "admin", AuthVersion: user.AuthVersion, ExpiresAt: expiresAt},
		},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	app.storeAccessMu.Lock()
	type dialResult struct {
		conn     *websocket.Conn
		response *http.Response
		err      error
	}
	dialDone := make(chan dialResult, 1)
	header := http.Header{"Origin": []string{"http://" + server.Listener.Addr().String()}}
	go func() {
		conn, response, err := websocket.DefaultDialer.Dial(
			"ws"+strings.TrimPrefix(server.URL, "http")+"/?ticket="+ticket,
			header,
		)
		dialDone <- dialResult{conn: conn, response: response, err: err}
	}()

	// Wait until the handler consumes the ticket, proving its first expiry
	// check happened before the Store lease became available.
	deadline := time.Now().Add(time.Second)
	for {
		app.browserTicketMu.Lock()
		_, exists := app.browserTickets[ticket]
		app.browserTicketMu.Unlock()
		if !exists {
			break
		}
		if time.Now().After(deadline) {
			app.storeAccessMu.Unlock()
			t.Fatal("WebSocket handler did not consume its one-time ticket")
		}
		time.Sleep(time.Millisecond)
	}
	if !time.Now().Before(expiresAt) {
		app.storeAccessMu.Unlock()
		t.Fatal("ticket expired before the handler reached the Store lease")
	}
	time.Sleep(time.Until(expiresAt) + 10*time.Millisecond)
	app.storeAccessMu.Unlock()

	select {
	case result := <-dialDone:
		if result.conn != nil {
			_ = result.conn.Close()
		}
		if result.err == nil {
			t.Fatal("WebSocket accepted a ticket that expired while waiting for the Store lease")
		}
		if result.response == nil || result.response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expired ticket response=%v err=%v, want HTTP 401", result.response, result.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expired-ticket handshake did not return")
	}
}


func TestBrowserWebSocketSessionRevocationCannotMissConcurrentHandshake(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "browser-ws-revocation-race.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = store.db.Close() })
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("test-admin-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("hash admin password: %v", err)
	}
	if err := store.CreateUser("admin", string(passwordHash), "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := store.UserByUsername("admin")
	if err != nil || user == nil {
		t.Fatalf("read admin user: user=%#v err=%v", user, err)
	}

	const ticket = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	validated := make(chan struct{})
	releaseHandshake := make(chan struct{})
	app := &App{
		store: store,
		browserTickets: map[string]browserWSTicket{
			ticket: {Username: "admin", AuthVersion: user.AuthVersion, ExpiresAt: time.Now().Add(5 * time.Second)},
		},
		afterBrowserWSTicketValidated: func() {
			close(validated)
			<-releaseHandshake
		},
	}
	server := httptest.NewServer(http.HandlerFunc(app.handleBrowserEventsWebSocket))
	defer server.Close()

	dialDone := make(chan struct {
		conn *websocket.Conn
		err  error
	}, 1)
	header := http.Header{"Origin": []string{"http://" + server.Listener.Addr().String()}}
	go func() {
		conn, _, err := websocket.DefaultDialer.Dial(
			"ws"+strings.TrimPrefix(server.URL, "http")+"/?ticket="+ticket,
			header,
		)
		dialDone <- struct {
			conn *websocket.Conn
			err  error
		}{conn: conn, err: err}
	}()

	select {
	case <-validated:
	case <-time.After(2 * time.Second):
		close(releaseHandshake)
		t.Fatal("browser handshake did not reach the authenticated-but-unregistered state")
	}

	// Password rotation commits after ticket validation but before registry
	// insertion. Its session-revocation snapshot must wait for the handshake
	// registry lock and then close the just-registered stale session.
	if _, err := store.db.Exec("UPDATE users SET auth_version = auth_version + 1 WHERE username = ?", "admin"); err != nil {
		close(releaseHandshake)
		t.Fatalf("advance administrator auth version: %v", err)
	}
	revocationDone := make(chan struct{})
	go func() {
		app.revokeBrowserEventSessionsExcept("admin", nil)
		close(revocationDone)
	}()
	close(releaseHandshake)

	var dial struct {
		conn *websocket.Conn
		err  error
	}
	select {
	case dial = <-dialDone:
	case <-time.After(2 * time.Second):
		t.Fatal("browser handshake did not finish after session revocation")
	}
	if dial.conn != nil {
		defer dial.conn.Close()
	}
	select {
	case <-revocationDone:
	case <-time.After(2 * time.Second):
		t.Fatal("session revocation did not finish after the handshake registry insertion")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		app.browserWSMu.Lock()
		active := len(app.browserWSClients)
		app.browserWSMu.Unlock()
		if active == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	app.browserWSMu.Lock()
	defer app.browserWSMu.Unlock()
	t.Fatalf("revocation missed a concurrent stale browser session: active=%d dial_error=%v", len(app.browserWSClients), dial.err)
}
