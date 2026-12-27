package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrTemplateProfileNotFound = errors.New("Mihomo 模板不存在")
	ErrTemplateProfileDefault = errors.New("默认模板不可删除")
	ErrTemplateProfileInUse = errors.New("模板仍被设备绑定，不能删除")
	ErrTemplateVersionInUse = errors.New("模板版本仍被设备绑定，不能删除")
	ErrTemplateVersionCurrent = errors.New("当前发布版本不能删除")
	ErrTemplateVersionNotFound = errors.New("模板版本不存在")
	ErrTemplateDraftChanged = errors.New("模板草稿在发布前已发生变化，请重新校验后发布")
)

type TemplateProfile struct {
	TemplateID    string    `json:"template_id"`
	DisplayName   string    `json:"display_name"`
	PlatformScope string    `json:"platform_scope"`
	DraftYAML     string    `json:"draft_yaml"`
	CurrentVersion int      `json:"current_version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type TemplateProfileVersion struct {
	TemplateID string    `json:"template_id"`
	Version    int       `json:"version"`
	YAML       string    `json:"yaml_text"`
	SHA256     string    `json:"sha256"`
	Note       string    `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

// TemplateProfileRepository owns profile and immutable-version transactions.
// HTTP handlers must not issue direct SQL against these tables.
type TemplateProfileRepository struct { db *sql.DB }

func NewTemplateProfileRepository(db *sql.DB) *TemplateProfileRepository {
	return &TemplateProfileRepository{db: db}
}

func (r *TemplateProfileRepository) List(ctx context.Context) ([]TemplateProfile, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT template_id, display_name, platform_scope, draft_yaml,
		       current_version, created_at, updated_at
		FROM mihomo_template_profiles ORDER BY template_id
	`)
	if err != nil { return nil, fmt.Errorf("读取 Mihomo 模板列表失败: %w", err) }
	defer rows.Close()
	profiles := make([]TemplateProfile, 0)
	for rows.Next() {
		var item TemplateProfile
		if err := rows.Scan(&item.TemplateID, &item.DisplayName, &item.PlatformScope,
			&item.DraftYAML, &item.CurrentVersion, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("解析 Mihomo 模板列表失败: %w", err)
		}
		profiles = append(profiles, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历 Mihomo 模板列表失败: %w", err) }
	return profiles, nil
}

// GetVersionTx locks the profile row before reading an immutable version.
// Callers can keep this lock until their Apply transaction commits, preventing
// concurrent profile metadata changes or version deletion from racing an Apply.
func (r *TemplateProfileRepository) GetVersionTx(
	ctx context.Context,
	tx *sql.Tx,
	templateID string,
	version int,
) (*TemplateProfile, *TemplateProfileVersion, error) {
	templateID = strings.TrimSpace(templateID)
	if tx == nil || templateID == "" || version < 1 {
		return nil, nil, fmt.Errorf("模板事务、ID 或版本号无效")
	}
	var profile TemplateProfile
	if err := tx.QueryRowContext(ctx, `
		SELECT template_id, display_name, platform_scope, draft_yaml,
		       current_version, created_at, updated_at
		FROM mihomo_template_profiles
		WHERE template_id=$1
		FOR UPDATE
	`, templateID).Scan(
		&profile.TemplateID, &profile.DisplayName, &profile.PlatformScope,
		&profile.DraftYAML, &profile.CurrentVersion, &profile.CreatedAt, &profile.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrTemplateProfileNotFound
		}
		return nil, nil, fmt.Errorf("锁定 Mihomo 模板失败: %w", err)
	}
	var item TemplateProfileVersion
	if err := tx.QueryRowContext(ctx, `
		SELECT template_id, version, yaml_text, sha256, note, created_at
		FROM mihomo_template_profile_versions
		WHERE template_id=$1 AND version=$2
	`, templateID, version).Scan(
		&item.TemplateID, &item.Version, &item.YAML, &item.SHA256, &item.Note, &item.CreatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrTemplateVersionNotFound
		}
		return nil, nil, fmt.Errorf("读取 Mihomo 模板不可变版本失败: %w", err)
	}
	return &profile, &item, nil
}

func (r *TemplateProfileRepository) Get(ctx context.Context, templateID string) (*TemplateProfile, error) {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" { return nil, fmt.Errorf("模板 ID 不能为空") }
	var item TemplateProfile
	err := r.db.QueryRowContext(ctx, `
		SELECT template_id, display_name, platform_scope, draft_yaml,
		       current_version, created_at, updated_at
		FROM mihomo_template_profiles WHERE template_id=$1
	`, templateID).Scan(&item.TemplateID, &item.DisplayName, &item.PlatformScope,
		&item.DraftYAML, &item.CurrentVersion, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) { return nil, ErrTemplateProfileNotFound }
		return nil, fmt.Errorf("读取 Mihomo 模板失败: %w", err)
	}
	return &item, nil
}

func (r *TemplateProfileRepository) Create(ctx context.Context, item TemplateProfile) error {
	item.TemplateID = strings.TrimSpace(item.TemplateID)
	item.DisplayName = strings.TrimSpace(item.DisplayName)
	item.PlatformScope = strings.TrimSpace(item.PlatformScope)
	if item.TemplateID == "" || item.DisplayName == "" { return fmt.Errorf("模板 ID 和名称不能为空") }
	if item.PlatformScope == "" { item.PlatformScope = "any" }
	if item.PlatformScope != "any" && item.PlatformScope != "linux_container" && item.PlatformScope != "routeros_container" {
		return fmt.Errorf("模板平台范围无效")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO mihomo_template_profiles
		(template_id, display_name, platform_scope, draft_yaml, current_version, created_at, updated_at)
		VALUES ($1,$2,$3,$4,0,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)
	`, item.TemplateID, item.DisplayName, item.PlatformScope, item.DraftYAML)
	if err != nil { return fmt.Errorf("创建 Mihomo 模板失败: %w", err) }
	return nil
}

