package app

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"

	"s5m-server/internal/httpapi"
)

type App struct {
	cfg    Config
	store  *Store
	// afterRollbackCandidateBuilt is a deterministic concurrency-test seam; nil in production.
	afterRollbackCandidateBuilt func(context.Context, string) error
	hostIsolationMu sync.Mutex
	jwtKey []byte
	loginLimiter loginAttemptLimiter

	agentWSMu          sync.Mutex
	agentWSConnections map[string]*agentWSConnection
	agentWSPending map[*agentWSConnection]struct{}
	agentTelemetrySeq map[string]uint64
	// Per-Agent telemetry persistence locks serialize heartbeat/telemetry status writes
	// without holding the command lock during background telemetry database I/O.
	agentTelemetryPersistenceMu sync.Mutex
	agentTelemetryPersistenceLocks map[string]*agentTelemetryPersistenceLock
	// Per-Agent command locks preserve ordering within a node without serializing
	// unrelated nodes behind one slow command or ACK.
	agentWSCommandMu    sync.Mutex
	agentWSCommandLocks map[string]*agentWSCommandLock
	agentHeartbeatAt   map[string]int64
	agentTelemetryPersistAt map[string]time.Time
	agentTelemetryLogAt     map[string]time.Time
	browserWSSessionMu sync.Mutex
	browserWSMu        sync.Mutex
	browserWSClients   map[*browserEventClient]struct{}
	// afterBrowserWSTicketValidated is a deterministic concurrency-test seam.
	afterBrowserWSTicketValidated func()
	browserTicketMu    sync.Mutex
	browserTickets     map[string]browserWSTicket
	configPublishMu    contextMutex
	// policyMutationMu fences shared policy-input writes and node policy saves
	// against administrator Apply snapshot creation.
	policyMutationMu contextMutex
	// storeAccessMu excludes every in-flight API/WebSocket handler while
	// PostgreSQL restore swaps the Store connection pool.
	storeAccessMu sync.RWMutex
	storeRestoreInProgress atomic.Bool
	// storeRestoreFailed keeps the API gate closed when rollback cannot restore a usable live Store.
	storeRestoreFailed atomic.Bool
	// webSocketsClosing prevents an upgraded socket from escaping a shutdown snapshot.
	webSocketsClosing atomic.Bool
	restoreRequestMu sync.Mutex
}

func New(cfg Config) (*App, error) {
	restoreCheckCtx, restoreCheckCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer restoreCheckCancel()
	if err := inspectPendingPostgresRestoreJournal(restoreCheckCtx, cfg); err != nil {
		return nil, err
	}
	st, err := OpenStore(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, store: st, jwtKey: []byte(cfg.JWTSecret)}
	if err := a.ensureAdmin(); err != nil {
		_ = st.db.Close()
		return nil, err
	}
	return a, nil
}

