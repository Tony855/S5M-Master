package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"s5m-server/internal/proxy"
)

func normalizeProxyAgentCodes(machineCodes []string) ([]string, error) {
	return proxy.NormalizeAgentMachineCodes(machineCodes)
}

func replaceProxyAgentBindingsTx(ctx context.Context, tx *postgresTx, proxyIDs []int64, codes []string, revokeResultMessage string) error {
	if len(proxyIDs) == 0 || len(proxyIDs) > 500 { return fmt.Errorf("请选择 1-500 个代理") }
	ids := append([]int64(nil), proxyIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i, id := range ids {
		if id <= 0 { return fmt.Errorf("代理 ID 无效") }
		if i > 0 && ids[i-1] == id { return fmt.Errorf("代理 ID %d 重复", id) }
	}
	selectedCodes := make(map[string]struct{}, len(codes))
	for _, code := range codes { selectedCodes[code] = struct{}{} }
	for _, id := range ids {
		var found int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM proxies WHERE id=? FOR UPDATE", id).Scan(&found); err != nil {
			if err == sql.ErrNoRows { return sql.ErrNoRows }
			return fmt.Errorf("锁定代理 %d 失败: %w", id, err)
		}
	}
	oldCodes := make(map[string]struct{})
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, "SELECT a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.proxy_id=? AND b.state='active' ORDER BY a.machine_code", proxyID)
		if err != nil { return fmt.Errorf("读取代理 %d 旧授权失败: %w", proxyID, err) }
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil { _ = rows.Close(); return fmt.Errorf("读取代理 %d 旧 Agent 身份失败: %w", proxyID, err) }
			oldCodes[code] = struct{}{}
		}
		if err := rows.Err(); err != nil { _ = rows.Close(); return fmt.Errorf("遍历代理 %d 旧授权失败: %w", proxyID, err) }
		if err := rows.Close(); err != nil { return fmt.Errorf("关闭代理 %d 旧授权结果失败: %w", proxyID, err) }
	}
	allCodes := make(map[string]struct{}, len(oldCodes)+len(codes))
	for code := range oldCodes { allCodes[code] = struct{}{} }
	for _, code := range codes { allCodes[code] = struct{}{} }
	orderedCodes := make([]string, 0, len(allCodes))
	for code := range allCodes { orderedCodes = append(orderedCodes, code) }
	sort.Strings(orderedCodes)
	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		var credential string
		credentialErr := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=? FOR SHARE", "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows { return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, credentialErr) }
		if _, selected := selectedCodes[code]; selected && (credentialErr == sql.ErrNoRows || strings.TrimSpace(credential) == "") {
			return fmt.Errorf("Agent 未注册或专属凭据为空，拒绝授权: %s", code)
		}
		var agentID string
		var registered bool
		if err := tx.QueryRowContext(ctx, "SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE", code).Scan(&agentID, &registered); err != nil {
			if err == sql.ErrNoRows { return fmt.Errorf("Agent 稳定身份不存在，拒绝修改授权: %s", code) }
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, err)
		}
		if _, selected := selectedCodes[code]; selected && !registered { return fmt.Errorf("Agent 尚未完成注册，拒绝新增或保留授权: %s", code) }
		agentIDByCode[code] = agentID
	}
	type proxyGrantChange struct { proxyID int64 }
	changes := make([]proxyGrantChange, 0, len(ids))
	changedAgents := make(map[string]struct{})
	removedByAgent := make(map[string][]int64)
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, "SELECT a.machine_code FROM proxy_agent_bindings b JOIN agent_identities a ON a.agent_id=b.agent_id WHERE b.proxy_id=? AND b.state='active' ORDER BY a.machine_code FOR UPDATE OF b", proxyID)
		if err != nil { return fmt.Errorf("锁定代理 %d 现有授权失败: %w", proxyID, err) }
		current := make([]string, 0)
		currentSet := make(map[string]struct{})
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil { _ = rows.Close(); return fmt.Errorf("读取代理 %d 锁定授权失败: %w", proxyID, err) }
			current = append(current, code)
			currentSet[code] = struct{}{}
		}
		if err := rows.Err(); err != nil { _ = rows.Close(); return fmt.Errorf("遍历代理 %d 锁定授权失败: %w", proxyID, err) }
		if err := rows.Close(); err != nil { return fmt.Errorf("关闭代理 %d 锁定授权结果失败: %w", proxyID, err) }
		equal := len(currentSet) == len(selectedCodes)
		if equal { for code := range selectedCodes { if _, ok := currentSet[code]; !ok { equal = false; break } } }
		if equal { continue }
		changes = append(changes, proxyGrantChange{proxyID: proxyID})
		for _, code := range current {
			if _, retained := selectedCodes[code]; !retained {
				agentID := agentIDByCode[code]
				changedAgents[agentID] = struct{}{}
				removedByAgent[agentID] = append(removedByAgent[agentID], proxyID)
			}
		}
		for _, code := range codes {
			if _, existed := currentSet[code]; !existed { changedAgents[agentIDByCode[code]] = struct{}{} }
		}
	}
	if len(changes) == 0 { return nil }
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
	for agentID := range changedAgents { changedIDs = append(changedIDs, agentID) }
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
		// A source allocation is only valid while its explicit proxy grant is
		// active. Release it in the same transaction as the authorization edge
		// so config generation never observes an ungranted active allocation.
		for _, proxyID := range revokedProxyIDs {
			result, err := tx.ExecContext(ctx, "UPDATE agent_proxy_source_allocations SET state='released',released_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND proxy_id=? AND state='active'", agentID, proxyID)
			if err != nil { return fmt.Errorf("释放已撤销代理 %d 的来源地址分配失败 (%s): %w", proxyID, agentID, err) }
			count, err := result.RowsAffected()
			if err != nil { return fmt.Errorf("读取代理 %d 来源地址释放结果失败: %w", proxyID, err) }
			if count > 0 {
				if _, err := bumpAgentSourceCIDRRevisionTx(ctx, tx, agentID); err != nil { return fmt.Errorf("递增 Agent 来源路由版本失败 (%s): %w", agentID, err) }
			}
		}
		if err := enqueueProxyGrantRevocationWithMessage(tx, agentID, revisions[agentID], revokedProxyIDs, revokeResultMessage); err != nil {
			return fmt.Errorf("持久化 Agent 代理授权撤权事件失败 (%s): %w", agentID, err)
		}
	}
	for _, agentID := range changedIDs {
		if len(removedByAgent[agentID]) != 0 { continue }
		if _, err := tx.ExecContext(ctx, "UPDATE agent_apply_transactions SET apply_state='failed', result_message='Agent proxy grant changed; pending Apply invalidated', rollback_state='authorization_changed', updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))", agentID); err != nil {
			return fmt.Errorf("使授权变更 Agent 的 pending Apply 失效 (%s): %w", agentID, err)
		}
	}
	return nil
}

