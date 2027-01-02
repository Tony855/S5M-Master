package app

import (
	"context"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"s5m-server/internal/mihomodns"
)

func (a *App) buildNodeConfigCandidateContext(ctx context.Context, machineCode string) (string, *NodeConfig, error) {
	existing, err := a.store.GetNodeConfigContext(ctx, machineCode)
	if err != nil {
		return "", nil, fmt.Errorf("读取独立节点配置失败: %w", err)
	}
	baseYAML := ""
	if existing != nil {
		baseYAML = existing.YAML
	}
	candidate, err := a.buildNodeConfigCandidateFromBaseContext(ctx, machineCode, baseYAML)
	if err != nil {
		return "", nil, err
	}
	return candidate, existing, nil
}

func (a *App) buildMihomoTemplateCandidateContext(ctx context.Context, machineCode, templateYAML string) (string, error) {
	if strings.TrimSpace(templateYAML) == "" {
		return "", fmt.Errorf("Mihomo 模板版本内容为空")
	}
	return a.buildNodeConfigCandidateFromBaseContext(ctx, machineCode, templateYAML)
}

func (a *App) buildMihomoTemplateCandidateForRuntimeContext(
	ctx context.Context,
	machineCode, templateYAML, platformScope, runtimeStatusJSON string,
) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" {
		return "", fmt.Errorf("Agent machine_code 不能为空")
	}
	runtimeStatus, err := decodeAgentRuntimeCapabilitySnapshot(runtimeStatusJSON)
	if err != nil {
		return "", fmt.Errorf("Agent 运行能力快照无效或已过期，拒绝应用模板: %w", err)
	}
	platform, ok := runtimeStatus["runtime_platform"].(string)
	if !ok || (platform != "linux_container" && platform != "routeros_container") {
		return "", fmt.Errorf("Agent 尚未提供可信的平台能力快照，拒绝应用模板")
	}
	tunSupported, ok := runtimeStatus["tun_supported"].(bool)
	if !ok || (platform == "linux_container" && !tunSupported) ||
		(platform == "routeros_container" && !tunSupported) {
		return "", fmt.Errorf("Agent 平台与 TUN 能力报告不一致，拒绝应用模板")
	}
	switch strings.TrimSpace(platformScope) {
	case "any":
	case "linux_container":
		if platform != "linux_container" {
			return "", fmt.Errorf("模板仅兼容 Linux Agent，当前设备平台为 %s", platform)
		}
	case "routeros_container":
		if platform != "routeros_container" {
			return "", fmt.Errorf("模板仅兼容 RouterOS Agent，当前设备平台为 %s", platform)
		}
	default:
		return "", fmt.Errorf("模板平台范围无效")
	}
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("读取 Agent 专属配置密钥失败: %w", err)
	}
	if strings.TrimSpace(settings["agent_mihomo_secret_"+machineCode]) == "" {
		return "", fmt.Errorf("Agent 尚无已保存的设备专属 Mihomo Secret，拒绝在候选生成期间创建凭据")
	}
	candidate, err := a.buildMihomoTemplateCandidateContext(ctx, machineCode, templateYAML)
	if err != nil {
		return "", err
	}
	candidate, err = applyAgentRuntimeCapabilities(candidate, runtimeStatus)
	if err != nil {
		return "", err
	}
	return candidate, nil
}

func (a *App) buildNodeConfigCandidateFromBaseContext(ctx context.Context, machineCode, baseYAML string) (string, error) {
	generated, err := a.BuildConfigForMachineContext(ctx, machineCode)
	if err != nil {
		return "", fmt.Errorf("生成 Agent 策略失败: %w", err)
	}
	if strings.TrimSpace(baseYAML) != "" {
		// Keep every candidate path on the same validated merge pipeline:
		// reject duplicate YAML keys, preserve public settings, and prune stale
		// proxy/group/rule references before managed DNS is reapplied.
		generated, err = mergeManagedProxySections(baseYAML, generated)
		if err != nil {
			return "", fmt.Errorf("合并配置公共层失败: %w", err)
		}
	}
	// Re-apply the Master DNS policy after merging public YAML. The generated
	// baseline was already normalized, but a caller-provided layer may carry a
	// DNS block and must not bypass managed egress.
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("读取 Mihomo DNS 设置失败: %w", err)
	}
	bootstrapResolvers, err := mihomodns.ParseBootstrapResolvers(settings["bootstrap_dns"])
	if err != nil {
		return "", fmt.Errorf("主控端 Bootstrap DNS 配置无效: %w", err)
	}
	ordinaryResolvers, err := mihomodns.ParseDefaultNameserverResolvers(settings["mihomo_dns_nameservers"])
	if err != nil {
		return "", fmt.Errorf("主控端普通 DNS 上游配置无效: %w", err)
	}
	var candidateDoc map[string]any
	if err := yaml.Unmarshal([]byte(generated), &candidateDoc); err != nil {
		return "", fmt.Errorf("解析合并后的节点候选失败: %w", err)
	}
	proxyAvailable := false
	if proxies, ok := candidateDoc["proxies"].([]any); ok {
		proxyAvailable = len(proxies) > 0
	}
	dnsViaProxy := strings.EqualFold(strings.TrimSpace(settings["mihomo_dns_proxy_enabled"]), "true")
	generated, err = mihomodns.ApplyWithDNSSettingsMode(generated, proxyAvailable, true, dnsViaProxy, bootstrapResolvers, ordinaryResolvers)
	if err != nil {
		return "", fmt.Errorf("合并后重新应用 Mihomo DNS 策略失败: %w", err)
	}
	generated, err = normalizeAgentProxyConfig(generated)
	if err != nil {
		return "", fmt.Errorf("校正节点候选配置失败: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(generated), &doc); err != nil {
		return "", fmt.Errorf("节点候选 YAML 校验失败: %w", err)
	}
	if len(doc) == 0 {
		return "", fmt.Errorf("节点候选 YAML 内容为空")
	}
	return generated, nil
}
