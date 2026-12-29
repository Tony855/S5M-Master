package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

)

const (
	agentWSMaxMessageBytes         = 16 << 10
	agentWSPingInterval    = 30 * time.Second
	agentWSHeartbeatTTL    = 5 * time.Minute
	agentWSMaxVersionBytes = 128
	agentWSMaxErrorBytes   = 2048
	)

var agentWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// Agent clients do not need browser Origin headers. Reject browser-originated
	// connections rather than accepting arbitrary cross-site WebSocket requests.
	CheckOrigin: func(r *http.Request) bool {
		return strings.TrimSpace(r.Header.Get("Origin")) == ""
	},
}

func closeAgentWebSocket(conn *websocket.Conn, reason string) {
	if conn == nil {
		return
	}
	_ = conn.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, reason),
		time.Now().Add(time.Second),
	)
	_ = conn.Close()
}

type agentWSConnection struct {
	conn         *websocket.Conn
	cancel       context.CancelFunc
	machineCode  string
	backgroundWG sync.WaitGroup
}

func runAgentWSPingLoop(ctx context.Context, conn *websocket.Conn, machineCode string, interval time.Duration) {
	if interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Gorilla permits WriteControl concurrently with the session's data
			// writer. A bounded Ping keeps half-open Agent sessions detectable
			// without serializing heartbeat/config traffic behind a data write.
			if err := conn.WriteControl(websocket.PingMessage, []byte("s5m-agent"), time.Now().Add(5*time.Second)); err != nil {
				fmt.Printf("agent_ws: ping failed machine_code=%q: %s\\n", machineCode, safeAgentWebSocketError("发送心跳探测", err))
				_ = conn.Close()
				return
			}
		}
	}
}








// writeAgentWSJSON applies a bounded write deadline to every server-to-Agent
// frame. Without this, a slow or half-open peer can stall command/config handling
// indefinitely and make the control channel appear unresponsive.
func writeAgentWSJSON(conn *websocket.Conn, machineCode string, payload any) error {
	messageType := "unknown"
	switch message := payload.(type) {
	case map[string]any:
		if value, ok := message["type"].(string); ok {
			messageType = value
		}
	case map[string]string:
		if value, ok := message["type"]; ok {
			messageType = value
		}
	}
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		fmt.Printf("agent_ws: set write deadline failed machine_code=%q message_type=%q: %s\n", machineCode, messageType, safeAgentWebSocketError("设置写入超时", err))
		return err
	}
	if err := conn.WriteJSON(payload); err != nil {
		fmt.Printf("agent_ws: write failed machine_code=%q message_type=%q: %s\n", machineCode, messageType, safeAgentWebSocketError("发送消息", err))
		return err
	}
	return nil
}



