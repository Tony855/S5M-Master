package app

import (
	"context"
	"errors"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestEnsureAdminRequiresExplicitPassword(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "admin-init.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{cfg: Config{AdminUser: "admin"}, store: store}
	if err := a.ensureAdmin(); err == nil {
		t.Fatal("expected first startup without an administrator password to fail")
	}
	count, err := store.CountUsers()
	if err != nil {
		t.Fatalf("CountUsers: %v", err)
	}
	if count != 0 {
		t.Fatalf("unexpected administrator account created without a password: %d", count)
	}

	a.cfg.AdminPass = "short"
	if err := a.ensureAdmin(); err == nil {
		t.Fatal("expected a weak initial administrator password to be rejected")
	}
	count, err = store.CountUsers()
	if err != nil || count != 0 {
		t.Fatalf("weak password created an administrator: count=%d err=%v", count, err)
	}

	a.cfg.AdminPass = "test-only-strong-password"
	if err := a.ensureAdmin(); err != nil {
		t.Fatalf("ensureAdmin with configured password: %v", err)
	}
	// On upgrade, an existing database user remains authoritative even when
	// S5M_ADMIN_PASSWORD is absent from the installer environment.
	a.cfg.AdminPass = ""
	if err := a.ensureAdmin(); err != nil {
		t.Fatalf("ensureAdmin must preserve existing database credentials: %v", err)
	}
	count, err = store.CountUsers()
	if err != nil {
		t.Fatalf("CountUsers after initialization: %v", err)
	}
	if count != 1 {
		t.Fatalf("administrator count = %d, want 1", count)
	}
}

func TestHealthChecksDatabaseReadiness(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "health.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	a := &App{store: store}
	response := httptest.NewRecorder()
	a.handleHealth(response, httptest.NewRequest("GET", "/api/v1/health", nil))
	if response.Code != 200 {
		t.Fatalf("healthy database returned HTTP %d", response.Code)
	}
	if err := store.db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	response = httptest.NewRecorder()
	a.handleHealth(response, httptest.NewRequest("GET", "/api/v1/health", nil))
	if response.Code != 503 {
		t.Fatalf("closed database returned HTTP %d, want 503", response.Code)
	}
}

func TestRetryNodeConfigSyncReturnsSuccessWhenNoAuthorizedNodes(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "config-sync.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{store: store}
	response := httptest.NewRecorder()
	a.handleRetryNodeConfigSync(response, httptest.NewRequest("POST", "/api/v1/nodes/config-sync", nil))
	if response.Code != 200 {
		t.Fatalf("sync with no authorized nodes returned HTTP %d: %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"ok":true`) {
		t.Fatalf("expected success response, got %s", response.Body.String())
	}
}

func TestBackupEndpointRequiresBearerAuthentication(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "backup-auth.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{cfg: Config{DatabaseURL: filepath.Join(t.TempDir(), "backup-auth.db")}, store: store, jwtKey: []byte("test-signing-key")}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/backup", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated backup request returned HTTP %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestManagementEndpointsRequireAdminRole(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "role-auth.db")
	store, err := openTestStore(t, dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.CreateUser("operator", "test-hash", "operator"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	operator, err := store.UserByUsername("operator")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	a := &App{cfg: Config{DatabaseURL: dbPath}, store: store, jwtKey: []byte("test-signing-key")}
	token, err := a.signToken(operator)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}

	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("operator management request returned HTTP %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
}

func TestOperatorCannotAccessAdministrativeRouteMatrix(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "role-matrix.db")
	store, err := openTestStore(t, dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.CreateUser("operator", "test-hash", "operator"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	operator, err := store.UserByUsername("operator")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	a := &App{cfg: Config{DatabaseURL: dbPath}, store: store, jwtKey: []byte("test-signing-key")}
	token, err := a.signToken(operator)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/agents"},
		{http.MethodPut, "/api/v1/settings"},
		{http.MethodGet, "/api/v1/logs"},
		{http.MethodPost, "/api/v1/restore"},
		{http.MethodDelete, "/api/v1/agents"},
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusForbidden {
				t.Fatalf("operator request returned HTTP %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
			}
		})
	}
}

func TestGlobalConfigEndpointsAreRemoved(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "removed-global-config.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/config/preview"},
		{http.MethodPost, "/api/v1/config/save"},
		{http.MethodPost, "/api/v1/config/publish"},
		{http.MethodGet, "/api/v1/config/versions"},
		{http.MethodPost, "/api/v1/config/rollback"},
		{http.MethodPost, "/api/v1/mihomo/update"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound {
				t.Fatalf("removed global config endpoint returned HTTP %d, want 404: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestRemovedContainerManagementEndpointsReturnNotFound(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "removed-container-api.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/container/nodes"},
		{http.MethodPost, "/api/v1/agent/container/status"},
		{http.MethodGet, "/api/v1/agent/container/tasks/next"},
		{http.MethodPost, "/api/v1/agents/routeros-command"},
		{http.MethodGet, "/api/v1/agents/routeros-command-result"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound {
				t.Fatalf("removed endpoint returned HTTP %d, want 404", response.Code)
			}
		})
	}
}

func TestDeleteMihomoTemplateVersionRequiresAdminRole(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "template-delete-auth.db")
	store, err := openTestStore(t, dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	if err := store.CreateUser("operator", "test-hash", "operator"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	operator, err := store.UserByUsername("operator")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	a := &App{cfg: Config{DatabaseURL: dbPath}, store: store, jwtKey: []byte("test-signing-key")}
	token, err := a.signToken(operator)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}

	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/mihomo/template/2", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("operator template deletion returned HTTP %d, want %d; body=%s", response.Code, http.StatusForbidden, response.Body.String())
	}
}

func TestEmbeddedAdminAssetsAreNotCachedAcrossDeployments(t *testing.T) {
	handler := (&App{}).Router(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>admin</html>")},
		"app.js":     &fstest.MapFile{Data: []byte("console.log('admin')")},
	})

	for _, path := range []string{"/", "/app.js"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s returned HTTP %d, want %d", path, response.Code, http.StatusOK)
			}
			if got := response.Header().Get("Cache-Control"); got != "no-cache" {
				t.Fatalf("GET %s Cache-Control = %q, want no-cache", path, got)
			}
		})
	}
}

