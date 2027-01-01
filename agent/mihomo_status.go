package main

import (
	"runtime"
	"sync"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Device heartbeat status snapshot and Mihomo runtime health reporting.
func trafficCounter(value any) (uint64, bool) {
	n, ok := value.(float64)
	if !ok || n < 0 || n > 1.8e19 {
		return 0, false
	}
	return uint64(n), true
}

func calculateMihomoSpeeds(upload, download uint64, now time.Time) (uint64, uint64) {
	mihomoSpeedMu.Lock()
	defer mihomoSpeedMu.Unlock()
	var upSpeed, downSpeed uint64
	if !mihomoSpeedLastTime.IsZero() {
		seconds := now.Sub(mihomoSpeedLastTime).Seconds()
		if seconds > 0 {
			if upload >= mihomoSpeedLastUpload {
				upSpeed = uint64(float64(upload-mihomoSpeedLastUpload) / seconds)
			}
			if download >= mihomoSpeedLastDownload {
				downSpeed = uint64(float64(download-mihomoSpeedLastDownload) / seconds)
			}
		}
	}
	mihomoSpeedLastTime = now
	mihomoSpeedLastUpload = upload
	mihomoSpeedLastDownload = download
	return upSpeed, downSpeed
}

func agentRuntimeCapabilities() (string, bool) {
	if isRouterOSRuntime() {
		return "routeros_container", routerOSManagedTUNRuntimeProbe()
	}
	return "linux_container", true
}

func collectMihomoStatus() map[string]any {
	runtimePlatform, tunSupported := agentRuntimeCapabilities()
	status := map[string]any{
		"arch": runtime.GOARCH, "os": runtime.GOOS,
		"runtime_platform": runtimePlatform,
		"tun_supported": tunSupported,
		"hostname": "", "mihomo_version": "", "mihomo_healthy": false,
		"mihomo_process_running": false, "mihomo_api_healthy": false,
		"upload_total": int64(0), "download_total": int64(0),
		"upload_speed": float64(0), "download_speed": float64(0),
		"connections": 0, "config_sha256": "", "runtime_config_sha256": "", "last_error": "",
		"mihomo_runtime_rules_verified": false,
		"agent_lifecycle_state_known": false,
		"agent_lifecycle_mode": "unknown",
		"agent_lifecycle_generation": uint64(0),
		"agent_lifecycle_applied_generation": uint64(0),
		"agent_lifecycle_acknowledged_generation": uint64(0),
		"agent_lifecycle_activated_generation": uint64(0),
		"agent_failed_apply_generation": uint64(0),
		"agent_failed_apply_receipt_pending": false,
		"agent_revocation_fence_known": false,
		"agent_revocation_fence_active": false,
		"agent_revocation_active_epoch": uint64(0),
		"agent_revocation_clear_watermark_epoch": uint64(0),
	}
	if runtimePlatform == "routeros_container" {
		tunState := "inactive"
		if tunSupported {
			tunState = "active"
		}
		// Schema v2 defines tun_supported as live gVisor interface readiness.
		status["capability_schema_version"] = 2
		status["tun_backend"] = "gvisor"
		status["tun_runtime_state"] = tunState
		status["ipv6_supported"] = false // RouterOS IPv6 PBR/forwarding is not implemented yet.
		status["ipv6_tun_address_present"] = routerOSManagedTUNIPv6AddressPresent()
	}
	if lifecycle, lifecycleErr := readAgentRuntimeLifecycleState(); lifecycleErr == nil {
		status["agent_lifecycle_state_known"] = true
		status["agent_lifecycle_mode"] = string(lifecycle.Mode)
		status["agent_lifecycle_generation"] = lifecycle.Generation
		status["agent_lifecycle_applied_generation"] = lifecycle.AppliedGeneration
		status["agent_lifecycle_acknowledged_generation"] = lifecycle.AcknowledgedGeneration
		status["agent_lifecycle_activated_generation"] = lifecycle.ActivatedGeneration
		status["agent_failed_apply_generation"] = lifecycle.FailedApplyGeneration
		status["agent_failed_apply_receipt_pending"] = lifecycle.FailedApplyReceiptPending
	}
	if fence, fenceErr := readAuthorizationRevocationFenceV2State(); fenceErr == nil {
		status["agent_revocation_fence_known"] = true
		status["agent_revocation_fence_active"] = fence.ActiveFence != nil
		status["agent_revocation_clear_watermark_epoch"] = fence.ClearWatermark.RevokeEpoch
		if fence.ActiveFence != nil {
			status["agent_revocation_active_epoch"] = fence.ActiveFence.RevokeEpoch
		}
	}
	status["mihomo_process_running"] = exec.Command("pidof", "mihomo").Run() == nil
	// Preserve the last known telemetry even when the config file or Mihomo
	// version endpoint is temporarily unavailable.
	applyMihomoTelemetrySnapshot(status, agentMihomoTelemetry.snapshot(), time.Now())
	if hostname, err := agentHostname(); err == nil {
		status["hostname"] = hostname
	}
	configPath := mihomoConfigPath()
	data, err := os.ReadFile(configPath)
	if err != nil {
		status["last_error"] = "读取配置失败: " + err.Error()
		return status
	}
	hashData, hashErr := configHashSource()
	if hashErr != nil {
		hashData = data
	}
	status["config_sha256"] = controllerConfigHash(hashData)
	status["runtime_config_sha256"] = controllerConfigHash(data)
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		status["last_error"] = "解析配置失败: " + err.Error()
		return status
	}
	secret, err := mihomoAPISecretFromConfig(cfg)
	if err != nil {
		status["last_error"] = err.Error()
		return status
	}
	client := &http.Client{Timeout: 3 * time.Second}
	get := func(path string) (map[string]any, error) {
		req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8088"+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		var result map[string]any
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
			return nil, err
		}
		return result, nil
	}
	version, err := get("/version")
	if err != nil {
		status["last_error"] = "读取 Mihomo 版本失败: " + err.Error()
		return status
	}
	versionText, ok := version["version"].(string)
	if !ok || strings.TrimSpace(versionText) == "" {
		status["last_error"] = "读取 Mihomo 版本失败: /version 响应缺少有效 version 字段"
		return status
	}
	status["mihomo_version"] = versionText
	status["mihomo_healthy"] = true // Backward-compatible alias for API health.
	status["mihomo_api_healthy"] = true
	// /version proves API reachability only. Independently compare the live
	// Mihomo rule table with the current runtime YAML before reporting this
	// narrower runtime-policy verification signal.
	if err := verifyMihomoRuntimeRules(client, "http://127.0.0.1:8088", secret, data); err != nil {
		status["last_error"] = "Mihomo 运行规则回读校验失败: " + err.Error()
		return status
	}
	// The rules API read is asynchronous. Re-read the on-disk file afterwards
	// and refuse to attest a snapshot that changed during the verification window.
	latestConfig, readErr := os.ReadFile(configPath)
	if readErr != nil {
		status["last_error"] = "规则回读后重新读取配置失败: " + readErr.Error()
		return status
	}
	if string(latestConfig) != string(data) {
		status["last_error"] = "规则回读期间 Mihomo 配置文件发生变化，拒绝确认运行规则"
		return status
	}
	status["runtime_config_sha256"] = controllerConfigHash(latestConfig)
	status["mihomo_runtime_rules_verified"] = true
	// The dedicated telemetry poller is the sole owner of /connections;
	// the heartbeat reuses its cached sample instead of issuing a duplicate request.
	return status
}


var mihomoSpeedMu sync.Mutex
var mihomoSpeedLastTime time.Time
var mihomoSpeedLastUpload uint64
var mihomoSpeedLastDownload uint64