func (r *TemplateProfileRepository) UpdateMetadata(ctx context.Context, templateID, displayName, platformScope string) error {
	templateID, displayName, platformScope = strings.TrimSpace(templateID), strings.TrimSpace(displayName), strings.TrimSpace(platformScope)
	if templateID == "" || displayName == "" { return fmt.Errorf("模板 ID 和名称不能为空") }
	if platformScope != "any" && platformScope != "linux_container" && platformScope != "routeros_container" {
		return fmt.Errorf("模板平台范围无效")
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE mihomo_template_profiles SET display_name=$2, platform_scope=$3, updated_at=CURRENT_TIMESTAMP
		WHERE template_id=$1
	`, templateID, displayName, platformScope)
	if err != nil { return fmt.Errorf("更新 Mihomo 模板信息失败: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return err }
	if count == 0 { return ErrTemplateProfileNotFound }
	return nil
}

func (r *TemplateProfileRepository) SaveDraft(ctx context.Context, templateID, yamlText string) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE mihomo_template_profiles SET draft_yaml=$2, updated_at=CURRENT_TIMESTAMP
		WHERE template_id=$1
	`, strings.TrimSpace(templateID), yamlText)
	if err != nil { return fmt.Errorf("保存 Mihomo 模板草稿失败: %w", err) }
	count, err := result.RowsAffected()
	if err != nil { return err }
	if count == 0 { return ErrTemplateProfileNotFound }
	return nil
}

