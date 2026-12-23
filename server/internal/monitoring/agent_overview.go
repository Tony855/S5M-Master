package monitoring

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// agentHeartbeatIsOnline is the canonical liveness rule for authenticated
// Agent heartbeats. A 30-second future tolerance absorbs small clock skew;
// the 90-second freshness boundary is inclusive across API and UI views.
func agentHeartbeatIsOnline(lastSeen int64, now time.Time) bool {
	if lastSeen <= 0 {
		return false
	}
	seenAt := time.Unix(lastSeen, 0)
	return !seenAt.After(now.Add(30*time.Second)) && !seenAt.Before(now.Add(-90*time.Second))
}

func BuildRemoteNode(code, token, defaultToken string, settings map[string]string, now time.Time) (map[string]any, bool) {
	if code == "" || strings.TrimSpace(token) == "" || token == defaultToken {
		return nil, false
	}

	lastSeen, _ := strconv.ParseInt(settings["agent_lastseen_"+code], 10, 64)
	status := map[string]any{}
	if raw := settings["agent_status_"+code]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &status)
	}
	if lastSeen <= 0 {
		if receivedAt, ok := status["received_at"].(float64); ok && receivedAt > 0 && receivedAt <= 9.0e15 {
			lastSeen = int64(receivedAt)
		}
	}

	online := agentHeartbeatIsOnline(lastSeen, now)
	healthy, _ := status["mihomo_api_healthy"].(bool)
	if _, exists := status["mihomo_api_healthy"]; !exists {
		healthy, _ = status["mihomo_healthy"].(bool)
	}
	updatedAt := ""
	if lastSeen > 0 {
		updatedAt = time.Unix(lastSeen, 0).Format(time.RFC3339)
	}
	_, runtimeRulesKnown := status["mihomo_runtime_rules_verified"]

	return map[string]any{
		"machine_code":                         code,
		"hostname":                             status["hostname"],
		"online":                               online,
		"healthy":                              online && healthy,
		"mihomo_api_online":                    online && healthy,
		"mihomo_runtime_rules_verified":        status["mihomo_runtime_rules_verified"],
		"mihomo_runtime_rules_known":           runtimeRulesKnown,
		"agent_lifecycle_state_known":           status["agent_lifecycle_state_known"],
		"agent_lifecycle_mode":                 status["agent_lifecycle_mode"],
		"agent_lifecycle_generation":            status["agent_lifecycle_generation"],
		"agent_lifecycle_activated_generation": status["agent_lifecycle_activated_generation"],
		"agent_failed_apply_receipt_pending":    status["agent_failed_apply_receipt_pending"],
		"agent_revocation_fence_known":          status["agent_revocation_fence_known"],
		"agent_revocation_fence_active":         status["agent_revocation_fence_active"],
		"agent_revocation_active_epoch":         status["agent_revocation_active_epoch"],
		"agent_revocation_clear_watermark_epoch": status["agent_revocation_clear_watermark_epoch"],
		"mihomo_version":                        status["mihomo_version"],
		"connections":                           status["connections"],
		"downloadSpeed":                         status["download_speed"],
		"uploadSpeed":                           status["upload_speed"],
		"downloadTotal":                         status["download_total"],
		"uploadTotal":                           status["upload_total"],
		"telemetryStale":                        status["telemetry_stale"],
		"telemetrySampledAt":                    status["telemetry_sampled_at_ms"],
		"telemetryUpdatedAt":                    status["telemetry_received_at_ms"],
		"last_seen":                             lastSeen,
		"updated_at":                            updatedAt,
		"last_error":                            status["last_error"],
	}, true
}

func CountRemoteAgentOnline(nodes []map[string]any) int {
	count := 0
	for _, node := range nodes {
		if online, _ := node["online"].(bool); online {
			count++
		}
	}
	return count
}

func CountRemoteMihomoHealthy(nodes []map[string]any) int {
	count := 0
	for _, node := range nodes {
		if healthy, _ := node["healthy"].(bool); healthy {
			count++
		}
	}
	return count
}
