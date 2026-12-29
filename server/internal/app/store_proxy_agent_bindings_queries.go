package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"s5m-server/internal/proxy"
)

// ProxyAgentBindingsMatch reports whether every selected proxy already has
// exactly the requested active Agent set. It is a read-only preflight used to
// avoid invalidating policy review state for a no-op bulk authorization request.
func (s *Store) ProxyAgentBindingsMatch(proxyIDs []int64, machineCodes []string) (bool, error) {
	return s.ProxyAgentBindingsMatchContext(context.Background(), proxyIDs, machineCodes)
}

// ProxyAgentBindingsMatchContext makes the no-op preflight cancellable.
func (s *Store) ProxyAgentBindingsMatchContext(ctx context.Context, proxyIDs []int64, machineCodes []string) (bool, error) {
	if len(proxyIDs) == 0 || len(proxyIDs) > 500 {
		return false, fmt.Errorf("请选择 1-500 个代理")
	}
	ids := append([]int64(nil), proxyIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i, id := range ids {
		if id <= 0 { return false, fmt.Errorf("代理 ID 无效") }
		if i > 0 && ids[i-1] == id { return false, fmt.Errorf("代理 ID %d 重复", id) }
	}
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return false, err }
	expected := make(map[string]struct{}, len(codes))
	for _, code := range codes { expected[code] = struct{}{} }
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids { args[i] = id }
	rows, err := s.db.QueryContext(ctx,
		"SELECT b.proxy_id,a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.state='active' AND b.proxy_id IN ("+placeholders+") ORDER BY b.proxy_id,a.machine_code",
		args...,
	)
	if err != nil { return false, fmt.Errorf("读取代理现有授权关系失败: %w", err) }
	defer rows.Close()
	actual := make(map[int64]map[string]struct{}, len(ids))
	for rows.Next() {
		var proxyID int64
		var code string
		if err := rows.Scan(&proxyID, &code); err != nil { return false, err }
		if actual[proxyID] == nil { actual[proxyID] = make(map[string]struct{}) }
		actual[proxyID][code] = struct{}{}
	}
	if err := rows.Err(); err != nil { return false, err }
	for _, id := range ids {
		current := actual[id]
		if len(current) != len(expected) { return false, nil }
		for code := range expected {
			if _, ok := current[code]; !ok { return false, nil }
		}
	}
	return true, nil
}

func (s *Store) ListActiveProxyIDsForAgent(machineCode string) ([]int64, error) {
	return s.ListActiveProxyIDsForAgentContext(context.Background(), machineCode)
}

// ListActiveProxyIDsForAgentContext propagates cancellation through the
// explicit proxy authorization lookup used while building an Agent config.
func (s *Store) ListActiveProxyIDsForAgentContext(ctx context.Context, machineCode string) ([]int64, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("Agent machine_code 无效")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.proxy_id
		  FROM proxy_agent_bindings b
		  JOIN agent_identities a ON a.agent_id = b.agent_id
		 WHERE a.machine_code = ? AND b.state = 'active' AND a.registered_at IS NOT NULL
		 ORDER BY b.proxy_id
	`, machineCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// filterProxiesForAgent applies the explicit N:M authorization snapshot to a
// proxy list. It deliberately ignores legacy MachineCode values; the returned
// copies normalize that field only for the existing config renderer.
func filterProxiesForAgent(proxies []Proxy, proxyIDs []int64, machineCode string) []Proxy {
	return proxy.FilterProxiesForAgent(proxies, proxyIDs, machineCode)
}
