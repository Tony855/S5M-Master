package app

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"s5m-server/internal/proxy"
)

// ProxyAgentBinding is an explicit authorization edge between one proxy and
// one stable Agent identity. Revoked rows are retained for audit history.
type ProxyAgentBinding struct {
	ProxyID     int64     `json:"proxy_id"`
	AgentID     string    `json:"agent_id"`
	MachineCode string    `json:"machine_code"`
	State       string    `json:"state"`
	CreatedAt   time.Time `json:"created_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

// ListProxyAgentBindings returns active and revoked edges for an existing
// proxy. The caller must not infer authorization from legacy proxies.machine_code.
func (s *Store) ListProxyAgentBindings(proxyID int64) ([]ProxyAgentBinding, error) {
	if proxyID <= 0 {
		return nil, fmt.Errorf("proxy ID 无效")
	}
	rows, err := s.db.Query(`
		SELECT b.proxy_id, b.agent_id::text, a.machine_code, b.state, b.created_at, b.revoked_at
		  FROM proxy_agent_bindings b
		  JOIN agent_identities a ON a.agent_id = b.agent_id
		 WHERE b.proxy_id = ?
		 ORDER BY a.machine_code
	`, proxyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ProxyAgentBinding, 0)
	for rows.Next() {
		var item ProxyAgentBinding
		var revoked sql.NullTime
		if err := rows.Scan(&item.ProxyID, &item.AgentID, &item.MachineCode, &item.State, &item.CreatedAt, &revoked); err != nil {
			return nil, err
		}
		if revoked.Valid {
			t := revoked.Time
			item.RevokedAt = &t
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ReplaceProxyAgentBindings atomically replaces the active Agent set for a
// proxy. Existing edges are revoked (not deleted), and only identities that
// already exist in agent_identities can be granted. An empty list revokes all.
func (s *Store) ReplaceProxyAgentBindings(proxyID int64, machineCodes []string) error {
	return s.ReplaceProxyAgentBindingsBatch([]int64{proxyID}, machineCodes)
}

// ReplaceProxyAgentBindingsBatch atomically replaces the active Agent set for
// every selected proxy. Validation and identity resolution happen before any
// grant is revoked, so an invalid member cannot leave a partially updated batch.
func (s *Store) ReplaceProxyAgentBindingsBatch(proxyIDs []int64, machineCodes []string) error {
	return s.ReplaceProxyAgentBindingsBatchContext(context.Background(), proxyIDs, machineCodes)
}

// ReplaceProxyAgentBindingsBatchContext keeps the atomic grant replacement
// cancellable without changing its deterministic lock order or revocation outbox.
func (s *Store) ReplaceProxyAgentBindingsBatchContext(ctx context.Context, proxyIDs []int64, machineCodes []string) error {
	if len(proxyIDs) == 0 || len(proxyIDs) > 500 {
		return fmt.Errorf("请选择 1-500 个代理")
	}
	ids := append([]int64(nil), proxyIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i, id := range ids {
		if id <= 0 {
			return fmt.Errorf("代理 ID 无效")
		}
		if i > 0 && ids[i-1] == id {
			return fmt.Errorf("代理 ID %d 重复", id)
		}
	}
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil {
		return err
	}
	selectedCodes := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		selectedCodes[code] = struct{}{}
	}

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始批量代理授权事务失败: %w", err)
	}
	defer tx.Rollback()

	// Lock proxies first, in a stable order. All grant replacement paths use
	// this order before locking credentials and stable Agent identities.
	for _, id := range ids {
		var found int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM proxies WHERE id=? FOR UPDATE", id).Scan(&found); err != nil {
			if err == sql.ErrNoRows {
				return sql.ErrNoRows
			}
			return fmt.Errorf("锁定代理 %d 失败: %w", id, err)
		}
	}

	// Discover the old grant set while proxy rows are locked. Agent deletion
	// may still be in progress, so the set is re-read after identity locks.
	oldCodes := make(map[string]struct{})
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, "SELECT a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.proxy_id=? AND b.state='active' ORDER BY a.machine_code", proxyID)
		if err != nil {
			return fmt.Errorf("读取代理 %d 旧授权失败: %w", proxyID, err)
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 旧 Agent 身份失败: %w", proxyID, err)
			}
			oldCodes[code] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 旧授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 旧授权结果失败: %w", proxyID, err)
		}
	}

	allCodes := make(map[string]struct{}, len(oldCodes)+len(codes))
	for code := range oldCodes {
		allCodes[code] = struct{}{}
	}
	for _, code := range codes {
		allCodes[code] = struct{}{}
	}
	orderedCodes := make([]string, 0, len(allCodes))
	for code := range allCodes {
		orderedCodes = append(orderedCodes, code)
	}
	sort.Strings(orderedCodes)

	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		var credential string
		credentialErr := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=? FOR SHARE", "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, credentialErr)
		}
		if _, selected := selectedCodes[code]; selected {
			if credentialErr == sql.ErrNoRows || strings.TrimSpace(credential) == "" {
				return fmt.Errorf("Agent 未注册或专属凭据为空，拒绝授权: %s", code)
			}
		}

		var agentID string
		var registered bool
		if err := tx.QueryRowContext(ctx, "SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE", code).Scan(&agentID, &registered); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("Agent 稳定身份不存在，拒绝修改授权: %s", code)
			}
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, err)
		}
		if _, selected := selectedCodes[code]; selected && !registered {
			return fmt.Errorf("Agent 尚未完成注册，拒绝新增或保留授权: %s", code)
		}
		agentIDByCode[code] = agentID
	}

	type proxyGrantChange struct {
		proxyID int64
	}
	changes := make([]proxyGrantChange, 0, len(ids))
	changedAgents := make(map[string]struct{})
	removedByAgent := make(map[string][]int64)

	// Re-read and lock each active edge after all identity locks. A no-op
	// replacement must not advance authorization revisions or invalidate Apply.
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, "SELECT a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.proxy_id=? AND b.state='active' ORDER BY a.machine_code FOR UPDATE OF b", proxyID)
		if err != nil {
			return fmt.Errorf("锁定代理 %d 现有授权失败: %w", proxyID, err)
		}
		current := make([]string, 0)
		currentSet := make(map[string]struct{})
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 锁定授权失败: %w", proxyID, err)
			}
			current = append(current, code)
			currentSet[code] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 锁定授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 锁定授权结果失败: %w", proxyID, err)
		}

		equal := len(currentSet) == len(selectedCodes)
		if equal {
			for code := range selectedCodes {
				if _, exists := currentSet[code]; !exists {
					equal = false
					break
				}
			}
		}
		if equal {
			continue
		}
		changes = append(changes, proxyGrantChange{proxyID: proxyID})
		for _, code := range current {
			if _, retained := selectedCodes[code]; !retained {
				agentID := agentIDByCode[code]
				changedAgents[agentID] = struct{}{}
				removedByAgent[agentID] = append(removedByAgent[agentID], proxyID)
			}
		}
		for _, code := range codes {
			if _, existed := currentSet[code]; !existed {
				changedAgents[agentIDByCode[code]] = struct{}{}
			}
		}
	}

	if len(changes) == 0 {
		return tx.Commit()
	}

	for _, change := range changes {
		if _, err := tx.ExecContext(ctx, "UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE proxy_id=? AND state='active'", change.proxyID); err != nil {
			return fmt.Errorf("撤销代理 %d 旧授权失败: %w", change.proxyID, err)
		}
		for _, code := range codes {
			if _, err := tx.ExecContext(ctx, "INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,revoked_at) VALUES (?,?::uuid,'active',NULL) ON CONFLICT(proxy_id,agent_id) DO UPDATE SET state='active',revoked_at=NULL", change.proxyID, agentIDByCode[code]); err != nil {
				return fmt.Errorf("写入代理 %d 新授权失败: %w", change.proxyID, err)
			}
		}
	}

	changedIDs := make([]string, 0, len(changedAgents))
	for agentID := range changedAgents {
		changedIDs = append(changedIDs, agentID)
	}
	sort.Strings(changedIDs)
	revisions := make(map[string]int64, len(changedIDs))
	for _, agentID := range changedIDs {
		var revision int64
		if err := tx.QueryRowContext(ctx, "UPDATE agent_identities SET authorization_revision=authorization_revision+1 WHERE agent_id=?::uuid RETURNING authorization_revision", agentID).Scan(&revision); err != nil {
			return fmt.Errorf("递增 Agent 授权版本失败 (%s): %w", agentID, err)
		}
		revisions[agentID] = revision
	}
	for agentID, revokedProxyIDs := range removedByAgent {
		if err := enqueueProxyGrantRevocation(tx, agentID, revisions[agentID], revokedProxyIDs); err != nil {
			return fmt.Errorf("持久化 Agent 代理授权撤权事件失败 (%s): %w", agentID, err)
		}
	}
	for _, agentID := range changedIDs {
		if len(removedByAgent[agentID]) != 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE agent_apply_transactions SET apply_state='failed', result_message='Agent proxy grant changed; pending Apply invalidated', rollback_state='authorization_changed', updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))", agentID); err != nil {
			return fmt.Errorf("使授权变更 Agent 的 pending Apply 失效失败 (%s): %w", agentID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交批量代理授权事务失败: %w", err)
	}
	return nil
}

// enqueueProxyGrantRevocation writes a durable revoke event in the same
// transaction as the grant replacement. One event per Agent snapshots every
// removed proxy in deterministic order and fences pending Apply generations.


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

func (s *Store) ValidateProxyAgentCodes(machineCodes []string) error {
	return s.ValidateProxyAgentCodesContext(context.Background(), machineCodes)
}

// ValidateProxyAgentCodesContext binds credential and identity validation to
// the initiating request.
func (s *Store) ValidateProxyAgentCodesContext(ctx context.Context, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	for _, code := range codes {
		var credential string
		if err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", "agent_machine_"+code).Scan(&credential); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册或已删除，拒绝授权: %s", code) }
			return fmt.Errorf("读取 Agent 专属凭据失败: %w", err)
		}
		if strings.TrimSpace(credential) == "" { return fmt.Errorf("Agent 专属凭据为空，拒绝授权: %s", code) }
		var identity string
		if err := s.db.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code = ? AND registered_at IS NOT NULL", code).Scan(&identity); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册，拒绝授权: %s", code) }
			return fmt.Errorf("读取 Agent 身份失败: %w", err)
		}
	}
	return nil
}
func (s *Store) ListProxiesWithAgentBindings() ([]Proxy, error) {
	proxies, err := s.ListProxies()
	if err != nil { return nil, err }
	byID := make(map[int64]int, len(proxies))
	for i := range proxies { proxies[i].MachineCodes = make([]string, 0); byID[proxies[i].ID] = i }
	if len(proxies) == 0 { return proxies, nil }
	rows, err := s.db.Query("SELECT b.proxy_id, a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.state='active' AND a.registered_at IS NOT NULL ORDER BY b.proxy_id, a.machine_code")
	if err != nil { return nil, err }
	defer rows.Close()
	for rows.Next() {
		var proxyID int64; var machineCode string
		if err := rows.Scan(&proxyID, &machineCode); err != nil { return nil, err }
		if index, ok := byID[proxyID]; ok { proxies[index].MachineCodes = append(proxies[index].MachineCodes, machineCode) }
	}
	if err := rows.Err(); err != nil { return nil, err }
	return proxies, nil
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

// ListProxiesWithAgentBindingsContext propagates browser request cancellation
// through both the proxy scan and the authorization-binding scan.
func (s *Store) ListProxiesWithAgentBindingsContext(ctx context.Context) ([]Proxy, error) {
	proxies, err := s.ListProxiesContext(ctx)
	if err != nil { return nil, err }
	byID := make(map[int64]int, len(proxies))
	for i := range proxies {
		proxies[i].MachineCodes = make([]string, 0)
		byID[proxies[i].ID] = i
	}
	if len(proxies) == 0 { return proxies, nil }
	rows, err := s.db.QueryContext(ctx, `SELECT b.proxy_id, a.machine_code
		FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id
		WHERE b.state='active' AND a.registered_at IS NOT NULL
		ORDER BY b.proxy_id, a.machine_code`)
	if err != nil { return nil, err }
	defer rows.Close()
	for rows.Next() {
		var proxyID int64
		var machineCode string
		if err := rows.Scan(&proxyID, &machineCode); err != nil { return nil, err }
		if index, ok := byID[proxyID]; ok { proxies[index].MachineCodes = append(proxies[index].MachineCodes, machineCode) }
	}
	if err := rows.Err(); err != nil { return nil, err }
	return proxies, nil
}
