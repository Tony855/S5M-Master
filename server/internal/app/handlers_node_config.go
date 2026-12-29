package app

import (
	"fmt"
	"net/http"
	"strings"

	"gopkg.in/yaml.v3"
)

func (a *App) handleGetNodeConfig(w http.ResponseWriter, r *http.Request) {
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" { writeErr(w, 400, "机器码不能为空"); return }
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil { writeErr(w, 500, "读取授权状态失败"); return }
	mt := settings["agent_machine_"+code]
	if strings.TrimSpace(mt) == "" || mt == settings["agent_token"] { writeErr(w, 404, "节点未授权"); return }

	candidate, existing, err := a.buildNodeConfigCandidateContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "生成节点策略候选失败: "+err.Error()); return }
	initialMissing := existing == nil || strings.TrimSpace(existing.YAML) == ""
	reason, err := a.store.AgentPolicyReviewContext(r.Context(), code)
	if err != nil { writeErr(w, http.StatusInternalServerError, "读取节点策略复核状态失败"); return }
	if initialMissing && reason == "" {
		reason = "尚无管理员批准的 Agent YAML；当前显示的是初始候选配置，保存前不会下发 Apply"
	}
	if !initialMissing {
		normalizedApproved, normalizeErr := normalizeAgentProxyConfig(existing.YAML)
		if normalizeErr != nil { writeErr(w, http.StatusInternalServerError, "校验已批准节点配置失败: "+normalizeErr.Error()); return }
		if reason == "" && strings.TrimSpace(candidate) != strings.TrimSpace(normalizedApproved) {
			reason = "当前生成候选与已批准配置不一致；请复核候选并显式保存后再 Apply"
			if err := a.store.SetAgentPolicyReviewsContext(r.Context(), map[string]string{code: reason}); err != nil {
				writeErr(w, http.StatusInternalServerError, "建立节点策略复核门禁失败: "+err.Error())
				return
			}
		}
		if reason == "" && normalizedApproved != existing.YAML {
			updated, saveErr := a.store.SaveNodeConfigIfUnchangedContext(r.Context(), code, existing.YAML, normalizedApproved)
			if saveErr != nil { writeErr(w, http.StatusInternalServerError, "保存校正后的节点配置失败"); return }
			if !updated { writeErr(w, http.StatusConflict, "节点配置已被并发修改，请重新加载候选配置"); return }
			candidate = normalizedApproved
		}
	}
	cfg := existing
	if cfg == nil { cfg = &NodeConfig{MachineCode: code} }
	cfg.YAML, cfg.CandidateSHA256 = candidate, hashConfig(candidate)
	cfg.NeedsReview, cfg.ReviewReason = reason != "", reason
	writeJSON(w, http.StatusOK, cfg)
}

func (a *App) handleSaveNodeConfig(w http.ResponseWriter, r *http.Request) {
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }; defer unlockPolicy()
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" { writeErr(w, 400, "机器码不能为空"); return }
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil { writeErr(w, 500, "读取授权状态失败"); return }
	mt := settings["agent_machine_"+code]
	if strings.TrimSpace(mt) == "" || mt == settings["agent_token"] { writeErr(w, 404, "节点未授权"); return }
	var in struct {
		YAML string `json:"config_yaml"`
		CandidateSHA256 string `json:"candidate_sha256"`
	}
	if err := decodeLimited(r, 2<<20, "2 MiB", &in); err != nil {
		if strings.Contains(err.Error(), "2 MiB") { writeErr(w, http.StatusRequestEntityTooLarge, "节点配置请求超过 2 MiB 限制") } else { writeErr(w, http.StatusBadRequest, "请求 JSON 无效") }
		return
	}
	if len(strings.TrimSpace(in.CandidateSHA256)) != 64 { writeErr(w, http.StatusBadRequest, "候选配置版本摘要无效，请重新加载候选配置"); return }
	currentCandidate, _, candidateErr := a.buildNodeConfigCandidateContext(r.Context(), code)
	if candidateErr != nil { writeErr(w, http.StatusInternalServerError, "重新生成当前节点候选失败: "+candidateErr.Error()); return }
	if !strings.EqualFold(strings.TrimSpace(in.CandidateSHA256), hashConfig(currentCandidate)) {
		writeErr(w, http.StatusConflict, "节点策略候选已更新，拒绝保存陈旧配置；请重新加载候选配置后再保存")
		return
	}
	if strings.TrimSpace(in.YAML) == "" { writeErr(w, 400, "YAML 不能为空"); return }
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(in.YAML), &cfg); err != nil { writeErr(w, http.StatusBadRequest, fmt.Sprintf("Mihomo YAML 解析失败：%v", err)); return }
	if len(cfg) == 0 { writeErr(w, http.StatusBadRequest, "Mihomo YAML 配置为空：至少需要一个顶层配置项"); return }
	secret, _ := cfg["secret"].(string)
	if strings.TrimSpace(secret) == "" { writeErr(w, 400, "完整配置必须包含非空 secret"); return }
	if _, ok := cfg["tun"]; !ok { writeErr(w, 400, "完整配置缺少 tun 配置块；关闭 TUN 时也应设置 tun.enable: false"); return }
	if _, ok := cfg["dns"]; !ok { writeErr(w, 400, "完整配置缺少 dns 配置块"); return }
	normalizedYAML, normalizeErr := normalizeAgentProxyConfig(in.YAML)
	if normalizeErr != nil { writeErr(w, http.StatusBadRequest, "透明代理配置校验失败: "+normalizeErr.Error()); return }
	if err := a.store.SaveApprovedNodeConfigContext(r.Context(), code, normalizedYAML, hashConfig(normalizedYAML)); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存已批准节点配置失败: "+err.Error()); return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "完整节点配置已保存为独立草稿；请在节点配置页单独点击“应用配置”创建 Apply 快照"})
}

func (a *App) handleRetryNodeConfigSync(w http.ResponseWriter, r *http.Request) {
	// Serialize policy-input changes with Apply snapshot creation.
	unlockPolicy, ok := lockRequestContext(w, r, &a.policyMutationMu, "等待策略变更锁超时")
	if !ok { return }
	defer unlockPolicy()
	if err := a.syncAuthorizedNodeConfigsContext(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, "节点策略复核标记失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已重新检查所有已授权 Agent 的候选配置；有变化的策略已标记待复核，未自动覆盖或 Apply",
	})
}
