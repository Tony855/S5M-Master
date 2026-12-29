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

func (s *Store) ListMachineProxyModes() (map[string]string, error) {
	rows, err := s.db.Query(`
		SELECT substr(credentials.key, 15),
		       COALESCE(machine_modes.routing_mode, 'rule')
		  FROM settings AS credentials
		  LEFT JOIN machine_proxy_settings AS machine_modes
		    ON machine_modes.machine_code = substr(credentials.key, 15)
		 WHERE substr(credentials.key, 1, 14) = 'agent_machine_'
		   AND trim(credentials.value) <> ''
		   AND substr(credentials.key, 15) <> '__GLOBAL__'
		 ORDER BY substr(credentials.key, 15)
	`)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code, mode string
		if err := rows.Scan(&code, &mode); err != nil { return nil, err }
		out[code] = mode
	}
	if err := rows.Err(); err != nil { return nil, err }
	return out, nil
}

func (s *Store) GetMachineProxyMode(machineCode string) (string, error) {
	return s.GetMachineProxyModeContext(context.Background(), machineCode)
}

func (s *Store) GetMachineProxyModeContext(ctx context.Context, machineCode string) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx, `SELECT routing_mode FROM machine_proxy_settings WHERE machine_code=?`, strings.TrimSpace(machineCode)).Scan(&mode)
	if err == sql.ErrNoRows { return "rule", nil }
	if err != nil { return "", err }
	return mode, nil
}

func (s *Store) SetMachineProxyMode(machineCode, mode string) error {
	machineCode = strings.TrimSpace(machineCode)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if machineCode == "" || machineCode == "__GLOBAL__" { return fmt.Errorf("机器码无效") }
	switch mode { case "global", "split", "rule", "return", "game": default: return fmt.Errorf("代理模式无效") }
	_, err := s.db.Exec(`INSERT INTO machine_proxy_settings(machine_code,routing_mode,updated_at) VALUES(?,?,?)
		ON CONFLICT(machine_code) DO UPDATE SET routing_mode=excluded.routing_mode,updated_at=excluded.updated_at`, machineCode, mode, time.Now().Format(time.RFC3339))
	return err
}

func (s *Store) ListProxies() ([]Proxy, error) {
	rows, err := s.db.Query(`SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		var extra string
		var en bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &en); err != nil {
			return nil, err
		}
		p.Enabled = en
		p.Extra = map[string]any{}
		if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil {
			return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err)
		}
		if p.Extra == nil {
			p.Extra = map[string]any{}
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历代理记录失败: %w", err)
	}
	return out, nil
}

func (s *Store) GetProxy(id int64) (*Proxy, error) {
	var p Proxy
	var extra string
	var en bool
	err := s.db.QueryRow(`SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &en)
	if err != nil {
		return nil, err
	}
	p.Enabled = en
	p.Extra = map[string]any{}
	if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil {
		return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err)
	}
	if p.Extra == nil {
		p.Extra = map[string]any{}
	}
	return &p, nil
}

func (s *Store) CreateProxy(p *Proxy) error {
	// Authorization is stored exclusively in proxy_agent_bindings.
	p.MachineCode = ""
	p.Mode = "rule"
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理扩展配置失败: %w", err)
	}
	err = s.db.QueryRow(`INSERT INTO proxies(name,mode,type,server,port,machine_code,config_json,enabled) VALUES(?,?,?,?,?,?,?,?) RETURNING id`, p.Name, p.Mode, p.Type, p.Server, p.Port, p.MachineCode, string(extra), p.Enabled).Scan(&p.ID)
	if err != nil {
		return err
	}
	return nil
}

