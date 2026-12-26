package app

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// mergeLiveAgentSourceCIDRAllocations restores the current live per-Agent pools
// and allocation history after the candidate's backup-era Agent identities and
// grants have been replaced. Pool IDs remain stable; proxy IDs are remapped by
// exact semantic identity in the caller.
func mergeLiveAgentSourceCIDRAllocations(ctx context.Context, sourceTx, targetTx *sql.Tx, proxyTargets map[int64]int64) error {
	archiveRows, err := sourceTx.QueryContext(ctx, "SELECT proxy_id,proxy_name,source_cidr,active_binding_count,migration_state,archived_at FROM legacy_proxy_source_cidr_archive ORDER BY proxy_id")
	if err != nil {
		return fmt.Errorf("读取线上旧代理来源 CIDR 归档失败: %w", err)
	}
	for archiveRows.Next() {
		var sourceProxyID int64
		var proxyName, sourceCIDR, migrationState string
		var activeBindingCount int
		var archivedAt time.Time
		if err := archiveRows.Scan(&sourceProxyID, &proxyName, &sourceCIDR, &activeBindingCount, &migrationState, &archivedAt); err != nil {
			archiveRows.Close()
			return fmt.Errorf("读取旧代理来源 CIDR 归档记录失败: %w", err)
		}
		if targetProxyID, ok := proxyTargets[sourceProxyID]; ok {
			if _, err := targetTx.ExecContext(ctx, "INSERT INTO legacy_proxy_source_cidr_archive(proxy_id,proxy_name,source_cidr,active_binding_count,migration_state,archived_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(proxy_id) DO UPDATE SET proxy_name=EXCLUDED.proxy_name,source_cidr=EXCLUDED.source_cidr,active_binding_count=EXCLUDED.active_binding_count,migration_state=EXCLUDED.migration_state,archived_at=EXCLUDED.archived_at", targetProxyID, proxyName, sourceCIDR, activeBindingCount, migrationState, archivedAt); err != nil {
				archiveRows.Close()
				return fmt.Errorf("合并代理 %d 的旧来源 CIDR 归档失败: %w", targetProxyID, err)
			}
		}
	}
	if err := archiveRows.Err(); err != nil {
		archiveRows.Close()
		return fmt.Errorf("遍历旧代理来源 CIDR 归档失败: %w", err)
	}
	if err := archiveRows.Close(); err != nil {
		return fmt.Errorf("关闭旧代理来源 CIDR 归档查询失败: %w", err)
	}

	// agent_source_cidr_state is copied together with Agent identities by
	// mergeLiveAgentSecurityState. Copying it again here violates its one-row-
	// per-Agent primary key. This phase owns only the pool and allocation graph.
	if err := copySecurityRowsJSON(ctx, sourceTx, targetTx, "agent_source_cidr_pools"); err != nil {
		return err
	}

	rows, err := sourceTx.QueryContext(ctx, "SELECT id,agent_id::text,pool_id,proxy_id,source_cidr::text,allocation_mode,state,created_at,released_at FROM agent_proxy_source_allocations ORDER BY id")
	if err != nil {
		return fmt.Errorf("读取线上设备来源地址分配失败: %w", err)
	}
	for rows.Next() {
		var id, poolID, sourceProxyID int64
		var agentID, cidr, mode, state string
		var createdAt time.Time
		var releasedAt sql.NullTime
		if err := rows.Scan(&id, &agentID, &poolID, &sourceProxyID, &cidr, &mode, &state, &createdAt, &releasedAt); err != nil {
			rows.Close()
			return fmt.Errorf("读取线上设备来源地址分配记录失败: %w", err)
		}
		targetProxyID, ok := proxyTargets[sourceProxyID]
		if !ok {
			// The caller has already fenced any active grant whose proxy could
			// not be mapped. Never attach this allocation to a guessed proxy ID.
			continue
		}
		if state == "active" {
			var active bool
			if err := targetTx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM proxy_agent_bindings WHERE agent_id=$1::uuid AND proxy_id=$2 AND state='active')", agentID, targetProxyID).Scan(&active); err != nil {
				rows.Close()
				return fmt.Errorf("校验恢复后的来源分配授权关系失败: %w", err)
			}
			if !active {
				rows.Close()
				return fmt.Errorf("Agent %s 的活动来源分配与恢复后的代理授权不一致（代理 %d）", agentID, targetProxyID)
			}
		}
		if _, err := targetTx.ExecContext(ctx, "INSERT INTO agent_proxy_source_allocations(id,agent_id,pool_id,proxy_id,source_cidr,allocation_mode,state,created_at,released_at) VALUES($1,$2::uuid,$3,$4,$5::cidr,$6,$7,$8,$9)", id, agentID, poolID, targetProxyID, cidr, mode, state, createdAt, nullableTimeValue(releasedAt)); err != nil {
			rows.Close()
			return fmt.Errorf("合并 Agent %s 代理 %d 的来源地址分配失败: %w", agentID, targetProxyID, err)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("遍历线上设备来源地址分配失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("关闭线上设备来源地址分配查询失败: %w", err)
	}

	for _, sequence := range []string{"agent_source_cidr_pools", "agent_proxy_source_allocations"} {
		query := fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%s','id'), COALESCE(MAX(id),1), MAX(id) IS NOT NULL) FROM %s", sequence, sequence)
		if _, err := targetTx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("同步恢复候选库 %s ID 序列失败: %w", sequence, err)
		}
	}
	return nil
}
