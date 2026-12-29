package app

import (
	"context"
	"fmt"
	"time"
)

// signalAgentWSConfigAvailable coalesces wake-ups per authenticated session.
// The pending immutable snapshot in PostgreSQL, not this channel, is authoritative.
func (a *App) signalAgentWSConfigAvailable(machineCode string) {
	a.agentWSMu.Lock()
	session := a.agentWSConnections[machineCode]
	if session != nil && session.configWake != nil {
		select {
		case session.configWake <- struct{}{}:
		default:
		}
	}
	a.agentWSMu.Unlock()
}

func (a *App) runAgentWSConfigNotificationLoop(ctx context.Context, session *agentWSConnection) {
	a.runAgentWSConfigNotificationLoopWithInterval(ctx, session, 30*time.Second)
}

func (a *App) runAgentWSConfigNotificationLoopWithInterval(ctx context.Context, session *agentWSConnection, retryInterval time.Duration) {
	a.runAgentWSConfigNotificationLoopWithNotifier(ctx, session, retryInterval, a.sendAgentWSConfigAvailable)
}

// runAgentWSConfigNotificationLoopWithNotifier keeps retry scheduling independent
// from the notification operation, allowing deterministic transient-failure tests.
func (a *App) runAgentWSConfigNotificationLoopWithNotifier(ctx context.Context, session *agentWSConnection, retryInterval time.Duration, notify func(context.Context, *agentWSConnection) error) {
	if session == nil || session.configWake == nil || notify == nil {
		return
	}
	// A wake-up can coincide with a transient database/lock failure. Keep the
	// durable pending snapshot recoverable while this socket remains connected,
	// even when the original in-memory wake-up has already been consumed.
	if retryInterval <= 0 { retryInterval = 30 * time.Second }
	retryTicker := time.NewTicker(retryInterval)
	defer retryTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-session.configWake:
		case <-retryTicker.C:
		}
		// Do not notify until this exact authenticated session has persisted
		// its first heartbeat; stale last-seen data from a prior socket is not
		// evidence that the replacement session is ready.
		select {
		case <-ctx.Done():
			return
		case <-session.heartbeatReady:
		}
		if err := notify(ctx, session); err != nil && ctx.Err() == nil {
			fmt.Printf("agent_ws: config notification deferred machine_code=%q: %s\n",
				session.machineCode, safeAgentWebSocketError("检查待应用配置通知", err))
		}
	}
}

func (a *App) sendAgentWSConfigAvailable(parent context.Context, session *agentWSConnection) error {
	if session == nil || session.conn == nil || session.machineCode == "" {
		return fmt.Errorf("invalid Agent WebSocket notification session")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	unlockNode, err := a.lockAgentWSCommandContext(ctx, session.machineCode)
	if err != nil { return err }
	defer unlockNode()

	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil { return err }
	defer unlockPolicy()

	a.agentWSMu.Lock()
	current := a.agentWSConnections[session.machineCode] == session
	a.agentWSMu.Unlock()
	if !current { return fmt.Errorf("Agent WebSocket session was superseded") }

	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, session.machineCode)
	if err != nil { return err }
	if reviewReason != "" { return nil }

	pending, err := a.store.PendingAgentApplySnapshot(ctx, session.machineCode)
	if err != nil { return err }
	if pending == nil { return nil }
	if err := a.validatePendingAgentApplyGeneration(ctx, session.machineCode, pending); err != nil {
		return fmt.Errorf("pending Apply generation is not eligible for notification: %w", err)
	}

	// Recheck the session fence immediately before the write. Replacement and
	// revocation take the same per-Agent command lock, so an old socket cannot
	// receive a notification after a newer session has taken ownership.
	a.agentWSMu.Lock()
	current = a.agentWSConnections[session.machineCode] == session
	a.agentWSMu.Unlock()
	if !current { return fmt.Errorf("Agent WebSocket session was superseded before notification") }

	return writeAgentWSJSON(session.conn, session.machineCode, map[string]any{
		"type": "config.available",
		"request_id": pending.RequestID,
		"config_generation": pending.Generation,
		"sha256": pending.SHA256,
	})
}