func (a *App) handleAgentWebSocket(w http.ResponseWriter, r *http.Request) {
	machineCode, err := a.agentMachineFromRequestContext(r.Context(), r)
	if err != nil {
		if errors.Is(err, errAgentCredentialLookupUnavailable) {
			writeErr(w, http.StatusInternalServerError, "读取 Agent 授权失败")
			return
		}
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}

	conn, err := agentWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return // The upgrader has already written the HTTP error response.
	}
	defer conn.Close()

	// Track upgraded sockets before they wait for the per-Agent command lock.
	// Shutdown and revocation must be able to cancel these pending sessions too.
	sessionCtx, cancelSession := context.WithCancel(r.Context())
	session := &agentWSConnection{conn: conn, cancel: cancelSession, machineCode: machineCode}
	a.agentWSMu.Lock()
	if a.agentWSPending == nil {
		a.agentWSPending = make(map[*agentWSConnection]struct{})
	}
	a.agentWSPending[session] = struct{}{}
	a.agentWSMu.Unlock()
	defer func() {
		cancelSession()
		// Closing the socket interrupts any in-flight bounded control write;
		// join the session-owned Ping loop before unregistering the session.
		_ = conn.Close()
		session.backgroundWG.Wait()
		a.agentWSMu.Lock()
		delete(a.agentWSPending, session)
		if a.agentWSConnections[machineCode] == session {
			delete(a.agentWSConnections, machineCode)
		}
		a.agentWSMu.Unlock()
	}()

	// Restore can raise its gate and snapshot active/pending sessions just
	// before this upgraded socket is registered. Recheck after registration:
	// either this check observes the gate, or restore's snapshot sees us.
	if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() {
		cancelSession()
		closeAgentWebSocket(conn, "Master PostgreSQL restore in progress")
		return
	}

	// Serialize session replacement with per-Agent command delivery/ACK. Without
	// this fence, a new socket could supersede the old generation after the old
	// socket passed its generation check but before it sent a command or persisted
	// an ACK. Keep lock ordering consistent: command lock, then agentWSMu.
	unlockCommand, lockErr := a.lockAgentWSCommandContext(sessionCtx, machineCode)
	if lockErr != nil { closeAgentWebSocket(conn, "Agent connection cancelled while waiting for command lock"); return }

	// The credential may have been revoked after the initial JWT check but
	// before the WebSocket upgrade completed. Revalidate under the same lock
	// used by revocation before registering this socket: telemetry intentionally
	// relies on the registered session generation instead of querying PostgreSQL
	// for every frame.
	// The per-Agent lock fences revocation and replacement while this
	// credential lookup runs. Keep PostgreSQL reads outside the global session mutex.
	currentCode, authErr := a.agentMachineFromRequestContext(sessionCtx, r)
	if authErr != nil || currentCode != machineCode {
		unlockCommand()
		closeAgentWebSocket(conn, "Agent binding is no longer authorized")
		return
	}
	a.agentWSMu.Lock()

	// A newly authenticated connection supersedes any older connection for the
	// same Agent. Older sockets may still be blocked in ReadJSON, so every
	// heartbeat must verify its generation before it can mutate persisted state.
	if a.agentWSConnections == nil {
		a.agentWSConnections = make(map[string]*agentWSConnection)
	}
	// Detach the previous socket while holding the session mutex, but perform
	// the potentially blocking network close only after releasing the global lock.
	var previousSession *agentWSConnection
	if previous := a.agentWSConnections[machineCode]; previous != nil {
		previousSession = previous
	}
	delete(a.agentWSPending, session)
	a.agentWSConnections[machineCode] = session
	a.agentWSMu.Unlock()
	if previousSession != nil {
		if previousSession.cancel != nil { previousSession.cancel() }
		if previousSession.conn != nil { closeAgentWebSocket(previousSession.conn, "Agent connection superseded") }
	}
	unlockCommand()
	// Keep the generation counter after disconnect to prevent an ABA reuse.

	conn.SetReadLimit(agentWSMaxMessageBytes)
	_ = conn.SetReadDeadline(time.Now().Add(agentWSHeartbeatTTL))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(agentWSHeartbeatTTL))
	})

	if err := writeAgentWSJSON(conn, machineCode, map[string]any{
		"type":                   "welcome",
		"protocol":               1,
		"heartbeat_interval_sec": 30,
	}); err != nil {
		return
	}
	session.backgroundWG.Add(1)
	go func() {
		defer session.backgroundWG.Done()
		runAgentWSPingLoop(sessionCtx, conn, machineCode, agentWSPingInterval)
	}()

	for {
		messageType, payload, readErr := conn.ReadMessage()
		if readErr != nil {
			if !websocket.IsCloseError(readErr, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				fmt.Printf("agent_ws: read failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("读取消息", readErr))
			}
			return
		}
		if messageType != websocket.TextMessage {
			fmt.Printf("agent_ws: rejected non-text message machine_code=%q\n", machineCode)
			return
		}
		msg, decodeErr := decodeAgentWSMessage(payload)
		if decodeErr != nil {
			fmt.Printf("agent_ws: rejected ambiguous JSON machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("解析消息", decodeErr))
			return
		}
		if msg.Type == "telemetry" {
			if err := validateAgentWSTelemetry(msg.Status); err != nil {
				// Telemetry is a one-way stream: the Agent publisher does not read
				// per-frame responses. Sending an unsolicited error here would be
				// consumed as the next heartbeat/config/command response and tear
				// down an otherwise healthy control session.
				fmt.Printf("agent_ws: telemetry rejected machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("校验 Telemetry", err))
				_ = conn.SetReadDeadline(time.Now().Add(agentWSHeartbeatTTL))
				continue
			}
			sanitizeAgentStatusDiagnostics(msg.Status)
			receivedAt := time.Now()
			telemetry := map[string]any{
				"upload_speed": msg.Status["upload_speed"],
				"download_speed": msg.Status["download_speed"],
				"connections": msg.Status["connections"],
				"upload_total": msg.Status["upload_total"],
				"download_total": msg.Status["download_total"],
				"traffic_error": msg.Status["traffic_error"],
				"connections_error": msg.Status["connections_error"],
				"telemetry_received_at_ms": receivedAt.UnixMilli(),
			}
			if stale, ok := msg.Status["telemetry_stale"].(bool); ok {
				telemetry["telemetry_stale"] = stale
			}
			if sampledAt, ok := msg.Status["telemetry_sampled_at_ms"]; ok {
				telemetry["telemetry_sampled_at_ms"] = sampledAt
			}
			// Serialize persisted state changes per Agent, not globally. Revocation
			// and session replacement take the same per-Agent lock before agentWSMu.
			// This keeps a node's heartbeat/telemetry snapshots ordered while allowing
			// unrelated nodes to proceed during PostgreSQL I/O.
			unlockNode, lockErr := a.lockAgentWSCommandContext(sessionCtx, machineCode)
			if lockErr != nil { return }
			a.agentWSMu.Lock()
			if a.agentWSConnections[machineCode] != session {
				a.agentWSMu.Unlock()
				unlockNode()
				return
			}
			if a.agentTelemetrySeq == nil {
				a.agentTelemetrySeq = make(map[string]uint64)
			}
			a.agentTelemetrySeq[machineCode]++
			telemetryEventSeq := a.agentTelemetrySeq[machineCode]
			// The socket was authenticated at upgrade. Its generation/session
			// identity is the revocation fence; do not hit the credential store
			// for every 200ms telemetry frame. Heartbeats still revalidate tokens.
			// Keep the latest snapshot in the existing status record at most once
			// every 5 seconds.
			if a.agentTelemetryPersistAt == nil {
				a.agentTelemetryPersistAt = make(map[string]time.Time)
			}
			if a.agentTelemetryLogAt == nil {
				a.agentTelemetryLogAt = make(map[string]time.Time)
			}
			shouldPersist := receivedAt.Sub(a.agentTelemetryPersistAt[machineCode]) >= 5*time.Second
			shouldLog := shouldLogAgentTelemetry(receivedAt, a.agentTelemetryLogAt[machineCode], time.Minute)
			if shouldLog {
				a.agentTelemetryLogAt[machineCode] = receivedAt
			}
			if shouldPersist {
				// Throttle failed persistence attempts too; a database outage must
				// not turn every 200ms frame into another database read/write.
				a.agentTelemetryPersistAt[machineCode] = receivedAt
			}
			a.agentWSMu.Unlock()
			if shouldLog {
				fmt.Printf("agent_ws: telemetry received machine_code=%q upload_speed=%v download_speed=%v upload_total=%v download_total=%v connections=%v stale=%v traffic_error=%q connections_error=%q\n",
					machineCode, telemetry["upload_speed"], telemetry["download_speed"], telemetry["upload_total"], telemetry["download_total"], telemetry["connections"], telemetry["telemetry_stale"], telemetry["traffic_error"], telemetry["connections_error"])
			}
			if shouldPersist {
				// Bound both the snapshot read and write: this per-Agent lock also
				// fences revocation and session replacement.
				func() {
					persistCtx, cancel := context.WithTimeout(sessionCtx, 10*time.Second)
					defer cancel()
					settings, settingsErr := a.store.GetSettingsContext(persistCtx)
					if settingsErr != nil {
						fmt.Printf("agent_ws: telemetry snapshot read failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("读取统计快照", settingsErr))
						return
					}
					var saved map[string]any
					raw := strings.TrimSpace(settings["agent_status_"+machineCode])
					if raw != "" {
						if unmarshalErr := json.Unmarshal([]byte(raw), &saved); unmarshalErr != nil {
							fmt.Printf("agent_ws: telemetry snapshot decode failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("解析已有统计快照", unmarshalErr))
						}
					}
					if saved == nil {
						saved = make(map[string]any)
					}
					for key, value := range telemetry { saved[key] = value }
					// Persist server receive time separately from the Agent's sample clock
					// so dashboard freshness is not affected by remote clock skew.
					saved["telemetry_received_at_ms"] = receivedAt.UnixMilli()
					payload, marshalErr := json.Marshal(saved)
					if marshalErr != nil {
						fmt.Printf("agent_ws: telemetry snapshot encode failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("序列化统计快照", marshalErr))
					} else if updateErr := a.store.UpdateSettingsContext(persistCtx, map[string]string{"agent_status_"+machineCode: string(payload)}); updateErr != nil {
						fmt.Printf("agent_ws: telemetry snapshot persistence failed machine_code=%q: %s\n", machineCode, safeAgentWebSocketError("保存统计快照", updateErr))
					}
				}()
			}
			unlockNode()
			a.publishBrowserEvent(map[string]any{"type": "agent.telemetry.updated", "machine_code": machineCode, "event_seq": telemetryEventSeq, "received_at_ms": receivedAt.UnixMilli(), "status": telemetry})
			_ = conn.SetReadDeadline(time.Now().Add(agentWSHeartbeatTTL))
			continue
		}
		if msg.Type != "heartbeat" {
			if msg.Type == "config.request" {
				fmt.Printf("agent_ws: config request machine_code=%q id=%q client_sha256=%q\n", machineCode, msg.ID, msg.ConfigHash)
			} else {
				fmt.Printf("agent_ws: request received machine_code=%q type=%q id=%q\n", machineCode, msg.Type, msg.ID)
			}
		}
		if isAgentWSRequestMessageType(msg.Type) {
			// Serialize each node's operation with revocation, but never hold the
			// process-wide session mutex across credential or configuration DB I/O.
			unlockNode, lockErr := a.lockAgentWSCommandContext(sessionCtx, machineCode)
			if lockErr != nil { return }
			a.agentWSMu.Lock()
			stale := a.agentWSConnections[machineCode] != session
			a.agentWSMu.Unlock()
			if stale {
				unlockNode()
				_ = writeAgentWSJSON(conn, machineCode, map[string]string{"type": "error", "id": msg.ID, "message": "Agent WebSocket 连接已被更新连接取代"})
				return
			}
			authorizedCode, authErr := a.agentMachineFromRequestContext(sessionCtx, r)
			if authErr != nil || authorizedCode != machineCode {
				unlockNode()
				_ = writeAgentWSJSON(conn, machineCode, map[string]string{"type": "error", "id": msg.ID, "message": "Agent 未授权或授权已失效"})
				return
			}
			switch msg.Type {
			case "config.request":
				err = a.sendAgentWSConfig(sessionCtx, conn, machineCode, msg)
			case "command.request":
				err = a.sendAgentWSCommandContext(sessionCtx, conn, machineCode, msg.ID)
			case "command.ack":
				err = a.ackAgentWSCommandContext(sessionCtx, machineCode, msg.ID, msg.CommandStatus, msg.Message, msg.Config)
			case "config.ack":
				err = a.ackAgentWSApplyContext(sessionCtx, machineCode, msg)
			case "config.activated":
				err = a.ackAgentWSActivatedContext(sessionCtx, machineCode, msg)
			case "authorization_revocation.poll":
				if msg.ProtocolVersion != 2 { err = fmt.Errorf("unsupported authorization revocation protocol version %d", msg.ProtocolVersion) } else { err = a.sendAgentWSAuthorizationRevocationContext(sessionCtx, conn, machineCode, msg.ID) }
			case "authorization_revocation.ack":
				err = a.ackAgentWSAuthorizationRevocationContext(sessionCtx, machineCode, msg)
			case "authorization_revocation.clear.ack":
				err = a.ackAgentWSAuthorizationRevocationClearContext(sessionCtx, machineCode, msg)
			}
			unlockNode()
			if err != nil && msg.Type == "config.activated" {
				ctx, cancel := context.WithTimeout(sessionCtx, 5*time.Second)
				terminal, lookupErr := a.store.AgentApplyTransactionByRequestID(ctx, machineCode, msg.ID)
				cancel()
				if lookupErr == nil && terminal != nil && terminal.State == "failed" &&
					terminal.Generation == msg.ConfigGeneration && terminal.SHA256 == msg.AppliedSHA256 {
					_ = writeAgentWSJSON(conn, machineCode, map[string]any{
						"type": "config.activated.rejected", "id": msg.ID,
						"config_generation": msg.ConfigGeneration, "sha256": terminal.SHA256,
						"ok": false, "code": "apply_invalidated",
						"message": terminal.Message,
					})
					continue
				}
			}
			if err != nil {
				operation := "处理 Agent WebSocket 请求"
				if msg.Type == "config.request" {
					operation = "读取节点配置"
				} else if msg.Type == "command.request" {
					operation = "读取待执行命令"
				}
				message := safeAgentWebSocketError(operation, err)
				fmt.Printf("agent_ws: request failed machine_code=%q type=%q id=%q: %s\n", machineCode, msg.Type, msg.ID, message)
				errorPayload := map[string]any{"type": "error", "id": msg.ID, "message": message}
				if msg.Type == "authorization_revocation.poll" || msg.Type == "authorization_revocation.ack" || msg.Type == "authorization_revocation.clear.ack" {
					errorPayload["protocol_version"] = 2
				}
				_ = writeAgentWSJSON(conn, machineCode, errorPayload)
				continue
			}
			if msg.Type == "command.ack" {
				if err := writeAgentWSJSON(conn, machineCode, map[string]any{"type": "command.acknowledged", "id": msg.ID, "ok": true}); err != nil {
					return
				}
			} else if msg.Type == "config.ack" {
				if err := writeAgentWSJSON(conn, machineCode, map[string]any{"type":"config.acknowledged","id":msg.ID,"config_generation":msg.ConfigGeneration,"ok":true}); err != nil { return }
			} else if msg.Type == "config.activated" {
				if err := writeAgentWSJSON(conn, machineCode, map[string]any{"type":"config.activated.acknowledged","id":msg.ID,"config_generation":msg.ConfigGeneration,"ok":true}); err != nil { return }
			} else if msg.Type == "authorization_revocation.ack" {
				if err := writeAgentWSJSON(conn, machineCode, map[string]any{
					"type": "authorization_revocation.acknowledged",
					"protocol_version": 2,
					"id": msg.ID,
					"event_id": msg.RevocationEventID,
					"revoke_epoch": msg.RevocationEpoch,
					"ok": true,
				}); err != nil { return }
			} else if msg.Type == "authorization_revocation.clear.ack" {
				if err := writeAgentWSJSON(conn, machineCode, map[string]any{
					"type": "authorization_revocation.clear.acknowledged",
					"protocol_version": 2,
					"id": msg.ID,
					"clear_authorization_id": msg.ClearAuthorizationID,
					"ok": true,
				}); err != nil { return }
			}
			continue
		}
		if msg.Type != "heartbeat" || msg.Status == nil {
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{"type": "error", "id": msg.ID, "message": "不支持的 WebSocket 消息类型"})
			continue
		}
		if err := validateAgentWSStatus(msg.Status); err != nil {
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{
				"type":    "error",
				"id":      msg.ID,
				"message": err.Error(),
			})
			continue
		}
		sanitizeAgentStatusDiagnostics(msg.Status)
		receivedAt := time.Now()
		msg.Status["received_at"] = receivedAt.Unix()
		payload, marshalErr := json.Marshal(msg.Status)
		if marshalErr != nil {
			return
		}
		now := strconv.FormatInt(receivedAt.Unix(), 10)
		// Serialize this Agent's heartbeat with its telemetry persistence and
		// revocation/session replacement, but never hold the global session mutex
		// while PostgreSQL performs a potentially blocking write.
		unlockNode, lockErr := a.lockAgentWSCommandContext(sessionCtx, machineCode)
			if lockErr != nil { return }
		// Revocation and session replacement also take unlockNode first, so
		// credential lookup can safely happen without holding the global mutex.
		// This avoids blocking unrelated Agents on a PostgreSQL read.
		authorizedCode, authErr := a.agentMachineFromRequestContext(sessionCtx, r)
		a.agentWSMu.Lock()
		if a.agentWSConnections[machineCode] != session {
			a.agentWSMu.Unlock()
			unlockNode()
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{
				"type":    "error",
				"id":      msg.ID,
				"message": "Agent WebSocket 连接已被更新连接取代",
			})
			return
		}
		// Revalidate credentials for heartbeats as well as config/command
		// operations. The per-Agent lock fences revocation while this lookup runs.
		if authErr != nil || authorizedCode != machineCode {
			a.agentWSMu.Unlock()
			unlockNode()
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{
				"type":    "error",
				"id":      msg.ID,
				"message": "Agent 未授权或授权已失效",
			})
			return
		}
		if a.agentHeartbeatAt == nil {
			a.agentHeartbeatAt = make(map[string]int64)
		}
		if receivedAt.UnixNano() < a.agentHeartbeatAt[machineCode] {
			a.agentWSMu.Unlock()
			unlockNode()
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{
				"type":    "error",
				"id":      msg.ID,
				"message": "已忽略较旧的 Agent 心跳",
			})
			continue
		}
		a.agentWSMu.Unlock()
		persistCtx, cancelPersist := context.WithTimeout(sessionCtx, 10*time.Second)
		persistErr := a.store.UpdateSettingsContext(persistCtx, map[string]string{
			"agent_lastseen_" + machineCode: now,
			"agent_status_" + machineCode:   string(payload),
		})
		cancelPersist()
		if persistErr != nil {
			unlockNode()
			_ = writeAgentWSJSON(conn, machineCode, map[string]string{
				"type":    "error",
				"id":      msg.ID,
				"message": "保存 Agent 心跳失败",
			})
			continue
		}

		a.agentWSMu.Lock()
		a.agentHeartbeatAt[machineCode] = receivedAt.UnixNano()
		a.agentWSMu.Unlock()
		unlockNode()
		// A persisted heartbeat must be acknowledged before optional browser
		// event fan-out. A slow admin WebSocket must never hold the Agent in
		// "waiting for authenticated heartbeat" after the Master has accepted it.
		_ = conn.SetReadDeadline(time.Now().Add(agentWSHeartbeatTTL))
		if err := writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "heartbeat.ack",
			"id":   msg.ID,
			"ok":   true,
		}); err != nil {
			return
		}
		a.publishBrowserEvent(map[string]any{"type": "agent.status.updated", "machine_code": machineCode, "last_seen": receivedAt.Unix(), "server_time": time.Now().Unix(), "status": msg.Status})
	}
}

