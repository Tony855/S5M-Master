package app

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strings"
)

func loadAgentSourcePoolsTx(ctx context.Context, tx *postgresTx, agentID string) ([]SourceCIDRPool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,source_cidr::text,enabled,revision FROM agent_source_cidr_pools WHERE agent_id=?::uuid ORDER BY id", agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SourceCIDRPool, 0)
	for rows.Next() {
		var item SourceCIDRPool
		if err := rows.Scan(&item.ID, &item.Name, &item.CIDR, &item.Enabled, &item.Revision); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func bumpAgentSourceCIDRRevisionTx(ctx context.Context, tx *postgresTx, agentID string) (int64, error) {
	if _, err := tx.ExecContext(ctx, "INSERT INTO agent_source_cidr_state(agent_id) VALUES(?::uuid) ON CONFLICT(agent_id) DO NOTHING", agentID); err != nil {
		return 0, fmt.Errorf("初始化设备来源路由版本失败: %w", err)
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, "UPDATE agent_source_cidr_state SET revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE agent_id=?::uuid RETURNING revision", agentID).Scan(&revision); err != nil {
		return 0, fmt.Errorf("递增设备来源路由版本失败: %w", err)
	}
	// Pool CRUD is also a source-routing input mutation. Invalidate any
	// generation that was approved against the previous routing revision in
	// the same transaction, so a later WebSocket request cannot deliver it.
	if _, err := tx.ExecContext(ctx, `
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       rollback_state='policy_changed',
		       result_message='Agent source routing pool changed; pending Apply invalidated',
		       activation_state='failed',
		       activation_failure_message='Agent source routing pool changed; pending Apply invalidated',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE agent_id=$1::uuid
		   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
	`, agentID); err != nil {
		return 0, fmt.Errorf("来源地址池变更后使 pending Apply 失效失败: %w", err)
	}
	return revision, nil
}

func lockRegisteredAgentTx(ctx context.Context, tx *postgresTx, machineCode string) (string, error) {
	var agentID string
	var registered bool
	err := tx.QueryRowContext(ctx,
		"SELECT agent_id::text, registered_at IS NOT NULL FROM agent_identities WHERE machine_code=? FOR UPDATE",
		machineCode,
	).Scan(&agentID, &registered)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", fmt.Errorf("Agent 设备不存在")
		}
		return "", fmt.Errorf("锁定 Agent 稳定身份失败: %w", err)
	}
	if !registered {
		return "", fmt.Errorf("Agent 设备尚未完成注册")
	}
	return agentID, nil
}