func (r *TemplateProfileRepository) Publish(ctx context.Context, templateID, yamlText, note string) (*TemplateProfileVersion, error) {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" || strings.TrimSpace(yamlText) == "" { return nil, fmt.Errorf("模板 ID 和发布内容不能为空") }
	hash := sha256.Sum256([]byte(yamlText))
	digest := hex.EncodeToString(hash[:])
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return nil, fmt.Errorf("启动模板发布事务失败: %w", err) }
	defer tx.Rollback()
	var current int
	if err := tx.QueryRowContext(ctx, `
		SELECT current_version FROM mihomo_template_profiles WHERE template_id=$1 FOR UPDATE
	`, templateID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) { return nil, ErrTemplateProfileNotFound }
		return nil, fmt.Errorf("锁定 Mihomo 模板失败: %w", err)
	}
	next := current + 1
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO mihomo_template_profile_versions
		(template_id, version, yaml_text, sha256, note, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, templateID, next, yamlText, digest, strings.TrimSpace(note), now); err != nil {
		return nil, fmt.Errorf("保存 Mihomo 模板不可变版本失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE mihomo_template_profiles
		SET draft_yaml=$2, current_version=$3, updated_at=$4 WHERE template_id=$1
	`, templateID, yamlText, next, now); err != nil {
		return nil, fmt.Errorf("更新 Mihomo 模板当前版本失败: %w", err)
	}
	if err := tx.Commit(); err != nil { return nil, fmt.Errorf("提交 Mihomo 模板发布事务失败: %w", err) }
	return &TemplateProfileVersion{TemplateID: templateID, Version: next, YAML: yamlText,
		SHA256: digest, Note: strings.TrimSpace(note), CreatedAt: now}, nil
}

// PublishDraft publishes the exact draft that the caller validated. The profile row
// lock prevents a concurrent draft update from being silently published after
// validation; a stale expectedDraft is rejected so the caller can re-read and
// revalidate the latest draft.
func (r *TemplateProfileRepository) PublishDraft(ctx context.Context, templateID, expectedDraft, note string) (*TemplateProfileVersion, error) {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" || strings.TrimSpace(expectedDraft) == "" {
		return nil, fmt.Errorf("模板 ID 和发布草稿不能为空")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("启动模板草稿发布事务失败: %w", err)
	}
	defer tx.Rollback()

	var current int
	var draftYAML string
	if err := tx.QueryRowContext(ctx, `
		SELECT current_version, draft_yaml
		FROM mihomo_template_profiles
		WHERE template_id=$1
		FOR UPDATE
	`, templateID).Scan(&current, &draftYAML); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTemplateProfileNotFound
		}
		return nil, fmt.Errorf("锁定 Mihomo 模板草稿失败: %w", err)
	}
	if draftYAML != expectedDraft {
		return nil, ErrTemplateDraftChanged
	}
	hash := sha256.Sum256([]byte(draftYAML))
	digest := hex.EncodeToString(hash[:])
	next := current + 1
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO mihomo_template_profile_versions
		(template_id, version, yaml_text, sha256, note, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, templateID, next, draftYAML, digest, strings.TrimSpace(note), now); err != nil {
		return nil, fmt.Errorf("保存 Mihomo 模板不可变版本失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE mihomo_template_profiles
		SET current_version=$2, updated_at=$3
		WHERE template_id=$1
	`, templateID, next, now); err != nil {
		return nil, fmt.Errorf("更新 Mihomo 模板当前版本失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交 Mihomo 模板草稿发布事务失败: %w", err)
	}
	return &TemplateProfileVersion{
		TemplateID: templateID, Version: next, YAML: draftYAML,
		SHA256: digest, Note: strings.TrimSpace(note), CreatedAt: now,
	}, nil
}