func TestFaviconReturnsNoContentInsteadOfNotFound(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "favicon.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{store: store}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/favicon.ico", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("favicon returned HTTP %d, want %d", response.Code, http.StatusNoContent)
	}
}

func TestAgentRuntimeEndpointsUseWebSocketOnly(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "runtime-routes.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/agent/config"},
		{http.MethodPost, "/api/v1/agent/heartbeat"},
		{http.MethodGet, "/api/v1/agent/command"},
		{http.MethodPost, "/api/v1/agent/command/ack"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound {
				t.Fatalf("legacy HTTP runtime endpoint must be unregistered and return 404: status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}

	// Registration and the authenticated WebSocket runtime endpoint remain
	// registered; only legacy runtime config/heartbeat/command HTTP routes go.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/agent/register"},
		{http.MethodGet, "/api/v1/agent/ws"},
	} {
		t.Run("retained "+tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code == http.StatusNotFound {
				t.Fatalf("required Agent endpoint missing: %s", tc.path)
			}
		})
	}
}


type readDeadlineTestResponseWriter struct {
	header   http.Header
	body     strings.Builder
	status   int
	deadline time.Time
}

func (w *readDeadlineTestResponseWriter) Header() http.Header {
	if w.header == nil { w.header = make(http.Header) }
	return w.header
}
func (w *readDeadlineTestResponseWriter) WriteHeader(status int) { w.status = status }
func (w *readDeadlineTestResponseWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *readDeadlineTestResponseWriter) SetReadDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

