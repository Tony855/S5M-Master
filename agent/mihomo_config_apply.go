package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Mihomo controller configuration apply and atomic commit orchestration.
func mergeConfig(agentYml []byte) (bool, error) {
	return mergeConfigWithCentralURL(agentYml, "")
}

func mergeConfigWithCentralURL(agentYml []byte, centralURL string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigApplyLockTimeout)
	defer cancel()
	return mergeConfigWithCentralURLContext(ctx, agentYml, centralURL)
}

func mergeConfigWithCentralURLContext(ctx context.Context, agentYml []byte, centralURL string) (bool, error) {
	unlock, err := lockMihomoConfigApply(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	return mergeConfigWithCentralURLLockedContext(ctx, agentYml, centralURL)
}

func mergeConfigWithCentralURLLocked(agentYml []byte, centralURL string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigValidationTimeout)
	defer cancel()
	return mergeConfigWithCentralURLLockedContext(ctx, agentYml, centralURL)
}

func mergeConfigWithCentralURLLockedContext(ctx context.Context, agentYml []byte, centralURL string) (bool, error) {
	mainPath := mihomoConfigPath()
	nextCfg, err := validateMihomoConfigYAML(agentYml)
	if err != nil {
		return false, err
	}
	oldData, err := os.ReadFile(mainPath)
	if err != nil {
		return false, fmt.Errorf("读取本地 Mihomo 配置失败")
	}
	var oldCfg map[string]interface{}
	if err := yaml.Unmarshal(oldData, &oldCfg); err != nil {
		return false, fmt.Errorf("本地 Mihomo YAML 无效: %w", err)
	}

	// Mihomo's external-controller authentication is established at core startup.
	// A normal /configs reload must not rotate the API secret behind the Agent's
	// back: keep the currently configured secret stable across controller updates.
	if err := preserveMihomoSecret(oldCfg, nextCfg); err != nil {
		return false, err
	}
	var managedCentralCIDRs []string
	if strings.TrimSpace(centralURL) != "" {
		var routeErr error
		managedCentralCIDRs, _, routeErr = setCentralRouteExclusions(nextCfg, centralURL)
		if routeErr != nil {
			return false, fmt.Errorf("更新主控直连路由排除地址失败，拒绝应用配置: %w", routeErr)
		}

	}

	oldNorm, err := yaml.Marshal(oldCfg)
	if err != nil {
		return false, err
	}
	newNorm, err := yaml.Marshal(nextCfg)
	if err != nil {
		return false, err
	}
	if string(oldNorm) == string(newNorm) {
		// A matching runtime YAML may still need a reload after an interrupted
		// apply. The caller owns the transaction lifecycle; this merge layer
		// never creates a previous-config restore point.
		needsApply := controllerConfigNeedsApply(agentYml)
		if strings.TrimSpace(centralURL) != "" && len(managedCentralCIDRs) > 0 {
			if err := writeManagedRouteCIDRs(managedCentralCIDRs); err != nil {
				return false, fmt.Errorf("保存动态主控地址记录失败: %w", err)
			}
		}
		// The controller hash is committed only after Mihomo reload succeeds.
		return needsApply, nil
	}
	tmpPath := mainPath + ".tmp"
	// Write the normalized configuration so the preserved local secret is
	// actually persisted; writing agentYml here would undo the protection above.
	if err := atomicWriteFile(tmpPath, newNorm, 0600); err != nil {
		return false, err
	}
	validationOutput, validationErr := validateMihomoConfigWithContext(ctx, mihomoBinaryPath(), tmpPath)
	if validationErr != nil {
		// Do not retry with GeoIP filtering disabled: that would validate a
		// different policy from the one being committed and can hide a broken
		// MMDB bootstrap path. GeoIP initialization failures remain explicit
		// validation failures until the independent, integrity-checked MMDB
		// bootstrap is available.
		_ = os.Remove(tmpPath)
		return false, fmt.Errorf("新配置未通过 Mihomo 校验：%s: %w", safeMihomoValidationDiagnostic(validationOutput), safeMihomoValidationError(validationErr))
	}
	if err := atomicWriteFile(mainPath, newNorm, 0600); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	_ = os.Remove(tmpPath)
	if strings.TrimSpace(centralURL) != "" {
		if len(managedCentralCIDRs) > 0 {
			if err := writeManagedRouteCIDRs(managedCentralCIDRs); err != nil {
				return false, fmt.Errorf("保存动态主控地址记录失败，候选 Mihomo 配置已写入，交由上层事务处理: %w", err)
			}
		}
		// The controller hash is committed only after Mihomo reload succeeds.
		// Keeping the old hash on reload failure makes the Agent retry the desired YAML.
	}
	return true, nil
}

func persistControllerConfigAfterReload(config []byte, reload func() error, persist func([]byte) error) error {
	if err := reload(); err != nil {
		return err
	}
	return persist(config)
}

