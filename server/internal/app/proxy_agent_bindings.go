package app

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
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
	if proxyID <= 0 {
		return fmt.Errorf("proxy ID 无效")
	}
	normalized := make([]string, 0, len(machineCodes))
	seen := make(map[string]struct{}, len(machineCodes))
	for _, raw := range machineCodes {
		code := strings.TrimSpace(raw)
		if code == "" || code == "__GLOBAL__" || len(code) > 128 {
			return fmt.Errorf("Agent machine_code 无效")
		}
		if _, ok := seen[code]; ok {
			return fmt.Errorf("Agent machine_code 重复: %s", code)
		}
		seen[code] = struct{}{}
		normalized = append(normalized, code)
	}
	sort.Strings(normalized)

	tx, err := s.db.BeginTxx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("开始代理授权事务失败: %w", err)
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT id FROM proxies WHERE id = ? FOR UPDATE`, proxyID).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return sql.ErrNoRows
		}
		return err
	}
	agentIDs := make([]string, 0, len(normalized))
	for _, code := range normalized {
		var id string
		if err := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code = ? FOR SHARE`, code).Scan(&id); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("Agent 未注册，拒绝授权: %s", code)
			}
			return err
		}
		agentIDs = append(agentIDs, id)
	}
	if _, err := tx.Exec(`
		UPDATE proxy_agent_bindings
		   SET state = 'revoked', revoked_at = CURRENT_TIMESTAMP
		 WHERE proxy_id = ? AND state = 'active'
	`, proxyID); err != nil {
		return fmt.Errorf("撤销旧代理授权失败: %w", err)
	}
	for _, id := range agentIDs {
		if _, err := tx.Exec(`
			INSERT INTO proxy_agent_bindings(proxy_id, agent_id, state, revoked_at)
			VALUES (?, ?::uuid, 'active', NULL)
			ON CONFLICT (proxy_id, agent_id)
			DO UPDATE SET state = 'active', revoked_at = NULL
		`, proxyID, id); err != nil {
			return fmt.Errorf("写入代理授权失败: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交代理授权事务失败: %w", err)
	}
	return nil
}

// ListActiveProxyIDsForAgent resolves authorization exclusively through the
// explicit binding table. A newly registered Agent receives no implicit GLOBAL
// grant; legacy GLOBAL rows are frozen by the migration snapshot.
func (s *Store) ListActiveProxyIDsForAgent(machineCode string) ([]int64, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("Agent machine_code 无效")
	}
	rows, err := s.db.Query(`
		SELECT b.proxy_id
		  FROM proxy_agent_bindings b
		  JOIN agent_identities a ON a.agent_id = b.agent_id
		 WHERE a.machine_code = ? AND b.state = 'active'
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
	allowed := make(map[int64]struct{}, len(proxyIDs))
	for _, id := range proxyIDs {
		allowed[id] = struct{}{}
	}
	filtered := make([]Proxy, 0, len(allowed))
	for _, proxy := range proxies {
		if _, ok := allowed[proxy.ID]; !ok {
			continue
		}
		proxy.MachineCode = machineCode
		filtered = append(filtered, proxy)
	}
	return filtered
}
