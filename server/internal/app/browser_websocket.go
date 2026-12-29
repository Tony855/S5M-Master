package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	browserEventsMaxMessageBytes = 4 << 20
	browserEventsRPCTimeout = 30 * time.Second
	browserEventsRPCReadsPerConnection = 4
)

type browserWSTicket struct {
	Username    string
	AuthVersion int64
	ExpiresAt   time.Time
}

type browserRPCJob struct {
	requestID string
	rpcType   string
	readOnly  bool
	ctx       context.Context
	cancel    context.CancelFunc
	deadlineResponseOnce *sync.Once
	enqueuedAt time.Time
	run       func(context.Context)
}

type browserEventClient struct {
	conn        *websocket.Conn
	username    string
	authVersion int64
	ctx         context.Context
	cancel      context.CancelFunc
	rpcQueue    chan browserRPCJob
	// eventQueue isolates Agent/HTTP event producers from slow browser sockets.
	// A full queue closes the client so it reconnects and reloads an authoritative snapshot.
	eventQueue  chan map[string]any
	mu          sync.Mutex
	backgroundWG sync.WaitGroup
}

func (c *browserEventClient) startBackground(run func()) {
	c.backgroundWG.Add(1)
	go func() {
		defer c.backgroundWG.Done()
		run()
	}()
}

func runBrowserPingLoop(client *browserEventClient, stop <-chan struct{}) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			// Gorilla permits WriteControl concurrently with data writes.
			// Do not queue heartbeat behind a slow JSON response.
			err := client.conn.WriteControl(websocket.PingMessage, []byte("s5m"), time.Now().Add(5*time.Second))
			if err != nil {
				fmt.Printf("browser_ws: ping failed user=%q: %v\n", client.username, err)
				_ = client.conn.Close()
				return
			}
		}
	}
}

type browserControlMessage struct {
	Type            string          `json:"type"`
	RequestID       string          `json:"request_id"`
	TaskID          string          `json:"task_id"`
	MachineCode     string          `json:"machine_code"`
	Remark          string          `json:"remark"`
	ProxyID         string          `json:"proxy_id"`
	ProxyPayload    json.RawMessage `json:"proxy"`
	YAML            string          `json:"yaml"`
	ImportContent   string          `json:"content"`
	Version         string          `json:"version"`
	TemplateVersion int             `json:"template_version"`
	SHA256          string          `json:"sha256"`
	Config          string          `json:"config"`
	ConfigYAML      string          `json:"config_yaml"`
	CandidateSHA256 string          `json:"candidate_sha256"`
	Note            string          `json:"note"`
	Confirm         bool            `json:"confirm"`
	PasswordOld     string          `json:"old"`
	PasswordNew     string          `json:"new"`
}

const browserEventsMaxConnections = 128

const (
	browserEventsReadRPCSlotLimit = 24
	browserEventsWriteRPCSlotLimit = 8
)

var (
	browserEventsReadRPCSlots = make(chan struct{}, browserEventsReadRPCSlotLimit)
	browserEventsWriteRPCSlots = make(chan struct{}, browserEventsWriteRPCSlotLimit)
	browserEventsConnectionSlots = make(chan struct{}, browserEventsMaxConnections)
)

func tryAcquireBrowserEventsConnectionSlot(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

var browserEventsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin == "" {
			return false
		}
		parsed, err := url.Parse(origin)
		return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host) &&
			(parsed.Scheme == "https" || parsed.Scheme == "http")
	},
}


type browserEventClientContextKey struct{}

func (a *App) revokeBrowserEventSessions(username string) {
	a.revokeBrowserEventSessionsExcept(username, nil)
}

// Password changes initiated over the browser WebSocket keep only the initiating
// connection alive long enough to deliver its correlated success response. The
// caller closes that connection immediately after the response is written.
func (a *App) revokeBrowserEventSessionsExcept(username string, except *browserEventClient) {
	a.browserWSSessionMu.Lock()
	a.browserWSMu.Lock()
	clients := make([]*browserEventClient, 0, len(a.browserWSClients))
	for client := range a.browserWSClients {
		if client.username == username && client != except {
			clients = append(clients, client)
		}
	}
	a.browserWSMu.Unlock()
	a.browserWSSessionMu.Unlock()

	for _, client := range clients {
		// Cancel queued and in-flight RPC contexts before closing the transport.
		if client.cancel != nil {
			client.cancel()
		}
		client.mu.Lock()
		_ = client.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session revoked"),
			time.Now().Add(time.Second),
		)
		_ = client.conn.Close()
		client.mu.Unlock()
	}
}

