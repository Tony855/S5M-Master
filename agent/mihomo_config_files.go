package main

import (
	"fmt"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Mihomo file paths, validation and crash-safe file persistence.
var mihomoBinaryPathOverrideForTest func() string
func mihomoHome() string {
	home := strings.TrimSpace(os.Getenv("MIHOMO_HOME"))
	if home == "" {
		return "/data"
	}
	return strings.TrimRight(home, "/")
}

func mihomoBinaryPath() string {
	if mihomoBinaryPathOverrideForTest != nil {
		return mihomoBinaryPathOverrideForTest()
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("S5M_ROUTEROS")), "1") {
		return filepath.Join(mihomoHome(), "bin", "mihomo")
	}
	return "/usr/local/bin/mihomo"
}

func mihomoConfigPath() string {
	return mihomoHome() + "/config.yaml"
}

func preserveMihomoSecret(current, incoming map[string]interface{}) error {
	secret, ok := current["secret"].(string)
	secret = strings.TrimSpace(secret)
	if !ok || secret == "" {
		return fmt.Errorf("本地 Mihomo 配置缺少有效 secret，拒绝热更新以避免 API 鉴权失联")
	}
	incoming["secret"] = secret
	return nil
}


func safeMihomoValidationDiagnostic(output []byte) string {
	message := strings.TrimSpace(string(output))
	if message == "" {
		return "Mihomo 未提供详细错误输出"
	}
	lines := strings.Split(message, "\n")
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	message = strings.Join(lines, " | ")
	message = regexp.MustCompile(`(?i)(["']?(?:secret|token|password|api[_-]?key)["']?\s*[:=]\s*)("[^"\\]*(?:\\.[^"\\]*)*"|'[^'\\]*(?:\\.[^'\\]*)*'|[^"'[:space:],;}{]+)`).ReplaceAllString(message, "$1\"[已隐藏]\"")
	message = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+)[A-Za-z0-9._~+/=-]+`).ReplaceAllString(message, "$1[已隐藏]")
	message = regexp.MustCompile(`([A-Za-z]:)?[/\\][^[:space:]\"']+`).ReplaceAllString(message, "[路径已隐藏]")
	message = strings.Join(strings.Fields(message), " ")
	if len(message) > 700 {
		message = message[:700] + "…"
	}
	return message
}

func validateMihomoConfigYAML(data []byte) (map[string]interface{}, error) {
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


func controllerConfigPath() string {
	return filepath.Join(mihomoHome(), "controller-config.yaml")
}

func configHashSource() ([]byte, error) {
	if data, err := os.ReadFile(controllerConfigPath()); err == nil && len(data) > 0 {
		return data, nil
	}
	return os.ReadFile(mihomoConfigPath())
}

func controllerConfigNeedsApply(config []byte) bool {
	current, err := os.ReadFile(controllerConfigPath())
	return err != nil || len(current) == 0 || string(current) != string(config)
}

func controllerConfigHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	return atomicWriteFileWithCrashHook(path, data, mode, nil)
}

func atomicWriteFileWithCrashHook(path string, data []byte, mode os.FileMode, afterStep func(string)) error {
	step := func(name string) {
		if afterStep != nil {
			afterStep(name)
		}
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".s5m-atomic-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	step("temp-write")
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	step("file-fsync")
	if err := tmp.Close(); err != nil {
		return err
	}
	step("file-close")
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	step("rename")
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil {
		return err
	}
	step("directory-fsync")
	return nil
}

func writeControllerConfig(data []byte) error {
	return atomicWriteFile(controllerConfigPath(), data, 0600)
}

