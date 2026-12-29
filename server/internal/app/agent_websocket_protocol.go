package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"s5m-server/internal/agent"
)

type agentWSMessage = agent.WebSocketMessage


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

func shouldLogAgentTelemetry(now, last time.Time, interval time.Duration) bool {
	return interval > 0 && (last.IsZero() || now.Sub(last) >= interval)
}