func (a *App) handleBrowserEventsWebSocket(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if len(ticket) != 64 {
		writeErr(w, http.StatusUnauthorized, "实时通道授权无效或已过期")
		return
	}
	// Only accept lower-case hexadecimal tickets generated by the ticket endpoint.
	if _, err := hex.DecodeString(ticket); err != nil {
		writeErr(w, http.StatusUnauthorized, "实时通道授权无效或已过期")
		return
	}
	now := time.Now()
	a.browserTicketMu.Lock()
	issued, ok := a.browserTickets[ticket]
	delete(a.browserTickets, ticket) // Tickets are single-use, even when expired.
	a.browserTicketMu.Unlock()
	if !ok || !issued.ExpiresAt.After(now) {
		writeErr(w, http.StatusUnauthorized, "实时通道授权无效或已过期")
		return
	}

	// WebSocket handlers outlive the HTTP request that upgraded them. Do not
	// hold the Store read lock for the whole socket lifetime: each RPC acquires
	// its own Store lease below. Keep this short handshake lease until the new
	// client is registered so restore cannot miss a connection racing startup.
	a.storeAccessMu.RLock()
	if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() {
		a.storeAccessMu.RUnlock()
		writeErr(w, http.StatusServiceUnavailable, "主控端正在切换 PostgreSQL 数据库，请稍后重试")
		return
	}
	// Serialize ticket revalidation and registry insertion with password/session
	// revocation. Otherwise a password change could snapshot the client registry
	// after this lookup but before the new client is inserted.
	a.browserWSSessionMu.Lock()
	if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() {
		a.browserWSSessionMu.Unlock()
		a.storeAccessMu.RUnlock()
		writeErr(w, http.StatusServiceUnavailable, "主控端正在切换 PostgreSQL 数据库，请稍后重试")
		return
	}
	u, err := a.store.UserByUsernameContext(r.Context(), issued.Username)
	if err != nil || u == nil || !u.Enabled || u.Role != "admin" || u.AuthVersion != issued.AuthVersion || u.MustChangePassword {
		a.browserWSSessionMu.Unlock()
		a.storeAccessMu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "管理员账户或实时通道授权已失效，请重新登录")
		return
	}
	if a.afterBrowserWSTicketValidated != nil {
		a.afterBrowserWSTicketValidated()
	}
	if !tryAcquireBrowserEventsConnectionSlot(browserEventsConnectionSlots) {
		a.browserWSSessionMu.Unlock()
		a.storeAccessMu.RUnlock()
		writeErr(w, http.StatusServiceUnavailable, "实时通道连接数已达上限，请稍后重试")
		return
	}
	// The ticket may expire while waiting for a Store lease or during the
	// user/session lookup. Revalidate immediately before upgrading the socket.
	if !issued.ExpiresAt.After(time.Now()) {
		<-browserEventsConnectionSlots
		a.browserWSSessionMu.Unlock()
		a.storeAccessMu.RUnlock()
		writeErr(w, http.StatusUnauthorized, "实时通道授权无效或已过期")
		return
	}
	conn, err := browserEventsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		<-browserEventsConnectionSlots
		a.browserWSSessionMu.Unlock()
		a.storeAccessMu.RUnlock()
		return
	}
	connectedAt := time.Now()
	clientCtx, cancelClient := context.WithCancel(context.Background())
	client := &browserEventClient{
		conn: conn, username: issued.Username, authVersion: issued.AuthVersion,
		ctx: clientCtx, cancel: cancelClient, rpcQueue: make(chan browserRPCJob, 8),
		eventQueue: make(chan map[string]any, 64),
	}
	a.browserWSMu.Lock()
	if a.browserWSClients == nil {
		a.browserWSClients = make(map[*browserEventClient]struct{})
	}
	a.browserWSClients[client] = struct{}{}
	a.browserWSMu.Unlock()
	a.browserWSSessionMu.Unlock()
	a.storeAccessMu.RUnlock()
	// If restore began while the handshake lease was held, close this newly
	// registered client: the restore's earlier client snapshot may not include it.
	if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() {
		cancelClient()
		_ = conn.Close()
		<-browserEventsConnectionSlots
		a.browserWSMu.Lock()
		delete(a.browserWSClients, client)
		a.browserWSMu.Unlock()
		return
	}
	pingDone := make(chan struct{})
	client.startBackground(func() {
		a.runBrowserRPCWorkerWithSlots(client, browserEventsReadRPCSlots, browserEventsWriteRPCSlots)
	})
	defer func() {
		// Stop producers first, then close the socket to interrupt any bounded
		// in-flight write. Join the connection-owned loops before releasing its
		// admission slot or removing it from the active-client registry.
		cancelClient()
		close(pingDone)
		_ = conn.Close()
		client.backgroundWG.Wait()
		<-browserEventsConnectionSlots
		a.browserWSMu.Lock()
		delete(a.browserWSClients, client)
		a.browserWSMu.Unlock()
		fmt.Printf("browser_ws: closed user=%q duration_ms=%d\n", client.username, time.Since(connectedAt).Milliseconds())
	}()
	if err := client.writeJSON(map[string]any{"type": "connected", "at": time.Now().Unix()}); err != nil {
		return
	}
	// Start event delivery only after the connection banner is written, so an
	// event queued during registration cannot overtake the initial connected frame.
	client.startBackground(func() { a.runBrowserEventWriter(client) })
	// WebSocket is the primary live control channel. HTTP remains the
	// authentication/ticket, initial snapshot, health, and recovery path.
	conn.SetReadLimit(browserEventsMaxMessageBytes)
	if err := conn.SetReadDeadline(time.Now().Add(90 * time.Second)); err != nil {
		fmt.Printf("browser_ws: set read deadline user=%q: %v\n", client.username, err)
		return
	}
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(90 * time.Second)) })
	client.startBackground(func() { runBrowserPingLoop(client, pingDone) })
	for {
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			if closeErr, ok := err.(*websocket.CloseError); ok {
				fmt.Printf("browser_ws: read closed user=%q code=%d reason=%q duration_ms=%d\n", client.username, closeErr.Code, closeErr.Text, time.Since(connectedAt).Milliseconds())
			} else {
				fmt.Printf("browser_ws: read failed user=%q duration_ms=%d: %v\n", client.username, time.Since(connectedAt).Milliseconds(), err)
			}
			return
		}
		if messageType != websocket.TextMessage {
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseUnsupportedData, "text JSON messages required"),
				time.Now().Add(time.Second))
			return
		}
		if err := rejectDuplicateAgentJSONMembers(payload); err != nil {
			fmt.Printf("browser_ws: rejected ambiguous JSON user=%q: %v\n", client.username, err)
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "invalid JSON message"),
				time.Now().Add(time.Second))
			return
		}
		var message browserControlMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "invalid JSON message"),
				time.Now().Add(time.Second))
			return
		}
		if err := conn.SetReadDeadline(time.Now().Add(90 * time.Second)); err != nil {
			fmt.Printf("browser_ws: refresh deadline user=%q: %v\n", client.username, err)
			return
		}
		if strings.TrimSpace(message.RequestID) == "" {
			_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": "", "ok": false, "error": "缺少 request_id，无法关联操作结果"})
			continue
		}
		a.enqueueBrowserRPC(client, message.RequestID, message.Type, func(rpcCtx context.Context) {
		// Revalidate the administrator session for every browser RPC, not only
		// when the one-time WebSocket ticket is exchanged.
		u, authErr := a.store.UserByUsernameContext(rpcCtx, client.username)
		if authErr != nil || u == nil || !u.Enabled || u.Role != "admin" || u.AuthVersion != client.authVersion {
			_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "管理员会话已失效，请重新登录"})
			client.cancel()
			_ = client.conn.Close()
			return
		}
		if u.MustChangePassword && message.Type != "auth.password.change" {
			_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "首次登录必须先修改管理员密码"})
			client.cancel()
			_ = client.conn.Close()
			return
		}
		switch message.Type {
		case "monitor.overview.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleOverview, httptest.NewRequest(http.MethodGet, "/api/v1/monitor/overview", nil))
		case "agents.list.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGetAgents, httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil))
		case "proxies.list.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleListProxies, httptest.NewRequest(http.MethodGet, "/api/v1/proxies", nil))
		case "auth.password.change":
			body, _ := json.Marshal(map[string]string{"old": message.PasswordOld, "new": message.PasswordNew})
			req := httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handlePassword, req)
			// Deliver the password-change result before closing the initiating
			// WebSocket. Its old JWT is already invalid and the browser logs out.
			client.mu.Lock()
			_ = client.conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "session revoked"),
				time.Now().Add(time.Second))
			_ = client.conn.Close()
			client.mu.Unlock()
			return
		case "settings.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGetSettings, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
		case "mihomo.template.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGetMihomoTemplate, httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/template", nil))
		case "mihomo.template.nodes.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGetNodeTemplateStatus, httptest.NewRequest(http.MethodGet, "/api/v1/mihomo/template/nodes", nil))
		case "system.logs.get":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGetLogs, httptest.NewRequest(http.MethodGet, "/api/v1/logs", nil))
		case "nodes.config-sync.retry":
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleRetryNodeConfigSync, httptest.NewRequest(http.MethodPost, "/api/v1/nodes/config-sync", nil))
		case "agent.remark.set":
			body, _ := json.Marshal(map[string]string{"machine_code": message.MachineCode, "remark": message.Remark})
			req := httptest.NewRequest(http.MethodPut, "/api/v1/agents/remark", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleUpdateAgentRemark, req)
		case "agent.binding.generate":
			body, _ := json.Marshal(map[string]string{"machine_code": message.MachineCode})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/generate", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleGenerateAgentToken, req)
		case "agent.binding.revoke":
			code := strings.TrimSpace(message.MachineCode)
			if !regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$").MatchString(code) {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "机器码格式无效"})
				return
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/agents?code="+url.QueryEscape(code), nil)
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleDeleteAgent, req)
		case "mihomo.template.publish":
			body, _ := json.Marshal(map[string]string{"note": message.Note})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/publish", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handlePublishMihomoTemplate, req)
		case "mihomo.template.apply":
			if message.TemplateVersion < 1 {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "必须选择有效模板版本"})
				return
			}
			body, _ := json.Marshal(map[string]any{"machine_code": message.MachineCode, "version": message.TemplateVersion, "confirm": message.Confirm})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/apply", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleApplyMihomoTemplate, req)
		case "mihomo.template.rollback":
			body, _ := json.Marshal(map[string]any{"machine_code": message.MachineCode, "confirm": message.Confirm})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/rollback", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleRollbackNodeTemplate, req)
		case "proxy.save":
			idText := strings.TrimSpace(message.ProxyID)
			method, path := http.MethodPost, "/api/v1/proxies"
			if idText != "" {
				id, err := strconv.ParseInt(idText, 10, 64)
				if err != nil || id <= 0 || strconv.FormatInt(id, 10) != idText {
					_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "代理 ID 无效"})
					return
				}
				method, path = http.MethodPut, "/api/v1/proxies/"+idText
			}
			if len(message.ProxyPayload) == 0 || len(message.ProxyPayload) > 1<<20 || !json.Valid(message.ProxyPayload) {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "代理数据无效或超过 1 MiB"})
				return
			}
			req := httptest.NewRequest(method, path, strings.NewReader(string(message.ProxyPayload)))
			req.Header.Set("Content-Type", "application/json")
			if idText != "" {
				req.SetPathValue("id", idText)
			}
			handler := a.handleCreateProxy
			if method == http.MethodPut {
				handler = a.handleUpdateProxy
			}
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, handler, req)
		case "proxies.import":
			if len(message.ImportContent) > 1<<20 {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "代理导入请求超过 1 MiB 限制"})
				return
			}
			body, _ := json.Marshal(map[string]string{"content": message.ImportContent})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/proxies/import", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleImportProxies, req)
		case "mihomo.template.validate":
			body, _ := json.Marshal(map[string]string{"yaml": message.YAML})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/template/validate", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleValidateMihomoTemplate, req)
		case "mihomo.template.save":
			body, _ := json.Marshal(map[string]string{"yaml": message.YAML})
			req := httptest.NewRequest(http.MethodPut, "/api/v1/mihomo/template", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleSaveMihomoTemplateDraft, req)
		case "proxy.delete":
			idText := strings.TrimSpace(message.ProxyID)
			id, err := strconv.ParseInt(idText, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != idText {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "代理 ID 无效"})
				return
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/proxies/"+strconv.FormatInt(id, 10), nil)
			req.SetPathValue("id", strconv.FormatInt(id, 10))
			a.runBrowserHTTPHandlerWithContext(rpcCtx, u, client, message.RequestID, a.handleDeleteProxy, req)
		case "mihomo.template.delete":
			versionText := strings.TrimSpace(message.Version)
			version, err := strconv.Atoi(versionText)
			if err != nil || version < 1 || strconv.Itoa(version) != versionText {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "模板版本号无效"})
				return
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/mihomo/template/"+strconv.Itoa(version), nil)
			req.SetPathValue("version", strconv.Itoa(version))
			rec := httptest.NewRecorder()
			req = req.WithContext(browserRPCContext(rpcCtx, u, client))
			a.handleDeleteMihomoTemplateVersion(rec, req)
			var payload map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &payload)
			reply := map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": rec.Code >= 200 && rec.Code < 300}
			for key, value := range payload {
				reply[key] = value
			}
			if rec.Code < 200 || rec.Code >= 300 {
				if errText, ok := payload["error"].(string); ok {
					reply["error"] = errText
				} else {
					reply["error"] = "删除模板版本失败"
				}
			}
			_ = client.writeJSON(reply)
		case "agent.mihomo.update-info":
			req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/kernel-update-info?machine_code="+url.QueryEscape(message.MachineCode), nil)
			rec := httptest.NewRecorder()
			req = req.WithContext(browserRPCContext(rpcCtx, u, client))
			a.handleAgentMihomoUpdateInfo(rec, req)
			var payload map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &payload)
			reply := map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": rec.Code >= 200 && rec.Code < 300}
			for key, value := range payload {
				reply[key] = value
			}
			if rec.Code < 200 || rec.Code >= 300 {
				if errText, ok := payload["error"].(string); ok {
					reply["error"] = errText
				}
			}
			_ = client.writeJSON(reply)
		case "node.config.apply":
			code := strings.TrimSpace(message.MachineCode)
			requestID := "admin-apply-" + strings.TrimSpace(message.RequestID)
			if !regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$").MatchString(code) ||
				strings.TrimSpace(message.RequestID) == "" || len(requestID) > 128 {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "Apply 目标或请求 ID 无效"})
				return
			}
			ctx, cancel := context.WithTimeout(rpcCtx, 15*time.Second)
			unlockNode, lockErr := a.lockAgentWSCommandContext(ctx, code)
			if lockErr != nil { cancel(); _ = client.writeJSON(map[string]any{"type":"request.result", "request_id":message.RequestID, "ok":false, "error":lockErr.Error()}); return }
			snapshot, applyErr := a.createAgentApplySnapshot(ctx, code, requestID)
			cancel()
			unlockNode()
			if applyErr != nil {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": applyErr.Error()})
				return
			}
			_ = client.writeJSON(map[string]any{
				"type": "request.result", "request_id": message.RequestID, "ok": true,
				"data": map[string]any{
					"machine_code": code, "request_id": snapshot.RequestID,
					"generation": snapshot.Generation, "sha256": snapshot.SHA256,
					"state": snapshot.State,
					"message": "已创建不可变 Apply 快照；Agent 在线时将按此 generation 拉取并回执。",
				},
			})
		case "node.config.get":
			req := httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+message.MachineCode+"/config", nil)
			req.SetPathValue("code", message.MachineCode)
			rec := httptest.NewRecorder()
			req = req.WithContext(browserRPCContext(rpcCtx, u, client))
			a.handleGetNodeConfig(rec, req)
			var payload map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &payload)
			reply := map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": rec.Code >= 200 && rec.Code < 300}
			for key, value := range payload {
				reply[key] = value
			}
			if rec.Code < 200 || rec.Code >= 300 {
				if errText, ok := payload["error"].(string); ok {
					reply["error"] = errText
				}
			}
			_ = client.writeJSON(reply)
		case "node.config.save":
			body, _ := json.Marshal(map[string]string{"config_yaml": message.ConfigYAML, "candidate_sha256": message.CandidateSHA256})
			req := httptest.NewRequest(http.MethodPut, "/api/v1/nodes/"+message.MachineCode+"/config", strings.NewReader(string(body)))
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("code", message.MachineCode)
			rec := httptest.NewRecorder()
			req = req.WithContext(browserRPCContext(rpcCtx, u, client))
			a.handleSaveNodeConfig(rec, req)
			var payload map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &payload)
			reply := map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": rec.Code >= 200 && rec.Code < 300, "status": rec.Code}
			for key, value := range payload {
				reply[key] = value
			}
			if rec.Code < 200 || rec.Code >= 300 {
				if errText, ok := payload["error"].(string); ok {
					reply["error"] = errText
				}
			}
			_ = client.writeJSON(reply)
		case "agent.mihomo.update":
			if err := a.queueAgentMihomoUpdateContext(rpcCtx, message.MachineCode, message.Version, message.SHA256); err != nil {
				_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": err.Error()})
				return
			}
			_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": true, "message": "更新任务已通过 WebSocket 排队"})
		default:
			_ = client.writeJSON(map[string]any{"type": "request.result", "request_id": message.RequestID, "ok": false, "error": "不支持的实时操作类型"})
		}
		})
	}
}

