package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"s5m-server/internal/agent"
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

type agentWSMessage = agent.WebSocketMessage

// rejectDuplicateAgentJSONMembers rejects ambiguous object members before
 // encoding/json can collapse duplicates or case-fold struct field names.
func rejectDuplicateAgentJSONMembers(data []byte) error { return agent.RejectDuplicateJSONMembers(data) }
func isCanonicalAgentJSONMemberName(value string) bool { return agent.IsCanonicalJSONMemberName(value) }

func decodeAgentWSMessage(data []byte) (agentWSMessage, error) {
	var message agentWSMessage
	if err := rejectDuplicateAgentJSONMembers(data); err != nil {
		return message, err
	}
	if err := json.Unmarshal(data, &message); err != nil {
		return message, err
	}
	return message, nil
}

// validateAgentWSStatus rejects malformed telemetry before it reaches persistent
// node status. JSON numbers decode as float64, so integer counters are bounded
// to the exact-integer range supported by float64.
func validateAgentWSStatus(status map[string]any) error {
	return agent.ValidateHeartbeatStatus(status)
}

func validateAgentWSTelemetry(status map[string]any) error {
	return agent.ValidateTelemetry(status)
}

func newAgentCommandID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("生成 Agent 命令 ID 失败: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}

func (a *App) queueAgentMihomoUpdate(machineCode, version, sha256sum string) error {
	return a.queueAgentMihomoUpdateContext(context.Background(), machineCode, version, sha256sum)
}

func (a *App) queueAgentMihomoUpdateContext(ctx context.Context, machineCode, version, sha256sum string) error {
	machineCode = strings.TrimSpace(machineCode)
	version = strings.TrimSpace(version)
	sha256sum = strings.ToLower(strings.TrimSpace(sha256sum))
	if !regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$").MatchString(machineCode) ||
		!regexp.MustCompile("^v[0-9]+\\.[0-9]+\\.[0-9]+$").MatchString(version) ||
		!regexp.MustCompile("^[a-f0-9]{64}$").MatchString(sha256sum) {
		return fmt.Errorf("机器码、版本号或 SHA-256 格式无效")
	}
	commandID, err := newAgentCommandID()
	if err != nil {
		return err
	}
	command := map[string]string{"id": commandID, "type": "update_mihomo", "version": version, "sha256": sha256sum}
	payload, err := json.Marshal(command)
	if err != nil {
		return fmt.Errorf("生成内核更新命令失败")
	}
	if err := a.store.QueueAuthorizedAgentCommandContext(ctx, machineCode, string(payload)); err != nil {
		if errors.Is(err, ErrAgentCommandPending) {
			return fmt.Errorf("该 Agent 已有待执行命令，请等待完成后重试")
		}
		return fmt.Errorf("Agent 未授权或保存内核更新命令失败: %w", err)
	}
	now := time.Now()
	a.publishBrowserEvent(map[string]any{"type": "agent.command.queued", "machine_code": machineCode, "command_id": command["id"], "command_type": command["type"], "version": version, "at": now.Unix(), "at_ms": now.UnixMilli()})
	return nil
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

func sanitizeAgentWebSocketText(value string) string {
	detail := strings.TrimSpace(value)
	// Handle both plain key=value diagnostics and JSON-like quoted fields.
	detail = regexp.MustCompile(`(?i)(["']?(?:secret|token|password|api[_-]?key)["']?\s*[:=]\s*)("[^"\\]*(?:\\.[^"\\]*)*"|'[^'\\]*(?:\\.[^'\\]*)*'|[^"'[:space:],;}{]+)`).ReplaceAllString(detail, "$1\"[已隐藏]\"")
	// Authorization headers commonly carry credentials without a token key.
	detail = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+)[A-Za-z0-9._~+/=-]+`).ReplaceAllString(detail, "$1[已隐藏]")
	detail = regexp.MustCompile(`([A-Za-z]:)?[/\\\\][^[:space:]\\"']+`).ReplaceAllString(detail, "[路径已隐藏]")
	detail = strings.Join(strings.Fields(detail), " ")
	if len(detail) > 600 {
		detail = detail[:600] + "…"
	}
	return detail
}

// sanitizeAgentStatusDiagnostics prevents Agent-provided error details from
// leaking credentials or local paths into persisted status, logs, and browser events.
func sanitizeAgentStatusDiagnostics(status map[string]any) {
	// The Master no longer consumes or exposes Agent-side SmartDNS telemetry.
	// Apply receipt fields belong to the Mihomo-only V2 transaction path.
	for _, key := range []string{
		"smartdns_image_included", "smartdns_available", "smartdns_control_supported",
		"smartdns_enabled", "smartdns_running", "smartdns_domestic_listener",
		"smartdns_dns_healthy", "smartdns_version", "smartdns_config_sha256",
		"smartdns_last_error",
	} {
		delete(status, key)
	}

	for _, key := range []string{"last_error", "traffic_error", "connections_error"} {
		if value, ok := status[key].(string); ok {
			status[key] = sanitizeAgentWebSocketText(value)
		}
	}
}

func safeAgentWebSocketError(operation string, err error) string {
	detail := "未知错误"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		detail = sanitizeAgentWebSocketText(err.Error())
	}
	return operation + "失败: " + detail
}

// shouldLogAgentTelemetry rate-limits successful receive diagnostics per Agent.
// It is independent from persistence throttling and never affects telemetry delivery.
func shouldLogAgentTelemetry(now, last time.Time, interval time.Duration) bool {
	return interval > 0 && (last.IsZero() || now.Sub(last) >= interval)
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
func (a *App) buildAgentApplyYAML(ctx context.Context, machineCode string) (string, string, error) {
	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, machineCode)
	if err != nil {
		return "", "", err
	}
	if reviewReason != "" {
		return "", "", fmt.Errorf("Agent %s 的策略授权或路由输入已变化，必须先由管理员复核并显式保存节点配置：%s", machineCode, reviewReason)
	}
	approved, err := a.store.GetNodeConfigContext(ctx, machineCode)
	if err != nil {
		return "", "", err
	}
	if approved == nil || strings.TrimSpace(approved.YAML) == "" {
		return "", "", fmt.Errorf("Agent %s 尚无管理员明确保存的 Managed YAML；保持 Bootstrap Direct，拒绝创建 Apply 快照", machineCode)
	}

	// Apply must use the same database-authoritative merge and managed DNS
	// pipeline as the candidate shown to the administrator. Do not apply the
	// saved draft directly: it may contain stale or hand-edited proxy entries
	// that are not present in the Agent's current authorization inventory.
	yml, _, err := a.buildNodeConfigCandidateContext(ctx, machineCode)
	if err != nil {
		return "", "", fmt.Errorf("构建与节点配置页一致的 Agent Apply 候选失败: %w", err)
	}

	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", "", fmt.Errorf("读取 Agent 运行能力失败: %w", err)
	}
	runtimeStatus, err := decodeAgentRuntimeCapabilitySnapshot(settings["agent_status_"+machineCode])
	if err != nil {
		return "", "", fmt.Errorf("Agent 运行能力快照无效，拒绝创建 Apply 快照: %w", err)
	}
	yml, err = applyAgentRuntimeCapabilities(yml, runtimeStatus)
	if err != nil {
		return "", "", err
	}
	return yml, digestAgentApplyPayload(approved.YAML), nil
}

