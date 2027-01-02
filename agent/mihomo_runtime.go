package main

import (
	"encoding/json"
	"io"
	"sync"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

)

// Mihomo process lifecycle, readiness and runtime version checks.
func runMihomoBinaryCommandWithTimeout(ctx context.Context, binary string, timeout time.Duration, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output, err := runMihomoBinaryCommandContext(commandCtx, binary, args...)
	if commandCtx.Err() != nil {
		return output, commandCtx.Err()
	}
	return output, err
}

func validateMihomoConfigWithContext(ctx context.Context, binary, configPath string) ([]byte, error) {
	return runMihomoBinaryCommandWithTimeout(ctx, binary, mihomoConfigValidationTimeout, "-t", "-d", mihomoHome(), "-f", configPath)
}

func safeMihomoValidationError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("Mihomo 配置校验超时: %w", context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("Mihomo 配置校验已取消: %w", context.Canceled)
	}
	return fmt.Errorf("Mihomo 配置校验失败")
}

func validateMihomoConfigOnDisk() error {
	output, err := validateMihomoConfigWithContext(context.Background(), mihomoBinaryPath(), mihomoConfigPath())
	if err != nil {
		return fmt.Errorf("Mihomo 离线校验失败: %s: %w", safeMihomoValidationDiagnostic(output), safeMihomoValidationError(err))
	}
	return nil
}

func stopMihomoDataPlane() error {
	mihomoServiceControlMu.Lock()
	defer mihomoServiceControlMu.Unlock()
	return stopMihomoDataPlaneLocked()
}

func stopMihomoDataPlaneLocked() error {
	output, err := exec.Command("s6-svc", "-d", "/run/service/mihomo").CombinedOutput()
	if err != nil { return fmt.Errorf("请求停止 Mihomo 服务失败: %v: %s", err, strings.TrimSpace(string(output))) }
	output, err = exec.Command("s6-svwait", "-D", "-t", "30000", "/run/service/mihomo").CombinedOutput()
	if err != nil { return fmt.Errorf("等待 Mihomo 服务完全停止失败: %v: %s", err, strings.TrimSpace(string(output))) }
	return nil
}

func startMihomoDataPlane(expectedDigest string) error {
	mihomoServiceControlMu.Lock()
	defer mihomoServiceControlMu.Unlock()
	controllerData, err := os.ReadFile(controllerConfigPath())
	if err != nil { return fmt.Errorf("读取已提交的主控配置摘要失败: %w", err) }
	if controllerConfigHash(controllerData) != expectedDigest { return fmt.Errorf("待激活主控配置摘要与 Master ACK 不一致，拒绝启动 Mihomo") }
	output, err := exec.Command("s6-svc", "-u", "/run/service/mihomo").CombinedOutput()
	if err != nil { return fmt.Errorf("请求启动 Mihomo 服务失败: %v: %s", err, strings.TrimSpace(string(output))) }
	output, err = exec.Command("s6-svwait", "-u", "-t", "30000", "/run/service/mihomo").CombinedOutput()
	if err != nil { return fmt.Errorf("等待 Mihomo 服务启动失败: %v: %s", err, strings.TrimSpace(string(output))) }
	return waitForMihomoRuntimeReady(45 * time.Second)
}

func routerOSTUNStartupGraceExpired(startedAt, now time.Time, tunWasReady bool) bool {
	if tunWasReady {
		return true
	}
	return !now.Before(startedAt.Add(45 * time.Second))
}

