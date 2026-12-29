package app


import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type DashboardOverviewSnapshot struct {
	ProxyTotal          int
	ProxyEnabled        int
	AgentSettings       map[string]string
	RegisteredAgentCodes map[string]bool
}


func (s *Store) GetDashboardOverviewSnapshotContext(ctx context.Context) (*DashboardOverviewSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH proxy_counts AS (
			SELECT COUNT(*) AS total,
			       COALESCE(SUM(CASE WHEN enabled THEN 1 ELSE 0 END), 0) AS enabled
			FROM proxies
		)
		SELECT pc.total, pc.enabled, s.key, s.value,
		       (ai.registered_at IS NOT NULL) AS registered
		FROM proxy_counts pc
		LEFT JOIN settings s ON (
			s.key = 'agent_token'
			OR s.key LIKE 'agent!_machine!_%' ESCAPE '!'
			OR s.key LIKE 'agent!_lastseen!_%' ESCAPE '!'
			OR s.key LIKE 'agent!_status!_%' ESCAPE '!'
		)
		LEFT JOIN agent_identities ai ON
			ai.machine_code = SUBSTR(s.key, 15)
			AND s.key LIKE 'agent!_machine!_%' ESCAPE '!'
		ORDER BY s.key
	`)
	if err != nil {
		return nil, fmt.Errorf("读取仪表盘数据失败: %w", err)
	}
	defer rows.Close()

	snapshot := &DashboardOverviewSnapshot{
		AgentSettings: make(map[string]string),
		RegisteredAgentCodes: make(map[string]bool),
	}
	firstRow := true
	for rows.Next() {
		var total, enabled int
		var key, value sql.NullString
		var registered bool
		if err := rows.Scan(&total, &enabled, &key, &value, &registered); err != nil {
			return nil, fmt.Errorf("解析仪表盘数据失败: %w", err)
		}
		if firstRow {
			snapshot.ProxyTotal = total
			snapshot.ProxyEnabled = enabled
			firstRow = false
		}
		if !key.Valid {
			continue
		}
		snapshot.AgentSettings[key.String] = value.String
		if registered && strings.HasPrefix(key.String, "agent_machine_") {
			code := strings.TrimPrefix(key.String, "agent_machine_")
			snapshot.RegisteredAgentCodes[code] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历仪表盘数据失败: %w", err)
	}
	return snapshot, nil
}