func (c *browserEventClient) writeJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return fmt.Errorf("设置 WebSocket 写入超时失败: %w", err)
	}
	return c.conn.WriteJSON(v)
}

// runBrowserHTTPHandler reuses an existing read handler for a narrowly whitelisted
// WebSocket RPC. Authorization is checked by handleBrowserEventsWebSocket first.
func (a *App) runBrowserHTTPHandler(client *browserEventClient, requestID string, handler http.HandlerFunc, req *http.Request) {
	rec := httptest.NewRecorder()
	started := time.Now()
	handler(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		fmt.Printf("browser_ws: rpc failed user=%q request_id=%q status=%d duration_ms=%d path=%q\n", client.username, requestID, rec.Code, time.Since(started).Milliseconds(), req.URL.Path)
	}
	var payload any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		payload = map[string]any{"error": "服务器返回了无效 JSON"}
	}
	// A handler may return after its deadline (for example, after an
	// uninterruptible downstream call). In that case the worker owns the
	// single timeout/unknown-outcome response; never race it with a late
	// success or failure response carrying the same request_id.
	if req.Context().Err() != nil {
		fmt.Printf("browser_ws: suppress late rpc response user=%q request_id=%q path=%q context_err=%v\n",
			client.username, requestID, req.URL.Path, req.Context().Err())
		return
	}
	reply := map[string]any{"type": "request.result", "request_id": requestID, "ok": rec.Code >= 200 && rec.Code < 300}
	if rec.Code >= 200 && rec.Code < 300 {
		reply["data"] = payload
	} else if object, ok := payload.(map[string]any); ok {
		if errText, ok := object["error"].(string); ok {
			reply["error"] = errText
		} else {
			reply["error"] = "读取数据失败"
		}
	} else {
		reply["error"] = "读取数据失败"
	}
	if err := client.writeJSON(reply); err != nil {
		fmt.Printf("browser_ws: rpc response write failed user=%q request_id=%q path=%q: %v\n", client.username, requestID, req.URL.Path, err)
	}
}