func (a *App) ensureAdmin() error {
	n, err := a.store.CountUsers()
	if err != nil {
		return fmt.Errorf("检查管理员账户失败: %w", err)
	}
	if n > 0 {
		return nil
	}
	pass := a.cfg.AdminPass
	if strings.TrimSpace(pass) == "" {
		return fmt.Errorf("首次启动必须设置 S5M_ADMIN_PASSWORD；拒绝使用默认管理员密码")
	}
	if policyError := validateNewPassword(pass); policyError != "" {
		return fmt.Errorf("首次管理员密码不符合安全要求: %s", policyError)
	}
	if strings.TrimSpace(a.cfg.AdminUser) == "" {
		return fmt.Errorf("首次启动必须设置有效的 S5M_ADMIN_USER")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("生成管理员密码哈希失败: %w", err)
	}
	return a.store.CreateInitialAdmin(a.cfg.AdminUser, string(h))
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.store.db.PingContext(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok"})
}
func (a *App) Router(static fs.FS) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("POST /api/v1/auth/login", a.handleLogin)
	mux.HandleFunc("GET /api/v1/subscribe", a.handleSubscribe)
	mux.HandleFunc("POST /api/v1/agent/register", a.handleAgentRegister)
	mux.HandleFunc("GET /api/v1/agent/ws", a.handleAgentWebSocket)
	mux.HandleFunc("GET /api/v1/events/ws", a.handleBrowserEventsWebSocket)

	authed := map[string]http.HandlerFunc{
		"GET /api/v1/backup":                       a.handleDownloadBackup,
		"GET /api/v1/auth/me":                      a.handleMe,
		"POST /api/v1/events/ticket":               a.handleCreateBrowserEventsTicket,
		"GET /api/v1/agents":                       a.handleGetAgents,
		"GET /api/v1/agents/{code}/host-isolation": a.handleGetAgentHostIsolation,
		"GET /api/v1/agents/{code}/host-isolation/audit": a.handleGetAgentHostIsolationAudit,
		"POST /api/v1/agents/{code}/host-isolation/retry": a.handleRetryAgentHostIsolation,
		"PUT /api/v1/agents/{code}/host-isolation": a.handleSaveAgentHostIsolation,
		"POST /api/v1/agents/{code}/subscription-token": a.handleRotateAgentSubscriptionToken,
		"POST /api/v1/agents/generate":             a.handleGenerateAgentToken,
		"GET /api/v1/agents/kernel-update-info":    a.handleAgentMihomoUpdateInfo,
		"POST /api/v1/agents/kernel-update":        a.handleQueueMihomoUpdate,
		"DELETE /api/v1/agents":                    a.handleDeleteAgent,
		"PUT /api/v1/auth/password":                a.handlePassword,
		"GET /api/v1/settings":                     a.handleGetSettings,
		"PUT /api/v1/agents/remark":               a.handleUpdateAgentRemark,
		"GET /api/v1/mihomo/templates":                                      a.handleListMihomoTemplateProfiles,
		"POST /api/v1/mihomo/templates":                                     a.handleCreateMihomoTemplateProfile,
		"GET /api/v1/mihomo/templates/{templateID}":                         a.handleGetMihomoTemplateProfile,
		"PUT /api/v1/mihomo/templates/{templateID}":                         a.handleUpdateMihomoTemplateProfile,
		"DELETE /api/v1/mihomo/templates/{templateID}":                      a.handleDeleteMihomoTemplateProfile,
		"PUT /api/v1/mihomo/templates/{templateID}/draft":                   a.handleSaveMihomoTemplateProfileDraft,
		"POST /api/v1/mihomo/templates/{templateID}/publish":                a.handlePublishMihomoTemplateProfile,
		"GET /api/v1/mihomo/templates/{templateID}/versions":                a.handleListMihomoTemplateProfileVersions,
		"GET /api/v1/mihomo/templates/{templateID}/nodes":                   a.handleGetMihomoTemplateProfileNodes,
		"POST /api/v1/mihomo/templates/{templateID}/apply":                  a.handleApplyMihomoTemplateProfile,
		"POST /api/v1/mihomo/templates/{templateID}/apply-batch":             a.handleApplyMihomoTemplateProfileBatch,
		"POST /api/v1/nodes/{code}/template/rollback":                          a.handleRollbackMihomoTemplateProfile,
		"DELETE /api/v1/mihomo/templates/{templateID}/versions/{version}":   a.handleDeleteMihomoTemplateProfileVersion,
		"GET /api/v1/mihomo/template":              a.handleGetMihomoTemplate,
		"PUT /api/v1/mihomo/template":              a.handleSaveMihomoTemplateDraft,
		"POST /api/v1/mihomo/template/validate":    a.handleValidateMihomoTemplate,
		"POST /api/v1/mihomo/template/publish":     a.handlePublishMihomoTemplate,
		"DELETE /api/v1/mihomo/template/{version}": a.handleDeleteMihomoTemplateVersion,
		"GET /api/v1/mihomo/template/nodes":        a.handleGetNodeTemplateStatus,
		"POST /api/v1/mihomo/template/apply":       a.handleApplyMihomoTemplate,
		"POST /api/v1/mihomo/template/rollback":    a.handleRollbackNodeTemplate,
		"PUT /api/v1/settings":                     a.handleUpdateSettings,
		"GET /api/v1/nodes/proxy-modes":           a.handleListMachineProxyModes,
		"GET /api/v1/nodes/{code}/proxy-mode":        a.handleGetMachineProxyMode,
		"GET /api/v1/nodes/{code}/source-routing":    a.handleGetAgentSourceRouting,
		"POST /api/v1/nodes/{code}/source-routing/preview": a.handlePreviewAgentSourceRouting,
		"PUT /api/v1/nodes/{code}/source-routing":         a.handleSaveAgentSourceRouting,
		"POST /api/v1/nodes/{code}/source-pools":       a.handleCreateAgentSourceCIDRPool,
		"PUT /api/v1/nodes/{code}/source-pools/{poolID}": a.handleUpdateAgentSourceCIDRPool,
		"DELETE /api/v1/nodes/{code}/source-pools/{poolID}": a.handleDeleteAgentSourceCIDRPool,
		"PUT /api/v1/nodes/{code}/proxy-mode":        a.handleSetMachineProxyMode,
		"GET /api/v1/nodes/{code}/config":          a.handleGetNodeConfig,
		"PUT /api/v1/nodes/{code}/config":          a.handleSaveNodeConfig,
		"POST /api/v1/nodes/config-sync":           a.handleRetryNodeConfigSync,
		"GET /api/v1/instances":                    a.handleListInstances,
		"POST /api/v1/instances":                   a.handleCreateInstance,
		"DELETE /api/v1/instances/{id}":            a.handleDeleteInstance,
		"GET /api/v1/proxies":                      a.handleListProxies,
		"POST /api/v1/proxies":                     a.handleCreateProxy,
		"POST /api/v1/proxies/import":              a.handleImportProxies,
		"PUT /api/v1/proxies/{id}":                 a.handleUpdateProxy,
		"DELETE /api/v1/proxies/{id}":              a.handleDeleteProxy,
		"POST /api/v1/proxies/bulk-delete":        a.handleBulkDeleteProxies,
		"POST /api/v1/proxies/bulk-bind":          a.handleBulkBindProxies,
		"GET /api/v1/monitor/overview":             a.handleOverview,
		"GET /api/v1/logs":                         a.handleGetLogs,
	}
	// Serialize restore admission before authentication. A second restore
	// request must not perform DB-backed auth while the first is swapping pools.
	mux.HandleFunc("POST /api/v1/restore", func(w http.ResponseWriter, r *http.Request) {
		a.restoreRequestMu.Lock()
		defer a.restoreRequestMu.Unlock()
		a.auth(a.requireAdmin(a.handleRestoreBackup))(w, r)
	})

	// Only explicitly read-only/user-scoped endpoints are available to any
	// authenticated account. Mutating and infrastructure-wide endpoints require admin.
	userScoped := map[string]bool{
		"GET /api/v1/auth/me": true,
	}
	for pat, h := range authed {
		handler := a.auth(h)
		if !userScoped[pat] {
			handler = a.auth(a.requireAdmin(h))
		}
		mux.HandleFunc(pat, handler)
	}

	// Browsers request this conventional icon path automatically. Return 204 when no icon is bundled.
	// This avoids treating a harmless browser request as an application/API warning.
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	// Embedded assets are shipped as one versioned application bundle without
	// content-hashed filenames. Revalidate every asset so a deployment cannot
	// mix a cached app.js with a newer index.html or stylesheet.
	adminSPA := serveAdminSPA(static)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		adminSPA.ServeHTTP(w, r)
	}))
	return withRecover(a.withStoreAccessGate(mux))
}

type statusResponseWriter = httpapi.StatusResponseWriter

const httpRequestBodyReadTimeout = 2 * time.Minute

func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ReadHeaderTimeout protects only headers. Bound request-body reads too,
		// otherwise an unauthenticated client can hold a handler/goroutine open
		// indefinitely by slowly streaming a small body. Do not use Server.ReadTimeout:
		// this server also upgrades long-lived Agent/browser WebSockets, whose
		// handlers install their own heartbeat/read deadlines after the upgrade.
		controller := http.NewResponseController(w)
		readDeadlineSet := controller.SetReadDeadline(time.Now().Add(httpRequestBodyReadTimeout)) == nil
		defer func() {
			if readDeadlineSet {
				_ = controller.SetReadDeadline(time.Time{})
			}
		}()
		defer func() {
			if e := recover(); e != nil {
				slog.Error("系统发生 Panic 崩溃", "error", e, "path", r.URL.Path)
				writeErr(w, 500, "服务器内部错误")
			}
		}()
		sw := &statusResponseWriter{ResponseWriter: w, Status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if sw.Status >= 400 {
			slog.Warn("HTTP 请求异常", "method", r.Method, "path", r.URL.Path, "status", sw.Status, "ip", r.RemoteAddr)
		}
	})
}