func TestWithRecoverBoundsRequestBodyReadAndClearsDeadline(t *testing.T) {
	writer := &readDeadlineTestResponseWriter{}
	called := false
	handler := withRecover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if writer.deadline.IsZero() || time.Until(writer.deadline) <= 0 ||
			time.Until(writer.deadline) > httpRequestBodyReadTimeout {
			t.Fatalf("request body read deadline not set to a bounded future time: %v", writer.deadline)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/api/v1/agent/register", strings.NewReader("{}")))
	if !called { t.Fatal("handler was not invoked") }
	if !writer.deadline.IsZero() {
		t.Fatalf("request read deadline was not cleared after handler completion: %v", writer.deadline)
	}
}


func TestPasswordChangeRevokesAllPreviouslyIssuedJWTs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "password-revocation.db")
	store, err := openTestStore(t, dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	oldHash, err := bcrypt.GenerateFromPassword([]byte("old-password-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	if err := store.CreateUser("admin", string(oldHash), "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := store.UserByUsername("admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	oldTokenA, err := a.signToken(user)
	if err != nil {
		t.Fatalf("signToken A: %v", err)
	}
	oldTokenB, err := a.signToken(user)
	if err != nil {
		t.Fatalf("signToken B: %v", err)
	}
	handler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})

	change := httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", strings.NewReader(`{"old":"old-password-123","new":"new-password-456"}`))
	change.Header.Set("Authorization", "Bearer "+oldTokenA)
	changeResponse := httptest.NewRecorder()
	handler.ServeHTTP(changeResponse, change)
	if changeResponse.Code != http.StatusOK {
		t.Fatalf("password change returned HTTP %d: %s", changeResponse.Code, changeResponse.Body.String())
	}

	for name, token := range map[string]string{"first old session": oldTokenA, "second old session": oldTokenB} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("old JWT returned HTTP %d, want %d: %s", response.Code, http.StatusUnauthorized, response.Body.String())
			}
		})
	}

	// Revocation state must survive a server restart, not just process memory.
	if err := store.db.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	store, err = openTestStore(t, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer store.db.Close()
	a.store = store
	restartedHandler := a.Router(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+oldTokenB)
	response := httptest.NewRecorder()
	restartedHandler.ServeHTTP(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("old JWT after restart returned HTTP %d, want %d", response.Code, http.StatusUnauthorized)
	}

	currentUser, err := store.UserByUsername("admin")
	if err != nil {
		t.Fatalf("read updated user: %v", err)
	}
	newToken, err := a.signToken(currentUser)
	if err != nil {
		t.Fatalf("sign new JWT: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+newToken)
	response = httptest.NewRecorder()
	restartedHandler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("new JWT returned HTTP %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
}

func TestPasswordUpdateRejectsStaleVerifiedHash(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "password-race.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()
	if err := store.CreateUser("operator", "old-hash", "operator"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := store.UserByUsername("operator")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	if err := store.UpdatePassword(user.ID, user.PasswordHash, "new-hash"); err != nil {
		t.Fatalf("first UpdatePassword: %v", err)
	}
	if err := store.UpdatePassword(user.ID, user.PasswordHash, "stale-overwrite"); err != sql.ErrNoRows {
		t.Fatalf("stale UpdatePassword error = %v, want sql.ErrNoRows", err)
	}
}


func TestRestoredDatabaseInvalidatesOldSessionsAndPendingCommands(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "restore-security-state.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()
	if err := store.CreateUser("admin", "test-hash", "admin"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	user, err := store.UserByUsername("admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	oldToken, err := a.signToken(user)
	if err != nil {
		t.Fatalf("signToken: %v", err)
	}
	if err := store.UpdateSettings(map[string]string{
		"agent_token":                 "global-secret",
		"agent_command_node-1":        `{"id":"pending-old-command","type":"update_mihomo"}`,
		"agent_command_result_node-1": `{"id":"completed-old-command","status":"success"}`,
		"agent_machine_node-1":        "machine-secret-must-remain",
		"agent_machine_restore-pending": "restore-pending-secret",
		"agent_machine_restore-acked":   "restore-acked-secret",
	}); err != nil {
		t.Fatalf("seed restored state: %v", err)
	}
	ctx := context.Background()
	for _, code := range []string{"restore-pending", "restore-acked"} {
		if _, err := store.EnsureAgentIdentity(ctx, code); err != nil {
			t.Fatalf("ensure restored Agent identity %s: %v", code, err)
		}
		if _, err := store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?", code); err != nil {
			t.Fatalf("register restored Agent identity %s: %v", code, err)
		}
	}
	pendingSnapshot, err := store.PrepareAgentApplySnapshot(ctx, "restore-pending", "restore-pending-apply", "mixed-port: 7890\n")
	if err != nil {
		t.Fatalf("prepare pending Apply before restore: %v", err)
	}
	ackedSnapshot, err := store.PrepareAgentApplySnapshot(ctx, "restore-acked", "restore-acked-apply", "mixed-port: 7891\n")
	if err != nil {
		t.Fatalf("prepare acknowledged Apply before restore: %v", err)
	}
	if err := store.AckAgentApply(ctx, "restore-acked", ackedSnapshot.RequestID, ackedSnapshot.Generation, "applied", ackedSnapshot.SHA256, "none", "applied before restore"); err != nil {
		t.Fatalf("persist pre-restore Apply ACK: %v", err)
	}
	if err := store.InvalidateRestoredSecurityState(); err != nil {
		t.Fatalf("InvalidateRestoredSecurityState: %v", err)
	}

	updated, err := store.UserByUsername("admin")
	if err != nil {
		t.Fatalf("read updated user: %v", err)
	}
	if updated.AuthVersion != user.AuthVersion+1 {
		t.Fatalf("auth version after restore = %d, want %d", updated.AuthVersion, user.AuthVersion+1)
	}
	for _, key := range []string{"agent_command_node-1", "agent_command_result_node-1"} {
		if _, err := store.GetSetting(key); err != sql.ErrNoRows {
			t.Fatalf("%s remained after restore invalidation; err=%v", key, err)
		}
	}
	for _, key := range []string{"agent_machine_node-1", "agent_machine_restore-pending", "agent_machine_restore-acked", "agent_token"} {
		if _, err := store.GetSetting(key); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("restored Agent credential %s remains available; err=%v", key, err)
		}
	}
	for _, item := range []struct{ code, requestID string }{
		{code: "restore-pending", requestID: pendingSnapshot.RequestID},
		{code: "restore-acked", requestID: ackedSnapshot.RequestID},
	} {
		terminal, err := store.AgentApplyTransactionByRequestID(ctx, item.code, item.requestID)
		if err != nil || terminal == nil || terminal.State != "failed" || terminal.ActivationState != "failed" {
			t.Fatalf("restore did not terminalize unresolved Apply %s: terminal=%+v err=%v", item.requestID, terminal, err)
		}
		pending, err := store.PendingAgentApplySnapshot(ctx, item.code)
		if err != nil || pending != nil {
			t.Fatalf("restored Apply %s remains deliverable: pending=%+v err=%v", item.requestID, pending, err)
		}
	}
	active, err := store.LatestAcknowledgedAgentApplySnapshot(ctx, "restore-acked")
	if err != nil || active != nil {
		t.Fatalf("pre-restore acknowledged-but-unactivated Apply became active: active=%+v err=%v", active, err)
	}

	handler := a.auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, currentUser(r))
	})
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+oldToken)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("pre-restore JWT returned HTTP %d, want %d", response.Code, http.StatusUnauthorized)
	}
}


