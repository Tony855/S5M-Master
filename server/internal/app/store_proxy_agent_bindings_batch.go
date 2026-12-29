package app

import (
	"context"
	"fmt"
	"sort"
)

func (s *Store) ReplaceProxyAgentBindings(proxyID int64, machineCodes []string) error {
	return s.ReplaceProxyAgentBindingsBatch([]int64{proxyID}, machineCodes)
}

func (s *Store) ReplaceProxyAgentBindingsBatch(proxyIDs []int64, machineCodes []string) error {
	return s.ReplaceProxyAgentBindingsBatchContext(context.Background(), proxyIDs, machineCodes)
}

func (s *Store) ReplaceProxyAgentBindingsBatchContext(ctx context.Context, proxyIDs []int64, machineCodes []string) error {
	if len(proxyIDs) == 0 || len(proxyIDs) > 500 {
		return fmt.Errorf("请选择 1-500 个代理")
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
	codes, err := normalizeProxyAgentCodes(machineCodes)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始批量代理授权事务失败: %w", err)
	}
	defer tx.Rollback()
	if err := replaceProxyAgentBindingsTx(ctx, tx, ids, codes, "Proxy authorization revoked; pending Apply invalidated"); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交批量代理授权事务失败: %w", err)
	}
	return nil
}
