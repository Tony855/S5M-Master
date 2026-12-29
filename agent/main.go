package main

import (
	"bytes"
	"errors"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	mathrand "math/rand"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"gopkg.in/yaml.v3"
)

// 结构体定义
type Config struct {
	CentralURL string `json:"central_url"`
	Token      string `json:"token"`
	AgentID    string `json:"agent_id,omitempty"`
	MachineCode string `json:"machine_code,omitempty"`
}

// Mihomo 配置目录统一由 MIHOMO_HOME 控制，默认使用持久化挂载目录 /data。

// normalizeCentralURLInput defaults bare hostnames and IP addresses to HTTPS.
// Plain HTTP is only accepted when an operator explicitly opts in on a trusted network.
// newAgentRegistrationHTTPClient deliberately refuses redirects. The
// registration secret is in the POST body, so following a 307/308 redirect
// could disclose it to a different origin even when Authorization headers are
// stripped by net/http.
// safeAgentRegistrationFailure maps the controller's bounded response to actionable,
// non-secret diagnostics. Never echo arbitrary upstream bodies into the local UI.


// RouterOS control-plane DNS must remain available while Mihomo is stopped
// by the authorization Fence or lifecycle guard. Use the container's system
// resolver by default; an explicit override is retained for deployments that
// provision a dedicated bootstrap resolver independent of Mihomo.

















// Control-plane HTTP requests must not inherit HTTP(S)_PROXY settings: that
// would move the control channel onto an unrelated proxy route.












// validateCentralURL rejects malformed URLs and requires TLS by default.
// Plain HTTP is permitted only when an operator explicitly opts in for a trusted
// private network using S5M_ALLOW_INSECURE_HTTP=1. Registration sends the
// dedicated Agent credential in the request body, so transport encryption matters.





// 独立的重载函数，防止变量冲突

// preserveMihomoSecret keeps the local external-controller credential stable.
// Mihomo may continue authenticating with its startup secret after a config reload,
// so accepting a controller-provided replacement can lock the Agent out of its API.
) error {
	secret, ok := current["secret"].(string)
	secret = strings.TrimSpace(secret)
	if !ok || secret == "" {
		return fmt.Errorf("本地 Mihomo 配置缺少有效 secret，拒绝热更新以避免 API 鉴权失联")
	}
	incoming["secret"] = secret
	return nil
}

// safeMihomoValidationDiagnostic keeps useful error context without exposing local paths or secrets.

// mergeConfig applies the complete controller-generated Mihomo YAML.
// The previous config is kept until Mihomo successfully reloads.
, error) {
	if len(data) == 0 || len(data) > 2*1024*1024 {
		return nil, fmt.Errorf("服务器配置为空或超过 2 MiB")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("服务器 Mihomo YAML 无效: %w", err)
	}
	if err := validateAgentYAMLMappingKeys(&doc); err != nil {
		return nil, fmt.Errorf("服务器 Mihomo YAML 存在歧义: %w", err)
	}
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("服务器 Mihomo YAML 无效: %w", err)
	}
	if len(cfg) == 0 {
		return nil, fmt.Errorf("服务器 Mihomo 配置为空")
	}
	secret, ok := cfg["secret"].(string)
	if !ok || strings.TrimSpace(secret) == "" {
		return nil, fmt.Errorf("服务器配置缺少有效的 Mihomo secret，拒绝覆盖本地配置")
	}
	if _, ok := cfg["tun"].(map[string]interface{}); !ok {
		return nil, fmt.Errorf("服务器配置缺少有效的 tun 配置块")
	}
	if _, ok := cfg["dns"].(map[string]interface{}); !ok {
		return nil, fmt.Errorf("服务器配置缺少有效的 dns 配置块")
	}
	return cfg, nil
}

// controllerConfigPath stores the exact controller YAML separately from the
// Agent runtime config, which may contain dynamically resolved TUN exclusions.


