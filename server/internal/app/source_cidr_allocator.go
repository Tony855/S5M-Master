package app

import (
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strings"
)

type SourceCIDRPool struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CIDR      string `json:"cidr"`
	Enabled   bool   `json:"enabled"`
	Revision  int64  `json:"revision"`
}

type SourceCIDRAssignmentRequest struct {
	ProxyID int64  `json:"proxy_id"`
	PoolID  int64  `json:"pool_id"`
	Mode    string `json:"mode"`
}

type SourceCIDRAllocation struct {
	ProxyID int64  `json:"proxy_id"`
	PoolID  int64  `json:"pool_id"`
	CIDR    string `json:"cidr"`
	Mode    string `json:"mode"`
}

type parsedSourcePool struct {
	SourceCIDRPool
	canonical string
	network   *net.IPNet
}

func parseSourceCIDRPool(pool SourceCIDRPool) (parsedSourcePool, error) {
	pool.Name = strings.TrimSpace(pool.Name)
	if pool.ID <= 0 {
		return parsedSourcePool{}, fmt.Errorf("地址池 ID 无效")
	}
	if pool.Name == "" {
		return parsedSourcePool{}, fmt.Errorf("地址池名称不能为空")
	}
	ip, network, err := net.ParseCIDR(strings.TrimSpace(pool.CIDR))
	if err != nil || ip.To4() == nil || network.IP.To4() == nil {
		return parsedSourcePool{}, fmt.Errorf("地址池 %q 必须是合法 IPv4 CIDR", pool.Name)
	}
	ones, bits := network.Mask.Size()
	if bits != 32 || ones < 1 || ones > 30 {
		return parsedSourcePool{}, fmt.Errorf("地址池 %q 前缀必须在 /1 至 /30 之间", pool.Name)
	}
	network.IP = network.IP.To4()
	pool.CIDR = network.String()
	return parsedSourcePool{SourceCIDRPool: pool, canonical: network.String(), network: network}, nil
}

func sourceCIDRLastAddress(network *net.IPNet) net.IP {
	ip := network.IP.To4()
	last := make(net.IP, 4)
	for i := 0; i < 4; i++ {
		last[i] = ip[i] | ^network.Mask[i]
	}
	return last
}

func sourceCIDRNetworksOverlap(a, b *net.IPNet) bool {
	return a != nil && b != nil && (a.Contains(b.IP) || b.Contains(a.IP))
}

func sourceCIDRPoolContains(pool, allocation *net.IPNet) bool {
	return pool != nil && allocation != nil &&
		pool.Contains(allocation.IP) &&
		pool.Contains(sourceCIDRLastAddress(allocation))
}

// validateSourceCIDRPools rejects overlapping pools on one Agent. This keeps
// pool selection unambiguous and prevents the same host address being owned by
// two separate pool records. Different Agents are validated independently.
func validateSourceCIDRPools(pools []SourceCIDRPool) ([]parsedSourcePool, error) {
	parsed := make([]parsedSourcePool, 0, len(pools))
	ids := make(map[int64]bool, len(pools))
	names := make(map[string]bool, len(pools))
	for _, raw := range pools {
		pool, err := parseSourceCIDRPool(raw)
		if err != nil {
			return nil, err
		}
		if ids[pool.ID] {
			return nil, fmt.Errorf("地址池 ID %d 重复", pool.ID)
		}
		if names[strings.ToLower(pool.Name)] {
			return nil, fmt.Errorf("地址池名称 %q 重复", pool.Name)
		}
		ids[pool.ID] = true
		names[strings.ToLower(pool.Name)] = true
		for _, previous := range parsed {
			if sourceCIDRNetworksOverlap(previous.network, pool.network) {
				return nil, fmt.Errorf("设备地址池 %q (%s) 与 %q (%s) 重叠", previous.Name, previous.canonical, pool.Name, pool.canonical)
			}
		}
		parsed = append(parsed, pool)
	}
	sort.Slice(parsed, func(i, j int) bool { return parsed[i].ID < parsed[j].ID })
	return parsed, nil
}

