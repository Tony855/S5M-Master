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

func replaceProxyAgentBindingsTx(tx *postgresTx, proxyID int64, machineCodes []string) error {
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil {
		return err
	}
	newCodes := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		newCodes[code] = struct{}{}
	}

	// Discover the currently active identities without locking binding rows.
	// Lock order is credential -> stable identity -> binding rows, matching
	// DeleteAgentBinding and serializing changes to the same Agent across proxies.
	rows, err := tx.Query(`
		SELECT i.machine_code
		  FROM proxy_agent_bindings b
		  JOIN agent_identities i ON i.agent_id=b.agent_id
		 WHERE b.proxy_id=? AND b.state='active'
		 ORDER BY i.machine_code
	`, proxyID)
	if err != nil {
		return fmt.Errorf("读取代理现有 Agent 授权失败: %w", err)
	}
	oldCodes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			_ = rows.Close()
			return fmt.Errorf("读取代理现有 Agent 身份失败: %w", err)
		}
		oldCodes = append(oldCodes, code)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("遍历代理现有 Agent 授权失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭代理授权查询失败: %w", err)
	}

	affectedCodes := make(map[string]struct{}, len(oldCodes)+len(codes))
	for _, code := range oldCodes {
		affectedCodes[code] = struct{}{}
	}
	for _, code := range codes {
		affectedCodes[code] = struct{}{}
	}
	orderedCodes := make([]string, 0, len(affectedCodes))
	for code := range affectedCodes {
		orderedCodes = append(orderedCodes, code)
	}
	sort.Strings(orderedCodes)

	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		var credential string
		credentialErr := tx.QueryRow(`SELECT value FROM settings WHERE key=? FOR SHARE`, "agent_machine_"+code).Scan(&credential)
		if credentialErr != nil && credentialErr != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败: %w", credentialErr)
		}
		if _, isNewGrant := newCodes[code]; isNewGrant {
			if credentialErr == sql.ErrNoRows || strings.TrimSpace(credential) == "" {
				return fmt.Errorf("Agent 未注册或专属凭据为空，拒绝授权: %s", code)
			}
		}
		var agentID string
		var registered bool
		if err := tx.QueryRow(`SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE`, code).Scan(&agentID, &registered); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("Agent 稳定身份不存在，拒绝修改授权: %s", code)
			}
			return fmt.Errorf("锁定 Agent 稳定身份失败: %w", err)
		}
		if _, isSelected := newCodes[code]; isSelected && !registered {
			return fmt.Errorf("Agent 尚未完成注册，拒绝新增或保留授权: %s", code)
		}
		agentIDByCode[code] = agentID
	}

	// Re-read and lock the active binding set after all Agent identity locks.
	rows, err = tx.Query(`
		SELECT i.machine_code
		  FROM proxy_agent_bindings b
		  JOIN agent_identities i ON i.agent_id=b.agent_id
		 WHERE b.proxy_id=? AND b.state='active'
		 ORDER BY i.machine_code
		 FOR UPDATE OF b
	`, proxyID)
	if err != nil {
		return fmt.Errorf("锁定代理现有 Agent 授权失败: %w", err)
	}
	lockedOldCodes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			_ = rows.Close()
			return fmt.Errorf("读取锁定的代理 Agent 授权失败: %w", err)
		}
		lockedOldCodes = append(lockedOldCodes, code)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("遍历锁定的代理 Agent 授权失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭锁定的代理授权查询失败: %w", err)
	}

	// Re-saving an unchanged grant set is not an authorization change. Keep
	// pending Apply snapshots valid and avoid generating unnecessary revisions.
	unchanged := len(lockedOldCodes) == len(codes)
	if unchanged {
		for i := range codes {
			if lockedOldCodes[i] != codes[i] {
				unchanged = false
				break
			}
		}
	}
	if unchanged {
		return nil
	}

	if _, err := tx.Exec(`UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE proxy_id=? AND state='active'`, proxyID); err != nil {
		return fmt.Errorf("撤销旧代理授权失败: %w", err)
	}
	for _, code := range codes {
		agentID := agentIDByCode[code]
		if _, err := tx.Exec(`INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,revoked_at)
			VALUES (?,?::uuid,'active',NULL)
			ON CONFLICT(proxy_id,agent_id) DO UPDATE SET state='active',revoked_at=NULL`, proxyID, agentID); err != nil {
			return fmt.Errorf("写入代理授权失败: %w", err)
		}
	}

	// A removed grant is a dataplane authorization reduction. Persist its
	// revision, epoch and immutable outbox event in this same transaction;
	// additions are intentionally not mislabeled as revocations.
	oldCodeSet := make(map[string]struct{}, len(lockedOldCodes))
	for _, code := range lockedOldCodes {
		oldCodeSet[code] = struct{}{}
	}
	for _, code := range lockedOldCodes {
		if _, retained := newCodes[code]; retained {
			continue
		}
		agentID := agentIDByCode[code]
		revokedProxyIDsJSON, err := json.Marshal([]int64{proxyID})
		if err != nil {
			return fmt.Errorf("序列化撤销代理 ID 失败: %w", err)
		}
		var authorizationRevision int64
		if err := tx.QueryRow(`
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("递增被撤销 Agent 的授权版本失败: %w", err)
		}
		var revokeEpoch int64
		if err := tx.QueryRow(`
			INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
			VALUES(?::uuid,1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("递增被撤销 Agent 的撤权 epoch 失败: %w", err)
		}
		if _, err := tx.Exec(`
			INSERT INTO agent_authorization_revocation_outbox
			    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
			VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
		`, agentID, code, revokeEpoch, authorizationRevision, string(revokedProxyIDsJSON)); err != nil {
			return fmt.Errorf("写入代理授权撤销 Outbox 失败: %w", err)
		}
		if _, err := tx.Exec(`
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent proxy grant removed; pending Apply invalidated',
			       rollback_state='authorization_revoked',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("使被撤销 Agent 的 pending Apply 失效失败: %w", err)
		}
	}
	// New grants are not revocations, but they still advance the authorization
	// revision so an older pending Apply cannot be activated against a stale
	// grant snapshot. They do not create a revoke epoch or outbox event.
	for _, code := range codes {
		if _, existed := oldCodeSet[code]; existed {
			continue
		}
		agentID := agentIDByCode[code]
		if _, err := tx.Exec(`
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
		`, agentID); err != nil {
			return fmt.Errorf("递增新增 Agent 授权版本失败: %w", err)
		}
		if _, err := tx.Exec(`
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent proxy grant changed; pending Apply invalidated',
			       rollback_state='authorization_changed',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("使新增授权 Agent 的 pending Apply 失效失败: %w", err)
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
	if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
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
		if err := replaceProxyAgentBindingsTx(tx, p.ID, codes); err != nil { return err }
	}
	return tx.Commit()
}