// controllerConfigHash follows the WebSocket contract: hash exact payload bytes.
// Do not trim whitespace or re-serialize YAML before hashing.
// controllerConfigNeedsApply reports whether the exact controller payload has
// been committed as the last successfully reloaded configuration. A mismatch
// requires a reload even when config.yaml already contains identical YAML:
// the Agent may have restarted after the file rename but before Mihomo reload.


// atomicWriteFile writes a complete file beside its destination, fsyncs it,
// atomically renames it into place, then fsyncs the containing directory.

// atomicWriteFileWithCrashHook keeps the production write sequence identical
// while allowing subprocess tests to terminate at each durability boundary.
// A nil hook has no observable effect on production callers.


func mergeConfig(agentYml []byte) (bool, error) {
	return mergeConfigWithCentralURL(agentYml, "")
}

func mergeConfigWithCentralURL(agentYml []byte, centralURL string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigApplyLockTimeout)
	defer cancel()
	return mergeConfigWithCentralURLContext(ctx, agentYml, centralURL)
}

func mergeConfigWithCentralURLContext(ctx context.Context, agentYml []byte, centralURL string) (bool, error) {
	unlock, err := lockMihomoConfigApply(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	return mergeConfigWithCentralURLLockedContext(ctx, agentYml, centralURL)
}

// mergeConfigWithCentralURLLocked applies the controller configuration while
// the caller holds mihomoConfigApplyMu. The public wrapper above preserves the
// original serialization contract; coordinated transactions acquire both
// configuration locks first and call this lock-held variant directly.
func mergeConfigWithCentralURLLocked(agentYml []byte, centralURL string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigValidationTimeout)
	defer cancel()
	return mergeConfigWithCentralURLLockedContext(ctx, agentYml, centralURL)
}

func mergeConfigWithCentralURLLockedContext(ctx context.Context, agentYml []byte, centralURL string) (bool, error) {
	mainPath := mihomoConfigPath()
	nextCfg, err := validateMihomoConfigYAML(agentYml)
	if err != nil {
		return false, err
	}
	oldData, err := os.ReadFile(mainPath)
	if err != nil {
		return false, fmt.Errorf("读取本地 Mihomo 配置失败")
	}
	var oldCfg map[string]interface{}
	if err := yaml.Unmarshal(oldData, &oldCfg); err != nil {
		return false, fmt.Errorf("本地 Mihomo YAML 无效: %w", err)
	}

	// Mihomo's external-controller authentication is established at core startup.
	// A normal /configs reload must not rotate the API secret behind the Agent's
	// back: keep the currently configured secret stable across controller updates.
	if err := preserveMihomoSecret(oldCfg, nextCfg); err != nil {
		return false, err
	}
	var managedCentralCIDRs []string
	if strings.TrimSpace(centralURL) != "" {
		var routeErr error
		managedCentralCIDRs, _, routeErr = setCentralRouteExclusions(nextCfg, centralURL)
		if routeErr != nil {
			return false, fmt.Errorf("更新主控直连路由排除地址失败，拒绝应用配置: %w", routeErr)
		}

	}

	oldNorm, err := yaml.Marshal(oldCfg)
	if err != nil {
		return false, err
	}
	newNorm, err := yaml.Marshal(nextCfg)
	if err != nil {
		return false, err
	}
	if string(oldNorm) == string(newNorm) {
		// A matching runtime YAML may still need a reload after an interrupted
		// apply. The caller owns the transaction lifecycle; this merge layer
		// never creates a previous-config restore point.
		needsApply := controllerConfigNeedsApply(agentYml)
		if strings.TrimSpace(centralURL) != "" && len(managedCentralCIDRs) > 0 {
			if err := writeManagedRouteCIDRs(managedCentralCIDRs); err != nil {
				return false, fmt.Errorf("保存动态主控地址记录失败: %w", err)
			}
		}
		// The controller hash is committed only after Mihomo reload succeeds.
		return needsApply, nil
	}
	tmpPath := mainPath + ".tmp"
	// Write the normalized configuration so the preserved local secret is
	// actually persisted; writing agentYml here would undo the protection above.
	if err := atomicWriteFile(tmpPath, newNorm, 0600); err != nil {
		return false, err
	}
	validationOutput, validationErr := validateMihomoConfigWithContext(ctx, mihomoBinaryPath(), tmpPath)
	if validationErr != nil {
		// Do not retry with GeoIP filtering disabled: that would validate a
		// different policy from the one being committed and can hide a broken
		// MMDB bootstrap path. GeoIP initialization failures remain explicit
		// validation failures until the independent, integrity-checked MMDB
		// bootstrap is available.
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("新配置未通过 Mihomo 校验：%s: %w", safeMihomoValidationDiagnostic(validationOutput), safeMihomoValidationError(validationErr))
	}
	if err := atomicWriteFile(mainPath, newNorm, 0600); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	_ = os.Remove(tmpPath)
	if strings.TrimSpace(centralURL) != "" {
		if len(managedCentralCIDRs) > 0 {
			if err := writeManagedRouteCIDRs(managedCentralCIDRs); err != nil {
				return false, fmt.Errorf("保存动态主控地址记录失败，候选 Mihomo 配置已写入，交由上层事务处理: %w", err)
			}
		}
		// The controller hash is committed only after Mihomo reload succeeds.
		// Keeping the old hash on reload failure makes the Agent retry the desired YAML.
	}
	return true, nil
}