func (s *Store) CreateAgentSourceCIDRPoolContext(ctx context.Context, machineCode, name, cidr string) (*SourceCIDRPool, error) {
	machineCode = strings.TrimSpace(machineCode)
	candidate := SourceCIDRPool{ID: 1, Name: strings.TrimSpace(name), CIDR: strings.TrimSpace(cidr), Enabled: true}
	parsed, err := parseSourceCIDRPool(candidate)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开始创建设备地址池事务失败: %w", err)
	}
	defer tx.Rollback()
	agentID, err := lockRegisteredAgentTx(ctx, tx, machineCode)
	if err != nil {
		return nil, err
	}
	pools, err := loadAgentSourcePoolsTx(ctx, tx, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取设备现有地址池失败: %w", err)
	}
	maxID := int64(0)
	for _, pool := range pools {
		if pool.ID > maxID {
			maxID = pool.ID
		}
	}
	candidate.ID = maxID + 1
	parsed.ID = candidate.ID
	pools = append(pools, parsed.SourceCIDRPool)
	if _, err := validateSourceCIDRPools(pools); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO agent_source_cidr_pools(agent_id,name,source_cidr,enabled)
		VALUES(?::uuid,?,?,TRUE)
		RETURNING id,revision
	`, agentID, parsed.Name, parsed.CIDR).Scan(&parsed.ID, &parsed.Revision); err != nil {
		return nil, fmt.Errorf("创建设备来源地址池失败: %w", err)
	}
	if _, err := bumpAgentSourceCIDRRevisionTx(ctx, tx, agentID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交设备来源地址池创建失败: %w", err)
	}
	return &parsed.SourceCIDRPool, nil
}

func (s *Store) UpdateAgentSourceCIDRPoolContext(ctx context.Context, machineCode string, poolID, expectedRevision int64, name, cidr string, enabled bool) (*SourceCIDRPool, error) {
	machineCode = strings.TrimSpace(machineCode)
	if poolID <= 0 || expectedRevision <= 0 {
		return nil, fmt.Errorf("地址池 ID 或版本无效")
	}
	candidate := SourceCIDRPool{ID: poolID, Name: strings.TrimSpace(name), CIDR: strings.TrimSpace(cidr), Enabled: enabled}
	parsed, err := parseSourceCIDRPool(candidate)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开始更新设备地址池事务失败: %w", err)
	}
	defer tx.Rollback()
	agentID, err := lockRegisteredAgentTx(ctx, tx, machineCode)
	if err != nil {
		return nil, err
	}
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM agent_source_cidr_pools WHERE id=? AND agent_id=?::uuid FOR UPDATE", poolID, agentID).Scan(&currentRevision); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("设备地址池不存在")
		}
		return nil, fmt.Errorf("锁定设备地址池失败: %w", err)
	}
	if currentRevision != expectedRevision {
		return nil, fmt.Errorf("地址池版本已变化，请刷新后重新预览")
	}
	pools, err := loadAgentSourcePoolsTx(ctx, tx, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取设备地址池失败: %w", err)
	}
	found := false
	for i := range pools {
		if pools[i].ID == poolID {
			pools[i] = parsed.SourceCIDRPool
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("设备地址池不存在")
	}
	if _, err := validateSourceCIDRPools(pools); err != nil {
		return nil, err
	}
	var activeCount int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_proxy_source_allocations WHERE pool_id=? AND agent_id=?::uuid AND state='active'", poolID, agentID).Scan(&activeCount); err != nil {
		return nil, fmt.Errorf("检查地址池现有分配失败: %w", err)
	}
	if activeCount > 0 && !enabled {
		return nil, fmt.Errorf("地址池仍有代理分配，不能停用；请先调整代理关联")
	}
	rows, err := tx.QueryContext(ctx, "SELECT source_cidr::text,allocation_mode FROM agent_proxy_source_allocations WHERE pool_id=? AND agent_id=?::uuid AND state='active' ORDER BY proxy_id", poolID, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取地址池现有代理分配失败: %w", err)
	}
	for rows.Next() {
		var allocationCIDR, mode string
		if err := rows.Scan(&allocationCIDR, &mode); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ip, allocation, parseErr := net.ParseCIDR(allocationCIDR)
		if parseErr != nil || ip.To4() == nil || allocation.IP.To4() == nil || !sourceCIDRPoolContains(parsed.network, allocation) {
			_ = rows.Close()
			return nil, fmt.Errorf("新地址池范围不包含现有分配 %s；请先调整代理分配", allocationCIDR)
		}
		switch mode {
		case "single":
			ones, bits := allocation.Mask.Size()
			host := ip.To4()
			if bits != 32 || ones != 32 || host.Equal(parsed.network.IP) || host.Equal(sourceCIDRLastAddress(parsed.network)) || sourceCIDRReservedHost(host) {
				_ = rows.Close()
				return nil, fmt.Errorf("新地址池会使现有单 IP 分配 %s 成为网络地址、广播地址或保留地址；请先调整代理分配", allocationCIDR)
			}
		case "pool":
			if allocation.String() != parsed.canonical {
				_ = rows.Close()
				return nil, fmt.Errorf("该地址池正被代理整段占用，不能直接修改 CIDR；请先调整代理分配")
			}
		default:
			_ = rows.Close()
			return nil, fmt.Errorf("现有代理地址分配模式无效: %s", mode)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE agent_source_cidr_pools
		   SET name=?,source_cidr=?::cidr,enabled=?,revision=revision+1,updated_at=CURRENT_TIMESTAMP
		 WHERE id=? AND agent_id=?::uuid
		RETURNING revision
	`, parsed.Name, parsed.CIDR, enabled, poolID, agentID).Scan(&parsed.Revision); err != nil {
		return nil, fmt.Errorf("更新设备来源地址池失败: %w", err)
	}
	if _, err := bumpAgentSourceCIDRRevisionTx(ctx, tx, agentID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交设备来源地址池更新失败: %w", err)
	}
	return &parsed.SourceCIDRPool, nil
}

func (s *Store) DeleteAgentSourceCIDRPoolContext(ctx context.Context, machineCode string, poolID, expectedRevision int64) error {
	machineCode = strings.TrimSpace(machineCode)
	if poolID <= 0 || expectedRevision <= 0 {
		return fmt.Errorf("地址池 ID 或版本无效")
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始删除设备地址池事务失败: %w", err)
	}
	defer tx.Rollback()
	agentID, err := lockRegisteredAgentTx(ctx, tx, machineCode)
	if err != nil {
		return err
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM agent_source_cidr_pools WHERE id=? AND agent_id=?::uuid FOR UPDATE", poolID, agentID).Scan(&revision); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("设备地址池不存在")
		}
		return fmt.Errorf("锁定设备地址池失败: %w", err)
	}
	if revision != expectedRevision {
		return fmt.Errorf("地址池版本已变化，请刷新后重试")
	}
	var activeCount int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_proxy_source_allocations WHERE pool_id=? AND agent_id=?::uuid AND state='active'", poolID, agentID).Scan(&activeCount); err != nil {
		return fmt.Errorf("检查地址池现有分配失败: %w", err)
	}
	if activeCount > 0 {
		return fmt.Errorf("地址池仍有代理分配，不能删除；请先调整代理关联")
	}
	if _, err := tx.ExecContext(ctx, "UPDATE agent_source_cidr_pools SET enabled=FALSE,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE id=? AND agent_id=?::uuid", poolID, agentID); err != nil {
		return fmt.Errorf("删除设备来源地址池失败: %w", err)
	}
	if _, err := bumpAgentSourceCIDRRevisionTx(ctx, tx, agentID); err != nil {
		return err
	}
	return tx.Commit()
}
