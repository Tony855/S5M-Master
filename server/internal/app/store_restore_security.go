package app

import "fmt"

func (s *Store) InvalidateRestoredSecurityState() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE users SET auth_version=auth_version+1`); err != nil {
		return fmt.Errorf("撤销恢复数据库中的旧登录凭证失败: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE substr(key,1,14)='agent_command_'`); err != nil {
		return fmt.Errorf("清理恢复数据库中的待执行 Agent 命令失败: %w", err)
	}
	// A backup can predate an Agent revocation. Removing the restored
	// per-Agent credentials prevents old JWTs from authenticating; revoking
	// every active grant prevents those permissions from silently returning
	// if an administrator later re-registers the same machine_code.
	for _, prefix := range []string{"agent_machine_", "agent_secret_", "agent_mihomo_secret_", "mihomo_secret_"} {
		if _, err := tx.Exec(`DELETE FROM settings WHERE LEFT(key, LENGTH(?))=?`, prefix, prefix); err != nil {
			return fmt.Errorf("清理恢复数据库中的旧 Agent 凭据失败 (%s): %w", prefix, err)
		}
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key='agent_token'`); err != nil {
		return fmt.Errorf("清理恢复数据库中的旧全局 Agent 凭据失败: %w", err)
	}
	if _, err := tx.Exec(`
		WITH revoked AS (
			UPDATE proxy_agent_bindings
			   SET state='revoked', revoked_at=COALESCE(revoked_at,CURRENT_TIMESTAMP)
			 WHERE state='active'
			 RETURNING agent_id
		), affected AS (
			SELECT DISTINCT agent_id FROM revoked
		)
		UPDATE agent_identities
		   SET authorization_revision=authorization_revision+1
		  FROM affected
		 WHERE agent_identities.agent_id=affected.agent_id
	`); err != nil {
		return fmt.Errorf("撤销恢复数据库中的旧 Agent 代理授权并推进授权版本失败: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       rollback_state='not_attempted',
		       result_message='Database restore invalidated unresolved Agent Apply',
		       activation_state='failed',
		       activation_failure_message='Database restore invalidated unresolved Agent Apply',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE apply_state='pending'
		    OR (apply_state='acknowledged' AND activation_state='pending')
	`); err != nil {
		return fmt.Errorf("失效恢复数据库中的未完成 Agent Apply 事务失败: %w", err)
	}
	return tx.Commit()
}
