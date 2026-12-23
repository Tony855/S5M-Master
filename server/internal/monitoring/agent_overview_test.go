package monitoring

import (
	"testing"
	"time"
)

func TestBuildRemoteNodeUsesLegacyHealthAlias(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	settings := map[string]string{
		"agent_machine_node1":  "private-token",
		"agent_lastseen_node1": "1800000000",
		"agent_status_node1":   `{"hostname":"edge-1","mihomo_healthy":true}`,
	}
	node, ok := BuildRemoteNode("node1", settings["agent_machine_node1"], "global-token", settings, now)
	if !ok {
		t.Fatal("expected node to be included")
	}
	if node["online"] != true || node["healthy"] != true || node["mihomo_api_online"] != true {
		t.Fatalf("legacy health alias was not preserved: %#v", node)
	}
}

func TestBuildRemoteNodeRejectsGlobalAndEmptyTokens(t *testing.T) {
	settings := map[string]string{"agent_machine_a": "global"}
	if _, ok := BuildRemoteNode("a", "global", "global", settings, time.Now()); ok {
		t.Fatal("global token should be excluded")
	}
	if _, ok := BuildRemoteNode("a", " ", "global", settings, time.Now()); ok {
		t.Fatal("empty token should be excluded")
	}
}

func TestBuildRemoteNodeUsesReceivedAtFallbackAndMarksStale(t *testing.T) {
	now := time.Unix(1_800_000_100, 0)
	settings := map[string]string{
		"agent_machine_a": "private",
		"agent_status_a":  `{"received_at":1800000000,"mihomo_api_healthy":true}`,
	}
	node, ok := BuildRemoteNode("a", "private", "global", settings, now)
	if !ok {
		t.Fatal("expected node")
	}
	if node["last_seen"] != int64(1_800_000_000) || node["online"] != false {
		t.Fatalf("unexpected stale node: %#v", node)
	}
}


func TestAgentHeartbeatIsOnlineBoundaries(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name     string
		lastSeen int64
		want     bool
	}{
		{name: "fresh heartbeat", lastSeen: now.Unix() - 30, want: true},
		{name: "at freshness limit", lastSeen: now.Unix() - 90, want: true},
		{name: "stale heartbeat", lastSeen: now.Unix() - 91, want: false},
		{name: "future timestamp within tolerance", lastSeen: now.Unix() + 30, want: true},
		{name: "future timestamp beyond tolerance", lastSeen: now.Unix() + 31, want: false},
		{name: "missing timestamp", lastSeen: 0, want: false},
		{name: "negative timestamp", lastSeen: -1, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := agentHeartbeatIsOnline(tt.lastSeen, now); got != tt.want {
				t.Fatalf("agentHeartbeatIsOnline(%d) = %v, want %v", tt.lastSeen, got, tt.want)
			}
		})
	}
}

func TestOverviewCounters(t *testing.T) {
	nodes := []map[string]any{
		{"online": true, "healthy": true},
		{"online": true, "healthy": false},
		{"online": false, "healthy": true},
	}
	if got := CountRemoteAgentOnline(nodes); got != 2 {
		t.Fatalf("online=%d", got)
	}
	if got := CountRemoteMihomoHealthy(nodes); got != 2 {
		t.Fatalf("healthy=%d", got)
	}
}