func sourceCIDRReservedHost(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return true
	}
	// Explicit S5M reservation policy: never allocate host addresses ending
	// in .1 (conventional gateway) or .255 (broadcast/reserved convention),
	// even when those are technically usable inside a larger subnet.
	return v4[3] == 1 || v4[3] == 255
}

func allocateSourceCIDRHost(pool *net.IPNet, occupied []*net.IPNet) (string, error) {
	if pool == nil {
		return "", fmt.Errorf("未选择有效的 IPv4 地址池")
	}
	first := binary.BigEndian.Uint32(pool.IP.To4()) + 1
	last := binary.BigEndian.Uint32(sourceCIDRLastAddress(pool)) - 1
	for candidate := first; candidate <= last; candidate++ {
		raw := make(net.IP, 4)
		binary.BigEndian.PutUint32(raw, candidate)
		if sourceCIDRReservedHost(raw) {
			continue
		}
		used := false
		for _, allocation := range occupied {
			if allocation.Contains(raw) {
				used = true
				break
			}
		}
		if !used {
			return raw.String() + "/32", nil
		}
	}
	return "", fmt.Errorf("地址池 %s 已耗尽：可分配地址已用完或均属于保留地址（网络地址、广播地址、末段 .1、末段 .255）", pool.String())
}

