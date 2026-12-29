package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func (s *Store) ListRegisteredAgentMachineCodes() (map[string]bool, error) {
	rows, err := s.db.Query(`
		SELECT machine_code
		  FROM agent_identities
		 WHERE registered_at IS NOT NULL
		 ORDER BY machine_code
	`)
	if err != nil {
		return nil, fmt.Errorf("读取已注册 Agent 身份失败: %w", err)
	}
	defer rows.Close()
	registered := make(map[string]bool)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("读取已注册 Agent 机器码失败: %w", err)
		}
		registered[code] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历已注册 Agent 身份失败: %w", err)
	}
	return registered, nil
}

func (s *Store) ListRegisteredAgentMachineCodesContext(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT machine_code FROM agent_identities WHERE registered_at IS NOT NULL ORDER BY machine_code`)
	if err != nil { return nil, fmt.Errorf("读取已注册 Agent 身份失败: %w", err) }
	defer rows.Close()
	registered := make(map[string]bool)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil { return nil, fmt.Errorf("读取已注册 Agent 机器码失败: %w", err) }
		registered[code] = true
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历已注册 Agent 身份失败: %w", err) }
	return registered, nil
}

func (s *Store) DeleteAgentBinding(machineCode string) error {
	return s.DeleteAgentBindingContext(context.Background(), machineCode)
}

func (s *Store) DeleteAgentBindingContext(ctx context.Context, machineCode string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The credential row is the authoritative binding. Do not report a
	// successful revocation for an unknown machine code.
	credentialResult, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, "agent_machine_"+machineCode)
	if err != nil {
		return err
	}
	credentialRows, err := credentialResult.RowsAffected()
	if err != nil {
		return err
	}
	if credentialRows == 0 {
		return sql.ErrNoRows
	}
	// Subscription credentials are bound to the same Agent binding and must
	// be revoked atomically with the Agent credential.
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, "agent_subscription_token_hash_"+machineCode); err != nil {
		return fmt.Errorf("撤销 Agent 订阅凭据失败: %w", err)
	}
	// Revoke every explicit proxy grant before removing the credential. Keep the
	// stable identity and revoked rows so a later registration cannot inherit
	// the deleted Agent's previous permissions.
	var agentID string
	identityErr := tx.QueryRowContext(ctx, `SELECT agent_id::text FROM agent_identities WHERE machine_code=$1 FOR UPDATE`, machineCode).Scan(&agentID)
	if identityErr != nil && identityErr != sql.ErrNoRows {
		return fmt.Errorf("锁定 Agent 稳定身份失败: %w", identityErr)
	}
	if identityErr == nil {
		// Snapshot the active grants before revoking them. The durable outbox
		// event and monotonically increasing epoch are committed atomically with
		// credential deletion, so reconnect/replay can never miss this revoke.
		proxyRows, err := tx.QueryContext(ctx, `SELECT proxy_id FROM proxy_agent_bindings WHERE agent_id=$1::uuid AND state='active' ORDER BY proxy_id FOR UPDATE`, agentID)
		if err != nil {
			return fmt.Errorf("读取待撤销的 Agent 代理授权失败: %w", err)
		}
		revokedProxyIDs := make([]int64, 0)
		for proxyRows.Next() {
			var proxyID int64
			if err := proxyRows.Scan(&proxyID); err != nil {
				_ = proxyRows.Close()
				return fmt.Errorf("读取待撤销的代理 ID 失败: %w", err)
			}
			revokedProxyIDs = append(revokedProxyIDs, proxyID)
		}
		if err := proxyRows.Err(); err != nil {
			_ = proxyRows.Close()
			return fmt.Errorf("遍历待撤销的代理授权失败: %w", err)
		}
		if err := proxyRows.Close(); err != nil {
			return fmt.Errorf("关闭待撤销代理授权结果失败: %w", err)
		}
		revokedProxyIDsJSON, err := json.Marshal(revokedProxyIDs)
		if err != nil {
			return fmt.Errorf("序列化撤销代理授权事件失败: %w", err)
		}
		var authorizationRevision int64
		if err := tx.QueryRowContext(ctx, `
			UPDATE agent_identities
			   SET authorization_revision = authorization_revision + 1
			 WHERE agent_id = ?::uuid
			RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("递增 Agent 撤销授权版本失败: %w", err)
		}
		var revokeEpoch int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO agent_authorization_revocation_state(agent_id, revoke_epoch)
			VALUES(?::uuid, 1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("递增 Agent 撤权 epoch 失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO agent_authorization_revocation_outbox
			    (agent_id, machine_code, event_type, revoke_epoch, authorization_revision, revoked_proxy_ids)
			VALUES(?::uuid, ?, 'authorization_revoked', ?, ?, ?::jsonb)
		`, agentID, machineCode, revokeEpoch, authorizationRevision, string(revokedProxyIDsJSON)); err != nil {
			return fmt.Errorf("持久化 Agent 撤权事件失败: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE proxy_agent_bindings SET state='revoked', revoked_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid AND state='active'`, agentID); err != nil {
			return fmt.Errorf("撤销 Agent 的代理授权失败: %w", err)
		}
		// An old pending snapshot must never survive credential revocation and
		// become deliverable after the same machine_code registers again.
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_apply_transactions
			   SET apply_state='failed',
			       result_message='Agent credential revoked; pending Apply invalidated',
			       rollback_state='credential_revoked',
			       activation_state='failed',
			       activation_failure_message='Agent credential revoked; pending Apply invalidated',
			       updated_at=CURRENT_TIMESTAMP
			 WHERE agent_id=?::uuid
			   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
		`, agentID); err != nil {
			return fmt.Errorf("终止已撤销 Agent 的 pending Apply 失败: %w", err)
		}
		// Retain the stable identity and revoked history, but clear registration
		// proof so a newly preallocated token cannot inherit registered status.
		if _, err := tx.ExecContext(ctx, `UPDATE agent_identities SET registered_at=NULL WHERE agent_id=?::uuid`, agentID); err != nil {
			return fmt.Errorf("清除 Agent 注册状态失败: %w", err)
		}
	}
	for _, key := range []string{"agent_lastseen_" + machineCode, "agent_config_requested_at_" + machineCode, "agent_status_" + machineCode, "agent_command_" + machineCode, "agent_command_result_" + machineCode, "agent_secret_" + machineCode, "agent_mihomo_secret_" + machineCode} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key=?`, key); err != nil {
			return err
		}
	}
	// Remove the live template binding in the same transaction as revoking the
	// machine credential. Keep node_configs and node_template_history for audit
	// and possible re-registration; only the active binding must disappear.
	if _, err := tx.ExecContext(ctx, `DELETE FROM node_template_bindings WHERE machine_code=?`, machineCode); err != nil {
		return err
	}
	return tx.Commit()
}
