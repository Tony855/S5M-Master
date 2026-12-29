package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func (a *App) markAuthorizedNodeConfigsPending() error {
	return a.markAuthorizedNodeConfigsPendingContext(context.Background())
}

func (a *App) markAuthorizedNodeConfigsPendingContext(ctx context.Context) error {
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return fmt.Errorf("读取机器授权失败: %w", err)
	}
	const prefix = "agent_machine_"
	pending := make(map[string]string)
	for key, token := range settings {
		if !strings.HasPrefix(key, prefix) || strings.TrimSpace(token) == "" {
			continue
		}
		code := strings.TrimSpace(strings.TrimPrefix(key, prefix))
		if code == "" {
			continue
		}
		pending[code] = "代理授权或路由输入已变化；候选配置正在复核，复核完成前禁止 Apply"
	}
	if len(pending) == 0 {
		return nil
	}
	if err := a.store.SetAgentPolicyReviewsContext(ctx, pending); err != nil {
		return fmt.Errorf("预先设置 Agent 策略 fail-closed 复核标记并失效旧 Apply 失败: %w", err)
	}
	return nil
}

func (a *App) syncAuthorizedNodeConfigs() error {
	return a.syncAuthorizedNodeConfigsContext(context.Background())
}

func (a *App) syncAuthorizedNodeConfigsContext(ctx context.Context) error {
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil { return fmt.Errorf("读取机器授权失败: %w", err) }
	const prefix = "agent_machine_"
	reviewUpdates, pendingReview := make(map[string]string), make(map[string]string)
	machineCodes := make([]string, 0)
	for key, token := range settings {
		if !strings.HasPrefix(key, prefix) || strings.TrimSpace(token) == "" { continue }
		code := strings.TrimSpace(strings.TrimPrefix(key, prefix))
		if code == "" { continue }
		machineCodes = append(machineCodes, code)
		pendingReview[code] = "代理授权或路由输入已变化；候选配置正在复核，复核完成前禁止 Apply"
	}
	if len(pendingReview) > 0 {
		if err := a.store.SetAgentPolicyReviewsContext(ctx, pendingReview); err != nil { return fmt.Errorf("预先设置 Agent 策略 fail-closed 复核标记失败: %w", err) }
	}
	sort.Strings(machineCodes)
	for _, code := range machineCodes {
		candidate, existing, err := a.buildNodeConfigCandidateContext(ctx, code)
		if err != nil { return fmt.Errorf("为机器 %s 生成配置失败: %w", code, err) }
		switch {
		case existing == nil || strings.TrimSpace(existing.YAML) == "":
			reviewUpdates[code] = "尚无管理员批准的 Agent YAML；请复核初始策略并显式保存后再 Apply"
		case strings.TrimSpace(candidate) != strings.TrimSpace(existing.YAML):
			reviewUpdates[code] = "代理授权或路由输入已变化；请复核并显式保存该 Agent 的完整 YAML 后再 Apply"
		default:
			reviewUpdates[code] = ""
		}
	}
	if len(reviewUpdates) > 0 {
		if err := a.store.SetAgentPolicyReviewsContext(ctx, reviewUpdates); err != nil { return fmt.Errorf("原子更新 Agent 策略复核状态失败: %w", err) }
	}
	return nil
}
