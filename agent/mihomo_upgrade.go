package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Mihomo release validation, download, installation and runtime verification.
var mihomoVersionPattern = regexp.MustCompile("^v[0-9]+\\.[0-9]+\\.[0-9]+$")
var sha256Pattern = regexp.MustCompile("^[a-fA-F0-9]{64}$")
func validateKernelUpdateCommand(cmd agentCommand) error {
	if !mihomoVersionPattern.MatchString(strings.TrimSpace(cmd.Version)) {
		return fmt.Errorf("更新命令版本号无效")
	}
	if !sha256Pattern.MatchString(strings.TrimSpace(cmd.SHA256)) {
		return fmt.Errorf("更新命令 SHA-256 必须为 64 位十六进制")
	}
	return nil
}

func isRetryableMihomoDownloadError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) {
		return true
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) && (networkErr.Timeout() || networkErr.Temporary())
}

func retryableMihomoHTTPStatus(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests ||
		status >= 500 && status <= 599
}

func mihomoRetryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if seconds, err := strconv.Atoi(header); err == nil && seconds > 0 {
		if seconds > 10 {
			return 10 * time.Second
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(header); err == nil {
		delay := when.Sub(now)
		if delay > 10*time.Second {
			return 10 * time.Second
		}
		if delay > 0 {
			return delay
		}
	}
	return 0
}

func mihomoReleaseRedirectPolicy(request *http.Request, via []*http.Request) error {
	if request == nil || request.URL == nil || len(via) >= 5 {
		return fmt.Errorf("Mihomo 下载重定向无效或超过限制")
	}
	host := strings.ToLower(request.URL.Hostname())
	allowedHost := host == "github.com" ||
		host == "release-assets.githubusercontent.com" ||
		host == "objects.githubusercontent.com"
	if request.URL.Scheme != "https" || !allowedHost ||
		request.URL.User != nil || (request.URL.Port() != "" && request.URL.Port() != "443") ||
		request.URL.Fragment != "" {
		return fmt.Errorf("Mihomo 下载重定向超出 HTTPS GitHub 资产主机白名单")
	}
	return nil
}

func downloadMihomoAsset(client *http.Client, request *http.Request, attempts int, wait func(time.Duration)) ([]byte, error) {
	if client == nil || request == nil || attempts < 1 {
		return nil, fmt.Errorf("Mihomo 下载参数无效")
	}
	if wait == nil {
		wait = time.Sleep
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		req := request.Clone(request.Context())
		response, err := client.Do(req)
		retry := false
		retryAfter := time.Duration(0)
		if err != nil {
			lastErr = err
			retry = isRetryableMihomoDownloadError(err)
		} else {
			if response.StatusCode != http.StatusOK {
				lastErr = fmt.Errorf("官方 Mihomo 下载返回 HTTP %d", response.StatusCode)
				retry = retryableMihomoHTTPStatus(response.StatusCode)
				retryAfter = mihomoRetryAfter(response.Header.Get("Retry-After"), time.Now())
				_ = response.Body.Close()
			} else {
				data, readErr := io.ReadAll(io.LimitReader(response.Body, 200<<20))
				closeErr := response.Body.Close()
				if readErr == nil && closeErr == nil {
					if len(data) == 0 || len(data) >= 200<<20 {
						return nil, fmt.Errorf("下载文件为空或超过 200 MiB 限制")
					}
					return data, nil
				}
				lastErr = readErr
				if lastErr == nil {
					lastErr = closeErr
				}
				retry = isRetryableMihomoDownloadError(lastErr)
			}
		}
		if !retry || attempt == attempts {
			break
		}
		delay := 8 * time.Second
		if attempt <= 4 {
			delay = time.Duration(1<<(attempt-1)) * time.Second
		}
		if retryAfter > delay {
			delay = retryAfter
		}
		fmt.Printf("mihomo_update: download retry attempt=%d/%d delay=%s error=%q\n",
			attempt+1, attempts, delay, safeMihomoValidationDiagnostic([]byte(lastErr.Error())))
		wait(delay)
	}
	return nil, fmt.Errorf("下载官方 Mihomo 内核失败（已尝试 %d 次）: %w", attempts, lastErr)
}

func updateMihomoKernel(cmd agentCommand) (result string, retErr error) {
	started := time.Now()
	stage := "start"
	defer func() {
		if retErr != nil {
			fmt.Printf("mihomo_update: failed command_id=%q stage=%q duration_ms=%d error=%q\n", cmd.ID, stage, time.Since(started).Milliseconds(), safeMihomoValidationDiagnostic([]byte(retErr.Error())))
		}
	}()
	fmt.Printf("mihomo_update: started command_id=%q target_version=%q arch=%q\n", cmd.ID, cmd.Version, runtime.GOARCH)
	stage = "validate"
	if err := validateKernelUpdateCommand(cmd); err != nil {
		fmt.Printf("mihomo_update: rejected command_id=%q stage=validate error=%q\n", cmd.ID, safeMihomoValidationDiagnostic([]byte(err.Error())))
		return "", err
	}
	cmd.Version = strings.TrimSpace(cmd.Version)
	cmd.SHA256 = strings.TrimSpace(cmd.SHA256)

	binaryPath := mihomoBinaryPath()
	configPath := mihomoConfigPath()

	// A replaced binary does not prove the running Mihomo process has restarted.
	// After an Agent crash between rename and restart/health-check, reconcile the
	// runtime version before acknowledging the retried command.
	stage = "check-current-version"
	fmt.Printf("mihomo_update: checking current version command_id=%q\n", cmd.ID)
	if output, err := runMihomoBinaryCommandWithTimeout(context.Background(), binaryPath, 10*time.Second, "-v"); err == nil {
		versionPattern := regexp.MustCompile(`\bv` + regexp.QuoteMeta(strings.TrimPrefix(cmd.Version, "v")) + `\b`)
		if versionPattern.Match(output) {
			configData, readErr := os.ReadFile(configPath)
			if readErr != nil {
				return "", fmt.Errorf("读取 Mihomo 配置以恢复升级状态失败: %w", readErr)
			}
			var config map[string]any
			if parseErr := yaml.Unmarshal(configData, &config); parseErr != nil {
				return "", fmt.Errorf("解析 Mihomo 配置以恢复升级状态失败: %w", parseErr)
			}
			secret, _ := config["secret"].(string)
			if strings.TrimSpace(secret) == "" {
				return "", fmt.Errorf("当前配置没有 Mihomo API secret，拒绝确认升级成功")
			}
			stage = "recover-runtime-version"
			expectedVersion := strings.TrimPrefix(cmd.Version, "v")
			recoveryErr := ensureMihomoRuntimeVersion(
				func() error { return waitForMihomoVersion(secret, expectedVersion, 0) },
				func() error { return restartMihomo(secret) },
				func() error { return waitForMihomoVersion(secret, expectedVersion, 30*time.Second) },
			)
			if recoveryErr != nil {
				return "", fmt.Errorf("磁盘内核已是目标版本，但运行态恢复/验证失败: %w", recoveryErr)
			}
			fmt.Printf("mihomo_update: recovered command_id=%q reason=runtime-version-verified duration_ms=%d\n", cmd.ID, time.Since(started).Milliseconds())
			return "Mihomo 磁盘和运行态均已确认目标版本 " + cmd.Version + "，升级重试已恢复", nil
		}
	} else if errors.Is(err, context.DeadlineExceeded) {
		return "", fmt.Errorf("读取当前 Mihomo 版本超时，拒绝继续升级")
	}
	asset := ""
	switch runtime.GOARCH {
	case "amd64":
		asset = "mihomo-linux-amd64-compatible-" + cmd.Version + ".gz"
	case "arm64":
		asset = "mihomo-linux-arm64-" + cmd.Version + ".gz"
	default:
		return "", fmt.Errorf("当前架构 %s 暂不支持自动更新", runtime.GOARCH)
	}
	url := "https://github.com/MetaCubeX/mihomo/releases/download/" + cmd.Version + "/" + asset
	stage = "download"
	fmt.Printf("mihomo_update: downloading command_id=%q asset=%q\n", cmd.ID, asset)
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	client := newAgentHTTPClient(3 * time.Minute)
	client.CheckRedirect = mihomoReleaseRedirectPolicy
	stage = "download"
	compressed, err := downloadMihomoAsset(client, request, 4, time.Sleep)
	if err != nil {
		return "", err
	}
	fmt.Printf("mihomo_update: download complete command_id=%q bytes=%d\n", cmd.ID, len(compressed))
	stage = "verify-sha256"
	sum := sha256.Sum256(compressed)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), cmd.SHA256) {
		fmt.Printf("mihomo_update: failed command_id=%q stage=sha256 error=mismatch\n", cmd.ID)
		return "", fmt.Errorf("Mihomo 下载文件 SHA-256 不匹配，已拒绝安装")
	}
	fmt.Printf("mihomo_update: checksum verified command_id=%q bytes=%d\n", cmd.ID, len(compressed))
	stage = "decompress"
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", fmt.Errorf("Mihomo 压缩包损坏: %w", err)
	}
	defer gz.Close()
	newBinary, err := os.CreateTemp(filepath.Dir(mihomoBinaryPath()), ".mihomo-update-*")
	if err != nil {
		return "", fmt.Errorf("创建内核临时文件失败")
	}
	newPath := newBinary.Name()
	defer os.Remove(newPath)
	written, copyErr := io.Copy(newBinary, io.LimitReader(gz, 256<<20))
	if copyErr != nil {
		_ = newBinary.Close()
		return "", copyErr
	}
	if written == 0 || written >= 256<<20 {
		_ = newBinary.Close()
		return "", fmt.Errorf("解压后的内核为空或超过 256 MiB 限制")
	}
	if err := newBinary.Chmod(0755); err != nil {
		_ = newBinary.Close()
		return "", err
	}
	if err := newBinary.Sync(); err != nil {
		_ = newBinary.Close()
		return "", fmt.Errorf("同步新 Mihomo 内核失败: %w", err)
	}
	if err := newBinary.Close(); err != nil {
		return "", err
	}
	stage = "binary-self-test"
	if _, err := runMihomoBinaryCommandWithTimeout(context.Background(), newPath, 10*time.Second, "-v"); err != nil {
		return "", fmt.Errorf("新内核自检失败（已隐藏底层路径详情）")
	}
	stage = "config-validation"
	if output, err := validateMihomoConfigWithContext(context.Background(), newPath, configPath); err != nil {
		fmt.Printf("mihomo_update: failed command_id=%q stage=config-validation error=%q\n", cmd.ID, safeMihomoValidationDiagnostic(output))
		return "", fmt.Errorf("新内核未通过当前配置校验（已隐藏底层路径详情）")
	}
	fmt.Printf("mihomo_update: config validated command_id=%q\n", cmd.ID)
	configData, err := os.ReadFile(configPath)
	if err != nil {
		return "", err
	}
	var config map[string]any
	if err := yaml.Unmarshal(configData, &config); err != nil {
		return "", err
	}
	secret, _ := config["secret"].(string)
	if strings.TrimSpace(secret) == "" {
		return "", fmt.Errorf("当前配置没有 Mihomo API secret")
	}
	stage = "install-binary"
	if err := installMihomoKernelFiles(newPath, binaryPath); err != nil {
		return "", fmt.Errorf("安装新 Mihomo 内核失败: %w", err)
	}
	stage = "restart-health-check"
	fmt.Printf("mihomo_update: binary installed command_id=%q stage=restart-and-health-check target_version=%q\n", cmd.ID, cmd.Version)
	expectedVersion := strings.TrimPrefix(cmd.Version, "v")
	upgradeErr := verifyKernelUpgrade(
		func() error { return restartMihomo(secret) },
		func() error { return waitForMihomoVersion(secret, expectedVersion, 30*time.Second) },
	)
	if upgradeErr != nil {
		fmt.Printf("mihomo_update: failed command_id=%q stage=restart-health-check duration_ms=%d error=%q\n", cmd.ID, time.Since(started).Milliseconds(), safeMihomoValidationDiagnostic([]byte(upgradeErr.Error())))
		return "", upgradeErr
	}
	fmt.Printf("mihomo_update: health check passed command_id=%q version=%q\n", cmd.ID, cmd.Version)
	fmt.Printf("mihomo_update: completed command_id=%q version=%q duration_ms=%d\n", cmd.ID, cmd.Version, time.Since(started).Milliseconds())
	return "Mihomo 内核已更新到 " + cmd.Version, nil
}

