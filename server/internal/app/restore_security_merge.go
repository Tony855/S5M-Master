package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
	"fmt"
)

// mergeLiveAgentSecurityState overlays the latest live Agent security state
// onto an isolated restore candidate. The source transaction is a repeatable
// read snapshot; all candidate changes are committed atomically.
func mergeLiveAgentSecurityState(ctx context.Context, liveDB, candidateDB *sql.DB) error {
	sourceTx, err := liveDB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("启动线上安全状态快照失败: %w", err)
	}
	defer sourceTx.Rollback()

	var productID string
	if err := sourceTx.QueryRowContext(ctx, "SELECT product_id FROM s5m_product_identity WHERE singleton=TRUE").Scan(&productID); err != nil {
		return fmt.Errorf("验证恢复前线上数据库产品身份失败: %w", err)
	}
	if productID != databaseProductIdentity {
		return fmt.Errorf("恢复前线上数据库产品身份不匹配: got %q want %q", productID, databaseProductIdentity)
	}

	targetTx, err := candidateDB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("启动恢复候选库安全状态合并事务失败: %w", err)
	}
	defer targetTx.Rollback()

	// User credentials and account authorization are also live security state.
	// Restoring an older password, role, enabled flag or auth_version could
	// revive an account/session that was changed after the backup was created.
	if _, err := targetTx.ExecContext(ctx, "DELETE FROM users"); err != nil {
		return fmt.Errorf("清理候选库旧用户安全状态失败: %w", err)
	}

	// Per-device routing mode directly controls which proxy policy is applied
	// to an Agent. It must follow the live database, not an older backup.
	if _, err := targetTx.ExecContext(ctx, "DELETE FROM machine_proxy_settings"); err != nil {
		return fmt.Errorf("清理候选库旧设备代理模式失败: %w", err)
	}
	modeRows, err := sourceTx.QueryContext(ctx, "SELECT machine_code,routing_mode,updated_at FROM machine_proxy_settings ORDER BY machine_code")
	if err != nil {
		return fmt.Errorf("读取线上设备代理模式失败: %w", err)
	}
	for modeRows.Next() {
		var machineCode, routingMode string
		var updatedAt time.Time
		if err := modeRows.Scan(&machineCode, &routingMode, &updatedAt); err != nil {
			modeRows.Close()
			return fmt.Errorf("读取线上设备代理模式记录失败: %w", err)
		}
		if _, err := targetTx.ExecContext(ctx, "INSERT INTO machine_proxy_settings(machine_code,routing_mode,updated_at) VALUES($1,$2,$3)", machineCode, routingMode, updatedAt); err != nil {
			modeRows.Close()
			return fmt.Errorf("合并线上设备代理模式失败 (%s): %w", machineCode, err)
		}
	}
	if err := modeRows.Err(); err != nil {
		modeRows.Close()
		return fmt.Errorf("遍历线上设备代理模式失败: %w", err)
	}
	if err := modeRows.Close(); err != nil {
		return fmt.Errorf("关闭线上设备代理模式查询失败: %w", err)
	}
	userRows, err := sourceTx.QueryContext(ctx, `
		SELECT id,username,password_hash,role,enabled,auth_version
		  FROM users ORDER BY id
	`)
	if err != nil {
		return fmt.Errorf("读取线上用户安全状态失败: %w", err)
	}
	for userRows.Next() {
		var id, authVersion int64
		var username, passwordHash, role string
		var enabled bool
		if err := userRows.Scan(&id, &username, &passwordHash, &role, &enabled, &authVersion); err != nil {
			userRows.Close()
			return fmt.Errorf("读取线上用户安全状态记录失败: %w", err)
		}
		if _, err := targetTx.ExecContext(ctx, `
			INSERT INTO users(id,username,password_hash,role,enabled,auth_version)
			VALUES($1,$2,$3,$4,$5,$6)
		`, id, username, passwordHash, role, enabled, authVersion+1); err != nil {
			userRows.Close()
			return fmt.Errorf("合并线上用户安全状态失败 (%s): %w", username, err)
		}
	}
	if err := userRows.Err(); err != nil {
		userRows.Close()
		return fmt.Errorf("遍历线上用户安全状态失败: %w", err)
	}
	if err := userRows.Close(); err != nil {
		return fmt.Errorf("关闭线上用户安全状态查询失败: %w", err)
	}
	var sequenceLastValue int64
	var sequenceCalled bool
	if err := sourceTx.QueryRowContext(ctx, "SELECT last_value,is_called FROM users_id_seq").Scan(&sequenceLastValue, &sequenceCalled); err != nil {
		return fmt.Errorf("读取线上用户 ID 序列状态失败: %w", err)
	}
	nextUserID := sequenceLastValue
	if sequenceCalled {
		nextUserID++
	}
	var minimumNextUserID int64
	if err := targetTx.QueryRowContext(ctx, "SELECT COALESCE(MAX(id),0)+1 FROM users").Scan(&minimumNextUserID); err != nil {
		return fmt.Errorf("读取恢复候选库下一个用户 ID 失败: %w", err)
	}
	if nextUserID < minimumNextUserID {
		nextUserID = minimumNextUserID
	}
	if _, err := targetTx.ExecContext(ctx, fmt.Sprintf("ALTER TABLE users ALTER COLUMN id RESTART WITH %d", nextUserID)); err != nil {
		return fmt.Errorf("同步恢复候选库用户 ID 序列失败: %w", err)
	}

	// Remove the candidate's backup-era authorization graph in FK order.
	for _, table := range []string{
		"agent_proxy_source_allocations",
		"agent_source_cidr_pools",
		"agent_source_cidr_state",
		"agent_authorization_revocation_clear_outbox",
		"agent_authorization_revocation_outbox",
		"agent_apply_transactions",
		"proxy_agent_bindings",
		"agent_authorization_revocation_state",
		"agent_identities",
	} {
		if _, err := targetTx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("清理候选库旧安全状态表 %s 失败: %w", table, err)
		}
	}

	// Restore stable identities first so all subsequent security rows retain
	// their original UUID references, registration proof and revision number.
	// Source CIDR pools and allocations are restored by mergeLiveAgentSourceCIDRAllocations below.
	for _, table := range []string[]string{"agent_identities", "agent_source_cidr_state", "agent_authorization_revocation_state", "agent_authorization_revocation_outbox", "agent_apply_transactions", "agent_authorization_revocation_clear_outbox"} {
		if err := copySecurityRowsJSON(ctx, sourceTx, targetTx, table); err != nil {
			return err
		}
	}

	// Credentials and Agent runtime identity/telemetry are live state. Pending
	// commands are intentionally excluded: restore must never replay commands
	// that were queued after the backup snapshot.
	const securitySettingPredicate = `key = 'agent_token'
		OR key = 'mihomo_secret_controller'
		OR starts_with(key, 'agent_machine_')
		OR starts_with(key, 'agent_secret_')
		OR starts_with(key, 'agent_mihomo_secret_')
		OR starts_with(key, 'mihomo_secret_')
		OR starts_with(key, 'agent_lastseen_')
		OR starts_with(key, 'agent_config_requested_at_')
		OR starts_with(key, 'agent_status_')
		OR starts_with(key, 'agent_command_result_')
		OR starts_with(key, 'agent_policy_review_')
		OR starts_with(key, 'agent_subscription_token_hash_')`
	if _, err := targetTx.ExecContext(ctx, "DELETE FROM settings WHERE "+securitySettingPredicate); err != nil {
		return fmt.Errorf("清理候选库旧 Agent 安全设置失败: %w", err)
	}
	rows, err := sourceTx.QueryContext(ctx, "SELECT key, value FROM settings WHERE "+securitySettingPredicate+" ORDER BY key")
	if err != nil {
		return fmt.Errorf("读取线上 Agent 安全设置失败: %w", err)
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			rows.Close()
			return fmt.Errorf("读取线上 Agent 安全设置记录失败: %w", err)
		}
		if _, err := targetTx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,$2)", key, value); err != nil {
			rows.Close()
			return fmt.Errorf("合并线上 Agent 安全设置失败 (%s): %w", key, err)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("遍历线上 Agent 安全设置失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭线上 Agent 安全设置查询失败: %w", err)
	}

	// Proxy IDs are not stable across a restore. Rebind only when the restored
	// proxy is an exact semantic match; never attach a live grant to a different
	// proxy that merely reused the same numeric ID or display name.
	bindingRows, err := sourceTx.QueryContext(ctx, `
		SELECT b.agent_id::text, a.machine_code, b.proxy_id, b.state, b.created_at, b.revoked_at,
		       p.name, p.mode, p.type, p.server, p.port, p.machine_code, p.config_json::text, p.enabled
		  FROM proxy_agent_bindings b
		  JOIN agent_identities a ON a.agent_id=b.agent_id
		  JOIN proxies p ON p.id=b.proxy_id
		 ORDER BY a.machine_code, p.name, p.type, p.server, p.port
	`)
	if err != nil {
		return fmt.Errorf("读取线上 Agent 代理授权关系失败: %w", err)
	}
	missingGrantReview := make(map[string][]int64)
	sourceProxyTargets := make(map[int64]int64)
	for bindingRows.Next() {
		var agentID, machineCode, state, name, proxyMode, proxyType, server, proxyMachineCode, configJSON string
		var sourceProxyID int64
		var createdAt time.Time
		var revokedAt sql.NullTime
		var port int
		var enabled bool
		if err := bindingRows.Scan(&agentID, &machineCode, &sourceProxyID, &state, &createdAt, &revokedAt, &name, &proxyMode, &proxyType, &server, &port, &proxyMachineCode, &configJSON, &enabled); err != nil {
			bindingRows.Close()
			return fmt.Errorf("读取线上 Agent 代理授权记录失败: %w", err)
		}
		candidateRows, matchErr := targetTx.QueryContext(ctx, `
			SELECT id FROM proxies
			 WHERE name=$1 AND mode=$2 AND type=$3 AND server=$4 AND port=$5
			   AND machine_code=$6 AND config_json=$7::jsonb AND enabled=$8
			 ORDER BY id
		`, name, proxyMode, proxyType, server, port, proxyMachineCode, configJSON, enabled)
		if matchErr != nil {
			bindingRows.Close()
			return fmt.Errorf("匹配恢复候选库代理身份失败 (%s): %w", name, matchErr)
		}
		candidateIDs := make([]int64, 0, 2)
		for candidateRows.Next() {
			var candidateID int64
			if err := candidateRows.Scan(&candidateID); err != nil {
				candidateRows.Close()
				bindingRows.Close()
				return fmt.Errorf("读取恢复候选库代理身份失败 (%s): %w", name, err)
			}
			candidateIDs = append(candidateIDs, candidateID)
		}
		if err := candidateRows.Err(); err != nil {
			candidateRows.Close()
			bindingRows.Close()
			return fmt.Errorf("遍历恢复候选库代理身份失败 (%s): %w", name, err)
		}
		if err := candidateRows.Close(); err != nil {
			bindingRows.Close()
			return fmt.Errorf("关闭恢复候选库代理身份查询失败 (%s): %w", name, err)
		}
		if len(candidateIDs) != 1 {
			if state == "active" {
				missingGrantReview[machineCode] = append(missingGrantReview[machineCode], sourceProxyID)
			}
			continue
		}
		candidateProxyID := candidateIDs[0]
		if previous, ok := sourceProxyTargets[sourceProxyID]; ok && previous != candidateProxyID {
			bindingRows.Close()
			return fmt.Errorf("线上代理 %d 在恢复候选库中匹配到多个不同代理 ID", sourceProxyID)
		}
		sourceProxyTargets[sourceProxyID] = candidateProxyID
		if _, err := targetTx.ExecContext(ctx, `
			INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,created_at,revoked_at)
			VALUES($1,$2::uuid,$3,$4,$5)
		`, candidateProxyID, agentID, state, createdAt, nullableTimeValue(revokedAt)); err != nil {
			bindingRows.Close()
			return fmt.Errorf("合并线上 Agent 代理授权失败 (%s/%s): %w", machineCode, name, err)
		}
	}
	if err := bindingRows.Err(); err != nil {
		bindingRows.Close()
		return fmt.Errorf("遍历线上 Agent 代理授权失败: %w", err)
	}
	if err := bindingRows.Close(); err != nil {
		return fmt.Errorf("关闭线上 Agent 代理授权查询失败: %w", err)
	}

	if err := mergeLiveAgentSourceCIDRAllocations(ctx, sourceTx, targetTx, sourceProxyTargets); err != nil {
		return fmt.Errorf("合并线上设备来源地址池与代理分配失败: %w", err)
	}

	for machineCode, proxyIDs := range missingGrantReview {
		reason := "恢复备份中的代理配置与线上授权对象不一致；已隔离不匹配授权，请管理员复核并重新授权"
		if _, err := targetTx.ExecContext(ctx, `
			INSERT INTO settings(key,value) VALUES($1,$2)
			ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value
		`, "agent_policy_review_"+machineCode, reason); err != nil {
			return fmt.Errorf("标记代理对象不匹配的 Agent 策略复核状态失败 (%s): %w", machineCode, err)
		}
		// A grant that cannot be mapped to the restored proxy graph must also
		// fence the Agent immediately; a policy-review flag alone would leave
		// the Agent's already-running dataplane with its pre-restore policy.
		var agentID string
		if err := targetTx.QueryRowContext(ctx, "SELECT agent_id::text FROM agent_identities WHERE machine_code=$1", machineCode).Scan(&agentID); err != nil {
			return fmt.Errorf("读取代理授权不匹配的 Agent 身份失败 (%s): %w", machineCode, err)
		}
		var authorizationRevision int64
		if err := targetTx.QueryRowContext(ctx, `
			UPDATE agent_identities SET authorization_revision=authorization_revision+1
			 WHERE agent_id=$1::uuid RETURNING authorization_revision
		`, agentID).Scan(&authorizationRevision); err != nil {
			return fmt.Errorf("推进代理授权不匹配的 Agent 授权版本失败 (%s): %w", machineCode, err)
		}
		var revokeEpoch int64
		if err := targetTx.QueryRowContext(ctx, `
			INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
			VALUES($1::uuid,1)
			ON CONFLICT(agent_id) DO UPDATE
			   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
			       updated_at=CURRENT_TIMESTAMP
			RETURNING revoke_epoch
		`, agentID).Scan(&revokeEpoch); err != nil {
			return fmt.Errorf("推进代理授权不匹配的 Agent 撤权 epoch 失败 (%s): %w", machineCode, err)
		}
		revokedProxyIDs, err := json.Marshal(proxyIDs)
		if err != nil {
			return fmt.Errorf("序列化代理授权不匹配的代理 ID 失败 (%s): %w", machineCode, err)
		}
		if _, err := targetTx.ExecContext(ctx, `
			INSERT INTO agent_authorization_revocation_outbox(
				agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids
			) VALUES($1::uuid,$2,'authorization_revoked',$3,$4,$5::jsonb)
		`, agentID, machineCode, revokeEpoch, authorizationRevision, string(revokedProxyIDs)); err != nil {
			return fmt.Errorf("写入代理授权不匹配的 Agent 撤权事件失败 (%s): %w", machineCode, err)
		}
	}

	// The latest live Apply history is retained, but unresolved snapshots cannot
	// be replayed against restored business configuration. Remove only pending
	// clear-Fence authorizations whose Apply is now failed or whose bound
	// authorization revision no longer matches the merged identity.
	if _, err := targetTx.ExecContext(ctx, `
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       rollback_state='not_attempted',
		       result_message='Restore merged live security state; unresolved Apply requires a fresh snapshot',
		       activation_state='failed',
		       activation_failure_message='Restore merged live security state; unresolved Apply requires a fresh snapshot',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE apply_state='pending'
		    OR (apply_state='acknowledged' AND activation_state='pending')
	`); err != nil {
		return fmt.Errorf("终止线上安全状态中的未完成 Agent Apply 事务失败: %w", err)
	}
	if _, err := targetTx.ExecContext(ctx, `
		DELETE FROM agent_authorization_revocation_clear_outbox c
		 USING agent_apply_transactions t, agent_identities i
		 WHERE c.delivery_state='pending'
		   AND c.apply_transaction_id=t.transaction_id
		   AND c.agent_id=i.agent_id
		   AND (t.apply_state <> 'acknowledged'
		        OR t.activation_state <> 'activated'
		        OR c.current_authorization_revision <> i.authorization_revision)
	`); err != nil {
		return fmt.Errorf("清理绑定未完成 Apply 的待确认 Fence 清除授权失败: %w", err)
	}

	if err := targetTx.Commit(); err != nil {
		return fmt.Errorf("提交线上 Agent 安全状态合并失败: %w", err)
	}
	if err := sourceTx.Commit(); err != nil {
		return fmt.Errorf("结束线上 Agent 安全状态快照失败: %w", err)
	}
	return nil
}

func copySecurityRowsJSON(ctx context.Context, sourceTx, targetTx *sql.Tx, table string) error {
	rows, err := sourceTx.QueryContext(ctx, "SELECT to_jsonb(source_row) FROM "+table+" AS source_row")
	if err != nil {
		return fmt.Errorf("读取线上安全状态表 %s 失败: %w", table, err)
	}
	insertSQL := "INSERT INTO " + table + " SELECT (jsonb_populate_record(NULL::" + table + ", $1::jsonb)).*"
	for rows.Next() {
		var raw json.RawMessage
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return fmt.Errorf("读取线上安全状态表 %s 记录失败: %w", table, err)
		}
		if _, err := targetTx.ExecContext(ctx, insertSQL, string(raw)); err != nil {
			rows.Close()
			return fmt.Errorf("写入候选库安全状态表 %s 失败: %w", table, err)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("遍历线上安全状态表 %s 失败: %w", table, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭线上安全状态表 %s 查询失败: %w", table, err)
	}
	return nil
}

func nullableTimeValue(value sql.NullTime) any {
	if !value.Valid {
		return nil
	}
	return value.Time
}

