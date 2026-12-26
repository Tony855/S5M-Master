package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type AgentSourceRoutingView struct {
	MachineCode string                   `json:"machine_code"`
	Revision    int64                    `json:"revision"`
	Pools       []SourceCIDRPool          `json:"pools"`
	Proxies     []AgentSourceRoutingProxy `json:"proxies"`
}

type AgentSourceRoutingProxy struct {
	ProxyID              int64  `json:"proxy_id"`
	Name                 string `json:"name"`
	Mode                 string `json:"mode"`
	Enabled              bool   `json:"enabled"`
	Selected             bool   `json:"selected"`
	PoolID               int64  `json:"pool_id,omitempty"`
	AllocationMode       string `json:"allocation_mode,omitempty"`
	SourceCIDR           string `json:"source_cidr,omitempty"`
	LegacySourceCIDR     string `json:"legacy_source_cidr,omitempty"`
	LegacyMigrationState string `json:"legacy_migration_state,omitempty"`
}

func (s *Store) GetAgentSourceRoutingContext(ctx context.Context, machineCode string) (*AgentSourceRoutingView, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("设备机器码无效")
	}
	var agentID string
	var registered bool
	if err := s.db.QueryRowContext(ctx,
		"SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=?",
		machineCode,
	).Scan(&agentID, &registered); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("Agent 设备不存在")
		}
		return nil, fmt.Errorf("读取 Agent 稳定身份失败: %w", err)
	}
	if !registered {
		return nil, fmt.Errorf("Agent 设备尚未完成注册")
	}

	view := &AgentSourceRoutingView{
		MachineCode: machineCode,
		Pools:       make([]SourceCIDRPool, 0),
		Proxies:     make([]AgentSourceRoutingProxy, 0),
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO agent_source_cidr_state(agent_id) VALUES(?::uuid) ON CONFLICT(agent_id) DO NOTHING", agentID); err != nil {
		return nil, fmt.Errorf("初始化设备来源路由版本失败: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT revision FROM agent_source_cidr_state WHERE agent_id=?::uuid", agentID).Scan(&view.Revision); err != nil {
		return nil, fmt.Errorf("读取设备来源路由版本失败: %w", err)
	}
	poolRows, err := s.db.QueryContext(ctx, `
		SELECT id, name, source_cidr::text, enabled, revision
		  FROM agent_source_cidr_pools
		 WHERE agent_id=?::uuid
		 ORDER BY id
	`, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取设备来源地址池失败: %w", err)
	}
	for poolRows.Next() {
		var pool SourceCIDRPool
		if err := poolRows.Scan(&pool.ID, &pool.Name, &pool.CIDR, &pool.Enabled, &pool.Revision); err != nil {
			_ = poolRows.Close()
			return nil, fmt.Errorf("读取设备来源地址池记录失败: %w", err)
		}
		view.Pools = append(view.Pools, pool)
	}
	if err := poolRows.Err(); err != nil {
		_ = poolRows.Close()
		return nil, fmt.Errorf("遍历设备来源地址池失败: %w", err)
	}
	if err := poolRows.Close(); err != nil {
		return nil, fmt.Errorf("关闭设备来源地址池结果失败: %w", err)
	}

	proxyRows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.name, p.mode, p.enabled,
		       (b.proxy_id IS NOT NULL),
		       COALESCE(a.pool_id, 0),
		       COALESCE(a.allocation_mode, ''),
		       COALESCE(a.source_cidr::text, ''),
		       COALESCE(l.source_cidr, ''),
		       COALESCE(l.migration_state, '')
		  FROM proxies p
		  LEFT JOIN proxy_agent_bindings b
		    ON b.proxy_id=p.id AND b.agent_id=?::uuid AND b.state='active'
		  LEFT JOIN agent_proxy_source_allocations a
		    ON a.proxy_id=p.id AND a.agent_id=?::uuid AND a.state='active'
		  LEFT JOIN legacy_proxy_source_cidr_archive l
		    ON l.proxy_id=p.id AND b.proxy_id IS NOT NULL
		 ORDER BY p.id
	`, agentID, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取设备代理关联和来源地址分配失败: %w", err)
	}
	for proxyRows.Next() {
		var item AgentSourceRoutingProxy
		if err := proxyRows.Scan(
			&item.ProxyID, &item.Name, &item.Mode, &item.Enabled, &item.Selected,
			&item.PoolID, &item.AllocationMode, &item.SourceCIDR,
			&item.LegacySourceCIDR, &item.LegacyMigrationState,
		); err != nil {
			_ = proxyRows.Close()
			return nil, fmt.Errorf("读取设备代理关联记录失败: %w", err)
		}
		view.Proxies = append(view.Proxies, item)
	}
	if err := proxyRows.Err(); err != nil {
		_ = proxyRows.Close()
		return nil, fmt.Errorf("遍历设备代理关联记录失败: %w", err)
	}
	if err := proxyRows.Close(); err != nil {
		return nil, fmt.Errorf("关闭设备代理关联结果失败: %w", err)
	}
	return view, nil
}