func (s *Store) UpdateProxy(p *Proxy) error {
	// Never reintroduce the retired single-machine/global selector.
	p.MachineCode = ""
	extra, err := json.Marshal(p.Extra)
	if err != nil {
		return fmt.Errorf("序列化代理配置失败: %w", err)
	}
	result, err := s.db.Exec(`UPDATE proxies SET name=?,type=?,server=?,port=?,machine_code=?,config_json=?,enabled=? WHERE id=?`, p.Name, p.Type, p.Server, p.Port, p.MachineCode, string(extra), p.Enabled, p.ID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteProxy(id int64) error {
	return s.DeleteProxyContext(context.Background(), id)
}

func (s *Store) DeleteProxyContext(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("代理 ID 无效")
	}
	return s.deleteProxiesWithRevocationContext(ctx, []int64{id}, true)
}

func (s *Store) DeleteProxies(ids []int64) error {
	return s.deleteProxiesWithRevocation(ids, false)
}

func (s *Store) deleteProxiesWithRevocation(proxyIDs []int64, single bool) error {
	return s.deleteProxiesWithRevocationContext(context.Background(), proxyIDs, single)
}

func (s *Store) deleteProxiesWithRevocationContext(ctx context.Context, proxyIDs []int64, single bool) error {
	if len(proxyIDs) == 0 {
		return fmt.Errorf("未选择代理")
	}
	if len(proxyIDs) > 500 {
		return fmt.Errorf("一次最多删除 500 个代理")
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

	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始代理删除事务失败: %w", err)
	}
	defer tx.Rollback()

	for _, id := range ids {
		var found int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM proxies WHERE id=? FOR UPDATE", id).Scan(&found); err != nil {
			if err == sql.ErrNoRows {
				if single {
					return sql.ErrNoRows
				}
				return fmt.Errorf("代理 ID %d 不存在，已取消整批删除", id)
			}
			return fmt.Errorf("锁定待删除代理 %d 失败: %w", id, err)
		}
	}

	// Discover all potentially affected identities while the proxy rows are
	// locked. Re-read active edges after credential/identity locks to serialize
	// against concurrent Agent deletion and grant replacement.
	oldCodes := make(map[string]struct{})
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, `
			SELECT a.machine_code
			  FROM proxy_agent_bindings b
			  JOIN agent_identities a ON a.agent_id=b.agent_id
			 WHERE b.proxy_id=? AND b.state='active'
			 ORDER BY a.machine_code
		`, proxyID)
		if err != nil {
			return fmt.Errorf("读取代理 %d 的 Agent 授权失败: %w", proxyID, err)
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 的 Agent 机器码失败: %w", proxyID, err)
			}
			oldCodes[code] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 的 Agent 授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 的 Agent 授权结果失败: %w", proxyID, err)
		}
	}

	orderedCodes := make([]string, 0, len(oldCodes))
	for code := range oldCodes {
		orderedCodes = append(orderedCodes, code)
	}
	sort.Strings(orderedCodes)
	agentIDByCode := make(map[string]string, len(orderedCodes))
	for _, code := range orderedCodes {
		// Serialize with DeleteAgentBinding, which removes this credential
		// before locking the stable identity. A missing credential is allowed
		// here because a concurrent revoke may already have committed.
		var credential string
		if err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=? FOR SHARE", "agent_machine_"+code).Scan(&credential); err != nil && err != sql.ErrNoRows {
			return fmt.Errorf("锁定 Agent 专属凭据失败 (%s): %w", code, err)
		}
		var agentID string
		if err := tx.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=? FOR UPDATE", code).Scan(&agentID); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("代理授权引用的 Agent 稳定身份不存在: %s", code)
			}
			return fmt.Errorf("锁定 Agent 稳定身份失败 (%s): %w", code, err)
		}
		agentIDByCode[code] = agentID
	}

	revokedByAgent := make(map[string][]int64)
	for _, proxyID := range ids {
		rows, err := tx.QueryContext(ctx, `
			SELECT a.machine_code
			  FROM proxy_agent_bindings b
			  JOIN agent_identities a ON a.agent_id=b.agent_id
			 WHERE b.proxy_id=? AND b.state='active'
			 ORDER BY a.machine_code
			 FOR UPDATE OF b
		`, proxyID)
		if err != nil {
			return fmt.Errorf("锁定代理 %d 的有效授权失败: %w", proxyID, err)
		}
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err != nil {
				_ = rows.Close()
				return fmt.Errorf("读取代理 %d 的锁定授权失败: %w", proxyID, err)
			}
			agentID := agentIDByCode[code]
			if agentID == "" {
				_ = rows.Close()
				return fmt.Errorf("代理 %d 的 Agent 身份未完成锁定: %s", proxyID, code)
			}
			revokedByAgent[agentID] = append(revokedByAgent[agentID], proxyID)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("遍历代理 %d 的锁定授权失败: %w", proxyID, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("关闭代理 %d 的锁定授权结果失败: %w", proxyID, err)
		}
	}

	agentIDs := make([]string, 0, len(revokedByAgent))
	for agentID := range revokedByAgent {
		agentIDs = append(agentIDs, agentID)
	}
	sort.Strings(agentIDs)
	for _, agentID := range agentIDs {
		var revision int64
		if err := tx.QueryRowContext(ctx, `
			UPDATE agent_identities
			   SET authorization_revision=authorization_revision+1
			 WHERE agent_id=?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&revision); err != nil {
			return fmt.Errorf("递增代理删除涉及的 Agent 授权版本失败 (%s): %w", agentID, err)
		}
		if err := enqueueProxyGrantRevocation(tx, agentID, revision, revokedByAgent[agentID]); err != nil {
			return fmt.Errorf("持久化代理删除撤权事件失败 (%s): %w", agentID, err)
		}
	}

	for _, id := range ids {
		result, err := tx.ExecContext(ctx, "DELETE FROM proxies WHERE id=?", id)
		if err != nil {
			return fmt.Errorf("删除代理 %d 失败: %w", id, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("读取代理 %d 删除结果失败: %w", id, err)
		}
		if affected != 1 {
			if single {
				return sql.ErrNoRows
			}
			return fmt.Errorf("代理 ID %d 不存在，已取消整批删除", id)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交代理删除和 Agent 撤权事务失败: %w", err)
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

func (s *Store) CountProxiesContext(ctx context.Context) (total, enabled int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE enabled) FROM proxies`).Scan(&total, &enabled)
	if err != nil {
		return 0, 0, fmt.Errorf("统计代理数量失败: %w", err)
	}
	return total, enabled, nil
}

func (s *Store) ListProxiesContext(ctx context.Context) ([]Proxy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,mode,type,server,port,machine_code,config_json,enabled FROM proxies ORDER BY id`)
	if err != nil { return nil, err }
	defer rows.Close()
	var out []Proxy
	for rows.Next() {
		var p Proxy
		var extra string
		var enabled bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.MachineCode, &extra, &enabled); err != nil { return nil, err }
		p.Enabled = enabled
		p.Extra = map[string]any{}
		if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil { return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err) }
		if p.Extra == nil { p.Extra = map[string]any{} }
		out = append(out, p)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历代理记录失败: %w", err) }
	return out, nil
}
