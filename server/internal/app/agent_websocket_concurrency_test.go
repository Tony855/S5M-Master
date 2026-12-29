package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestAgentWSCommandLocksArePerMachine(t *testing.T) {
	app := &App{}

	unlockA := app.lockAgentWSCommand("node-a")
	nodeBAcquired := make(chan struct{})
	go func() {
		unlock := app.lockAgentWSCommand("node-b")
		close(nodeBAcquired)
		unlock()
	}()
	select {
	case <-nodeBAcquired:
		// A different node must not wait for node-a's command.
	case <-time.After(time.Second):
		unlockA()
		t.Fatal("node-b command was blocked by node-a")
	}

	nodeASecondAcquired := make(chan struct{})
	go func() {
		unlock := app.lockAgentWSCommand("node-a")
		close(nodeASecondAcquired)
		unlock()
	}()
	select {
	case <-nodeASecondAcquired:
		unlockA()
		t.Fatal("two commands for the same node ran concurrently")
	case <-time.After(30 * time.Millisecond):
		// Same-node serialization is expected.
	}

	unlockA()
	select {
	case <-nodeASecondAcquired:
	case <-time.After(time.Second):
		t.Fatal("queued same-node command did not proceed after lock release")
	}
}

func TestAgentWSCommandLocksScaleAcrossNodes(t *testing.T) {
	app := &App{}
	for _, count := range []int{100, 300, 500} {
		acquired := make(chan func(), count)
		for i := 0; i < count; i++ {
			machineCode := fmt.Sprintf("node-%d-%d", count, i)
			go func(code string) {
				acquired <- app.lockAgentWSCommand(code)
			}(machineCode)
		}
		unlocks := make([]func(), 0, count)
		deadline := time.After(5 * time.Second)
		for len(unlocks) < count {
			select {
			case unlock := <-acquired:
				unlocks = append(unlocks, unlock)
			case <-deadline:
				for _, unlock := range unlocks {
					unlock()
				}
				t.Fatalf("%d distinct node locks did not acquire concurrently; acquired %d", count, len(unlocks))
			}
		}
		for _, unlock := range unlocks {
			unlock()
		}
	}
}


func TestAgentWSCommandLocksAreEvictedAfterUse(t *testing.T) {
	app := &App{}
	for i := 0; i < 1000; i++ {
		code := fmt.Sprintf("transient-node-%d", i)
		unlock := app.lockAgentWSCommand(code)
		unlock()
	}
	app.agentWSCommandMu.Lock()
	defer app.agentWSCommandMu.Unlock()
	if got := len(app.agentWSCommandLocks); got != 0 {
		t.Fatalf("idle per-agent lock map retained %d entries after 1000 distinct nodes; want 0", got)
	}
}

func TestAgentWSCommandLockWaitersKeepSharedLockUntilReleased(t *testing.T) {
	app := &App{}
	unlockFirst := app.lockAgentWSCommand("same-node")
	waiting := make(chan func(), 1)
	go func() { waiting <- app.lockAgentWSCommand("same-node") }()
	deadline := time.Now().Add(time.Second)
	for {
		app.agentWSCommandMu.Lock()
		lock := app.agentWSCommandLocks["same-node"]
		refs := 0
		if lock != nil { refs = lock.refs }
		app.agentWSCommandMu.Unlock()
		if refs == 2 { break }
		if time.Now().After(deadline) {
			unlockFirst()
			t.Fatal("waiting command did not register its lock reference")
		}
		time.Sleep(time.Millisecond)
	}
	unlockFirst()
	unlockSecond := <-waiting
	unlockSecond()
	app.agentWSCommandMu.Lock()
	defer app.agentWSCommandMu.Unlock()
	if _, ok := app.agentWSCommandLocks["same-node"]; ok {
		t.Fatal("lock entry remained after holder and waiter released it")
	}
}


func TestAgentWSCommandLocksPreservePerNodeIsolationAt500Nodes(t *testing.T) {
	const nodes = 500
	app := &App{}
	var active [nodes]atomic.Int32
	var violations atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for node := 0; node < nodes; node++ {
		for duplicate := 0; duplicate < 2; duplicate++ {
			wg.Add(1)
			go func(node int) {
				defer wg.Done()
				<-start
				unlock := app.lockAgentWSCommand(fmt.Sprintf("soak-node-%d", node))
				defer unlock()
				if active[node].Add(1) != 1 {
					violations.Add(1)
				}
				time.Sleep(time.Millisecond)
				active[node].Add(-1)
			}(node)
		}
	}
	close(start)
	wg.Wait()
	if got := violations.Load(); got != 0 {
		t.Fatalf("same-node commands overlapped %d times across %d nodes", got, nodes)
	}
	app.agentWSCommandMu.Lock()
	defer app.agentWSCommandMu.Unlock()
	if got := len(app.agentWSCommandLocks); got != 0 {
		t.Fatalf("500-node command soak retained %d idle locks", got)
	}
}


