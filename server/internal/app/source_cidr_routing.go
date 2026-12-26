package app

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

type AgentSourceRoutingPlanView struct {
	Revision    int64                   `json:"revision"`
	Allocations []SourceCIDRAllocation  `json:"allocations"`
	Added       []int64                 `json:"added_proxy_ids"`
	Removed     []int64                 `json:"removed_proxy_ids"`
	Changed     []int64                 `json:"changed_proxy_ids"`
}

func sourceRoutingPlanChanges(current, desired []SourceCIDRAllocation) (added, removed, changed []int64) {
	oldByProxy := make(map[int64]SourceCIDRAllocation, len(current))
	newByProxy := make(map[int64]SourceCIDRAllocation, len(desired))
	for _, item := range current {
		oldByProxy[item.ProxyID] = item
	}
	for _, item := range desired {
		newByProxy[item.ProxyID] = item
	}
	for id, next := range newByProxy {
		old, exists := oldByProxy[id]
		if !exists {
			added = append(added, id)
		} else if old.PoolID != next.PoolID || old.CIDR != next.CIDR || old.Mode != next.Mode {
			changed = append(changed, id)
		}
	}
	for id := range oldByProxy {
		if _, exists := newByProxy[id]; !exists {
			removed = append(removed, id)
		}
	}
	sort.Slice(added, func(i, j int) bool { return added[i] < added[j] })
	sort.Slice(removed, func(i, j int) bool { return removed[i] < removed[j] })
	sort.Slice(changed, func(i, j int) bool { return changed[i] < changed[j] })
	return
}

func (s *Store) PreviewAgentSourceRoutingContext(ctx context.Context, machineCode string, requests []SourceCIDRAssignmentRequest) (*AgentSourceRoutingPlanView, error) {
	view, err := s.GetAgentSourceRoutingContext(ctx, machineCode)
	if err != nil {
		return nil, err
	}
	existing := make([]SourceCIDRAllocation, 0)
	enabled := make(map[int64]bool)
	for _, proxy := range view.Proxies {
		enabled[proxy.ProxyID] = proxy.Enabled && proxy.Mode != "direct" && proxy.Mode != "reject"
		if proxy.Selected && proxy.SourceCIDR != "" {
			existing = append(existing, SourceCIDRAllocation{
				ProxyID: proxy.ProxyID, PoolID: proxy.PoolID,
				CIDR: proxy.SourceCIDR, Mode: proxy.AllocationMode,
			})
		}
	}
	desired, err := planSourceCIDRAllocations(view.Pools, requests, existing, enabled)
	if err != nil {
		return nil, err
	}
	added, removed, changed := sourceRoutingPlanChanges(existing, desired)
	addedSet := make(map[int64]bool, len(added))
	removedSet := make(map[int64]bool, len(removed))
	for _, id := range added { addedSet[id] = true }
	for _, id := range removed { removedSet[id] = true }
	desiredSet := make(map[int64]bool, len(requests))
	for _, request := range requests { desiredSet[request.ProxyID] = true }
	for _, proxy := range view.Proxies {
		if proxy.Selected && !desiredSet[proxy.ProxyID] && !removedSet[proxy.ProxyID] {
			removed = append(removed, proxy.ProxyID)
			removedSet[proxy.ProxyID] = true
		}
		if desiredSet[proxy.ProxyID] && !proxy.Selected && !addedSet[proxy.ProxyID] {
			added = append(added, proxy.ProxyID)
			addedSet[proxy.ProxyID] = true
		}
	}
	sort.Slice(added, func(i, j int) bool { return added[i] < added[j] })
	sort.Slice(removed, func(i, j int) bool { return removed[i] < removed[j] })
	return &AgentSourceRoutingPlanView{
		Revision: view.Revision, Allocations: desired,
		Added: added, Removed: removed, Changed: changed,
	}, nil
}