// persistControllerConfigAfterReload keeps the desired-config hash aligned with
// the runtime config: never commit the controller hash before reload succeeds.
func persistControllerConfigAfterReload(config []byte, reload func() error, persist func([]byte) error) error {
	if err := reload(); err != nil {
		return err
	}
	return persist(config)
}



// normalizeMihomoRuleType makes YAML and Mihomo API rule names comparable.

// mihomoRulePayloadEqual applies case-insensitive comparison only where the
// rule grammar defines the payload as case-insensitive. GEOIP country codes are
// case-insensitive (for example CN and cn); domain matching, regexes, file
// paths, and other rule payloads retain their existing exact comparison.



// expectedMihomoRuleProviderReferences returns the provider names used by
// RULE-SET entries in the candidate routing rules.
, error) {
	var parsed map[string]interface{}
	if err := yaml.Unmarshal(config, &parsed); err != nil {
		return nil, fmt.Errorf("解析待验证 Mihomo 配置失败: %w", err)
	}
	references := make(map[string]struct{})
	raw, exists := parsed["rules"]
	if !exists {
		return references, nil
	}
	rules, ok := raw.([]interface{})
	if !ok {
		return nil, fmt.Errorf("待验证 Mihomo 配置中的 rules 必须是数组")
	}
	for i, item := range rules {
		line, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("待验证规则第 %d 项不是字符串", i)
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 || !strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			return nil, fmt.Errorf("待验证规则第 %d 项缺少规则集名称", i)
		}
		references[name] = struct{}{}
	}
	return references, nil
}

// verifyMihomoRuntimeRuleProviders confirms every configured rule provider is
// present and initialized in Mihomo's live provider registry. Mihomo exposes
// ruleCount in provider metadata; a referenced provider with no loaded rules
// cannot satisfy the managed routing policy. This does not infer freshness.


// mihomoSecretCandidates returns unique secrets in previous-then-current order.
// During a config transition, the running core may still accept the old secret,
// or it may already have applied the new one despite a lost/ambiguous response.


var mihomoSpeedMu sync.Mutex
var mihomoSpeedLastTime time.Time
var mihomoSpeedLastUpload uint64
var mihomoSpeedLastDownload uint64





