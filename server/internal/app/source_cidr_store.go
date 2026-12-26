package app

import (
	"context"
	"fmt"
	"net"
	"strings"
)

func (s *Store) ListActiveSourceCIDRAllocationsForAgentContext(ctx context.Context, machineCode string) ([]SourceCIDRAllocation, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("Agent machine_code 无效")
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
		_, pool, err := net.ParseCIDR(poolCIDR)
		if err != nil || pool.IP.To4() == nil {
			return nil, fmt.Errorf("Agent 设备的地址池 %d CIDR 无效", item.PoolID)
		}
		pool.IP = pool.IP.To4()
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
			if bits != 32 || ones != 32 || sourceCIDRReservedHost(ip) {
				return nil, fmt.Errorf("Agent 设备代理 %d 的单 IP 分配不是有效且未保留的 IPv4 /32", item.ProxyID)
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