// enqueueBrowserRPC places work on a bounded per-connection queue. A single
// worker preserves request order for each browser while the read loop remains
// free to process Ping/Pong and subsequent messages.
func newBrowserRPCJob(parent context.Context, requestID, rpcType string, timeout time.Duration, fn func(context.Context)) browserRPCJob {
	jobCtx, cancel := context.WithTimeout(parent, timeout)
	return browserRPCJob{
		requestID: requestID, rpcType: rpcType, readOnly: isBrowserRPCReadOnly(rpcType),
		ctx: jobCtx, cancel: cancel, deadlineResponseOnce: &sync.Once{}, enqueuedAt: time.Now(), run: fn,
	}
}

func (a *App) enqueueBrowserRPC(client *browserEventClient, requestID, rpcType string, fn func(context.Context)) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// The deadline starts when the message enters the queue, not when a worker
	// eventually obtains a global RPC slot. Queue and ordering-barrier waits count.
	// The upgraded WebSocket itself does not hold Store access. Lease the
	// Store for each RPC so restore waits for handlers already using it, while
	// queued/cancelled work cannot touch a pool after the restore completes.
	leasedRun := func(jobCtx context.Context) {
		a.storeAccessMu.RLock()
		defer a.storeAccessMu.RUnlock()
		if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() || jobCtx.Err() != nil {
			return
		}
		fn(jobCtx)
	}
	job := newBrowserRPCJob(ctx, requestID, rpcType, browserEventsRPCTimeout, leasedRun)
	select {
	case <-ctx.Done():
		job.cancel()
		return
	case client.rpcQueue <- job:
	default:
		job.cancel()
		_ = client.writeJSON(map[string]any{
			"type": "request.result", "request_id": requestID, "ok": false,
			"error": "实时请求队列已满，请稍后重试",
		})
	}
}