// createAgentApplySnapshot is the sole administrator-approved snapshot creation
// path. The authorization revision is checked again under the identity lock in
// PostgreSQL to close the candidate-generation/revocation race.
func (a *App) createAgentApplySnapshot(ctx context.Context, machineCode, requestID string) (*AgentApplySnapshot, error) {
	// Shared policy inputs and approved node YAML remain stable from review-gate
	// validation through immutable snapshot persistence.
	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil { return nil, err }
	defer unlockPolicy()

	return agent.NewApplyService(a.store).CreateApprovedSnapshot(
		ctx, machineCode, requestID, a.buildAgentApplyYAML,
	)
}
// validatePendingAgentApplyGeneration prevents a durable but stale Master
// snapshot from being redelivered after the Agent has already advanced its
// local lifecycle. The immediately preceding authenticated heartbeat supplies
// a fresh state report; unknown or stale reports fail closed.
func (a *App) validatePendingAgentApplyGeneration(ctx context.Context, machineCode string, pending *AgentApplySnapshot) error {
	if pending == nil || pending.Generation == 0 {
		return fmt.Errorf("Master pending Apply generation 无效")
	}
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return fmt.Errorf("读取 Agent 生命周期状态失败: %w", err)
	}
	lastSeen, parseErr := strconv.ParseInt(strings.TrimSpace(settings["agent_lastseen_"+machineCode]), 10, 64)
	if parseErr != nil || lastSeen <= 0 {
		return fmt.Errorf("Agent 最近认证心跳时间缺失或无效，拒绝下发 pending Apply")
	}
	heartbeatAge := time.Since(time.Unix(lastSeen, 0))
	if heartbeatAge > 90*time.Second || heartbeatAge < -30*time.Second {
		return fmt.Errorf("Agent 生命周期报告已过期或时间异常，拒绝下发 pending Apply")
	}
	status, err := decodeAgentRuntimeCapabilitySnapshot(settings["agent_status_"+machineCode])
	if err != nil {
		return fmt.Errorf("Agent 生命周期状态不可用，拒绝下发 pending Apply: %w", err)
	}
	known, ok := status["agent_lifecycle_state_known"].(bool)
	if !ok || !known {
		return fmt.Errorf("Agent 尚未报告可信的本地生命周期状态，拒绝下发 pending Apply")
	}
	mode, ok := status["agent_lifecycle_mode"].(string)
	if !ok {
		return fmt.Errorf("Agent 生命周期模式缺失，拒绝下发 pending Apply")
	}
	readGeneration := func(key string) (uint64, bool) {
		raw, exists := status[key].(float64)
		if !exists || raw < 0 || raw > 9.0e15 || raw != float64(uint64(raw)) {
			return 0, false
		}
		return uint64(raw), true
	}
	generation, generationOK := readGeneration("agent_lifecycle_generation")
	applied, appliedOK := readGeneration("agent_lifecycle_applied_generation")
	acknowledged, acknowledgedOK := readGeneration("agent_lifecycle_acknowledged_generation")
	activated, activatedOK := readGeneration("agent_lifecycle_activated_generation")
	failedGeneration, failedGenerationOK := readGeneration("agent_failed_apply_generation")
	failedReceiptPending, failedReceiptFieldOK := status["agent_failed_apply_receipt_pending"].(bool)
	if !generationOK || !appliedOK || !acknowledgedOK || !activatedOK ||
		!failedGenerationOK || !failedReceiptFieldOK ||
		applied > generation || acknowledged > applied || activated > acknowledged {
		return fmt.Errorf("Agent 生命周期 generation 字段缺失或顺序不一致，拒绝下发 pending Apply")
	}
	switch mode {
	case "bootstrap_direct":
		if generation != 0 || applied != 0 || acknowledged != 0 || activated != 0 || pending.Generation == 0 {
			return fmt.Errorf("Agent Bootstrap Direct 生命周期与 Master pending generation 不一致")
		}
	case "managed_pending":
		if generation == 0 || activated >= generation || pending.Generation != generation {
			return fmt.Errorf("Master pending generation=%d 与 Agent 本地 pending generation=%d 不一致", pending.Generation, generation)
		}
	case "managed":
		if generation == 0 || applied != generation || acknowledged != generation ||
			activated != generation || pending.Generation <= generation {
			return fmt.Errorf("Agent Managed 生命周期不完整，或 Master pending generation=%d 不高于 Agent 已激活 generation=%d", pending.Generation, generation)
		}
	case "locked":
		if generation == 0 || failedGeneration == 0 || failedGeneration != generation ||
			failedReceiptPending || pending.Generation <= generation {
			return fmt.Errorf("Agent 处于 Locked 或失败回执待确认状态；Master pending generation=%d 不能作为更高版本恢复", pending.Generation)
		}
	default:
		return fmt.Errorf("Agent 生命周期模式 %q 不允许接收 pending Apply", mode)
	}
	return nil
}