func (s *Store) CreateProxyWithAgentBindings(p *Proxy, machineCodes []string) error {
	return s.CreateProxyWithAgentBindingsContext(context.Background(), p, machineCodes)
}

func (s *Store) CreateProxyWithAgentBindingsContext(ctx context.Context, p *Proxy, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil { return err }
	p.MachineCode = ""
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理扩展配置失败: %w", err) }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	if err := tx.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,machine_code,config_json,enabled)
		VALUES(?,?,?,?,?,?,?,?) RETURNING id`, p.Name,p.Mode,p.Type,p.Server,p.Port,p.MachineCode,string(extra),p.Enabled).Scan(&p.ID); err != nil {
		return err
	}
	if err := replaceProxyAgentBindingsTx(ctx, tx, []int64{p.ID}, codes, "Agent proxy grant removed; pending Apply invalidated"); err != nil { return err }
	return tx.Commit()
}

func (s *Store) UpdateProxyWithOptionalAgentBindings(p *Proxy, machineCodes *[]string) error {
	return s.UpdateProxyWithOptionalAgentBindingsContext(context.Background(), p, machineCodes)
}

func (s *Store) UpdateProxyWithOptionalAgentBindingsContext(ctx context.Context, p *Proxy, machineCodes *[]string) error {
	p.MachineCode = ""
	var codes []string
	var err error
	if machineCodes != nil {
		codes, err = normalizeProxyAgentCodes(*machineCodes)
		if err != nil { return err }
	}
	extra, err := json.Marshal(p.Extra)
	if err != nil { return fmt.Errorf("序列化代理配置失败: %w", err) }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return err }
	defer tx.Rollback()
	result, err := tx.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,machine_code=?,config_json=?,enabled=? WHERE id=?`,
		p.Name,p.Type,p.Server,p.Port,p.MachineCode,string(extra),p.Enabled,p.ID)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return sql.ErrNoRows }
	if machineCodes != nil {
		if err := replaceProxyAgentBindingsTx(ctx, tx, []int64{p.ID}, codes, "Agent proxy grant removed; pending Apply invalidated"); err != nil { return err }
	}
	return tx.Commit()
}
