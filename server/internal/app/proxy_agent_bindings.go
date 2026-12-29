package app

import (
	"context"
	"database/sql"
	"fmt"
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

func (s *Store) ListProxiesWithAgentBindings() ([]Proxy, error) {
	return s.ListProxiesWithAgentBindingsContext(context.Background())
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