// Only explicitly side-effect-free snapshot reads may overlap. In particular,
// node.config.get is excluded because it can initialize/normalize a draft.
// Every other RPC remains an ordering barrier.
func isBrowserRPCReadOnly(rpcType string) bool {
	switch rpcType {
	case "monitor.overview.get", "agents.list.get", "proxies.list.get",
		"settings.get", "mihomo.template.get", "mihomo.template.nodes.get",
		"system.logs.get":
		return true
	default:
		return false
	}
}

// runBrowserRPCWorker preserves the shared-pool form used by focused tests.
func (a *App) runBrowserRPCWorker(client *browserEventClient, slots chan struct{}) {
	a.runBrowserRPCWorkerWithSlots(client, slots, slots)
}

// Production uses independent read/write admission pools so slow snapshots
// cannot consume the reserved capacity for state-changing RPCs.
func (a *App) runBrowserRPCWorkerWithSlots(client *browserEventClient, readGlobalSlots, writeGlobalSlots chan struct{}) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	readSlots := make(chan struct{}, browserEventsRPCReadsPerConnection)
	// Track the per-connection read barrier with a closeable channel rather
	// than spawning a goroutine for WaitGroup.Wait on every write. A write
	// waiting behind a permanently blocked read can then exit immediately on
	// disconnect without leaving an orphaned waiter goroutine behind.
	var readBarrierMu sync.Mutex
	activeReadCount := 0
	readsDrained := make(chan struct{})
	close(readsDrained)
	startRead := func() {
		readBarrierMu.Lock()
		if activeReadCount == 0 {
			readsDrained = make(chan struct{})
		}
		activeReadCount++
		readBarrierMu.Unlock()
	}
	finishRead := func() {
		readBarrierMu.Lock()
		activeReadCount--
		if activeReadCount == 0 {
			close(readsDrained)
		}
		readBarrierMu.Unlock()
	}
	currentReadsDrained := func() <-chan struct{} {
		readBarrierMu.Lock()
		defer readBarrierMu.Unlock()
		return readsDrained
	}

	finishExpired := func(job browserRPCJob) {
		expired := job.ctx != nil && errors.Is(job.ctx.Err(), context.DeadlineExceeded)
		if job.cancel != nil {
			job.cancel()
		}
		if expired && ctx.Err() == nil {
			send := func() {
				_ = client.writeJSON(map[string]any{
					"type": "request.result", "request_id": job.requestID, "ok": false,
					"error": "实时请求超过服务器处理时限，操作结果尚未确认；请刷新状态后再决定是否重试",
				})
			}
			// finishExpired can be reached by both the worker and a read-slot
			// waiter. A running handler may also return after the worker has
			// already reported its deadline. Share one guard across job copies
			// so exactly one timeout result is emitted for this request_id.
			if job.deadlineResponseOnce != nil {
				job.deadlineResponseOnce.Do(send)
			} else {
				send()
			}
		}
	}

	run := func(job browserRPCJob) {
		defer func() {
			if job.cancel != nil {
				job.cancel()
			}
		}()
		globalSlots := writeGlobalSlots
		if job.readOnly {
			globalSlots = readGlobalSlots
		}
		select {
		case <-job.ctx.Done():
			finishExpired(job)
			return
		case globalSlots <- struct{}{}:
		}
		defer func() { <-globalSlots }()
		if job.ctx.Err() != nil {
			finishExpired(job)
			return
		}
		started := time.Now()
		// Run the handler separately so the worker can publish the deadline
		// result promptly even when a downstream call is slow to observe
		// cancellation. Keep the global slot and ordering barrier until the
		// handler actually exits; timing out must not admit overlapping writes.
		handlerDone := make(chan struct{})
		go func() {
			defer close(handlerDone)
			job.run(job.ctx)
		}()
		select {
		case <-handlerDone:
		case <-job.ctx.Done():
			finishExpired(job)
			<-handlerDone
		}
		if errors.Is(job.ctx.Err(), context.DeadlineExceeded) {
			finishExpired(job)
		}
		if elapsed := time.Since(started); elapsed >= 2*time.Second {
			fmt.Printf("browser_ws: slow rpc user=%q type=%q request_id=%q duration_ms=%d queue_depth=%d total_ms=%d\n",
				client.username, job.rpcType, job.requestID, elapsed.Milliseconds(), len(client.rpcQueue), time.Since(job.enqueuedAt).Milliseconds())
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case job := <-client.rpcQueue:
			if job.ctx == nil {
				job = newBrowserRPCJob(ctx, job.requestID, job.rpcType, browserEventsRPCTimeout, job.run)
			}
			if job.readOnly {
				// Acquire the per-connection read permit before creating a goroutine.
				// Acquiring it inside the goroutine bounded active handlers but still
				// allowed a burst of queued reads to create an unbounded number of
				// goroutines waiting for the same four permits.
				select {
				case <-job.ctx.Done():
					finishExpired(job)
					continue
				case readSlots <- struct{}{}:
				}
				startRead()
				go func(job browserRPCJob) {
					defer finishRead()
					defer func() { <-readSlots }()
					run(job)
				}(job)
				continue
			}

			// A write waits for all earlier reads; the job deadline covers this
			// ordering barrier as well as the global slot wait and handler execution.
			readsDone := currentReadsDrained()
			select {
			case <-ctx.Done():
				if job.cancel != nil {
					job.cancel()
				}
				return
			case <-job.ctx.Done():
				finishExpired(job)
				continue
			case <-readsDone:
			}
			run(job)
		}
	}
}
func browserRPCContext(ctx context.Context, user any, client *browserEventClient) context.Context {
	ctx = context.WithValue(ctx, userKey, user)
	return context.WithValue(ctx, browserEventClientContextKey{}, client)
}

