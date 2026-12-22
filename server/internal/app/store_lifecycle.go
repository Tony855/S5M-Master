package app

import (
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/gorilla/websocket"
)

var errStoreRestoreInProgress = errors.New("PostgreSQL restore is already in progress")

// withStoreAccessGate keeps the Store pointer stable for every in-flight API
// request and WebSocket handler. The restore endpoint is serialized separately
// before authentication and enters the exclusive gate only at the pool switch.
func (a *App) withStoreAccessGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if a.storeRestoreInProgress.Load() {
			writeErr(w, http.StatusServiceUnavailable, "主控端正在切换 PostgreSQL 数据库，请稍后重试")
			return
		}
		if r.URL.Path == "/api/v1/restore" {
			next.ServeHTTP(w, r)
			return
		}
		a.storeAccessMu.RLock()
		defer a.storeAccessMu.RUnlock()
		// Close the check/lock race: a restore may have started while this
		// request was waiting for the shared lock.
		if a.storeRestoreInProgress.Load() {
			writeErr(w, http.StatusServiceUnavailable, "主控端正在切换 PostgreSQL 数据库，请稍后重试")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// beginStoreRestore rejects new API work, closes long-lived WebSockets, and
// waits for every in-flight HTTP/Agent/browser handler to release its shared
// Store lock before the caller closes or replaces the PostgreSQL pool.
func (a *App) beginStoreRestore() (func(), error) {
	if !a.storeRestoreInProgress.CompareAndSwap(false, true) {
		return nil, errStoreRestoreInProgress
	}

	agentConnections := make([]*websocket.Conn, 0)
	a.agentWSMu.Lock()
	for _, session := range a.agentWSConnections {
		if session != nil && session.conn != nil {
			agentConnections = append(agentConnections, session.conn)
		}
	}
	a.agentWSMu.Unlock()
	for _, conn := range agentConnections {
		closeAgentWebSocket(conn, "Master PostgreSQL restore in progress")
	}

	browserClients := make([]*browserEventClient, 0)
	a.browserWSMu.Lock()
	for client := range a.browserWSClients {
		browserClients = append(browserClients, client)
	}
	a.browserWSMu.Unlock()
	for _, client := range browserClients {
		if client == nil || client.conn == nil {
			continue
		}
		client.mu.Lock()
		_ = client.conn.Close()
		client.mu.Unlock()
	}

	// The exclusive lock waits for already-running REST and WebSocket handlers
	// to exit. No new API handler can pass the atomic maintenance check.
	a.storeAccessMu.Lock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			a.storeAccessMu.Unlock()
			a.storeRestoreInProgress.Store(false)
		})
	}
	return release, nil
}
