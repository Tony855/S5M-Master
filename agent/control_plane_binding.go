package main

import (
	"net/http"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// Binding generation, active control socket and credential-rejection state.
var agentActiveWSMu sync.Mutex
var agentActiveWSConn *websocket.Conn
var agentBindingGeneration atomic.Uint64
var agentConnected atomic.Bool
var agentConnectionFailed atomic.Bool
var agentAuthorizationConfirmed atomic.Bool

type agentCredentialRejectedError struct {
	statusCode int
}

func lockAgentBind() func() {
	agentBindMu.Lock()
	return agentBindMu.Unlock
}

func tryLockAgentBind() (func(), bool) {
	if !agentBindMu.TryLock() {
		return nil, false
	}
	return agentBindMu.Unlock, true
}

func newAgentHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              "0.0.0.0:80",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}

func setAgentActiveWebSocket(conn *websocket.Conn, expectedGeneration uint64) bool {
	agentActiveWSMu.Lock()
	defer agentActiveWSMu.Unlock()
	if agentBindingGeneration.Load() != expectedGeneration {
		return false
	}
	agentActiveWSConn = conn
	// A newly dialed socket is not connected until its first heartbeat is
	// acknowledged by the Master. Never carry a previous session's state over.
	agentConnected.Store(false)
	return true
}

func markAgentWebSocketConnected(conn *websocket.Conn, expectedGeneration uint64) bool {
	agentActiveWSMu.Lock()
	defer agentActiveWSMu.Unlock()
	if agentActiveWSConn != conn || agentBindingGeneration.Load() != expectedGeneration {
		return false
	}
	agentConnected.Store(true)
	agentAuthorizationConfirmed.Store(true)
	return true
}

func clearAgentActiveWebSocket(conn *websocket.Conn) {
	agentActiveWSMu.Lock()
	if agentActiveWSConn == conn {
		agentActiveWSConn = nil
		agentConnected.Store(false)
	}
	agentActiveWSMu.Unlock()
}

func closeAgentWebSocketForRebind(conn *websocket.Conn) {
	if conn == nil {
		return
	}
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Agent credentials rebound"),
		time.Now().Add(time.Second))
	_ = conn.Close()
}

func closeAgentActiveWebSocketForRebind() {
	agentActiveWSMu.Lock()
	conn := agentActiveWSConn
	agentActiveWSConn = nil
	agentConnected.Store(false)
	agentActiveWSMu.Unlock()
	closeAgentWebSocketForRebind(conn)
}

func markAgentBindingCommitted() {
	agentActiveWSMu.Lock()
	agentBindingGeneration.Add(1)
	conn := agentActiveWSConn
	agentActiveWSConn = nil
	agentConnected.Store(false)
	agentConnectionFailed.Store(false)
	agentAuthorizationConfirmed.Store(false)
	agentActiveWSMu.Unlock()
	closeAgentWebSocketForRebind(conn)
}

func markAgentConnectionFailed(expectedGeneration uint64) bool {
	agentActiveWSMu.Lock()
	defer agentActiveWSMu.Unlock()
	if agentBindingGeneration.Load() != expectedGeneration {
		return false
	}
	agentConnectionFailed.Store(true)
	return true
}

func runAgentConnectionAttempt(cfg Config, generation uint64, probe func(Config) error, session func(Config, uint64) error) (bool, error) {
	if agentBindingGeneration.Load() != generation {
		return false, nil
	}
	sessionErr := session(cfg, generation)
	// A rebind may invalidate the session while its handshake is in flight.
	// Do not let that stale attempt publish an error for the newly saved binding.
	if agentBindingGeneration.Load() != generation {
		return false, nil
	}
	if sessionErr != nil && !isAgentAuthorizationRevoked(sessionErr) {
		// Probe only after the authenticated WebSocket attempt has failed. This
		// preserves HTTP diagnostics without delaying or gating control-plane recovery.
		if probeErr := probe(cfg); probeErr != nil {
			fmt.Printf("主控 HTTP 连通性探测失败（仅诊断）: %s\n", safeMihomoValidationDiagnostic([]byte(probeErr.Error())))
		}
	}
	return true, sessionErr
}

func isAgentCredentialRejected(err error) bool {
	var rejected *agentCredentialRejectedError
	return errors.As(err, &rejected)
}

func lockAgentAfterCredentialRejection(stop func() error) error {
	agentAuthorizationConfirmed.Store(false)
	state, stateErr := readAgentRuntimeLifecycleState()
	var lockErr error
	if stateErr != nil || state.Mode != agentRuntimeLocked {
		lockErr = lockAgentRuntimeLifecycle("Master rejected Agent credentials; data plane remains Locked until authorization is restored and a higher-generation policy is activated")
	}
	var stopErr error
	if stop != nil {
		stopErr = stop()
	}
	return errors.Join(lockErr, stopErr)
}

func isAgentAuthorizationRevoked(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "agent authorization revoked")
}

func clearRevokedAgentBinding() error {
	unlock := lockAgentBind()
	defer unlock()
	agentBindingGeneration.Add(1)
	closeAgentActiveWebSocketForRebind()
	err := os.Remove(filepath.Join(mihomoHome(), "agent.json"))
	if err != nil && !os.IsNotExist(err) { return fmt.Errorf("清除已撤销的本地绑定凭证失败: %w", err) }
	agentConnectionFailed.Store(false)
	agentAuthorizationConfirmed.Store(false)
	return nil
}

func (e *agentCredentialRejectedError) Error() string {
	if e == nil {
		return "Agent credentials rejected by controller"
	}
	return fmt.Sprintf("Agent credentials rejected by controller: WebSocket handshake HTTP %d", e.statusCode)
}