// reportHeartbeat sends runtime telemetry exclusively over WebSocket.
// HTTP is intentionally not used as a fallback: a failed session is retried by the
// Agent reconnect loop so the controller has one authoritative runtime channel.
func reportHeartbeat(cfg Config, status map[string]any) error {
	return reportHeartbeatWebSocket(cfg, status)
}

// fetchAgentConfigWebSocket fetches this machine's configuration without HTTP polling.
// A config hash allows the controller to avoid retransmitting unchanged YAML.
func fetchAgentConfigWebSocket(cfg Config, localHash string) ([]byte, bool, error) {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return nil, false, fmt.Errorf("主控地址无效")
	}
	switch strings.ToLower(base.Scheme) {
	case "http":
		base.Scheme = "ws"
	case "https":
		base.Scheme = "wss"
	default:
		return nil, false, fmt.Errorf("主控地址协议不支持")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/agent/ws"
	base.RawPath = ""
	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.Token)
	conn, response, err := newAgentWebSocketDialer().Dial(base.String(), header)
	if err != nil {
		if response != nil {
			return nil, false, fmt.Errorf("WebSocket 握手失败：HTTP %d：%w", response.StatusCode, err)
		}
		return nil, false, fmt.Errorf("WebSocket 连接失败：%w", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	var welcome struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&welcome); err != nil {
		return nil, false, fmt.Errorf("读取 WebSocket 欢迎消息失败：%w", err)
	}
	if welcome.Type != "welcome" {
		return nil, false, fmt.Errorf("WebSocket 欢迎消息类型无效")
	}
	requestID := fmt.Sprintf("cfg-%d", time.Now().UnixNano())
	if err := conn.WriteJSON(map[string]string{"type": "config.request", "id": requestID, "config_sha256": localHash}); err != nil {
		return nil, false, fmt.Errorf("发送配置请求失败：%w", err)
	}
	var result struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		YAML    string `json:"yaml"`
		Message string `json:"message"`
	}
	if err := conn.ReadJSON(&result); err != nil {
		return nil, false, fmt.Errorf("读取 WebSocket 配置响应失败：%w", err)
	}
	if result.ID != requestID {
		return nil, false, fmt.Errorf("WebSocket 配置响应 ID 不匹配")
	}
	switch result.Type {
	case "config.unchanged":
		return nil, true, nil
	case "config.sync":
		if strings.TrimSpace(result.YAML) == "" {
			return nil, false, fmt.Errorf("服务器返回空配置")
		}
		sum := sha256.Sum256([]byte(result.YAML))
		if result.SHA256 != hex.EncodeToString(sum[:]) {
			return nil, false, fmt.Errorf("服务器配置 SHA-256 校验失败")
		}
		return []byte(result.YAML), false, nil
	case "error":
		return nil, false, fmt.Errorf("服务器拒绝配置请求：%s", result.Message)
	default:
		return nil, false, fmt.Errorf("未知的 WebSocket 配置响应类型: %s", result.Type)
	}
}

func reportHeartbeatWebSocket(cfg Config, status map[string]any) error {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return fmt.Errorf("主控地址无效")
	}
	switch strings.ToLower(base.Scheme) {
	case "http":
		base.Scheme = "ws"
	case "https":
		base.Scheme = "wss"
	default:
		return fmt.Errorf("主控地址协议不支持")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/agent/ws"
	base.RawPath = ""
	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.Token)
	dialer := newAgentWebSocketDialer()
	conn, response, err := dialer.Dial(base.String(), header)
	if err != nil {
		if response != nil {
			if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
				// A rejected credential can mean rotation or a stale binding. Keep
				// the local binding, but the caller must lock the data plane.
				return &agentCredentialRejectedError{statusCode: response.StatusCode}
			}
			return fmt.Errorf("WebSocket 握手失败：HTTP %d：%w", response.StatusCode, err)
		}
		return fmt.Errorf("WebSocket 连接失败：%w", err)
	}
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	if err := conn.SetWriteDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	var welcome struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&welcome); err != nil {
		return fmt.Errorf("读取 WebSocket 欢迎消息失败：%w", err)
	}
	if welcome.Type != "welcome" {
		return fmt.Errorf("WebSocket 欢迎消息类型无效")
	}
	heartbeatID := fmt.Sprintf("hb-%d", time.Now().UnixNano())
	if err := conn.WriteJSON(map[string]any{
		"type":   "heartbeat",
		"id":     heartbeatID,
		"status": status,
	}); err != nil {
		return fmt.Errorf("发送 WebSocket 心跳失败：%w", err)
	}
	var ack struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		OK   bool   `json:"ok"`
	}
	if err := conn.ReadJSON(&ack); err != nil {
		return fmt.Errorf("读取 WebSocket 心跳确认失败：%w", err)
	}
	if ack.Type != "heartbeat.ack" || ack.ID != heartbeatID || !ack.OK {
		return fmt.Errorf("服务器心跳确认无效")
	}
	return nil
}

