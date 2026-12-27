package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"

	postgresstore "s5m-server/internal/persistence/postgres"
)

// applyMihomoTemplateProfile is the single Profile Apply V2 use case. Candidate
// generation is side-effect free; the immutable generation, approved YAML,
// history record, and template binding commit in one serializable transaction.
func (a *App) applyMihomoTemplateProfile(ctx context.Context, templateID, machineCode string, version int) (*AgentApplySnapshot, error) {
	templateID = strings.TrimSpace(templateID)
	machineCode = strings.TrimSpace(machineCode)
	if templateID == "" || machineCode == "" || version < 1 {
		return nil, fmt.Errorf("必须指定有效模板、设备和模板版本")
	}

	unlockPolicy, err := a.policyMutationMu.LockContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("等待策略变更锁失败: %w", err)
	}
	defer unlockPolicy()
	unlockProfile, err := a.configPublishMu.LockContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("等待模板生命周期锁失败: %w", err)
	}
	defer unlockProfile()

	profiles := a.store.TemplateProfiles()
	profile, err := profiles.Get(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("读取 Mihomo 模板失败: %w", err)
	}
	versions, err := profiles.ListVersions(ctx, templateID)
	if err != nil {
		return nil, fmt.Errorf("读取 Mihomo 模板版本失败: %w", err)
	}
	var selected *postgresstore.TemplateProfileVersion
	for i := range versions {
		if versions[i].Version == version {
			item := versions[i]
			selected = &item
			break
		}
	}
	if selected == nil {
		return nil, postgresstore.ErrTemplateVersionNotFound
	}

	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 策略复核状态失败: %w", err)
	}
	if reviewReason != "" {
		return nil, fmt.Errorf("Agent 策略仍需管理员复核，拒绝应用模板: %s", reviewReason)
	}
	approved, err := a.store.GetNodeConfigContext(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 已批准配置失败: %w", err)
	}
	if approved == nil || strings.TrimSpace(approved.YAML) == "" {
		return nil, fmt.Errorf("Agent 尚无管理员批准的配置，拒绝应用模板")
	}

	revision, err := a.store.AgentAuthorizationRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 授权版本失败: %w", err)
	}
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 运行能力失败: %w", err)
	}
	runtimeStatusJSON := settings["agent_status_"+machineCode]
	if strings.TrimSpace(runtimeStatusJSON) == "" {
		return nil, fmt.Errorf("Agent 尚未报告运行平台能力，拒绝应用模板")
	}

	normalizedTemplate, err := normalizeAgentProxyConfig(selected.YAML)
	if err != nil {
		return nil, fmt.Errorf("模板不能应用: %w", err)
	}
	if err := validateMihomoTemplate(normalizedTemplate); err != nil {
		return nil, fmt.Errorf("模板安全校验失败: %w", err)
	}
	candidate, err := a.buildMihomoTemplateCandidateForRuntimeContext(
		ctx, machineCode, normalizedTemplate, profile.PlatformScope, runtimeStatusJSON,
	)
	if err != nil {
		return nil, fmt.Errorf("构建 Agent 模板候选配置失败: %w", err)
	}

	var requestBytes [16]byte
	if _, err := rand.Read(requestBytes[:]); err != nil {
		return nil, fmt.Errorf("生成 Apply 请求标识失败: %w", err)
	}
	requestID := "profile-apply-" + hex.EncodeToString(requestBytes[:])

	tx, err := a.store.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, fmt.Errorf("启动 Profile Apply V2 事务失败: %w", err)
	}
	defer tx.Rollback()

	lockedProfile, lockedVersion, err := profiles.GetVersionTx(ctx, tx.Tx, templateID, version)
	if err != nil {
		return nil, err
	}
	if lockedProfile.PlatformScope != profile.PlatformScope || lockedVersion.SHA256 != selected.SHA256 {
		return nil, fmt.Errorf("模板版本或平台范围在候选生成期间发生变化，请重新应用")
	}
	var latestRuntimeStatus string
	if err := tx.Tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key=$1 FOR SHARE", "agent_status_"+machineCode,
	).Scan(&latestRuntimeStatus); err != nil {
		return nil, fmt.Errorf("在 Apply 事务中复核 Agent 运行能力失败: %w", err)
	}
	if latestRuntimeStatus != runtimeStatusJSON {
		return nil, fmt.Errorf("Agent 运行能力在候选生成期间发生变化，请等待最新心跳后重新应用")
	}

	snapshot, err := a.store.PrepareAgentApplySnapshotWithFenceTx(
		ctx, tx.Tx, machineCode, requestID, candidate, revision, digestAgentApplyPayload(approved.YAML),
	)
	if err != nil {
		return nil, fmt.Errorf("创建 Apply V2 Generation 失败: %w", err)
	}
	if err := profiles.ApplyConfigTx(
		ctx, tx.Tx, machineCode, templateID, version, approved.YAML, candidate,
	); err != nil {
		return nil, fmt.Errorf("保存模板配置及设备绑定失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交 Profile Apply V2 事务失败: %w", err)
	}
	return snapshot, nil
}

func writeMihomoTemplateApplyError(w http.ResponseWriter, err error) {
	if errors.Is(err, postgresstore.ErrTemplateProfileNotFound) || errors.Is(err, postgresstore.ErrTemplateVersionNotFound) {
		writeErr(w, 404, err.Error())
		return
	}
	writeErr(w, 409, err.Error())
}

func (a *App) handleApplyMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	templateID, ok := templateProfileID(r)
	if !ok {
		writeErr(w, 400, "模板 ID 格式无效")
		return
	}
	var in struct {
		MachineCode string `json:"machine_code"`
		Version int `json:"version"`
		Confirm bool `json:"confirm"`
	}
	if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
		writeErr(w, 400, "模板 Apply 请求 JSON 无效")
		return
	}
	if strings.TrimSpace(in.MachineCode) == "" || in.Version < 1 {
		writeErr(w, 400, "必须选择节点和有效模板版本")
		return
	}
	if !in.Confirm {
		writeErr(w, 400, "必须明确确认覆盖所选节点配置")
		return
	}
	snapshot, err := a.applyMihomoTemplateProfile(r.Context(), templateID, in.MachineCode, in.Version)
	if err != nil {
		writeMihomoTemplateApplyError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"message": "模板已生成新的 Apply V2 配置快照；Agent 将按 Generation 生命周期拉取、确认并激活配置",
		"machine_code": strings.TrimSpace(in.MachineCode),
		"template_id": templateID,
		"template_version": in.Version,
		"request_id": snapshot.RequestID,
		"generation": snapshot.Generation,
	})
}