func verifyKernelUpgrade(restart, healthCheck func() error) error {
	restartErr := restart()
	if healthErr := healthCheck(); healthErr != nil {
		if restartErr != nil {
			return fmt.Errorf("重启请求返回错误: %v；新内核健康检查失败，保留候选内核并停止更新: %w", restartErr, healthErr)
		}
		return fmt.Errorf("新内核健康检查失败，保留候选内核并停止更新: %w", healthErr)
	}
	return nil
}

func ensureMihomoRuntimeVersion(check, restart, healthCheck func() error) error {
	if check == nil || restart == nil || healthCheck == nil {
		return fmt.Errorf("Mihomo 运行态检查回调不完整")
	}
	if err := check(); err == nil {
		return nil
	}
	return verifyKernelUpgrade(restart, healthCheck)
}

func newMihomoRestartRequest(secret string) (*http.Request, error) {
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:8088/restart", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	return req, nil
}

func restartMihomo(secret string) error {
	mihomoServiceControlMu.Lock()
	defer mihomoServiceControlMu.Unlock()
	_ = secret // Retained in the signature for compatibility with update flow.
	output, err := exec.Command("s6-svc", "-r", "/run/service/mihomo").CombinedOutput()
	if err != nil {
		return fmt.Errorf("请求 s6 重启 Mihomo 服务失败: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func syncDirectoryForFile(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func installMihomoKernelFiles(newPath, binaryPath string) error {
	if err := os.Rename(newPath, binaryPath); err != nil {
		return fmt.Errorf("原子替换新内核失败: %w", err)
	}
	if err := syncDirectoryForFile(binaryPath); err != nil {
		return fmt.Errorf("新内核已替换但目录持久化确认失败，保留候选内核: %w", err)
	}
	return nil
}