func (r *TemplateProfileRepository) ListVersions(ctx context.Context, templateID string) ([]TemplateProfileVersion, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT template_id, version, yaml_text, sha256, note, created_at
		FROM mihomo_template_profile_versions WHERE template_id=$1 ORDER BY version DESC
	`, strings.TrimSpace(templateID))
	if err != nil { return nil, fmt.Errorf("读取 Mihomo 模板版本列表失败: %w", err) }
	defer rows.Close()
	items := make([]TemplateProfileVersion, 0)
	for rows.Next() {
		var item TemplateProfileVersion
		if err := rows.Scan(&item.TemplateID, &item.Version, &item.YAML, &item.SHA256, &item.Note, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("解析 Mihomo 模板版本列表失败: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历 Mihomo 模板版本列表失败: %w", err) }
	return items, nil
}


// Bind writes a template-sourced device binding while holding the profile row
// lock. Delete/DeleteVersion take the same lock, so a binding cannot appear
// after their in-transaction usage check.
func (r *TemplateProfileRepository) Bind(ctx context.Context, machineCode, templateID string, version int, configSHA256 string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("启动模板设备绑定事务失败: %w", err)
	}
	defer tx.Rollback()
	if err := r.BindTx(ctx, tx, machineCode, templateID, version, configSHA256); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交模板设备绑定事务失败: %w", err)
	}
	return nil
}

// BindTx is the transaction-aware form used when node config and binding
// must be committed atomically by a higher-level Apply operation.
func (r *TemplateProfileRepository) BindTx(ctx context.Context, tx *sql.Tx, machineCode, templateID string, version int, configSHA256 string) error {
	machineCode = strings.TrimSpace(machineCode)
	templateID = strings.TrimSpace(templateID)
	configSHA256 = strings.TrimSpace(configSHA256)
	if machineCode == "" || len(machineCode) > 64 {
		return fmt.Errorf("Agent machine_code 无效")
	}
	if templateID == "" || version < 1 {
		return fmt.Errorf("模板 ID 或版本号无效")
	}
	decodedHash, err := hex.DecodeString(configSHA256)
	if err != nil || len(decodedHash) != sha256.Size || configSHA256 != strings.ToLower(configSHA256) {
		return fmt.Errorf("节点配置 SHA-256 无效")
	}
	var lockedID string
	if err := tx.QueryRowContext(ctx, `
		SELECT template_id FROM mihomo_template_profiles WHERE template_id=$1 FOR UPDATE
	`, templateID).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTemplateProfileNotFound
		}
		return fmt.Errorf("锁定 Mihomo 模板失败: %w", err)
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM mihomo_template_profile_versions
			WHERE template_id=$1 AND version=$2
		)
	`, templateID, version).Scan(&exists); err != nil {
		return fmt.Errorf("检查模板版本失败: %w", err)
	}
	if !exists {
		return ErrTemplateVersionNotFound
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO node_template_bindings
			(machine_code, template_id, template_version, config_sha256, source, updated_at)
		VALUES ($1,$2,$3,$4,'template',CURRENT_TIMESTAMP)
		ON CONFLICT(machine_code) DO UPDATE SET
			template_id=EXCLUDED.template_id,
			template_version=EXCLUDED.template_version,
			config_sha256=EXCLUDED.config_sha256,
			source='template',
			updated_at=EXCLUDED.updated_at
	`, machineCode, templateID, version, configSHA256); err != nil {
		return fmt.Errorf("保存模板设备绑定失败: %w", err)
	}
	return nil
}

// ApplyConfigTx records the previous config, replaces the approved YAML, and
// binds the device to the exact immutable Profile version in the caller's
// transaction. The caller must create the Apply V2 snapshot in this same
// transaction before invoking this method.
func (r *TemplateProfileRepository) ApplyConfigTx(
	ctx context.Context,
	tx *sql.Tx,
	machineCode, templateID string,
	version int,
	expectedYAML, candidateYAML string,
) error {
	machineCode = strings.TrimSpace(machineCode)
	templateID = strings.TrimSpace(templateID)
	if tx == nil || machineCode == "" || templateID == "" || version < 1 ||
		strings.TrimSpace(expectedYAML) == "" || strings.TrimSpace(candidateYAML) == "" {
		return fmt.Errorf("模板 Apply 事务参数无效")
	}
	var currentYAML string
	if err := tx.QueryRowContext(ctx, `
		SELECT yaml_text FROM node_configs WHERE machine_code=$1 FOR UPDATE
	`, machineCode).Scan(&currentYAML); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("Agent 尚无管理员批准的节点配置，拒绝覆盖")
		}
		return fmt.Errorf("锁定 Agent 当前配置失败: %w", err)
	}
	if currentYAML != expectedYAML {
		return fmt.Errorf("Agent 已批准配置在模板 Apply 期间发生变化；请重新加载后再试")
	}
	var previousVersion int
	var previousSource, previousTemplateID string
	if err := tx.QueryRowContext(ctx, `
		SELECT template_version, source, COALESCE(template_id,'')
		FROM node_template_bindings WHERE machine_code=$1 FOR UPDATE
	`, machineCode).Scan(&previousVersion, &previousSource, &previousTemplateID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("锁定 Agent 当前模板绑定失败: %w", err)
		}
		previousSource = "independent"
		previousVersion = 0
		previousTemplateID = ""
	}
	if strings.TrimSpace(previousSource) == "" {
		previousSource = "independent"
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO node_template_history(
			machine_code, previous_yaml, previous_template_version,
			previous_source, previous_template_id, created_at
		) VALUES($1,$2,$3,$4,$5,CURRENT_TIMESTAMP)
	`, machineCode, currentYAML, previousVersion, previousSource,
		nullableTemplateIDForProfile(previousSource, previousTemplateID)); err != nil {
		return fmt.Errorf("保存 Agent 原配置历史失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM node_template_history
		WHERE machine_code=$1 AND id NOT IN (
			SELECT id FROM node_template_history WHERE machine_code=$1
			ORDER BY id DESC LIMIT 20
		)
	`, machineCode); err != nil {
		return fmt.Errorf("清理 Agent 旧配置历史失败: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE node_configs SET yaml_text=$1, updated_at=CURRENT_TIMESTAMP
		WHERE machine_code=$2 AND yaml_text=$3
	`, candidateYAML, machineCode, expectedYAML)
	if err != nil {
		return fmt.Errorf("保存 Agent 模板候选配置失败: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("确认 Agent 模板候选配置写入结果失败: %w", err)
	}
	if updated != 1 {
		return fmt.Errorf("Agent 已批准配置在模板 Apply 期间发生变化；已取消本次操作")
	}
	digest := sha256.Sum256([]byte(candidateYAML))
	if err := r.BindTx(ctx, tx, machineCode, templateID, version, hex.EncodeToString(digest[:])); err != nil {
		return fmt.Errorf("保存 Agent 模板绑定失败: %w", err)
	}
	return nil
}

func nullableTemplateIDForProfile(source, templateID string) any {
	if strings.TrimSpace(source) != "template" || strings.TrimSpace(templateID) == "" {
		return nil
	}
	return strings.TrimSpace(templateID)
}

func (r *TemplateProfileRepository) DeleteVersion(ctx context.Context, templateID string, version int) error {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" || version < 1 { return fmt.Errorf("模板 ID 或版本号无效") }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return fmt.Errorf("启动模板版本删除事务失败: %w", err) }
	defer tx.Rollback()
	var current int
	if err := tx.QueryRowContext(ctx, `
		SELECT current_version FROM mihomo_template_profiles WHERE template_id=$1 FOR UPDATE
	`, templateID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) { return ErrTemplateProfileNotFound }
		return fmt.Errorf("锁定 Mihomo 模板失败: %w", err)
	}
	if current == version { return ErrTemplateVersionCurrent }
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM mihomo_template_profile_versions WHERE template_id=$1 AND version=$2)
	`, templateID, version).Scan(&exists); err != nil { return fmt.Errorf("检查模板版本失败: %w", err) }
	if !exists { return ErrTemplateVersionNotFound }
	var bound bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM node_template_bindings WHERE template_id=$1 AND template_version=$2 AND source='template')
	`, templateID, version).Scan(&bound); err != nil { return fmt.Errorf("检查模板版本绑定失败: %w", err) }
	if bound { return ErrTemplateVersionInUse }
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM mihomo_template_profile_versions WHERE template_id=$1 AND version=$2
	`, templateID, version); err != nil { return fmt.Errorf("删除 Mihomo 模板版本失败: %w", err) }
	return tx.Commit()
}

func (r *TemplateProfileRepository) Delete(ctx context.Context, templateID string) error {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" { return fmt.Errorf("模板 ID 不能为空") }
	if templateID == "default" { return ErrTemplateProfileDefault }
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil { return fmt.Errorf("启动模板删除事务失败: %w", err) }
	defer tx.Rollback()
	var lockedID string
	if err := tx.QueryRowContext(ctx, `
		SELECT template_id FROM mihomo_template_profiles WHERE template_id=$1 FOR UPDATE
	`, templateID).Scan(&lockedID); err != nil {
		if errors.Is(err, sql.ErrNoRows) { return ErrTemplateProfileNotFound }
		return fmt.Errorf("锁定 Mihomo 模板失败: %w", err)
	}
	var bound bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM node_template_bindings WHERE template_id=$1)
	`, templateID).Scan(&bound); err != nil { return fmt.Errorf("检查模板设备绑定失败: %w", err) }
	if bound { return ErrTemplateProfileInUse }
	if _, err := tx.ExecContext(ctx, `DELETE FROM mihomo_template_profile_versions WHERE template_id=$1`, templateID); err != nil {
		return fmt.Errorf("删除 Mihomo 模板历史版本失败: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mihomo_template_profiles WHERE template_id=$1`, templateID); err != nil {
		return fmt.Errorf("删除 Mihomo 模板失败: %w", err)
	}
	return tx.Commit()
}
