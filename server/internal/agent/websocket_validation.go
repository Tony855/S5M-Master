package agent

import (
	"encoding/hex"
	"fmt"
	"math"
	"strings"
)

const (
	MaxVersionBytes = 128
	MaxErrorBytes = 2048
)

func ValidateHeartbeatStatus(status map[string]any) error {
	required := []string{
		"mihomo_version", "mihomo_healthy", "upload_total",
		"download_total", "upload_speed", "download_speed",
		"connections", "config_sha256", "last_error",
	}
	for _, key := range required {
		if _, ok := status[key]; !ok {
			return fmt.Errorf("心跳缺少必需字段: %s", key)
		}
	}

	version, ok := status["mihomo_version"].(string)
	if !ok || len(version) > MaxVersionBytes {
		return fmt.Errorf("mihomo_version 必须是长度不超过 %d 字节的字符串", MaxVersionBytes)
	}
	if healthy, ok := status["mihomo_healthy"].(bool); !ok {
		return fmt.Errorf("mihomo_healthy 必须是布尔值")
	} else if healthy && strings.TrimSpace(version) == "" {
		return fmt.Errorf("mihomo_healthy 为 true 时 mihomo_version 不能为空")
	}

	for _, key := range []string{"upload_total", "download_total", "upload_speed", "download_speed"} {
		value, ok := status[key].(float64)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 9.0e15 {
			return fmt.Errorf("%s 必须是有限的非负数且不超过 9e15", key)
		}
		if strings.HasSuffix(key, "_total") && math.Trunc(value) != value {
			return fmt.Errorf("%s 必须是整数", key)
		}
	}
	connections, ok := status["connections"].(float64)
	if !ok || math.IsNaN(connections) || math.IsInf(connections, 0) ||
		connections < 0 || connections > 9.0e15 || math.Trunc(connections) != connections {
		return fmt.Errorf("connections 必须是有限的非负整数且不超过 9e15")
	}

	configHash, ok := status["config_sha256"].(string)
	if !ok {
		return fmt.Errorf("config_sha256 必须是字符串")
	}
	if configHash != "" {
		decoded, err := hex.DecodeString(configHash)
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("config_sha256 必须为空或 64 位十六进制 SHA-256")
		}
	}
	lastError, ok := status["last_error"].(string)
	if !ok || len(lastError) > MaxErrorBytes {
		return fmt.Errorf("last_error 必须是长度不超过 %d 字节的字符串", MaxErrorBytes)
	}
	if value, exists := status["agent_lifecycle_state_known"]; exists {
		if _, ok := value.(bool); !ok { return fmt.Errorf("agent_lifecycle_state_known 必须是布尔值") }
	}
	if value, exists := status["agent_lifecycle_mode"]; exists {
		mode, ok := value.(string)
		switch mode {
		case "bootstrap_direct", "managed_pending", "managed", "managed_recovery", "locked", "unknown":
			if !ok { return fmt.Errorf("agent_lifecycle_mode 必须是字符串") }
		default:
			return fmt.Errorf("agent_lifecycle_mode 无效")
		}
	}
	for _, key := range []string{
		"agent_lifecycle_generation", "agent_lifecycle_applied_generation",
		"agent_lifecycle_acknowledged_generation", "agent_lifecycle_activated_generation",
		"agent_failed_apply_generation",
		"agent_revocation_active_epoch", "agent_revocation_clear_watermark_epoch",
	} {
		if value, exists := status[key]; exists {
			number, ok := value.(float64)
			if !ok || math.IsNaN(number) || math.IsInf(number, 0) ||
				number < 0 || number > 9.0e15 || math.Trunc(number) != number {
				return fmt.Errorf("%s 必须是有限的非负整数", key)
			}
		}
	}
	for _, key := range []string{
		"agent_failed_apply_receipt_pending", "agent_revocation_fence_known", "agent_revocation_fence_active",
	} {
		if value, exists := status[key]; exists {
			if _, ok := value.(bool); !ok { return fmt.Errorf("%s 必须是布尔值", key) }
		}
	}
	return nil
}


func ValidateTelemetry(status map[string]any) error {
	if status == nil { return fmt.Errorf("telemetry 缺少 status") }
	for _, key := range []string{"upload_speed", "download_speed", "upload_total", "download_total", "connections"} {
		value, ok := status[key].(float64)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 9.0e15 {
			return fmt.Errorf("telemetry %s 必须是有限的非负数", key)
		}
		if (key == "upload_total" || key == "download_total" || key == "connections") && math.Trunc(value) != value {
			return fmt.Errorf("telemetry %s 必须是整数", key)
		}
	}
	for _, key := range []string{"traffic_error", "connections_error"} {
		value, ok := status[key].(string)
		if !ok || len(value) > 512 {
			return fmt.Errorf("telemetry %s 必须是长度不超过 512 字节的字符串", key)
		}
	}
	if value, exists := status["telemetry_stale"]; exists {
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("telemetry telemetry_stale 必须是布尔值")
		}
	}
	if value, exists := status["telemetry_sampled_at_ms"]; exists {
		timestamp, ok := value.(float64)
		if !ok || math.IsNaN(timestamp) || math.IsInf(timestamp, 0) ||
			timestamp < 0 || timestamp > 9.0e15 || math.Trunc(timestamp) != timestamp {
			return fmt.Errorf("telemetry telemetry_sampled_at_ms 必须是有限的非负整数")
		}
	}
	return nil
}