// Browser RPC deadlines begin at enqueue. Saturating the global worker slots must
// expire the queued job without allowing its side effect to start.
func TestBrowserRPCDeadlineIncludesGlobalSlotWait(t *testing.T) {
	serverConnCh := make(chan *websocket.Conn, 1)
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnCh <- conn
		<-serverDone
		_ = conn.Close()
	}))
	defer func() {
		close(serverDone)
		server.Close()
	}()

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer clientConn.Close()
	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("server WebSocket was not upgraded")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &browserEventClient{
		conn: serverConn, ctx: ctx, cancel: cancel, username: "test-admin",
		rpcQueue: make(chan browserRPCJob, 4),
	}
	slots := make(chan struct{}, 1)
	slots <- struct{}{} // Keep the only global RPC slot occupied.
	app := &App{}
	go app.runBrowserRPCWorker(client, slots)

	var executed atomic.Int32
	job := newBrowserRPCJob(ctx, "deadline-slot-wait", "agent.binding.revoke", 50*time.Millisecond,
		func(context.Context) { executed.Add(1) })
	client.rpcQueue <- job

	_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var response map[string]any
	if err := clientConn.ReadJSON(&response); err != nil {
		t.Fatalf("read deadline response: %v", err)
	}
	if response["request_id"] != "deadline-slot-wait" || response["ok"] != false {
		t.Fatalf("unexpected deadline response: %#v", response)
	}
	if got := executed.Load(); got != 0 {
		t.Fatalf("expired queued write executed %d times; want 0", got)
	}
}


// If a handler returns after its request context has expired, its late
// response must not race the worker's single deadline/unknown-outcome result.
func TestBrowserRPCLateHandlerResponseIsSuppressed(t *testing.T) {
	serverConnCh := make(chan *websocket.Conn, 1)
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnCh <- conn
		<-serverDone
		_ = conn.Close()
	}))
	defer func() {
		close(serverDone)
		server.Close()
	}()

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer clientConn.Close()
	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("server WebSocket was not upgraded")
	}
	eventCtx, cancelEvent := context.WithCancel(context.Background())
	client := &browserEventClient{conn: serverConn, ctx: eventCtx, cancel: cancelEvent, username: "test-admin"}
	defer cancelEvent()

	requestCtx, cancelRequest := context.WithCancel(context.Background())
	cancelRequest()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil).WithContext(requestCtx)
	var handlerCalls atomic.Int32
	(&App{}).runBrowserHTTPHandler(client, "late-handler", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handlerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}), req)
	if got := handlerCalls.Load(); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}

	_ = clientConn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var response map[string]any
	if err := clientConn.ReadJSON(&response); err == nil {
		t.Fatalf("late handler response must be suppressed, got %#v", response)
	}
}