// planSourceCIDRAllocations creates a deterministic, stable allocation plan.
// Existing /32 assignments are retained only for the same proxy and pool.
// A pool-mode allocation exclusively owns its selected pool; other disjoint
// pools belonging to the same Agent remain independently usable.
func planSourceCIDRAllocations(
	pools []SourceCIDRPool,
	requests []SourceCIDRAssignmentRequest,
	existing []SourceCIDRAllocation,
	enabledProxyIDs map[int64]bool,
) ([]SourceCIDRAllocation, error) {
	parsedPools, err := validateSourceCIDRPools(pools)
	if err != nil {
		return nil, err
	}
	poolByID := make(map[int64]parsedSourcePool, len(parsedPools))
	for _, pool := range parsedPools {
		if pool.Enabled {
			poolByID[pool.ID] = pool
		}
	}
	requested := append([]SourceCIDRAssignmentRequest(nil), requests...)
	sort.Slice(requested, func(i, j int) bool {
		if requested[i].PoolID == requested[j].PoolID {
			return requested[i].ProxyID < requested[j].ProxyID
		}
		return requested[i].PoolID < requested[j].PoolID
	})
	seenProxy := make(map[int64]bool, len(requested))
	poolModes := make(map[int64]int)
	for _, request := range requested {
		if request.ProxyID <= 0 || seenProxy[request.ProxyID] {
			return nil, fmt.Errorf("代理 ID 无效或重复: %d", request.ProxyID)
		}
		seenProxy[request.ProxyID] = true
		if !enabledProxyIDs[request.ProxyID] {
			return nil, fmt.Errorf("代理 %d 不存在或已禁用，不能分配来源地址", request.ProxyID)
		}
		if request.Mode != "single" && request.Mode != "pool" {
			return nil, fmt.Errorf("代理 %d 的地址分配模式无效", request.ProxyID)
		}
		if _, ok := poolByID[request.PoolID]; !ok {
			return nil, fmt.Errorf("代理 %d 选择的地址池不存在或已停用", request.ProxyID)
		}
		if request.Mode == "pool" {
			poolModes[request.PoolID]++
		}
	}
	for poolID, count := range poolModes {
		singleOrPoolCount := 0
		for _, request := range requested {
			if request.PoolID == poolID {
				singleOrPoolCount++
			}
		}
		if count > 0 && singleOrPoolCount != 1 {
			return nil, fmt.Errorf("地址池 %d 已选择整段地址池模式，不能再分配给其他代理", poolID)
		}
	}

	existingByProxy := make(map[int64]SourceCIDRAllocation, len(existing))
	for _, allocation := range existing {
		if _, ok := existingByProxy[allocation.ProxyID]; !ok {
			existingByProxy[allocation.ProxyID] = allocation
		}
	}
	occupied := make(map[int64][]*net.IPNet)
	planned := make(map[int64]SourceCIDRAllocation, len(requested))

	// Preserve valid allocations before allocating any new addresses.
	for _, request := range requested {
		if request.Mode != "single" {
			continue
		}
		old, ok := existingByProxy[request.ProxyID]
		pool := poolByID[request.PoolID]
		if !ok || old.Mode != "single" || old.PoolID != request.PoolID {
			continue
		}
		ip, network, parseErr := net.ParseCIDR(old.CIDR)
		if parseErr != nil || ip.To4() == nil {
			continue
		}
		ones, bits := network.Mask.Size()
		if bits != 32 || ones != 32 || !pool.network.Contains(ip.To4()) {
			continue
		}
		host := ip.To4()
		if host.Equal(pool.network.IP) || host.Equal(sourceCIDRLastAddress(pool.network)) || sourceCIDRReservedHost(host) {
			continue
		}
		network.IP = host
		conflict := false
		for _, previous := range occupied[request.PoolID] {
			if sourceCIDRNetworksOverlap(previous, network) {
				conflict = true
				break
			}
		}
		if conflict {
			continue
		}
		occupied[request.PoolID] = append(occupied[request.PoolID], network)
		planned[request.ProxyID] = SourceCIDRAllocation{ProxyID: request.ProxyID, PoolID: request.PoolID, CIDR: network.String(), Mode: "single"}
	}

	for _, request := range requested {
		if _, ok := planned[request.ProxyID]; ok {
			continue
		}
		pool := poolByID[request.PoolID]
		if request.Mode == "pool" {
			planned[request.ProxyID] = SourceCIDRAllocation{ProxyID: request.ProxyID, PoolID: request.PoolID, CIDR: pool.canonical, Mode: "pool"}
			continue
		}
		cidr, allocErr := allocateSourceCIDRHost(pool.network, occupied[request.PoolID])
		if allocErr != nil {
			return nil, fmt.Errorf("代理 %d：%w", request.ProxyID, allocErr)
		}
		_, network, _ := net.ParseCIDR(cidr)
		network.IP = network.IP.To4()
		occupied[request.PoolID] = append(occupied[request.PoolID], network)
		planned[request.ProxyID] = SourceCIDRAllocation{ProxyID: request.ProxyID, PoolID: request.PoolID, CIDR: cidr, Mode: "single"}
	}

	out := make([]SourceCIDRAllocation, 0, len(requested))
	for _, request := range requested {
		allocation := planned[request.ProxyID]
		_, current, parseErr := net.ParseCIDR(allocation.CIDR)
		if parseErr != nil {
			return nil, fmt.Errorf("代理 %d 的来源地址分配无效", request.ProxyID)
		}
		current.IP = current.IP.To4()
		pool := poolByID[allocation.PoolID]
		if !sourceCIDRPoolContains(pool.network, current) {
			return nil, fmt.Errorf("代理 %d 的分配 CIDR 超出所选地址池", request.ProxyID)
		}
		if allocation.Mode == "pool" && allocation.CIDR != pool.canonical {
			return nil, fmt.Errorf("代理 %d 的整段地址池分配与池 CIDR 不一致", request.ProxyID)
		}
		for _, previous := range out {
			_, previousNetwork, _ := net.ParseCIDR(previous.CIDR)
			previousNetwork.IP = previousNetwork.IP.To4()
			if sourceCIDRNetworksOverlap(current, previousNetwork) {
				return nil, fmt.Errorf("设备内代理 %d 与代理 %d 的来源 CIDR 重叠", allocation.ProxyID, previous.ProxyID)
			}
		}
		out = append(out, allocation)
	}
	return out, nil
}