// sendAgentWSConfig is read-only with respect to Apply transactions. It can
// redeliver one exact pending snapshot or report the already-active generation;
// only the administrator Apply action may allocate a new generation.
func (a *App) sendAgentWSConfig(ctx context.Context, conn *websocket.Conn, machineCode string, msg agentWSMessage) error {
	// Keep the review gate and pending snapshot stable until the exact response
	// is written. Otherwise a concurrent policy/config mutation can invalidate a
	// snapshot after it was read but before the stale YAML reaches the Agent.
	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil { return err }
	defer unlockPolicy()
	requestID, clientHash := msg.ID, msg.ConfigHash
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// An Agent that restarted before its Apply became Managed persists a
	// fail-closed receipt locally. Reconcile that receipt before policy-review
	// gates or ordinary config delivery can hide the unresolved generation.
	if msg.FailedApplyReceiptPending {
		if msg.FailedApplyRequestID != requestID || msg.FailedApplyGeneration == 0 {
			return fmt.Errorf("Agent interrupted Apply receipt identity does not match config request")
		}
		message := sanitizeAgentWebSocketText(msg.FailedApplyMessage)
		if message == "" {
			message = "Agent restarted before Managed activation; runtime remains Locked"
		}
		state, receiptErr := a.store.RecordInterruptedAgentApplyFailure(
			ctx, machineCode, requestID, msg.FailedApplyGeneration,
			msg.FailedApplyPolicySHA256, msg.FailedApplyAppliedSHA256,
			msg.FailedApplyRollbackState, message,
		)
		if receiptErr != nil {
			return fmt.Errorf("persist interrupted Agent Apply receipt: %w", receiptErr)
		}
		if state == "apply_failed" {
			terminal, lookupErr := a.store.AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
			if lookupErr != nil || terminal == nil || terminal.State != "failed" {
				return fmt.Errorf("interrupted Apply terminal state could not be reloaded: %v", lookupErr)
			}
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.failed", "id": requestID,
				"config_generation": terminal.Generation,
				"sha256": terminal.SHA256,
				"applied_sha256": terminal.AppliedSHA256,
				"apply_state": "failed", "rollback_state": terminal.RollbackState,
				"message": terminal.Message, "ok": false,
			})
		}
		if state == "activation_failed" {
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.activation_failed.acknowledged", "id": requestID,
				"config_generation": msg.FailedApplyGeneration,
				"sha256": msg.FailedApplyPolicySHA256, "ok": true,
				"message": message,
			})
		}
		return fmt.Errorf("unknown interrupted Agent Apply receipt state %q", state)
	}

	// Resolve a receipt for this exact request before considering any pending
	// snapshot. ACK persistence and its WebSocket response are separate failure
	// boundaries: if the peer disconnects after the database commit, reconnect
	// must replay the durable terminal receipt rather than redeliver config.sync.
	terminal, err := a.store.AgentApplyTransactionByRequestID(ctx, machineCode, requestID)
	if err != nil {
		return err
	}
	if terminal != nil && (terminal.State == "failed" ||
		(terminal.State == "acknowledged" && terminal.ActivationState != "failed")) {
		response := map[string]any{
			"type": "config.acknowledged", "id": requestID,
			"config_generation": terminal.Generation, "ok": true,
			"sha256": terminal.SHA256, "applied_sha256": terminal.AppliedSHA256,
			"apply_state": terminal.State, "rollback_state": terminal.RollbackState,
			"message": terminal.Message,
		}
		if terminal.State == "failed" {
			response["type"] = "config.failed"
			response["ok"] = false
		}
		return writeAgentWSJSON(conn, machineCode, response)
	}

	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, machineCode)
	if err != nil {
		return err
	}
	if reviewReason != "" {
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "config.not_approved", "id": requestID,
			"code": "policy_review_required",
			"message": "节点策略待管理员复核并保存；当前保持现有运行配置。",
		})
	}

	pending, err := a.store.PendingAgentApplySnapshot(ctx, machineCode)
	if err != nil {
		return err
	}
	if pending != nil {
		if generationErr := a.validatePendingAgentApplyGeneration(ctx, machineCode, pending); generationErr != nil {
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "config.not_approved", "id": requestID,
				"code": "generation_conflict",
				"message": "Master 与 Agent 的策略版本记录不一致，已阻止旧配置下发；请核对 Apply 事务与设备生命周期状态。详细原因: " + sanitizeAgentWebSocketText(generationErr.Error()),
			})
		}
		// The snapshot's request ID is assigned by the controller at explicit
		// Apply time. On first delivery the Agent may still have a bootstrap
		// request ID; the Agent adopts this immutable transaction ID locally.
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "config.sync", "id": pending.RequestID,
			"config_generation": pending.Generation, "sha256": pending.SHA256,
			"yaml": pending.YAML,
		})
	}

	active, err := a.store.LatestAcknowledgedAgentApplySnapshot(ctx, machineCode)
	if err != nil {
		return err
	}
	if active != nil && clientHash == active.SHA256 {
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "config.unchanged", "id": requestID,
			"sha256": active.SHA256, "config_generation": active.Generation,
		})
	}
	message := "没有管理员批准的 pending Apply 快照；普通 config.request 不会创建新 generation。请在主控端节点配置页点击“应用配置”。"
	if active == nil {
		message = "该 Agent 尚无管理员批准的 Apply 快照；保持 Bootstrap Direct，等待管理员在主控端节点配置页点击“应用配置”。"
	}
	return writeAgentWSJSON(conn, machineCode, map[string]any{
		"type": "config.not_approved", "id": requestID,
		"code": "apply_required", "message": message,
	})
}