func reportHeartbeatHTTP(cfg Config, status map[string]any) error {
	body, err := json.Marshal(status)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.CentralURL, "/")+"/api/v1/agent/heartbeat", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	client := newAgentHTTPClient(10 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("服务器心跳返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return nil
}




// processAgentCommandWebSocket polls and acknowledges commands through the authenticated WebSocket protocol.




// isRetryableMihomoDownloadError identifies transient transport failures.



// downloadMihomoAsset retries the complete request+body read. A partial body is
// discarded and fetched again; callers only receive bytes from a complete read.
// Integrity verification remains a separate mandatory step before installation.



// verifyKernelUpgrade treats the running version as authoritative when a
// restart request fails because the controller connection may close on exec.
// A failed health check is terminal for this update attempt; the candidate
// binary remains installed for diagnosis and the Agent must report not-ready.

// ensureMihomoRuntimeVersion reconciles a disk-installed candidate with the
// running process. It never restores a previous binary after a failed check.

// newMihomoRestartRequest builds the documented Mihomo restart request.

var mihomoServiceControlMu sync.Mutex

// restartMihomo asks s6-supervise to restart the Mihomo data-plane process.
// The Agent service is an independent prerequisite of Mihomo, so this operation
// affects only the data plane and leaves the control channel running.

// validateMihomoConfigOnDisk runs Mihomo's own parser against the staged file
// while the supervised data-plane process is stopped.
var runMihomoBinaryCommandContext = func(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}





// stopMihomoDataPlane stops only Mihomo; the Agent control channel stays alive.


// startMihomoDataPlane is called only after durable Master ACK authorizes activation.

// monitorAgentDataPlaneLifecycle keeps the policy decision in the Agent process.
// s6 remains the only process supervisor: an invalid lifecycle/Fence state asks
// s6 to stop Mihomo, without managing or signaling a child process directly.

// waitForMihomoRuntimeReady checks the live rules API against the exact candidate.


// waitForMihomoVersion waits until the API responds with the expected running version.

// syncDirectoryForFile makes directory-entry changes durable after rename/remove.

// installMihomoKernelFiles atomically replaces the candidate binary. If the
// directory sync fails after rename, leave the candidate in place and report
// failure; do not copy an older binary back over it.





var machineIDPersistenceMu sync.Mutex

// loadOrCreateMachineID prefers /etc/machine-id. If unavailable, it generates
// a random ID and persists it under /data, which survives container recreation
// when the configured volume is retained. Storage errors are never ignored.





// probeControllerHTTP is deliberately limited to controller reachability.
// A received HTTP response proves network reachability; application data is never
// read from this endpoint and no HTTP fallback is used for Agent status/config/commands.
func probeControllerHTTP(cfg Config) error {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return fmt.Errorf("主控地址无效")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/health"
	base.RawPath = ""
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return err
	}
	resp, err := newAgentHTTPClient(5 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	// Even a 4xx/5xx response proves that the controller host is reachable.
	return nil
}

func nextReconnectDelay(current time.Duration) time.Duration {
	if current < 2*time.Second {
		return 2 * time.Second
	}
	current *= 2
	if current > 60*time.Second {
		return 60 * time.Second
	}
	return current
}

// reconnectDelayWithJitter spreads reconnect attempts across Agents after a
// controller outage. The returned delay is in [base, base+50% of base).
func reconnectDelayWithJitter(current time.Duration) time.Duration {
	base := current
	if base < 2*time.Second {
		base = 2 * time.Second
	}
	if base > 60*time.Second {
		base = 60 * time.Second
	}
	jitterMax := int64(base / 2)
	if jitterMax <= 0 {
		return base
	}
	return base + time.Duration(mathrand.Int63n(jitterMax))
}

// runAgentWebSocketSession owns one persistent connection for all Agent control-plane
// traffic. Every request/response is correlated by ID, and the existing safe config
// apply/rollback and idempotent kernel-upgrade paths are reused.
// applyAgentControlError exposes the most recent config-apply failure in the next
// heartbeat, while preserving any independent Mihomo health diagnostic.
func lockAgentBind() func() {
	agentBindMu.Lock()
	return agentBindMu.Unlock
}

// tryLockAgentBind rejects overlapping public registration attempts instead of
// queuing unbounded handler goroutines behind a slow upstream registration.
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

// Track the single active control-plane socket so a successful rebind can
// terminate the old authenticated session immediately. The reconnect loop then
// rereads agent.json and authenticates with the newly committed token.
var agentActiveWSMu sync.Mutex
var agentActiveWSConn *websocket.Conn
var agentBindingGeneration atomic.Uint64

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

// markAgentBindingCommitted serializes the generation change and stale status
// reset with connection-failure publication. A late failure from the old
// session can therefore never overwrite the new binding's connecting state.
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

// runAgentConnectionAttempt treats the HTTP health probe as diagnostic only.
// A transient health endpoint failure must not prevent the authoritative
// authenticated WebSocket handshake from being attempted.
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


var agentConnected atomic.Bool
var agentConnectionFailed atomic.Bool
// agentAuthorizationConfirmed records the last successful server-authenticated,
// persisted heartbeat. Transient socket loss must not downgrade authorization.
var agentAuthorizationConfirmed atomic.Bool

type agentCredentialRejectedError struct {
	statusCode int
}

func (e *agentCredentialRejectedError) Error() string {
	if e == nil {
		return "Agent credentials rejected by controller"
	}
	return fmt.Sprintf("Agent credentials rejected by controller: WebSocket handshake HTTP %d", e.statusCode)
}

func isAgentCredentialRejected(err error) bool {
	var rejected *agentCredentialRejectedError
	return errors.As(err, &rejected)
}

// lockAgentAfterCredentialRejection prevents stale data-plane traffic from
// continuing under a credential the Master no longer accepts. Keep the local
// binding/Fence for explicit recovery; never interpret this as a revocation ACK.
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

// supportLink is a public, non-secret contact/help destination shown on the
// device registration page. Configuration is supplied as JSON in the Agent env.







// decodeAgentWSJSONStrict rejects duplicate members, unknown fields (including
// nested contract fields), and trailing JSON values before an instruction can
// reach the config transaction. The regular decoder remains for non-contract
// compatibility messages such as the initial welcome frame.


// serveAgentRegistrationPage prevents browsers and intermediary proxies from
// retaining an obsolete registration UI after an Agent image upgrade.


func main() {
	if handled, err := runPreServiceStartupCommand(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "Agent pre-service startup command failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--validate-data-plane-before-service" {
		if err := validateAgentDataPlaneStart(); err != nil {
			fmt.Fprintf(os.Stderr, "Agent data-plane startup guard rejected service: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if len(os.Args) == 3 && os.Args[1] == "--check-controller-dns" {
		if err := checkAgentControlPlaneDNS(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// Recover an interrupted multi-file config transaction before the Agent
	// reconnects to the controller or accepts another config update.
	if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
		fmt.Fprintf(os.Stderr, "创建 Agent 数据目录失败: %v\n", err)
		os.Exit(1)
	}
	if err := recoverInterruptedConfigTransaction(); err != nil {
		fmt.Fprintf(os.Stderr, "Agent 联合配置事务恢复失败，停止启动以避免使用不一致配置: %v\n", err)
		os.Exit(1)
	}

	go monitorAgentDataPlaneLifecycle()

	// 启动 80 端口提供 Web 注册界面
	go func() {
		http.HandleFunc("/", serveAgentRegistrationPage)

		// ====== 提供前端页面的 API ======
		http.HandleFunc("/api/machine-id", machineIDHandler)
		http.HandleFunc("/api/hostname", hostnameHandler)

		http.HandleFunc("/api/config", agentConfigHandler)
		http.HandleFunc("/api/support-links", supportLinksHandler)

		http.HandleFunc("/api/bind", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", http.MethodPost)
				http.Error(w, "仅允许 POST", http.StatusMethodNotAllowed)
				return
			}
			// Hold the lock through remote registration and the atomic local commit:
			// otherwise overlapping requests can leave the controller and agent.json
			// referring to different registration tokens.
			unlockBind, acquired := tryLockAgentBind()
			if !acquired {
				w.Header().Set("Retry-After", "2")
				http.Error(w, "已有绑定请求正在处理，请稍后重试", http.StatusTooManyRequests)
				return
			}
			defer unlockBind()
			r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
			var in struct {
				CentralURL string `json:"central_url"`
				Secret     string `json:"secret"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				http.Error(w, "参数错误", http.StatusBadRequest)
				return
			}
			centralURL, urlErr := normalizeCentralURLInput(in.CentralURL)
			if urlErr != nil || strings.TrimSpace(in.Secret) == "" {
				http.Error(w, "主控地址或授权密钥无效；默认要求 HTTPS，可信内网如需 HTTP 必须显式设置 S5M_ALLOW_INSECURE_HTTP=1；地址不能包含凭据、查询参数或片段", http.StatusBadRequest)
				return
			}
			machineID, machineErr := getMachineID()
			if machineErr != nil {
				http.Error(w, "无法生成或读取有效机器码: "+machineErr.Error(), http.StatusInternalServerError)
				return
			}
			requestData, err := json.Marshal(map[string]string{"machine_code": machineID, "secret": in.Secret})
			if err != nil {
				http.Error(w, "生成注册请求失败", http.StatusInternalServerError)
				return
			}
			registerReq, err := http.NewRequest(http.MethodPost, centralURL+"/api/v1/agent/register", bytes.NewReader(requestData))
			if err != nil {
				http.Error(w, "主控地址无效", http.StatusBadRequest)
				return
			}
			registerReq.Header.Set("Content-Type", "application/json")
			resp, err := newAgentRegistrationHTTPClient().Do(registerReq)
			if err != nil {
				http.Error(w, "连接服务器失败，请检查地址和网络", http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				status := http.StatusBadGateway
				if resp.StatusCode == http.StatusTooManyRequests {
					status = http.StatusTooManyRequests
					if retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After")); retryAfter != "" {
						w.Header().Set("Retry-After", retryAfter)
					}
				} else if resp.StatusCode >= 400 && resp.StatusCode < 500 {
					status = http.StatusUnauthorized
				}
				http.Error(w, safeAgentRegistrationFailure(resp.StatusCode, body), status)
				return
			}
			var result struct {
				Token string `json:"token"`
			}
			if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&result); err != nil || strings.TrimSpace(result.Token) == "" {
				http.Error(w, "服务器返回的注册凭证无效", http.StatusBadGateway)
				return
			}
			if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
				http.Error(w, "创建 Agent 数据目录失败", http.StatusInternalServerError)
				return
			}
			b, err := json.Marshal(Config{CentralURL: centralURL, Token: result.Token, MachineCode: machineID})
			if err != nil {
				http.Error(w, "序列化绑定配置失败", http.StatusInternalServerError)
				return
			}
			configPath := filepath.Join(mihomoHome(), "agent.json")
			// The binding token is a credential: use the same fsync + atomic
			// replacement path as controller-managed configuration writes.
			if err := atomicWriteFile(configPath, b, 0600); err != nil {
				http.Error(w, "保存绑定配置失败", http.StatusInternalServerError)
				return
			}
			// Only after the new token is durably committed do we close the old
			// session. Failed registration or disk writes leave it untouched.
			markAgentBindingCommitted()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "绑定成功"})
		})
		fmt.Println("Agent Web 服务已启动: :80")
		server := newAgentHTTPServer(http.DefaultServeMux)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Println("Agent Web 服务启动失败:", err)
		}
	}()

	// 确保 data 目录存在
	os.MkdirAll(mihomoHome(), 0700)

	// 控制面采用单条持久 WebSocket：状态、配置同步、命令投递与 ACK 均走该连接。
	// HTTP 仅用于主控连通性探测和首次注册；绝不通过 HTTP 回退传输状态/配置/命令。
	backoff := 2 * time.Second
	for {
		bindingGeneration := agentBindingGeneration.Load()
		data, readErr := os.ReadFile(filepath.Join(mihomoHome(), "agent.json"))
		if readErr != nil || len(data) == 0 {
			time.Sleep(5 * time.Second)
			continue
		}
		var cfg Config
		if err := json.Unmarshal(data, &cfg); err != nil || strings.TrimSpace(cfg.Token) == "" {
			time.Sleep(5 * time.Second)
			continue
		}
		if routeErr := refreshAndApplyCentralRouteExclusions(cfg.CentralURL); routeErr != nil {
			fmt.Printf("刷新主控直连排除地址失败（将继续重试）: %s\n", safeMihomoValidationDiagnostic([]byte(routeErr.Error())))
		}
		sessionStarted := time.Now()
		attempted, sessionErr := runAgentConnectionAttempt(cfg, bindingGeneration, probeControllerHTTP, runAgentWebSocketSession)
		if !attempted {
			continue
		}
		if err := sessionErr; err != nil {
			if isAgentAuthorizationRevoked(err) {
				if clearErr := clearRevokedAgentBinding(); clearErr != nil {
					fmt.Printf("撤销授权后清除本地凭证失败: %s\n", safeMihomoValidationDiagnostic([]byte(clearErr.Error())))
				} else {
					fmt.Println("服务器已撤销 Agent 授权，本地绑定凭证已清除")
				}
				backoff = 2 * time.Second
				continue
			}
			if isAgentCredentialRejected(err) {
				if lockErr := lockAgentAfterCredentialRejection(stopMihomoDataPlane); lockErr != nil {
					fmt.Printf("Master 拒绝 Agent 凭证，锁定数据面时发生错误: %s\n", safeMihomoValidationDiagnostic([]byte(lockErr.Error())))
				} else {
					fmt.Println("Master 拒绝 Agent 凭证；本地绑定保留，Mihomo 数据面已锁定并停止")
				}
			}
			markAgentConnectionFailed(bindingGeneration)
			fmt.Printf("Agent WebSocket 会话断开: %s\n", safeMihomoValidationDiagnostic([]byte(err.Error())))
		}
		// A session that stayed healthy for at least two minutes resets the
		// exponential backoff; short-lived sessions continue backing off.
		if time.Since(sessionStarted) >= 2*time.Minute {
			backoff = 2 * time.Second
		}
		time.Sleep(reconnectDelayWithJitter(backoff))
		backoff = nextReconnectDelay(backoff)
	}
}
