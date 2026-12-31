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
	sourceRoutingRevision, err := a.store.AgentSourceRoutingRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 来源路由版本失败: %w", err)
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

	snapshot, err := a.store.PrepareAgentApplySnapshotWithRoutingFenceTx(
		ctx, tx.Tx, machineCode, requestID, candidate, revision, sourceRoutingRevision,
		digestAgentApplyPayload(approved.YAML),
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



// handleApplyMihomoTemplateProfileBatch applies one immutable Profile version to
// an administrator-selected set of devices. Each device uses the existing
// single-device Apply V2 use case and commits independently: a failure on one
// device is reported without rolling back successful devices or skipping later
// selections. The endpoint never discovers or adds devices implicitly.
func (a *App) handleApplyMihomoTemplateProfileBatch(w http.ResponseWriter, r *http.Request) {
	templateID, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	var in struct {
		MachineCodes []string `json:"machine_codes"`
		Version      int      `json:"version"`
		Confirm      bool     `json:"confirm"`
	}
	if err := decodeLimited(r, 64<<10, "64 KiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "批量模板 Apply 请求 JSON 无效或超过 64 KiB")
		return
	}
	if in.Version < 1 {
		writeErr(w, http.StatusBadRequest, "必须指定有效的模板版本")
		return
	}
	if !in.Confirm {
		writeErr(w, http.StatusBadRequest, "必须明确确认覆盖所选设备配置")
		return
	}
	if len(in.MachineCodes) == 0 || len(in.MachineCodes) > 100 {
		writeErr(w, http.StatusBadRequest, "每次必须明确选择 1 至 100 台设备")
		return
	}
	seen := make(map[string]struct{}, len(in.MachineCodes))
	machineCodes := make([]string, 0, len(in.MachineCodes))
	for _, raw := range in.MachineCodes {
		code := strings.TrimSpace(raw)
		if code == "" {
			writeErr(w, http.StatusBadRequest, "所选设备机器码不能为空")
			return
		}
		if _, exists := seen[code]; exists {
			writeErr(w, http.StatusBadRequest, "所选设备包含重复机器码")
			return
		}
		seen[code] = struct{}{}
		machineCodes = append(machineCodes, code)
	}

	profiles := a.store.TemplateProfiles()
	if _, err := profiles.Get(r.Context(), templateID); err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	versions, err := profiles.ListVersions(r.Context(), templateID)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	versionExists := false
	for _, item := range versions {
		if item.Version == in.Version {
			versionExists = true
			break
		}
	}
	if !versionExists {
		writeErr(w, http.StatusNotFound, "指定的模板版本不存在")
		return
	}

	results := make([]map[string]any, 0, len(machineCodes))
	succeeded, failed := 0, 0
	for _, code := range machineCodes {
		snapshot, applyErr := a.applyMihomoTemplateProfile(r.Context(), templateID, code, in.Version)
		if applyErr != nil {
			failed++
			results = append(results, map[string]any{
				"machine_code": code,
				"status":       "failed",
				"error":        applyErr.Error(),
			})
			continue
		}
		succeeded++
		results = append(results, map[string]any{
			"machine_code":     code,
			"status":           "accepted",
			"request_id":       snapshot.RequestID,
			"generation":       snapshot.Generation,
			"template_id":      templateID,
			"template_version": in.Version,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template_id":      templateID,
		"template_version": in.Version,
		"selected_count":   len(machineCodes),
		"succeeded_count":  succeeded,
		"failed_count":     failed,
		"results":          results,
		"message":          "批量 Apply 已逐设备处理；成功项已创建独立 Apply V2 Generation，失败项未影响其他设备",
	})
}


// templateRollbackResult describes the new Apply V2 generation created by a
// rollback. The historical row remains available; the pre-rollback state is
// appended as a new history entry in the same transaction.
type templateRollbackResult struct {
	Snapshot   *AgentApplySnapshot
	HistoryID  int64
	Source     string
	TemplateID string
	Version    int
}

var (
	errTemplateRollbackHistoryNotFound = errors.New("该节点没有可恢复的配置备份")
	errTemplateRollbackConfigNotFound  = errors.New("节点当前配置不存在，无法安全恢复")
)

// rollbackMihomoTemplateProfile restores the latest history entry through the
// same Apply V2 lifecycle as a Profile Apply. It deliberately does not cancel
// an unresolved Apply generation: PrepareAgentApplySnapshotWithFenceTx rejects
// that state, preserving the Agent's ACK/Activation recovery contract.
func (a *App) rollbackMihomoTemplateProfile(ctx context.Context, machineCode string) (*templateRollbackResult, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" {
		return nil, fmt.Errorf("Agent machine_code 不能为空")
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

	var historyID int64
	var previousYAML, previousSource, previousTemplateID string
	var previousVersion int
	historyVersion := 0
	err = a.store.db.QueryRowContext(ctx, `
		SELECT id, previous_yaml, previous_template_version,
		       COALESCE(previous_source,'independent'),
		       COALESCE(previous_template_id,'')
		FROM node_template_history
		WHERE machine_code=$1
		ORDER BY id DESC
		LIMIT 1
	`, machineCode).Scan(&historyID, &previousYAML, &previousVersion, &previousSource, &previousTemplateID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errTemplateRollbackHistoryNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取节点配置备份失败: %w", err)
	}
	if strings.TrimSpace(previousYAML) == "" {
		return nil, fmt.Errorf("历史配置内容为空，拒绝恢复")
	}

	historyVersion = previousVersion
	previousSource = strings.TrimSpace(previousSource)
	if previousSource == "" {
		previousSource = "independent"
	}
	previousTemplateID = strings.TrimSpace(previousTemplateID)
	historyTemplateID := previousTemplateID
	var profile *postgresstore.TemplateProfile
	var selectedVersion *postgresstore.TemplateProfileVersion
	profiles := a.store.TemplateProfiles()
	switch previousSource {
	case "template":
		if previousTemplateID == "" || previousVersion < 1 {
			return nil, fmt.Errorf("历史模板绑定身份不完整，拒绝恢复")
		}
		profile, err = profiles.Get(ctx, previousTemplateID)
		if err != nil {
			return nil, fmt.Errorf("历史模板 Profile 不存在或不可读取: %w", err)
		}
		versions, listErr := profiles.ListVersions(ctx, previousTemplateID)
		if listErr != nil {
			return nil, fmt.Errorf("读取历史模板版本失败: %w", listErr)
		}
		for i := range versions {
			if versions[i].Version == previousVersion {
				item := versions[i]
				selectedVersion = &item
				break
			}
		}
		if selectedVersion == nil {
			return nil, postgresstore.ErrTemplateVersionNotFound
		}
	case "independent":
		// Independent history must remain independent; do not infer a Profile
		// from a version number or silently bind it to the default Profile.
		if historyTemplateID != "" || historyVersion != 0 {
			return nil, fmt.Errorf("独立配置历史包含模板绑定字段，拒绝恢复")
		}
		previousTemplateID = ""
		previousVersion = 0
	default:
		return nil, fmt.Errorf("历史配置来源 %q 不受支持，拒绝恢复", previousSource)
	}

	reviewReason, err := a.store.AgentPolicyReviewContext(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 策略复核状态失败: %w", err)
	}
	if reviewReason != "" {
		return nil, fmt.Errorf("Agent 策略仍需管理员复核，拒绝回滚: %s", reviewReason)
	}
	approved, err := a.store.GetNodeConfigContext(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 当前批准配置失败: %w", err)
	}
	if approved == nil || strings.TrimSpace(approved.YAML) == "" {
		return nil, errTemplateRollbackConfigNotFound
	}
	revision, err := a.store.AgentAuthorizationRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 授权版本失败: %w", err)
	}
	sourceRoutingRevision, err := a.store.AgentSourceRoutingRevision(ctx, machineCode)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 来源路由版本失败: %w", err)
	}
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取 Agent 运行能力失败: %w", err)
	}
	runtimeStatusJSON := settings["agent_status_"+machineCode]
	if strings.TrimSpace(runtimeStatusJSON) == "" {
		return nil, fmt.Errorf("Agent 尚未报告运行平台能力，拒绝回滚")
	}
	platformScope := "any"
	if profile != nil {
		platformScope = profile.PlatformScope
	}
	candidate, err := a.buildMihomoTemplateCandidateForRuntimeContext(
		ctx, machineCode, previousYAML, platformScope, runtimeStatusJSON,
	)
	if err != nil {
		return nil, fmt.Errorf("构建回滚候选配置失败: %w", err)
	}
	if a.afterRollbackCandidateBuilt != nil {
		if err := a.afterRollbackCandidateBuilt(ctx, machineCode); err != nil {
			return nil, fmt.Errorf("回滚候选生成后复核失败: %w", err)
		}
	}

	var requestBytes [16]byte
	if _, err := rand.Read(requestBytes[:]); err != nil {
		return nil, fmt.Errorf("生成回滚 Apply 请求标识失败: %w", err)
	}
	requestID := "rollback-" + hex.EncodeToString(requestBytes[:])

	tx, err := a.store.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, fmt.Errorf("启动 Rollback V2 事务失败: %w", err)
	}
	defer tx.Rollback()

	if previousSource == "template" {
		lockedProfile, lockedVersion, lockErr := profiles.GetVersionTx(ctx, tx.Tx, previousTemplateID, previousVersion)
		if lockErr != nil {
			return nil, lockErr
		}
		if lockedProfile.PlatformScope != profile.PlatformScope ||
			lockedVersion.SHA256 != selectedVersion.SHA256 {
			return nil, fmt.Errorf("历史模板版本或平台范围在回滚候选生成期间发生变化，请重新加载")
		}
	}

	var latestRuntimeStatus string
	if err := tx.Tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key=$1 FOR SHARE", "agent_status_"+machineCode,
	).Scan(&latestRuntimeStatus); err != nil {
		return nil, fmt.Errorf("在回滚事务中复核 Agent 运行能力失败: %w", err)
	}
	if latestRuntimeStatus != runtimeStatusJSON {
		return nil, fmt.Errorf("Agent 运行能力在回滚候选生成期间发生变化，请等待最新心跳后重试")
	}

	snapshot, err := a.store.PrepareAgentApplySnapshotWithRoutingFenceTx(
		ctx, tx.Tx, machineCode, requestID, candidate, revision, sourceRoutingRevision,
		digestAgentApplyPayload(approved.YAML),
	)
	if err != nil {
		return nil, fmt.Errorf("创建回滚 Apply V2 Generation 失败: %w", err)
	}

	// Re-lock the exact latest history row so a concurrent history mutation
	// cannot cause this request to restore a different snapshot.
	var lockedYAML, lockedSource, lockedTemplateID string
	var lockedVersionNumber int
	if err := tx.Tx.QueryRowContext(ctx, `
		SELECT previous_yaml, previous_template_version,
		       COALESCE(previous_source,'independent'),
		       COALESCE(previous_template_id,'')
		FROM node_template_history
		WHERE id=$1 AND machine_code=$2
		FOR UPDATE
	`, historyID, machineCode).Scan(
		&lockedYAML, &lockedVersionNumber, &lockedSource, &lockedTemplateID,
	); err != nil {
		return nil, fmt.Errorf("锁定待恢复的历史配置失败: %w", err)
	}
	var latestHistoryID int64
	if err := tx.Tx.QueryRowContext(ctx,
		"SELECT id FROM node_template_history WHERE machine_code=$1 ORDER BY id DESC LIMIT 1",
		machineCode,
	).Scan(&latestHistoryID); err != nil || latestHistoryID != historyID {
		return nil, fmt.Errorf("节点历史配置在回滚期间发生变化，请重新加载后重试")
	}
	if lockedYAML != previousYAML || lockedVersionNumber != historyVersion ||
		strings.TrimSpace(lockedSource) != previousSource ||
		strings.TrimSpace(lockedTemplateID) != historyTemplateID {
		return nil, fmt.Errorf("待恢复的历史配置在回滚期间发生变化，请重新加载后重试")
	}

	var currentYAML string
	if err := tx.Tx.QueryRowContext(ctx,
		"SELECT yaml_text FROM node_configs WHERE machine_code=$1 FOR UPDATE", machineCode,
	).Scan(&currentYAML); err != nil {
		return nil, fmt.Errorf("锁定 Agent 当前批准配置失败: %w", err)
	}
	if currentYAML != approved.YAML {
		return nil, fmt.Errorf("Agent 当前批准配置在回滚期间发生变化，请重新加载后重试")
	}

	var currentVersion int
	var currentSource, currentTemplateID string
	bindingErr := tx.Tx.QueryRowContext(ctx, `
		SELECT template_version, COALESCE(source,'independent'),
		       COALESCE(template_id,'')
		FROM node_template_bindings WHERE machine_code=$1 FOR UPDATE
	`, machineCode).Scan(&currentVersion, &currentSource, &currentTemplateID)
	if bindingErr != nil && !errors.Is(bindingErr, sql.ErrNoRows) {
		return nil, fmt.Errorf("锁定 Agent 当前模板绑定失败: %w", bindingErr)
	}
	if errors.Is(bindingErr, sql.ErrNoRows) {
		currentSource, currentTemplateID, currentVersion = "independent", "", 0
	}
	if strings.TrimSpace(currentSource) == "" {
		currentSource = "independent"
	}
	var currentTemplateIDValue any
	switch currentSource {
	case "template":
		if strings.TrimSpace(currentTemplateID) == "" || currentVersion < 1 {
			return nil, fmt.Errorf("当前模板绑定身份不完整，拒绝创建回滚历史")
		}
		currentTemplateIDValue = strings.TrimSpace(currentTemplateID)
	case "independent":
		if strings.TrimSpace(currentTemplateID) != "" || currentVersion != 0 {
			return nil, fmt.Errorf("当前独立配置来源与模板绑定字段不一致，拒绝创建回滚历史")
		}
	default:
		return nil, fmt.Errorf("当前配置来源 %q 不受支持，拒绝回滚", currentSource)
	}
	if _, err := tx.Tx.ExecContext(ctx, `
		INSERT INTO node_template_history(
			machine_code, previous_yaml, previous_template_version,
			previous_source, previous_template_id, created_at
		) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP)
	`, machineCode, currentYAML, currentVersion, currentSource,
		currentTemplateIDValue); err != nil {
		return nil, fmt.Errorf("保存回滚前配置历史失败: %w", err)
	}

	result, err := tx.Tx.ExecContext(ctx, `
		UPDATE node_configs SET yaml_text=$1, updated_at=CURRENT_TIMESTAMP
		WHERE machine_code=$2 AND yaml_text=$3
	`, candidate, machineCode, approved.YAML)
	if err != nil {
		return nil, fmt.Errorf("保存回滚候选配置失败: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("确认回滚候选配置写入失败: %w", err)
	}
	if updated != 1 {
		return nil, fmt.Errorf("Agent 当前配置已变化，回滚操作已取消")
	}

	if previousSource == "template" {
		if err := profiles.BindTx(ctx, tx.Tx, machineCode, previousTemplateID, previousVersion, hashConfig(candidate)); err != nil {
			return nil, fmt.Errorf("恢复历史模板绑定失败: %w", err)
		}
	} else {
		if _, err := tx.Tx.ExecContext(ctx, `
			INSERT INTO node_template_bindings(
				machine_code, template_id, template_version, config_sha256, source, updated_at
			) VALUES($1,NULL,0,$2,'independent',CURRENT_TIMESTAMP)
			ON CONFLICT(machine_code) DO UPDATE SET
				template_id=NULL, template_version=0, config_sha256=EXCLUDED.config_sha256,
				source='independent', updated_at=EXCLUDED.updated_at
		`, machineCode, hashConfig(candidate)); err != nil {
			return nil, fmt.Errorf("恢复独立配置来源绑定失败: %w", err)
		}
	}
	if _, err := tx.Tx.ExecContext(ctx, `
		DELETE FROM node_template_history
		WHERE machine_code=$1 AND id NOT IN (
			SELECT id FROM node_template_history WHERE machine_code=$1
			ORDER BY id DESC LIMIT 20
		)
	`, machineCode); err != nil {
		return nil, fmt.Errorf("清理旧节点配置历史失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交 Rollback V2 事务失败: %w", err)
	}
	return &templateRollbackResult{
		Snapshot: snapshot, HistoryID: historyID, Source: previousSource,
		TemplateID: previousTemplateID, Version: previousVersion,
	}, nil
}