// ackAgentWSApply binds the receipt to the authenticated WebSocket machine identity.
func (a *App) ackAgentWSApply(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSApplyContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSApplyContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if msg.ConfigGeneration == 0 || strings.TrimSpace(msg.ID) == "" {
		return fmt.Errorf("Agent Apply ACK 缺少 generation 或 request ID")
	}
	message := sanitizeAgentWebSocketText(msg.Message)
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := a.store.AckAgentApply(ctx, machineCode, msg.ID, msg.ConfigGeneration,
		msg.ApplyState, msg.AppliedSHA256,
		msg.RollbackState, message); err != nil {
		return fmt.Errorf("持久化 Agent Apply ACK 失败: %w", err)
	}
	fmt.Printf("agent_ws: config ack durably persisted machine_code=%q generation=%d request_id=%q state=%q\\n",
		machineCode, msg.ConfigGeneration, msg.ID, msg.ApplyState)
	return nil
}

// ackAgentWSActivated records the second, post-readiness receipt against the
// authenticated WebSocket identity and immutable transaction snapshot.
func (a *App) ackAgentWSActivated(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSActivatedContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSActivatedContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if strings.TrimSpace(msg.ID) == "" || msg.ConfigGeneration == 0 {
		return fmt.Errorf("Agent activation receipt 缺少 request ID 或 generation")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := a.store.ActivateAgentApply(ctx, machineCode, msg.ID, msg.ConfigGeneration,
		msg.AppliedSHA256); err != nil {
		return fmt.Errorf("持久化 Agent Activated receipt 失败: %w", err)
	}
	a.publishBrowserEvent(map[string]any{
		"type": "agent.config.updated", "machine_code": machineCode,
		"generation": msg.ConfigGeneration, "request_id": msg.ID,
		"state": "activated", "applied_sha256": msg.AppliedSHA256,
		"activated_at": time.Now().Unix(),
	})
	return nil
}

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
