package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestStoreRestoreGateRemainsClosedWhenRecoveryFails(t *testing.T) {
	app := &App{}
	release, err := app.beginStoreRestore()
	if err != nil {
		t.Fatalf("beginStoreRestore: %v", err)
	}
	app.markStoreRestoreFailed("test rollback", errors.New("injected rollback failure"))
	release()

	if !app.storeRestoreInProgress.Load() {
		t.Fatal("restore gate was cleared after recovery failure")
	}
	rec := httptest.NewRecorder()
	app.withStoreAccessGate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("API handler ran while Store recovery had failed")
	})).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/proxies", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestStoreRestoreGateWaitsForInflightAPIAndRejectsNewRequests(t *testing.T) {
	app := &App{}
	entered := make(chan struct{})
	finish := make(chan struct{})
	var enteredOnce sync.Once
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enteredOnce.Do(func() { close(entered) })
		<-finish
		w.WriteHeader(http.StatusOK)
	})
	gated := app.withStoreAccessGate(next)

	firstRecorder := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodGet, "/api/v1/proxies", nil)
	firstDone := make(chan struct{})
	go func() {
		gated.ServeHTTP(firstRecorder, firstRequest)
		close(firstDone)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first API request did not enter the handler")
	}

	type restoreResult struct {
		release func()
		err error
	}
	restoreDone := make(chan restoreResult, 1)
	go func() {
		release, err := app.beginStoreRestore()
		restoreDone <- restoreResult{release: release, err: err}
	}()
	deadline := time.Now().Add(time.Second)
	for !app.storeRestoreInProgress.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !app.storeRestoreInProgress.Load() {
		t.Fatal("restore maintenance flag was not raised")
	}

	blockedRecorder := httptest.NewRecorder()
	gated.ServeHTTP(blockedRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/proxies", nil))
	if blockedRecorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("new API request status=%d, want %d", blockedRecorder.Code, http.StatusServiceUnavailable)
	}
	select {
	case <-restoreDone:
		t.Fatal("restore acquired exclusive Store access while an API request was still running")
	default:
	}

	close(finish)
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("in-flight API request did not finish")
	}
	var result restoreResult
	select {
	case result = <-restoreDone:
	case <-time.After(time.Second):
		t.Fatal("restore did not acquire exclusive Store access after API request completed")
	}
	if result.err != nil {
		t.Fatalf("beginStoreRestore: %v", result.err)
	}
	result.release()

	afterRecorder := httptest.NewRecorder()
	gated.ServeHTTP(afterRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/proxies", nil))
	if afterRecorder.Code != http.StatusOK {
		t.Fatalf("API request after restore release status=%d, want %d", afterRecorder.Code, http.StatusOK)
	}
}


func TestCloseWebSocketsCancelsBrowserRPCContextsAndClosesSocket(t *testing.T) {
	serverRead := make(chan error, 1)
	upgrader := websocket.Upgrader{}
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

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{ctx: ctx, cancel: cancel, conn: conn}
	app := &App{browserWSClients: map[*browserEventClient]struct{}{client: {}}}

	app.CloseWebSockets("test shutdown")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("browser RPC context was not canceled during WebSocket shutdown")
	}
	select {
	case err := <-serverRead:
		if err == nil {
			t.Fatal("server-side WebSocket read unexpectedly succeeded after shutdown")
		}
	case <-time.After(time.Second):
		t.Fatal("browser WebSocket connection remained open after shutdown")
	}
}


func TestBrowserWebSocketDoesNotHoldStoreLeaseForConnectionLifetime(t *testing.T) {
	app := &App{}
	entered := make(chan struct{})
	release := make(chan struct{})
	handler := app.withStoreAccessGate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-release // Model the lifetime of an upgraded browser WebSocket.
	}))

	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/events/ws", nil))
		close(done)
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("browser WebSocket handler did not start")
	}

	storeLockAcquired := make(chan struct{})
	storeLockReleased := make(chan struct{})
	go func() {
		app.storeAccessMu.Lock()
		close(storeLockAcquired)
		app.storeAccessMu.Unlock()
		close(storeLockReleased)
	}()
	select {
	case <-storeLockAcquired:
		// Restore can take the exclusive gate; each RPC separately owns a lease.
	case <-time.After(time.Second):
		close(release)
		t.Fatal("long-lived browser WebSocket retained the Store read lock")
	}
	<-storeLockReleased
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("browser WebSocket handler did not exit")
	}
}


func TestBrowserSessionRevocationCancelsRPCContextBeforeSocketClose(t *testing.T) {
	serverRead := make(chan error, 1)
	upgrader := websocket.Upgrader{}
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

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{ctx: ctx, cancel: cancel, conn: conn, username: "admin"}
	app := &App{browserWSClients: map[*browserEventClient]struct{}{client: {}}}

	app.revokeBrowserEventSessions("admin")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("browser RPC context was not cancelled during session revocation")
	}
	select {
	case err := <-serverRead:
		if err == nil {
			t.Fatal("server-side WebSocket read unexpectedly succeeded after session revocation")
		}
	case <-time.After(time.Second):
		t.Fatal("browser WebSocket remained open after session revocation")
	}
}
