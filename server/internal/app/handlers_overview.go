package app

import (
	"net/http"
	"strings"
	"time"

	"s5m-server/internal/monitoring"
)

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	snapshot, err := a.store.GetDashboardOverviewSnapshotContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取仪表盘概览失败")
		return
	}

	// Dashboard telemetry comes exclusively from remote Agent nodes.
	remoteNodes := make([]map[string]any, 0, len(snapshot.RegisteredAgentCodes))
	registeredCodes := snapshot.RegisteredAgentCodes
	settings := snapshot.AgentSettings
	total, enabled := snapshot.ProxyTotal, snapshot.ProxyEnabled
	now := time.Now()
	for key := range settings {
		if !strings.HasPrefix(key, "agent_machine_") {
			continue
		}
		code := strings.TrimPrefix(key, "agent_machine_")
		if !registeredCodes[code] {
			continue
		}
		if node, ok := monitoring.BuildRemoteNode(code, settings[key], settings["agent_token"], settings, now); ok {
			remoteNodes = append(remoteNodes, node)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"server_time":    time.Now().Unix(),
		"total":          total,
		"enabled":        enabled,
		"proxy_total":    total,
		"proxy_enabled":  enabled,
		"remote_nodes":   remoteNodes,
		"agent_total":    len(remoteNodes),
		"agent_online":   countRemoteAgentOnline(remoteNodes),
		"mihomo_healthy": countRemoteMihomoHealthy(remoteNodes),
		// Keep dashboard counter names aligned with the frontend's overview contract.
		"remote_node_total":     len(remoteNodes),
		"remote_online":         countRemoteAgentOnline(remoteNodes),
		"remote_mihomo_healthy": countRemoteMihomoHealthy(remoteNodes),
	})
}

func countRemoteAgentOnline(nodes []map[string]any) int {
	return monitoring.CountRemoteAgentOnline(nodes)
}

func countRemoteMihomoHealthy(nodes []map[string]any) int {
	return monitoring.CountRemoteMihomoHealthy(nodes)
}
