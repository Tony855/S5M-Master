package app

import (
	"context"
	"crypto/rand"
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
	agentWSMaxMessageBytes         = 16 << 10
	browserEventsMaxMessageBytes   = 4 << 20
	agentWSPingInterval    = 30 * time.Second
	agentWSHeartbeatTTL    = 5 * time.Minute
	agentWSMaxVersionBytes = 128
	agentWSMaxErrorBytes   = 2048
	browserEventsRPCTimeout     = 30 * time.Second
	browserEventsRPCReadsPerConnection = 4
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
