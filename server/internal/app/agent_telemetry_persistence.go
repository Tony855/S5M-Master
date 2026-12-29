package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type agentTelemetryPersistRequest struct {
	status     map[string]any
	receivedAt time.Time
}

type agentTelemetryPersistenceLock struct {
	gate chan struct{}
	refs int
}

// lockAgentTelemetryPersistenceContext serializes only status snapshot writers
// for one Agent. It is intentionally separate from the command lock so a slow
// telemetry database write cannot stall the WebSocket read loop or commands.
func (a *App) lockAgentTelemetryPersistenceContext(ctx context.Context, machineCode string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.agentTelemetryPersistenceMu.Lock()
	if a.agentTelemetryPersistenceLocks == nil {
		a.agentTelemetryPersistenceLocks = make(map[string]*agentTelemetryPersistenceLock)
	}
	lock := a.agentTelemetryPersistenceLocks[machineCode]
	if lock == nil {
		lock = &agentTelemetryPersistenceLock{gate: make(chan struct{}, 1)}
		lock.gate <- struct{}{}
		a.agentTelemetryPersistenceLocks[machineCode] = lock
	}
	lock.refs++
	a.agentTelemetryPersistenceMu.Unlock()

	releaseRef := func() {
		a.agentTelemetryPersistenceMu.Lock()
		lock.refs--
		if lock.refs == 0 && a.agentTelemetryPersistenceLocks[machineCode] == lock {
			delete(a.agentTelemetryPersistenceLocks, machineCode)
		}
		a.agentTelemetryPersistenceMu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		releaseRef()
		return nil, err
	}
	select {
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	case <-lock.gate:
		if err := ctx.Err(); err != nil {
			lock.gate <- struct{}{}
			releaseRef()
			return nil, err
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			lock.gate <- struct{}{}
			releaseRef()
		})
	}, nil
}

func enqueueAgentTelemetryPersistence(session *agentWSConnection, request agentTelemetryPersistRequest) {
	if session == nil || session.telemetryQueue == nil {
		return
	}
	// A single-slot queue coalesces bursts to the newest snapshot. Persistence
	// is best-effort; the live Browser event stream remains independent.
	select {
	case session.telemetryQueue <- request:
		return
	default:
	}
	select {
	case <-session.telemetryQueue:
	default:
	}
	select {
	case session.telemetryQueue <- request:
	default:
	}
}

func (a *App) runAgentTelemetryPersistence(ctx context.Context, session *agentWSConnection) {
	if session == nil || session.telemetryQueue == nil {
		return
	}
	var pending *agentTelemetryPersistRequest
	for {
		if pending == nil {
			select {
			case <-ctx.Done():
				return
			case request := <-session.telemetryQueue:
				pending = &request
			}
		}

		a.agentWSMu.Lock()
		lastPersistAt := a.agentTelemetryPersistAt[session.machineCode]
		a.agentWSMu.Unlock()
		wait := 5*time.Second - time.Since(lastPersistAt)
		if !lastPersistAt.IsZero() && wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return
			case request := <-session.telemetryQueue:
				if !timer.Stop() {
					select { case <-timer.C: default: }
				}
				// Replace a stale pending snapshot while the throttle window runs.
				pending = &request
				continue
			case <-timer.C:
			}
		}

		request := *pending
		pending = nil
		if ctx.Err() != nil {
			return
		}
		a.persistAgentTelemetrySnapshot(ctx, session, request)
	}
}

func (a *App) persistAgentTelemetrySnapshot(parent context.Context, session *agentWSConnection, request agentTelemetryPersistRequest) {
	if session == nil || request.receivedAt.IsZero() {
		return
	}
	unlock, err := a.lockAgentTelemetryPersistenceContext(parent, session.machineCode)
	if err != nil {
		return
	}
	defer unlock()
	if parent.Err() != nil {
		return
	}

	// Session identity is checked after acquiring the per-Agent persistence
	// fence. Reconnect and revocation take this same fence before replacing or
	// removing the active session pointer, so an old generation cannot write
	// after either transition commits.
	a.agentWSMu.Lock()
	active := a.agentWSConnections[session.machineCode] == session
	if !active {
		a.agentWSMu.Unlock()
		return
	}
	if a.agentTelemetryPersistAt == nil {
		a.agentTelemetryPersistAt = make(map[string]time.Time)
	}
	// Throttle failed attempts too, so a database outage cannot create a
	// tight retry loop. The next queued snapshot is retained until this window.
	a.agentTelemetryPersistAt[session.machineCode] = time.Now()
	a.agentWSMu.Unlock()

	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		fmt.Printf("agent_ws: telemetry snapshot read failed machine_code=%q: %s\n",
			session.machineCode, safeAgentWebSocketError("读取统计快照", err))
		return
	}
	var saved map[string]any
	raw := strings.TrimSpace(settings["agent_status_"+session.machineCode])
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			fmt.Printf("agent_ws: telemetry snapshot decode failed machine_code=%q: %s\n",
				session.machineCode, safeAgentWebSocketError("解析已有统计快照", err))
		}
	}
	if saved == nil {
		saved = make(map[string]any)
	}
	for key, value := range request.status {
		saved[key] = value
	}
	// Server receive time, not the Agent's wall clock, is the freshness source.
	saved["telemetry_received_at_ms"] = request.receivedAt.UnixMilli()
	payload, err := json.Marshal(saved)
	if err != nil {
		fmt.Printf("agent_ws: telemetry snapshot encode failed machine_code=%q: %s\n",
			session.machineCode, safeAgentWebSocketError("序列化统计快照", err))
		return
	}
	if err := a.store.UpdateSettingsContext(ctx, map[string]string{
		"agent_status_" + session.machineCode: string(payload),
	}); err != nil {
		fmt.Printf("agent_ws: telemetry snapshot persistence failed machine_code=%q: %s\n",
			session.machineCode, safeAgentWebSocketError("保存统计快照", err))
	}
}
