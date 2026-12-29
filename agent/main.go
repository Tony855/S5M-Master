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





// mergeConfigWithCentralURLLocked applies the controller configuration while
// the caller holds mihomoConfigApplyMu. The public wrapper above preserves the
// original serialization contract; coordinated transactions acquire both
// configuration locks first and call this lock-held variant directly.


// persistControllerConfigAfterReload keeps the desired-config hash aligned with
// the runtime config: never commit the controller hash before reload succeeds.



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







// reportHeartbeat sends runtime telemetry exclusively over WebSocket.
// HTTP is intentionally not used as a fallback: a failed session is retried by the
// Agent reconnect loop so the controller has one authoritative runtime channel.

// fetchAgentConfigWebSocket fetches this machine's configuration without HTTP polling.
// A config hash allows the controller to avoid retransmitting unchanged YAML.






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


// restartMihomo asks s6-supervise to restart the Mihomo data-plane process.
// The Agent service is an independent prerequisite of Mihomo, so this operation
// affects only the data plane and leaves the control channel running.

// validateMihomoConfigOnDisk runs Mihomo's own parser against the staged file
// while the supervised data-plane process is stopped.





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






// loadOrCreateMachineID prefers /etc/machine-id. If unavailable, it generates
// a random ID and persists it under /data, which survives container recreation
// when the configured volume is retained. Storage errors are never ignored.





// probeControllerHTTP is deliberately limited to controller reachability.
// A received HTTP response proves network reachability; application data is never
// read from this endpoint and no HTTP fallback is used for Agent status/config/commands.


// reconnectDelayWithJitter spreads reconnect attempts across Agents after a
// controller outage. The returned delay is in [base, base+50% of base).

// runAgentWebSocketSession owns one persistent connection for all Agent control-plane
// traffic. Every request/response is correlated by ID, and the existing safe config
// apply/rollback and idempotent kernel-upgrade paths are reused.
// applyAgentControlError exposes the most recent config-apply failure in the next
// heartbeat, while preserving any independent Mihomo health diagnostic.

// tryLockAgentBind rejects overlapping public registration attempts instead of
// queuing unbounded handler goroutines behind a slow upstream registration.


// Track the single active control-plane socket so a successful rebind can
// terminate the old authenticated session immediately. The reconnect loop then
// rereads agent.json and authenticates with the newly committed token.






// markAgentBindingCommitted serializes the generation change and stale status
// reset with connection-failure publication. A late failure from the old
// session can therefore never overwrite the new binding's connecting state.


// runAgentConnectionAttempt treats the HTTP health probe as diagnostic only.
// A transient health endpoint failure must not prevent the authoritative
// authenticated WebSocket handshake from being attempted.


// agentAuthorizationConfirmed records the last successful server-authenticated,
// persisted heartbeat. Transient socket loss must not downgrade authorization.


func (e *agentCredentialRejectedError) Error() string {
	if e == nil {
		return "Agent credentials rejected by controller"
	}
	return fmt.Sprintf("Agent credentials rejected by controller: WebSocket handshake HTTP %d", e.statusCode)
}


// lockAgentAfterCredentialRejection prevents stale data-plane traffic from
// continuing under a credential the Master no longer accepts. Keep the local
// binding/Fence for explicit recovery; never interpret this as a revocation ACK.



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