func (a *App) runBrowserHTTPHandlerWithContext(ctx context.Context, user any, client *browserEventClient, requestID string, handler http.HandlerFunc, req *http.Request) {
	a.runBrowserHTTPHandler(client, requestID, handler, req.WithContext(browserRPCContext(ctx, user, client)))
}

// enqueueBrowserEvent never performs network I/O on the event producer path.
// A saturated client is disconnected so the browser can reconnect and resync its
// active page from the authoritative HTTP/WebSocket snapshot endpoints.
func enqueueBrowserEvent(client *browserEventClient, event map[string]any) (accepted, overflow bool) {
	if client == nil || client.eventQueue == nil {
		return false, false
	}
	if client.ctx != nil {
		select {
		case <-client.ctx.Done():
			return false, false
		default:
		}
	}
	select {
	case client.eventQueue <- event:
		return true, false
	default:
		if client.cancel != nil {
			client.cancel()
		}
		if client.conn != nil {
			_ = client.conn.Close()
		}
		return false, true
	}
}

// runBrowserEventWriter is the sole asynchronous event writer for one browser.
// The bounded queue prevents a slow client from stalling Agent telemetry or other
// publishers; cancellation/connection close releases a writer blocked on I/O.
func (a *App) runBrowserEventWriter(client *browserEventClient) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-client.eventQueue:
			if ctx.Err() != nil {
				return
			}
			if err := client.writeJSON(event); err != nil {
				fmt.Printf("browser_ws: event write failed user=%q event_type=%v: %v\n", client.username, event["type"], err)
				if client.cancel != nil {
					client.cancel()
				}
				if client.conn != nil {
					_ = client.conn.Close()
				}
				return
			}
		}
	}
}

func (a *App) publishBrowserEvent(event map[string]any) {
	a.browserWSMu.Lock()
	clients := make([]*browserEventClient, 0, len(a.browserWSClients))
	for client := range a.browserWSClients {
		clients = append(clients, client)
	}
	a.browserWSMu.Unlock()
	for _, client := range clients {
		if _, overflow := enqueueBrowserEvent(client, event); overflow {
			fmt.Printf("browser_ws: event queue full; disconnecting slow client user=%q event_type=%v\n", client.username, event["type"])
		}
	}
}