// handleRollbackNodeTemplate accepts only an explicit confirmation and
// delegates all state changes to the atomic Rollback V2 use case.
func (a *App) handleRollbackNodeTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MachineCode string `json:"machine_code"`
		Confirm     bool   `json:"confirm"`
	}
	if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求 JSON 无效")
		return
	}
	code := strings.TrimSpace(in.MachineCode)
	if code == "" || !in.Confirm {
		writeErr(w, http.StatusBadRequest, "必须选择节点并明确确认恢复")
		return
	}
	result, err := a.rollbackMihomoTemplateProfile(r.Context(), code)
	if err != nil {
		switch {
		case errors.Is(err, errTemplateRollbackHistoryNotFound),
			errors.Is(err, errTemplateRollbackConfigNotFound),
			errors.Is(err, postgresstore.ErrTemplateProfileNotFound),
			errors.Is(err, postgresstore.ErrTemplateVersionNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
		default:
			writeErr(w, http.StatusConflict, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "已生成回滚 Apply V2 配置快照；Agent 将按 Generation 生命周期拉取、确认并激活配置",
		"machine_code": code,
		"source": result.Source,
		"template_id": result.TemplateID,
		"template_version": result.Version,
		"history_id": result.HistoryID,
		"request_id": result.Snapshot.RequestID,
		"generation": result.Snapshot.Generation,
	})
}


// handleRollbackMihomoTemplateProfile exposes Rollback V2 through the REST API.
// The device code is taken from the route, and rollback still uses the existing
// atomic per-device use case and explicit confirmation contract.
func (a *App) handleRollbackMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	var in struct { Confirm bool `json:"confirm"` }
	if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "回滚请求 JSON 无效")
		return
	}
	if code == "" || !in.Confirm {
		writeErr(w, http.StatusBadRequest, "必须选择设备并明确确认恢复")
		return
	}
	result, err := a.rollbackMihomoTemplateProfile(r.Context(), code)
	if err != nil {
		switch {
		case errors.Is(err, errTemplateRollbackHistoryNotFound),
			errors.Is(err, errTemplateRollbackConfigNotFound),
			errors.Is(err, postgresstore.ErrTemplateProfileNotFound),
			errors.Is(err, postgresstore.ErrTemplateVersionNotFound):
			writeErr(w, http.StatusNotFound, err.Error())
		default:
			writeErr(w, http.StatusConflict, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "已生成回滚 Apply V2 配置快照；Agent 将按 Generation 生命周期拉取、确认并激活配置",
		"machine_code": code, "source": result.Source, "template_id": result.TemplateID,
		"template_version": result.Version, "history_id": result.HistoryID,
		"request_id": result.Snapshot.RequestID, "generation": result.Snapshot.Generation,
	})
}