func sortedUniqueProxyIDs(requests []SourceCIDRAssignmentRequest) ([]int64, error) {
	ids := make([]int64, 0, len(requests))
	seen := make(map[int64]bool, len(requests))
	for _, request := range requests {
		if request.ProxyID <= 0 || seen[request.ProxyID] {
			return nil, fmt.Errorf("代理 ID 无效或重复: %d", request.ProxyID)
		}
		seen[request.ProxyID] = true
		ids = append(ids, request.ProxyID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func queryCurrentAgentProxyIDsTx(ctx context.Context, tx *postgresTx, agentID string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT proxy_id FROM proxy_agent_bindings WHERE agent_id=?::uuid AND state='active' ORDER BY proxy_id", agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func mergeProxyIDs(a, b []int64) []int64 {
	set := make(map[int64]bool, len(a)+len(b))
	for _, id := range a { set[id] = true }
	for _, id := range b { set[id] = true }
	out := make([]int64, 0, len(set))
	for id := range set { out = append(out, id) }
	sort.Slice(out, func(i,j int) bool { return out[i] < out[j] })
	return out
}

func sameProxyIDs(a, b []int64) bool {
	if len(a) != len(b) { return false }
	for i := range a { if a[i] != b[i] { return false } }
	return true
}

func (s *Store) ReplaceAgentSourceRoutingContext(ctx context.Context, machineCode string, expectedRevision int64, requests []SourceCIDRAssignmentRequest) (int64, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" || expectedRevision <= 0 {
		return 0, fmt.Errorf("设备机器码或来源路由版本无效")
	}
	desiredProxyIDs, err := sortedUniqueProxyIDs(requests)
	if err != nil { return 0, err }

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return 0, fmt.Errorf("开始设备来源路由事务失败: %w", err) }
	defer tx.Rollback()

	var agentID string
	if err := tx.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=?", machineCode).Scan(&agentID); err != nil {
		if err == sql.ErrNoRows { return 0, fmt.Errorf("Agent 设备不存在") }
		return 0, fmt.Errorf("读取 Agent 稳定身份失败: %w", err)
	}
	currentBeforeLock, err := queryCurrentAgentProxyIDsTx(ctx, tx, agentID)
	if err != nil { return 0, fmt.Errorf("读取设备当前代理授权失败: %w", err) }
	lockProxyIDs := mergeProxyIDs(currentBeforeLock, desiredProxyIDs)
	for _, proxyID := range lockProxyIDs {
		var found int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM proxies WHERE id=? FOR UPDATE", proxyID).Scan(&found); err != nil {
			if err == sql.ErrNoRows { return 0, fmt.Errorf("代理 %d 不存在", proxyID) }
			return 0, fmt.Errorf("锁定代理 %d 失败: %w", proxyID, err)
		}
	}

	var lockedAgentID string
	var registered bool
	if err := tx.QueryRowContext(ctx, "SELECT agent_id::text,registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE", machineCode).Scan(&lockedAgentID, &registered); err != nil {
		return 0, fmt.Errorf("锁定 Agent 稳定身份失败: %w", err)
	}
	if lockedAgentID != agentID || !registered {
		return 0, fmt.Errorf("Agent 身份已变化或尚未完成注册，请刷新后重试")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO agent_source_cidr_state(agent_id) VALUES(?::uuid) ON CONFLICT(agent_id) DO NOTHING", agentID); err != nil {
		return 0, fmt.Errorf("初始化设备来源路由版本失败: %w", err)
	}
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM agent_source_cidr_state WHERE agent_id=?::uuid FOR UPDATE", agentID).Scan(&currentRevision); err != nil {
		return 0, fmt.Errorf("锁定设备来源路由版本失败: %w", err)
	}
	if currentRevision != expectedRevision {
		return 0, fmt.Errorf("设备来源路由版本已变化，请刷新并重新预览")
	}
	currentAfterLock, err := queryCurrentAgentProxyIDsTx(ctx, tx, agentID)
	if err != nil { return 0, fmt.Errorf("重新读取设备代理授权失败: %w", err) }
	if !sameProxyIDs(currentBeforeLock, currentAfterLock) {
		return 0, fmt.Errorf("设备代理授权关系刚刚发生变化，请刷新后重新预览")
	}

	pools, err := loadAgentSourcePoolsTx(ctx, tx, agentID)
	if err != nil { return 0, fmt.Errorf("读取设备地址池失败: %w", err) }
	existing := make([]SourceCIDRAllocation, 0)
	allocationRows, err := tx.QueryContext(ctx, "SELECT proxy_id,pool_id,source_cidr::text,allocation_mode FROM agent_proxy_source_allocations WHERE agent_id=?::uuid AND state='active' ORDER BY proxy_id", agentID)
	if err != nil { return 0, fmt.Errorf("读取设备现有来源分配失败: %w", err) }
	for allocationRows.Next() {
		var item SourceCIDRAllocation
		if err := allocationRows.Scan(&item.ProxyID,&item.PoolID,&item.CIDR,&item.Mode); err != nil { _ = allocationRows.Close(); return 0, err }
		existing = append(existing,item)
	}
	if err := allocationRows.Err(); err != nil { _ = allocationRows.Close(); return 0, err }
	if err := allocationRows.Close(); err != nil { return 0, err }

	enabled := make(map[int64]bool, len(desiredProxyIDs))
	for _, proxyID := range desiredProxyIDs {
		var proxyEnabled bool
		var mode string
		if err := tx.QueryRowContext(ctx, "SELECT enabled,mode FROM proxies WHERE id=?", proxyID).Scan(&proxyEnabled,&mode); err != nil {
			return 0, fmt.Errorf("读取代理 %d 状态失败: %w", proxyID, err)
		}
		enabled[proxyID] = proxyEnabled && mode != "direct" && mode != "reject"
	}
	desired, err := planSourceCIDRAllocations(pools, requests, existing, enabled)
	if err != nil { return 0, err }
	addedAlloc, removedAlloc, changedAlloc := sourceRoutingPlanChanges(existing, desired)
	desiredSet := make(map[int64]bool, len(desiredProxyIDs))
	for _, id := range desiredProxyIDs { desiredSet[id] = true }
	currentSet := make(map[int64]bool, len(currentAfterLock))
	for _, id := range currentAfterLock { currentSet[id] = true }
	bindingAdded := make([]int64,0)
	bindingRemoved := make([]int64,0)
	for _, id := range desiredProxyIDs { if !currentSet[id] { bindingAdded=append(bindingAdded,id) } }
	for _, id := range currentAfterLock { if !desiredSet[id] { bindingRemoved=append(bindingRemoved,id) } }

	if len(addedAlloc)+len(removedAlloc)+len(changedAlloc)+len(bindingAdded)+len(bindingRemoved) == 0 {
		if err := tx.Commit(); err != nil { return 0, fmt.Errorf("提交设备来源路由无变化事务失败: %w", err) }
		return currentRevision,nil
	}

	for _, proxyID := range bindingRemoved {
		if _, err := tx.ExecContext(ctx, "UPDATE proxy_agent_bindings SET state='revoked',revoked_at=CURRENT_TIMESTAMP WHERE proxy_id=? AND agent_id=?::uuid AND state='active'", proxyID, agentID); err != nil {
			return 0, fmt.Errorf("撤销设备代理 %d 授权失败: %w", proxyID, err)
		}
	}
	for _, proxyID := range bindingAdded {
		if _, err := tx.ExecContext(ctx, "INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,revoked_at) VALUES(?,?::uuid,'active',NULL) ON CONFLICT(proxy_id,agent_id) DO UPDATE SET state='active',revoked_at=NULL", proxyID, agentID); err != nil {
			return 0, fmt.Errorf("新增设备代理 %d 授权失败: %w", proxyID, err)
		}
	}

	desiredByProxy := make(map[int64]SourceCIDRAllocation,len(desired))
	for _, item := range desired { desiredByProxy[item.ProxyID]=item }
	for _, old := range existing {
		next, keep := desiredByProxy[old.ProxyID]
		if keep && next.PoolID==old.PoolID && next.CIDR==old.CIDR && next.Mode==old.Mode { continue }
		if _, err := tx.ExecContext(ctx, "UPDATE agent_proxy_source_allocations SET state='released',released_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND proxy_id=? AND state='active'", agentID, old.ProxyID); err != nil {
			return 0, fmt.Errorf("释放代理 %d 的旧来源地址分配失败: %w", old.ProxyID, err)
		}
	}
	for _, item := range desired {
		old, keep := false, false
		for _, existingItem := range existing {
			if existingItem.ProxyID == item.ProxyID {
				old = true
				keep = existingItem.PoolID==item.PoolID && existingItem.CIDR==item.CIDR && existingItem.Mode==item.Mode
				break
			}
		}
		if old && keep { continue }
		if _, err := tx.ExecContext(ctx, "INSERT INTO agent_proxy_source_allocations(agent_id,pool_id,proxy_id,source_cidr,allocation_mode,state) VALUES(?::uuid,?,?,?::cidr,?,'active')", agentID,item.PoolID,item.ProxyID,item.CIDR,item.Mode); err != nil {
			return 0, fmt.Errorf("保存代理 %d 的来源地址分配失败: %w", item.ProxyID, err)
		}
	}

	if len(bindingAdded)+len(bindingRemoved) > 0 {
		var authorizationRevision int64
		if err := tx.QueryRowContext(ctx, "UPDATE agent_identities SET authorization_revision=authorization_revision+1 WHERE agent_id=?::uuid RETURNING authorization_revision", agentID).Scan(&authorizationRevision); err != nil {
			return 0, fmt.Errorf("递增 Agent 授权版本失败: %w", err)
		}
		if len(bindingRemoved) > 0 {
			if err := enqueueProxyGrantRevocation(tx, agentID, authorizationRevision, append([]int64(nil), bindingRemoved...)); err != nil {
				return 0, fmt.Errorf("写入 Agent 代理撤权事件失败: %w", err)
			}
		} else if _, err := tx.ExecContext(ctx, "UPDATE agent_apply_transactions SET apply_state='failed',result_message='Agent proxy grant changed; pending Apply invalidated',rollback_state='authorization_changed',updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))", agentID); err != nil {
			return 0, fmt.Errorf("使授权变更后的 pending Apply 失效失败: %w", err)
		}
	} else if _, err := tx.ExecContext(ctx, "UPDATE agent_apply_transactions SET apply_state='failed',result_message='Agent source routing changed; pending Apply invalidated',rollback_state='policy_changed',updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))", agentID); err != nil {
		return 0, fmt.Errorf("使来源路由变更后的 pending Apply 失效失败: %w", err)
	}

	var nextRevision int64
	if err := tx.QueryRowContext(ctx, "UPDATE agent_source_cidr_state SET revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid RETURNING revision", agentID).Scan(&nextRevision); err != nil {
		return 0, fmt.Errorf("递增设备来源路由版本失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("提交设备来源路由变更失败: %w", err)
	}
	return nextRevision,nil
}
