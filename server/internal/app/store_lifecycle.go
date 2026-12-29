package app

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"

)

var errStoreRestoreInProgress = errors.New("PostgreSQL restore is already in progress")

// withStoreAccessGate keeps the Store pointer stable for each in-flight API
// request and long-lived Agent WebSocket. Browser WebSockets use short handshake
// and per-RPC leases so an upgraded socket cannot hide RPC work from restore.
// The restore endpoint is serialized separately before authentication.
func (a *App) withStoreAccessGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/v1/events/ws" {
			// Browser WebSockets acquire a short Store lease during the ticket
			// handshake and a separate lease for every RPC. Holding this gate for
			// the entire upgraded connection would hide in-flight RPC goroutines
			// from restore's exclusive Store switch.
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
	a.storeRestoreFailed.Store(false)

	a.closeActiveWebSockets("Master PostgreSQL restore in progress")

	a.storeAccessMu.Lock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			a.storeAccessMu.Unlock()
			// A failed rollback/reopen is fail-stop: release the mutex so shutdown
			// can proceed, but keep the API gate raised until the process restarts.
			if !a.storeRestoreFailed.Load() {
				a.storeRestoreInProgress.Store(false)
			}
		})
	}
	return release, nil
}

func (a *App) markStoreRestoreFailed(stage string, err error) {
	a.storeRestoreFailed.Store(true)
	slog.Error("PostgreSQL restore left Store unavailable; API gate remains closed", "stage", stage, "error", err)
}

func (a *App) closeActiveWebSockets(reason string) {
	agentConnections := make([]*agentWSConnection, 0)
	a.agentWSMu.Lock()
	for _, session := range a.agentWSConnections {
		if session != nil {
			agentConnections = append(agentConnections, session)
		}
	}
	for session := range a.agentWSPending {
		if session != nil {
			agentConnections = append(agentConnections, session)
		}
	}
	a.agentWSMu.Unlock()
	for _, session := range agentConnections {
		if session.cancel != nil { session.cancel() }
		if session.conn != nil { closeAgentWebSocket(session.conn, reason) }
	}

	browserClients := make([]*browserEventClient, 0)
	a.browserWSSessionMu.Lock()
	a.browserWSMu.Lock()
	for client := range a.browserWSClients {
		browserClients = append(browserClients, client)
	}
	a.browserWSMu.Unlock()
	a.browserWSSessionMu.Unlock()
	for _, client := range browserClients {
		if client == nil {
			continue
		}
		// Cancel queued/in-flight browser RPC contexts before closing the socket.
		if client.cancel != nil {
			client.cancel()
		}
		if client.conn != nil {
			client.mu.Lock()
			_ = client.conn.Close()
			client.mu.Unlock()
		}
	}
}

// CloseWebSockets terminates hijacked WebSocket connections before HTTP shutdown.
// net/http does not include hijacked connections in Server.Shutdown.
func (a *App) CloseWebSockets(reason string) {
	a.webSocketsClosing.Store(true)
	a.closeActiveWebSockets(reason)
}

// Close stops long-lived WebSockets, waits for active Store users, and closes
// the PostgreSQL pool. It is intended for process shutdown after HTTP Shutdown.
func (a *App) Close() error {
	a.webSocketsClosing.Store(true)
	a.closeActiveWebSockets("Master is shutting down")
	a.storeAccessMu.Lock()
	defer a.storeAccessMu.Unlock()
	return a.store.db.Close()
}