func monitorAgentDataPlaneLifecycle() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	lastFailure := ""
	var mihomoStartedAt time.Time
	tunWasReady := false
	const routerOSTUNStartupGrace = 45 * time.Second
	for range ticker.C {
		mihomoServiceControlMu.Lock()
		if err := exec.Command("s6-svok", "/run/service/mihomo").Run(); err != nil {
			mihomoServiceControlMu.Unlock()
			continue // s6 has not created this service's supervise endpoint yet.
		}
		// A stopped/restarting Mihomo process must receive a fresh startup
		// window. The TUN is created asynchronously by Mihomo, not by s6.
		if err := exec.Command("pidof", "mihomo").Run(); err != nil {
			mihomoStartedAt = time.Time{}
			tunWasReady = false
			mihomoServiceControlMu.Unlock()
			continue
		}
		if mihomoStartedAt.IsZero() {
			mihomoStartedAt = time.Now()
		}
		if isRouterOSRuntime() {
			if routerOSTUNCapabilityProbe() {
				tunWasReady = true
			} else if !routerOSTUNStartupGraceExpired(mihomoStartedAt, time.Now(), tunWasReady) {
				// Do not race Mihomo's own TUN creation during cold start.
				mihomoServiceControlMu.Unlock()
				continue
			}
		}
		if guardErr := validateAgentDataPlaneLive(); guardErr != nil {
			stopErr := stopMihomoDataPlaneLocked()
			message := guardErr.Error()
			if stopErr != nil {
				message += "; s6 stop failed: " + stopErr.Error()
			}
			if message != lastFailure {
				fmt.Printf("Agent lifecycle watchdog blocked Mihomo: %s\n", safeMihomoValidationDiagnostic([]byte(message)))
				lastFailure = message
			}
			mihomoStartedAt = time.Time{}
			tunWasReady = false
		} else {
			lastFailure = ""
		}
		mihomoServiceControlMu.Unlock()
	}
}

func waitForMihomoRuntimeReady(timeout time.Duration) error {
	configData, err := os.ReadFile(mihomoConfigPath())
	if err != nil { return fmt.Errorf("读取候选 Mihomo 配置进行激活检查失败: %w", err) }
	secrets, err := mihomoSecretCandidates(mihomoConfigPath())
	if err != nil { return err }
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		for _, secret := range secrets {
			if err := verifyMihomoRuntimeRules(client, "http://127.0.0.1:8088", secret, configData); err == nil {
				if isRouterOSRuntime() && !routerOSTUNCapabilityProbe() {
					lastErr = fmt.Errorf("RouterOS Mihomo API is ready but the managed gVisor TUN interface is not ready")
					continue
				}
				return nil
			} else {
				lastErr = err
			}
		}
		if !time.Now().Before(deadline) { break }
		time.Sleep(500 * time.Millisecond)
	}
	if lastErr == nil { lastErr = fmt.Errorf("Mihomo rules API did not become ready") }
	return fmt.Errorf("Mihomo activation readiness failed within %s: %w", timeout, lastErr)
}

func mihomoVersionMatches(actual, expected string) bool {
	actual = strings.TrimPrefix(strings.TrimSpace(actual), "v")
	expected = strings.TrimPrefix(strings.TrimSpace(expected), "v")
	return actual != "" && expected != "" && actual == expected
}

func waitForMihomoVersion(secret, expected string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 3 * time.Second}
	var lastErr error
	for {
		req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:8088/version", nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+secret)
			resp, requestErr := client.Do(req)
			if requestErr != nil {
				lastErr = requestErr
			} else {
				var payload map[string]any
				decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&payload)
				resp.Body.Close()
				version, _ := payload["version"].(string)
				if resp.StatusCode >= 200 && resp.StatusCode < 300 && decodeErr == nil && mihomoVersionMatches(version, expected) {
					return nil
				}
				if decodeErr != nil {
					lastErr = decodeErr
				} else {
					lastErr = fmt.Errorf("Mihomo API 返回 HTTP %d，版本为 %q，期望 %q", resp.StatusCode, version, expected)
				}
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	if lastErr == nil {
		return fmt.Errorf("Mihomo 在 %s 内未通过版本健康检查", timeout)
	}
	return fmt.Errorf("Mihomo 在 %s 内未通过版本健康检查: %w", timeout, lastErr)
}


var mihomoServiceControlMu sync.Mutex

var runMihomoBinaryCommandContext = func(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}