// A running handler may outlive its request deadline. The worker must publish
// one unknown-outcome response promptly, retain its slot until the handler exits,
// and suppress the handler's later response.
func TestBrowserRPCDeadlineReportsWhileHandlerIsStillRunning(t *testing.T) {
	serverConnCh := make(chan *websocket.Conn, 1)
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnCh <- conn
		<-serverDone
		_ = conn.Close()
	}))
	defer func() {
		close(serverDone)
		server.Close()
	}()

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer clientConn.Close()
	var serverConn *websocket.Conn
	select {
	case serverConn = <-serverConnCh:
	case <-time.After(time.Second):
		t.Fatal("server WebSocket was not upgraded")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &browserEventClient{
		conn: serverConn, ctx: ctx, cancel: cancel, username: "test-admin",
		rpcQueue: make(chan browserRPCJob, 2),
	}
	app := &App{}
	slots := make(chan struct{}, 1)
	go app.runBrowserRPCWorker(client, slots)

	handlerStarted := make(chan struct{})
	releaseHandler := make(chan struct{})
	var handlerCalls atomic.Int32
	job := newBrowserRPCJob(ctx, "deadline-running-handler", "agent.binding.revoke", 75*time.Millisecond,
		func(jobCtx context.Context) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil)
			app.runBrowserHTTPHandlerWithContext(jobCtx, nil, client, "deadline-running-handler",
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					handlerCalls.Add(1)
					close(handlerStarted)
					<-releaseHandler // Deliberately ignore context until the test releases it.
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"ok":true}`))
				}), req)
		})
	client.rpcQueue <- job
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}

	_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var response map[string]any
	if err := clientConn.ReadJSON(&response); err != nil {
		t.Fatalf("deadline response was not sent while handler remained blocked: %v", err)
	}
	if response["request_id"] != "deadline-running-handler" || response["ok"] != false {
		t.Fatalf("unexpected deadline response: %#v", response)
	}
	if message, _ := response["error"].(string); !strings.Contains(message, "结果尚未确认") {
		t.Fatalf("deadline response must explain unknown outcome, got %#v", response)
	}

	close(releaseHandler)
	deadline := time.Now().Add(time.Second)
	for handlerCalls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := handlerCalls.Load(); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}
	_ = clientConn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	var late map[string]any
	if err := clientConn.ReadJSON(&late); err == nil {
		t.Fatalf("handler emitted a second late response: %#v", late)
	}
}


// Disconnecting a browser must cancel its in-flight RPC context, stop the
// per-connection worker, and prevent queued writes from starting.
func TestBrowserRPCDisconnectCancelsHandlerAndQueuedWrites(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &browserEventClient{
		ctx: ctx, cancel: cancel, username: "disconnect-test",
		rpcQueue: make(chan browserRPCJob, 2),
	}
	slots := make(chan struct{}, 1)
	workerDone := make(chan struct{})
	go func() {
		(&App{}).runBrowserRPCWorker(client, slots)
		close(workerDone)
	}()

	handlerStarted := make(chan struct{})
	handlerCanceled := make(chan struct{})
	var queuedWriteExecutions atomic.Int32
	first := newBrowserRPCJob(ctx, "disconnect-running-read", "monitor.overview.get", time.Minute,
		func(jobCtx context.Context) {
			close(handlerStarted)
			<-jobCtx.Done()
			close(handlerCanceled)
		})
	second := newBrowserRPCJob(ctx, "disconnect-queued-write", "agent.binding.revoke", time.Minute,
		func(context.Context) { queuedWriteExecutions.Add(1) })
	client.rpcQueue <- first
	select {
	case <-handlerStarted:
	case <-time.After(time.Second):
		t.Fatal("first RPC handler did not start")
	}
	client.rpcQueue <- second

	cancel()
	select {
	case <-handlerCanceled:
	case <-time.After(time.Second):
		t.Fatal("disconnect did not cancel the in-flight handler context")
	}
	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("RPC worker did not stop after browser disconnect")
	}
	if got := queuedWriteExecutions.Load(); got != 0 {
		t.Fatalf("queued write executed %d times after disconnect; want 0", got)
	}
	// Worker shutdown is separate from the handler goroutine's deferred
	// global-slot release. Wait for the slot to drain instead of assuming that
	// observing handler cancellation means the goroutine has fully returned.
	drainDeadline := time.Now().Add(time.Second)
	for len(slots) != 0 && time.Now().Before(drainDeadline) {
		time.Sleep(time.Millisecond)
	}
	if got := len(slots); got != 0 {
		t.Fatalf("global RPC slots retained after cooperative handler drained: %d", got)
	}
}


// Read-only RPC admission must be bounded before goroutines are created. A
// burst larger than the per-connection limit must wait in the worker queue
// rather than creating one goroutine per request while waiting for a permit.
func TestBrowserRPCReadAdmissionBoundsGoroutinesPerConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{
		ctx: ctx, cancel: cancel, username: "read-admission-test",
		rpcQueue: make(chan browserRPCJob, 8),
	}
	slots := make(chan struct{}, 8)
	workerDone := make(chan struct{})
	go func() {
		(&App{}).runBrowserRPCWorker(client, slots)
		close(workerDone)
	}()

	const reads = browserEventsRPCReadsPerConnection + 1
	started := make(chan int, reads)
	release := make([]chan struct{}, reads)
	var active atomic.Int32
	var maximum atomic.Int32
	for i := 0; i < reads; i++ {
		release[i] = make(chan struct{})
		index := i
		client.rpcQueue <- newBrowserRPCJob(ctx, fmt.Sprintf("bounded-read-%d", index),
			"monitor.overview.get", time.Minute, func(context.Context) {
				current := active.Add(1)
				for previous := maximum.Load(); current > previous; previous = maximum.Load() {
					if maximum.CompareAndSwap(previous, current) {
						break
					}
				}
				started <- index
				<-release[index]
				active.Add(-1)
			})
	}

	seen := make(map[int]bool, reads)
	for i := 0; i < browserEventsRPCReadsPerConnection; i++ {
		select {
		case index := <-started:
			seen[index] = true
		case <-time.After(time.Second):
			cancel()
			for _, ch := range release { close(ch) }
			t.Fatal("one of the first four read handlers did not start")
		}
	}
	select {
	case index := <-started:
		cancel()
		for _, ch := range release { close(ch) }
		t.Fatalf("read handler %d started before a permit was released", index)
	case <-time.After(75 * time.Millisecond):
	}

	// Release one admitted read. The fifth request may now start, while the
	// maximum number of simultaneously running read handlers stays at four.
	first := -1
	for index := range seen {
		first = index
		break
	}
	close(release[first])
	select {
	case index := <-started:
		seen[index] = true
	case <-time.After(time.Second):
		cancel()
		for i, ch := range release { if i != first { close(ch) } }
		t.Fatal("waiting read did not start after a permit was released")
	}
	for i, ch := range release {
		if i != first { close(ch) }
	}
	cancel()
	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("browser RPC worker did not stop after cancellation")
	}
	if got := maximum.Load(); got > browserEventsRPCReadsPerConnection {
		t.Fatalf("maximum concurrent read handlers=%d, want at most %d", got, browserEventsRPCReadsPerConnection)
	}
	// Worker cancellation is prompt; admitted handler goroutines may finish
	// just after the worker returns. Wait for their deferred slot release rather
	// than treating worker exit itself as proof that every child has drained.
	drainDeadline := time.Now().Add(time.Second)
	for len(slots) != 0 && time.Now().Before(drainDeadline) {
		time.Sleep(time.Millisecond)
	}
	if got := len(slots); got != 0 {
		t.Fatalf("global RPC slots retained after admitted handlers drained: %d", got)
	}
}


// Disconnecting while read RPCs wait for the per-connection admission permit
// must cancel the waiting jobs without starting additional handler goroutines.
func TestBrowserRPCDisconnectCancelsReadsWaitingForAdmission(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{
		ctx: ctx, cancel: cancel, username: "read-admission-disconnect-test",
		rpcQueue: make(chan browserRPCJob, browserEventsRPCReadsPerConnection+2),
	}
	slots := make(chan struct{}, browserEventsRPCReadsPerConnection+2)
	workerDone := make(chan struct{})
	go func() {
		(&App{}).runBrowserRPCWorker(client, slots)
		close(workerDone)
	}()

	started := make(chan struct{}, browserEventsRPCReadsPerConnection+1)
	releases := make([]chan struct{}, browserEventsRPCReadsPerConnection)
	for i := 0; i < browserEventsRPCReadsPerConnection; i++ {
		releases[i] = make(chan struct{})
		release := releases[i]
		client.rpcQueue <- newBrowserRPCJob(ctx, fmt.Sprintf("admission-held-%d", i),
			"monitor.overview.get", time.Minute, func(context.Context) {
				started <- struct{}{}
				<-release
			})
	}
	for i := 0; i < browserEventsRPCReadsPerConnection; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			cancel()
			for _, release := range releases { close(release) }
			t.Fatal("admitted read handler did not start")
		}
	}

	var waitingExecutions atomic.Int32
	client.rpcQueue <- newBrowserRPCJob(ctx, "admission-waiting-read",
		"agents.list.get", time.Minute, func(context.Context) {
			waitingExecutions.Add(1)
		})
	// Give the worker time to dequeue the fifth request and block on its
	// admission permit; no handler may start while all permits are occupied.
	time.Sleep(50 * time.Millisecond)
	cancel()
	for _, release := range releases { close(release) }

	select {
	case <-workerDone:
	case <-time.After(time.Second):
		t.Fatal("RPC worker did not stop after disconnect")
	}
	deadline := time.Now().Add(time.Second)
	for len(slots) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := waitingExecutions.Load(); got != 0 {
		t.Fatalf("read waiting for admission executed %d times after disconnect", got)
	}
	if got := len(slots); got != 0 {
		t.Fatalf("global RPC slots retained after disconnect handlers drained: %d", got)
	}
}