func TestAuthRejectsOversizedBearerTokenBeforeParsing(t *testing.T) {
	app := &App{jwtKey: []byte("test-signing-key")}
	called := false
	handler := app.auth(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+strings.Repeat("x", maxBearerTokenBytes+1))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("oversized bearer token returned HTTP %d, want %d", response.Code, http.StatusUnauthorized)
	}
	if called {
		t.Fatal("oversized bearer token reached the authenticated handler")
	}
}

func TestEnsureAdminMarksOnlyNewAdministratorForForcedPasswordChange(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "first-admin-password.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	a := &App{cfg: Config{AdminUser: "first-admin", AdminPass: "test-only-strong-password"}, store: store}
	if err := a.ensureAdmin(); err != nil { t.Fatalf("ensureAdmin: %v", err) }
	created, err := store.UserByUsername("first-admin")
	if err != nil { t.Fatalf("read initial admin: %v", err) }
	if !created.MustChangePassword { t.Fatal("new initial administrator must require a password change") }
	if err := store.CreateUser("legacy-admin", "already-hashed", "admin"); err != nil { t.Fatalf("create legacy admin fixture: %v", err) }
	legacy, err := store.UserByUsername("legacy-admin")
	if err != nil { t.Fatalf("read legacy admin: %v", err) }
	if legacy.MustChangePassword { t.Fatal("existing/ordinary account must retain migration default false") }
	a.cfg.AdminPass = "replacement-password-should-not-be-used"
	if err := a.ensureAdmin(); err != nil { t.Fatalf("repeat ensureAdmin: %v", err) }
	after, err := store.UserByUsername("first-admin")
	if err != nil { t.Fatalf("read existing initial admin: %v", err) }
	if !after.MustChangePassword { t.Fatal("startup must not rewrite an existing account's forced-change state") }
}

func TestAuthRestrictsForcedPasswordSessionToPasswordEndpoint(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "first-admin-auth-gate.db"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()
	if err := store.CreateInitialAdmin("first-admin", "unused-hash"); err != nil { t.Fatalf("create initial admin: %v", err) }
	u, err := store.UserByUsername("first-admin")
	if err != nil { t.Fatalf("read initial admin: %v", err) }
	a := &App{store: store, jwtKey: []byte("test-signing-key")}
	token, err := a.signToken(u)
	if err != nil { t.Fatalf("sign restricted session: %v", err) }
	handler := a.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	blocked := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(blocked, request)
	if blocked.Code != http.StatusForbidden { t.Fatalf("management/session endpoint status=%d, want 403", blocked.Code) }
	allowed := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(allowed, request)
	if allowed.Code != http.StatusNoContent { t.Fatalf("password endpoint status=%d, want 204", allowed.Code) }
}
