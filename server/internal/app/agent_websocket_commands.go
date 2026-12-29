package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type agentWSCommandLock struct {
	gate chan struct{}
	refs int
}

func (a *App) lockAgentWSCommandContext(ctx context.Context, machineCode string) (func(), error) {
	if ctx == nil { ctx = context.Background() }
	a.agentWSCommandMu.Lock()
	if a.agentWSCommandLocks == nil { a.agentWSCommandLocks = make(map[string]*agentWSCommandLock) }
	lock := a.agentWSCommandLocks[machineCode]
	if lock == nil {
		lock = &agentWSCommandLock{gate: make(chan struct{}, 1)}
		lock.gate <- struct{}{}
		a.agentWSCommandLocks[machineCode] = lock
	}
	lock.refs++
	a.agentWSCommandMu.Unlock()
	releaseRef := func() {
		a.agentWSCommandMu.Lock()
		lock.refs--
		if lock.refs == 0 && a.agentWSCommandLocks[machineCode] == lock { delete(a.agentWSCommandLocks, machineCode) }
		a.agentWSCommandMu.Unlock()
	}
	if err := ctx.Err(); err != nil { releaseRef(); return nil, err }
	select {
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	case <-lock.gate:
		if err := ctx.Err(); err != nil { lock.gate <- struct{}{}; releaseRef(); return nil, err }
	}
	var once sync.Once
	return func() { once.Do(func() { lock.gate <- struct{}{}; releaseRef() }) }, nil
}

func (a *App) lockAgentWSCommand(machineCode string) func() {
	unlock, err := a.lockAgentWSCommandContext(context.Background(), machineCode)
	if err != nil { panic(err) }
	return unlock
}

func (a *App) sendAgentWSCommand(conn *websocket.Conn, machineCode, requestID string) error {
	return a.sendAgentWSCommandContext(context.Background(), conn, machineCode, requestID)
}

func (a *App) sendAgentWSCommandContext(parent context.Context, conn *websocket.Conn, machineCode, requestID string) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return err
	}
	raw := strings.TrimSpace(settings["agent_command_"+machineCode])
	if raw == "" {
		return writeAgentWSJSON(conn, machineCode, map[string]any{"type": "command.none", "id": requestID})
	}
	var command map[string]any
	if err := json.Unmarshal([]byte(raw), &command); err != nil {
		return fmt.Errorf("解析待执行命令失败: %w", err)
	}
	if err := writeAgentWSJSON(conn, machineCode, map[string]any{"type": "command.deliver", "id": requestID, "command": command}); err != nil {
		return fmt.Errorf("发送待执行命令失败: %w", err)
	}
	fmt.Printf("agent_ws: command delivered machine_code=%q request_id=%q command_id=%v command_type=%v\n", machineCode, requestID, command["id"], command["type"])
	return nil
}

func (a *App) ackAgentWSCommand(machineCode, commandID, status, message, config string) error {
	return a.ackAgentWSCommandContext(context.Background(), machineCode, commandID, status, message, config)
}

func (a *App) ackAgentWSCommandContext(parent context.Context, machineCode, commandID, status, message, config string) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if strings.TrimSpace(commandID) == "" || (status != "success" && status != "failed") || len(message) > 2048 {
		return fmt.Errorf("命令 ID、状态或结果消息无效")
	}
	// Treat Agent-provided command output as untrusted: redact credentials and
	// local filesystem paths before persisting it or publishing it to the UI.
	message = sanitizeAgentWebSocketText(message)
	if len(config) > 8<<10 { return fmt.Errorf("Agent 返回的配置数据超过 8 KiB") }
	_, matched, err := a.store.AckAgentCommandWithConfigContext(ctx, machineCode, commandID, status, message, config, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("原子保存命令结果失败: %w", err)
	}
	if !matched {
		return fmt.Errorf("命令已被替换或不存在")
	}
	fmt.Printf("agent_ws: command ack persisted machine_code=%q command_id=%q status=%q message=%q\n", machineCode, commandID, status, message)
	now := time.Now()
	a.publishBrowserEvent(map[string]any{"type": "agent.command.updated", "machine_code": machineCode, "command_id": commandID, "status": status, "message": message, "at": now.Unix(), "at_ms": now.UnixMilli()})
	return nil
}