// sendAgentWSConfig returns only the configuration assigned to the authenticated machine.
// buildAgentApplyYAML creates the exact per-Agent runtime candidate from the
// administrator-saved draft and current authorization/runtime inputs. It never
// persists a draft or creates an Apply generation.


// createAgentApplySnapshot is the sole administrator-approved snapshot creation
// path. The authorization revision is checked again under the identity lock in
// PostgreSQL to close the candidate-generation/revocation race.

// validatePendingAgentApplyGeneration prevents a durable but stale Master
// snapshot from being redelivered after the Agent has already advanced its
// local lifecycle. The immediately preceding authenticated heartbeat supplies
// a fresh state report; unknown or stale reports fail closed.


// sendAgentWSConfig is read-only with respect to Apply transactions. It can
// redeliver one exact pending snapshot or report the already-active generation;
// only the administrator Apply action may allocate a new generation.


// ackAgentWSApply binds the receipt to the authenticated WebSocket machine identity.




// ackAgentWSActivated records the second, post-readiness receipt against the
// authenticated WebSocket identity and immutable transaction snapshot.




// sendAgentWSCommand redelivers the persisted pending command until an ACK is stored.
type agentWSCommandLock struct {
	gate chan struct{}
	refs int
}

// lockAgentWSCommandContext preserves per-Agent command ordering while allowing
// unrelated Agents to proceed. Waiters can abandon acquisition on cancellation.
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

// lockAgentWSCommand is retained for context-free tests and lifecycle callers.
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

// ackAgentWSCommand persists an ACK only for the currently pending command.
// Duplicate ACKs are accepted only when the prior result has the same command ID.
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
