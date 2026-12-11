package app

import (
	"context"
	"database/sql"
	"encoding/json"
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
		// Lock the dedicated credential before the identity. Agent deletion removes
		// this same row first, so a concurrent grant either commits before deletion
		// (and is then revoked) or observes the missing credential and fails.
		var credential string
		if err := tx.QueryRow(`SELECT value FROM settings WHERE key = ? FOR SHARE`, "agent_machine_"+code).Scan(&credential); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册或已删除，拒绝授权: %s", code) }
			return fmt.Errorf("锁定 Agent 专属凭据失败: %w", err)
		}
		if strings.TrimSpace(credential) == "" { return fmt.Errorf("Agent 专属凭据为空，拒绝授权: %s", code) }
		var id string
		if err := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code = ? AND registered_at IS NOT NULL`, code).Scan(&id); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("Agent 未注册，拒绝授权: %s", code)
			}
			return err
		}
		agentIDs = append(agentIDs, id)
	}
	// Advance the stable Agent authorization revision for every identity whose
	// effective grant set is touched by this replacement. Lock identities in UUID
	// order so concurrent multi-proxy operations cannot deadlock on identity rows.
	affected := make(map[string]struct{}, len(agentIDs))
	selectedIDs := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs { selectedIDs[id] = struct{}{} }
	removedByAgent := make(map[string][]int64)
	oldRows, err := tx.Query(`SELECT agent_id::text FROM proxy_agent_bindings WHERE proxy_id = ? AND state = 'active' ORDER BY agent_id`, proxyID)
	if err != nil { return fmt.Errorf("读取旧代理授权身份失败: %w", err) }
	for oldRows.Next() {
		var oldID string
		if err := oldRows.Scan(&oldID); err != nil { _ = oldRows.Close(); return fmt.Errorf("读取旧代理授权身份失败: %w", err) }
		affected[oldID] = struct{}{}
		if _, retained := selectedIDs[oldID]; !retained { removedByAgent[oldID] = append(removedByAgent[oldID], proxyID) }
	}
	if err := oldRows.Err(); err != nil { _ = oldRows.Close(); return fmt.Errorf("遍历旧代理授权身份失败: %w", err) }
	if err := oldRows.Close(); err != nil { return fmt.Errorf("关闭旧代理授权结果失败: %w", err) }
	for _, id := range agentIDs { affected[id] = struct{}{} }
	affectedIDs := make([]string, 0, len(affected))
	for id := range affected { affectedIDs = append(affectedIDs, id) }
	sort.Strings(affectedIDs)
	revisions := make(map[string]int64, len(affectedIDs))
	for _, id := range affectedIDs {
		var revision int64
		if err := tx.QueryRow(`UPDATE agent_identities SET authorization_revision = authorization_revision + 1 WHERE agent_id = ?::uuid RETURNING authorization_revision`, id).Scan(&revision); err != nil {
			return fmt.Errorf("递增 Agent 授权版本失败 (%s): %w", id, err)
		}
		revisions[id] = revision
	}
	for agentID, revokedProxyIDs := range removedByAgent {
		if err := enqueueProxyGrantRevocation(tx, agentID, revisions[agentID], revokedProxyIDs); err != nil {
			return fmt.Errorf("持久化 Agent 代理授权撤权事件失败 (%s): %w", agentID, err)
		}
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


 // ReplaceProxyAgentBindingsBatch atomically replaces the active Agent set for
 // every selected proxy. Validation and identity resolution happen before any
 // grant is revoked, so an invalid member cannot leave a partially updated batch.
 func (s *Store) ReplaceProxyAgentBindingsBatch(proxyIDs []int64, machineCodes []string) error {
  if len(proxyIDs) == 0 || len(proxyIDs) > 500 { return fmt.Errorf("请选择 1-500 个代理") }
  ids := append([]int64(nil), proxyIDs...)
  sort.Slice(ids, func(i,j int) bool { return ids[i] < ids[j] })
  for i,id := range ids {
   if id <= 0 { return fmt.Errorf("代理 ID 无效") }
   if i > 0 && ids[i-1] == id { return fmt.Errorf("代理 ID %d 重复", id) }
  }
  codes := make([]string, 0, len(machineCodes))
  seen := make(map[string]struct{}, len(machineCodes))
  for _, raw := range machineCodes {
   code := strings.TrimSpace(raw)
   if code == "" || code == "__GLOBAL__" || len(code) > 128 { return fmt.Errorf("Agent machine_code 无效") }
   for _, ch := range code { if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') { return fmt.Errorf("Agent machine_code 无效: %s", code) } }
   if _,ok := seen[code]; ok { return fmt.Errorf("Agent machine_code 重复: %s", code) }
   seen[code]=struct{}{}
   codes=append(codes,code)
  }
  sort.Strings(codes)
  tx,err:=s.db.BeginTxx(context.Background(),nil)
  if err!=nil { return fmt.Errorf("开始批量代理授权事务失败: %w",err) }
  defer tx.Rollback()
  for _,id:=range ids {
   var found int64
   if err:=tx.QueryRow("SELECT id FROM proxies WHERE id=? FOR UPDATE",id).Scan(&found); err!=nil {
    if err==sql.ErrNoRows { return sql.ErrNoRows }
    return err
   }
  }
  agentIDs:=make([]string,0,len(codes))
  for _,code:=range codes {
   // Serialize grants with DeleteAgentBinding through the dedicated credential row.
   var credential string
   if err:=tx.QueryRow("SELECT value FROM settings WHERE key=? FOR SHARE","agent_machine_"+code).Scan(&credential); err!=nil {
    if err==sql.ErrNoRows { return fmt.Errorf("Agent 未注册或已删除，拒绝授权: %s",code) }
    return fmt.Errorf("锁定 Agent 专属凭据失败: %w",err)
   }
   if strings.TrimSpace(credential)=="" { return fmt.Errorf("Agent 专属凭据为空，拒绝授权: %s",code) }
   var agentID string
   if err:=tx.QueryRow("SELECT agent_id::text FROM agent_identities WHERE machine_code=? AND registered_at IS NOT NULL",code).Scan(&agentID); err!=nil {
    if err==sql.ErrNoRows { return fmt.Errorf("Agent 未注册，拒绝授权: %s",code) }
    return err
   }
   agentIDs=append(agentIDs,agentID)
  }
  // Include both the old and new members in the revision bump. Stable identity
  // rows are updated in deterministic order and in the same transaction as edges.
  affected:=make(map[string]struct{},len(agentIDs))
  selectedIDs:=make(map[string]struct{},len(agentIDs))
  for _,agentID:=range agentIDs { selectedIDs[agentID]=struct{}{} }
  removedByAgent:=make(map[string][]int64)
  for _,proxyID:=range ids {
   oldRows,queryErr:=tx.Query("SELECT agent_id::text FROM proxy_agent_bindings WHERE proxy_id=? AND state='active' ORDER BY agent_id",proxyID)
   if queryErr!=nil { return fmt.Errorf("读取代理 %d 旧授权身份失败: %w",proxyID,queryErr) }
   for oldRows.Next() {
    var oldID string
    if scanErr:=oldRows.Scan(&oldID); scanErr!=nil { _=oldRows.Close(); return fmt.Errorf("读取代理 %d 旧授权身份失败: %w",proxyID,scanErr) }
    affected[oldID]=struct{}{}
    if _,retained:=selectedIDs[oldID]; !retained { removedByAgent[oldID]=append(removedByAgent[oldID],proxyID) }
   }
   if rowsErr:=oldRows.Err(); rowsErr!=nil { _=oldRows.Close(); return fmt.Errorf("遍历代理 %d 旧授权身份失败: %w",proxyID,rowsErr) }
   if closeErr:=oldRows.Close(); closeErr!=nil { return fmt.Errorf("关闭代理 %d 旧授权结果失败: %w",proxyID,closeErr) }
  }
  for _,agentID:=range agentIDs { affected[agentID]=struct{}{} }
  affectedIDs:=make([]string,0,len(affected))
  for agentID:=range affected { affectedIDs=append(affectedIDs,agentID) }
  sort.Strings(affectedIDs)
  revisions:=make(map[string]int64,len(affectedIDs))
  for _,agentID:=range affectedIDs {
   var revision int64
   if err:=tx.QueryRow("UPDATE agent_identities SET authorization_revision=authorization_revision+1 WHERE agent_id=?::uuid RETURNING authorization_revision",agentID).Scan(&revision); err!=nil {
    return fmt.Errorf("递增 Agent 授权版本失败 (%s): %w",agentID,err)
   }
   revisions[agentID]=revision
  }
  for agentID,revokedProxyIDs:=range removedByAgent {
   if err:=enqueueProxyGrantRevocation(tx,agentID,revisions[agentID],revokedProxyIDs); err!=nil {
    return fmt.Errorf("持久化 Agent 代理授权撤权事件失败 (%s): %w",agentID,err)
   }
  }
  for _,id:=range ids {
   if _,err:=tx.Exec("UPDATE proxy_agent_bindings SET state='revoked',revoked_at=CURRENT_TIMESTAMP WHERE proxy_id=? AND state='active'",id); err!=nil { return fmt.Errorf("撤销代理 %d 旧授权失败: %w",id,err) }
   for _,agentID:=range agentIDs {
    if _,err:=tx.Exec(`INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,revoked_at)
     VALUES (?,?::uuid,'active',NULL)
     ON CONFLICT(proxy_id,agent_id) DO UPDATE SET state='active',revoked_at=NULL`,id,agentID); err!=nil { return fmt.Errorf("写入代理 %d 授权失败: %w",id,err) }
   }
  }
  return tx.Commit()
 }


// enqueueProxyGrantRevocation writes a durable revoke event in the same
// transaction as the grant replacement. One event per Agent snapshots every
// removed proxy in deterministic order and fences pending Apply generations.
func enqueueProxyGrantRevocation(tx *postgresTx, agentID string, authorizationRevision int64, proxyIDs []int64) error {
	if len(proxyIDs) == 0 { return nil }
	sort.Slice(proxyIDs, func(i, j int) bool { return proxyIDs[i] < proxyIDs[j] })
	proxyIDs = compactProxyIDs(proxyIDs)
	var machineCode string
	if err := tx.QueryRow("SELECT machine_code FROM agent_identities WHERE agent_id=?::uuid FOR UPDATE", agentID).Scan(&machineCode); err != nil {
		return fmt.Errorf("读取稳定 Agent 标识失败: %w", err)
	}
	payload, err := json.Marshal(proxyIDs)
	if err != nil { return fmt.Errorf("序列化撤权代理列表失败: %w", err) }
	var revokeEpoch int64
	if err := tx.QueryRow(`
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
		VALUES(?::uuid,1)
		ON CONFLICT(agent_id) DO UPDATE
		   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
		       updated_at=CURRENT_TIMESTAMP
		RETURNING revoke_epoch
	`, agentID).Scan(&revokeEpoch); err != nil {
		return fmt.Errorf("递增撤权 epoch 失败: %w", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO agent_authorization_revocation_outbox
		    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
		VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
	`, agentID, machineCode, revokeEpoch, authorizationRevision, string(payload)); err != nil {
		return fmt.Errorf("写入撤权 outbox 失败: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       result_message='Proxy authorization revoked; pending Apply invalidated',
		       rollback_state='authorization_revoked',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE agent_id=?::uuid
		   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
	`, agentID); err != nil {
		return fmt.Errorf("使旧 Apply 失效失败: %w", err)
	}
	return nil
}

func compactProxyIDs(ids []int64) []int64 {
	if len(ids) < 2 { return ids }
	out := ids[:1]
	for _, id := range ids[1:] {
		if id != out[len(out)-1] { out = append(out, id) }
	}
	return out
}

// ListActiveProxyIDsForAgent resolves authorization exclusively through the
// explicit binding table. A newly registered Agent receives no implicit GLOBAL
// grant; legacy GLOBAL rows are frozen by the migration snapshot.
// ListProxiesWithAgentBindings returns proxies with active N:M grants.
// One additional query loads every grant, avoiding per-proxy lookups.
// ValidateProxyAgentCodes verifies every selected Agent before a batch operation starts.
// Grant transactions repeat these checks under row locks to close deletion races.
func (s *Store) ValidateProxyAgentCodes(machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	for _, code := range codes {
		var credential string
		if err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", "agent_machine_"+code).Scan(&credential); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 未注册或已删除，拒绝授权: %s", code) }
			return fmt.Errorf("读取 Agent 专属凭据失败: %w", err)
		}
		if strings.TrimSpace(credential) == "" { return fmt.Errorf("Agent 专属凭据为空，拒绝授权: %s", code) }
		var identity string
		if err := s.db.QueryRow("SELECT agent_id::text FROM agent_identities WHERE machine_code = ? AND registered_at IS NOT NULL", code).Scan(&identity); err != nil {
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
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || machineCode == "__GLOBAL__" {
		return nil, fmt.Errorf("Agent machine_code 无效")
	}
	rows, err := s.db.Query(`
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
