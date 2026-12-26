package app

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strings"
)

func (s *Store) ListActiveSourceCIDRAllocationsForAgentContext(ctx context.Context, machineCode string) ([]SourceCIDRAllocation, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("Agent machine_code 无效")
	}
	var agentID string
	if err := s.db.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=? AND registered_at IS NOT NULL", machineCode).Scan(&agentID); err != nil {
		if err == sql.ErrNoRows {
			// Config generation is also used for authorized-but-not-yet-registered
			// devices. They cannot own source pools yet, so produce no source
			// routing rules rather than failing the entire baseline candidate.
			return []SourceCIDRAllocation{}, nil
		}
		return nil, fmt.Errorf("读取 Agent 稳定身份失败: %w", err)
	}
	poolRows, err := s.db.QueryContext(ctx, "SELECT id,name,source_cidr::text,enabled,revision FROM agent_source_cidr_pools WHERE agent_id=?::uuid ORDER BY id", agentID)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 全部来源地址池失败: %w", err)
	}
	pools := make([]SourceCIDRPool, 0)
	for poolRows.Next() {
		var pool SourceCIDRPool
		if err := poolRows.Scan(&pool.ID, &pool.Name, &pool.CIDR, &pool.Enabled, &pool.Revision); err != nil {
			poolRows.Close()
			return nil, fmt.Errorf("读取 Agent 来源地址池记录失败: %w", err)
		}
		pools = append(pools, pool)
	}
	if err := poolRows.Err(); err != nil {
		poolRows.Close()
		return nil, fmt.Errorf("遍历 Agent 来源地址池失败: %w", err)
	}
	if err := poolRows.Close(); err != nil {
		return nil, fmt.Errorf("关闭 Agent 来源地址池查询失败: %w", err)
	}
	parsedPools, err := validateSourceCIDRPools(pools)
	if err != nil {
		return nil, fmt.Errorf("Agent 设备地址池存在 CIDR 冲突或无效配置: %w", err)
	}
	poolByID := make(map[int64]parsedSourcePool, len(parsedPools))
	for _, pool := range parsedPools {
		poolByID[pool.ID] = pool
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT a.proxy_id, a.pool_id, a.source_cidr::text, a.allocation_mode,
		       p.source_cidr::text, p.enabled, COALESCE(b.state, '')
		  FROM agent_proxy_source_allocations a
		  JOIN agent_identities i ON i.agent_id=a.agent_id
		  LEFT JOIN proxy_agent_bindings b
		    ON b.agent_id=a.agent_id AND b.proxy_id=a.proxy_id
		  JOIN agent_source_cidr_pools p
		    ON p.id=a.pool_id AND p.agent_id=a.agent_id
		 WHERE i.machine_code=? AND i.registered_at IS NOT NULL
		   AND a.state='active'
		 ORDER BY a.proxy_id
	`, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 来源地址分配失败: %w", err)
	}
	defer rows.Close()

	out := make([]SourceCIDRAllocation, 0)
	seenProxy := make(map[int64]bool)
	for rows.Next() {
		var item SourceCIDRAllocation
		var poolCIDR string
		var poolEnabled bool
		var bindingState string
		if err := rows.Scan(&item.ProxyID, &item.PoolID, &item.CIDR, &item.Mode, &poolCIDR, &poolEnabled, &bindingState); err != nil {
			return nil, fmt.Errorf("读取 Agent 来源地址分配记录失败: %w", err)
		}
		if seenProxy[item.ProxyID] {
			return nil, fmt.Errorf("Agent 设备的代理 %d 存在多条有效来源地址分配", item.ProxyID)
		}
		seenProxy[item.ProxyID] = true
		if bindingState != "active" {
			return nil, fmt.Errorf("Agent 设备代理 %d 存在有效分配，但当前授权关系不是 active", item.ProxyID)
		}
		if !poolEnabled {
			return nil, fmt.Errorf("Agent 设备的地址池 %d 已停用，但代理 %d 仍有有效分配", item.PoolID, item.ProxyID)
		}
		poolMeta, poolExists := poolByID[item.PoolID]
		if !poolExists || !poolMeta.Enabled {
			return nil, fmt.Errorf("Agent 设备的地址池 %d 不存在或已停用", item.PoolID)
		}
		_, pool, err := net.ParseCIDR(poolCIDR)
		if err != nil || pool.IP.To4() == nil {
			return nil, fmt.Errorf("Agent 设备的地址池 %d CIDR 无效", item.PoolID)
		}
		pool.IP = pool.IP.To4()
		if pool.String() != poolMeta.canonical {
			return nil, fmt.Errorf("Agent 设备的地址池 %d 读取结果不一致", item.PoolID)
		}
		ip, allocation, err := net.ParseCIDR(item.CIDR)
		if err != nil || ip.To4() == nil || allocation.IP.To4() == nil {
			return nil, fmt.Errorf("Agent 设备代理 %d 的来源 CIDR 无效", item.ProxyID)
		}
		allocation.IP = ip.To4()
		if !sourceCIDRPoolContains(pool, allocation) {
			return nil, fmt.Errorf("Agent 设备代理 %d 的来源 CIDR 超出地址池范围", item.ProxyID)
		}
		switch item.Mode {
		case "single":
			ones, bits := allocation.Mask.Size()
			host := ip.To4()
			if bits != 32 || ones != 32 || host.Equal(pool.IP) || host.Equal(sourceCIDRLastAddress(pool)) || sourceCIDRReservedHost(host) {
				return nil, fmt.Errorf("Agent 设备代理 %d 的单 IP 分配不是有效、非网络/广播且未保留的 IPv4 /32", item.ProxyID)
			}
		case "pool":
			if allocation.String() != pool.String() {
				return nil, fmt.Errorf("Agent 设备代理 %d 的整段分配与地址池 CIDR 不一致", item.ProxyID)
			}
		default:
			return nil, fmt.Errorf("Agent 设备代理 %d 的来源地址分配模式无效", item.ProxyID)
		}
		for _, previous := range out {
			_, previousNetwork, _ := net.ParseCIDR(previous.CIDR)
			previousNetwork.IP = previousNetwork.IP.To4()
			if sourceCIDRNetworksOverlap(allocation, previousNetwork) {
				return nil, fmt.Errorf("Agent 设备代理 %d 与代理 %d 的有效来源 CIDR 重叠", item.ProxyID, previous.ProxyID)
			}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历 Agent 来源地址分配失败: %w", err)
	}
	return out, nil
}
