package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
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


func TestCloseWebSocketsCancelsBrowserRPCContexts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &browserEventClient{ctx: ctx, cancel: cancel}
	app := &App{browserWSClients: map[*browserEventClient]struct{}{client: {}}}

	app.CloseWebSockets("test shutdown")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("browser RPC context was not canceled during WebSocket shutdown")
	}
}
