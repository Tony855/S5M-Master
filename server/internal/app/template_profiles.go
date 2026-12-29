package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	postgresstore "s5m-server/internal/persistence/postgres"
)

var mihomoTemplateIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func templateProfileID(r *http.Request) (string, bool) {
	id := strings.TrimSpace(r.PathValue("templateID"))
	return id, mihomoTemplateIDPattern.MatchString(id)
}

func writeTemplateProfileError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, postgresstore.ErrTemplateProfileNotFound),
		errors.Is(err, postgresstore.ErrTemplateVersionNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, postgresstore.ErrTemplateProfileDefault),
		errors.Is(err, postgresstore.ErrTemplateProfileInUse),
		errors.Is(err, postgresstore.ErrTemplateVersionInUse),
		errors.Is(err, postgresstore.ErrTemplateVersionCurrent),
		errors.Is(err, postgresstore.ErrTemplateDraftChanged):
		writeErr(w, http.StatusConflict, err.Error())
	case strings.Contains(strings.ToLower(err.Error()), "duplicate key"):
		writeErr(w, http.StatusConflict, "模板 ID 已存在")
	default:
		writeErr(w, http.StatusInternalServerError, "模板操作失败")
	}
}



// handleGetMihomoTemplateProfileNodes returns binding/drift information scoped
// to one Profile. Runtime platform is included so the administrator UI can
// filter eligible devices without guessing from host OS strings.
func (a *App) handleGetMihomoTemplateProfileNodes(w http.ResponseWriter, r *http.Request) {
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	profile, err := a.store.TemplateProfiles().Get(r.Context(), id)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取节点授权状态失败")
		return
	}
	type nodeState struct {
		MachineCode string `json:"machine_code"`
		TemplateID string `json:"template_id,omitempty"`
		TemplateVersion int `json:"template_version"`
		LatestVersion int `json:"latest_version"`
		ConfigSHA256 string `json:"config_sha256"`
		Source string `json:"source"`
		Status string `json:"status"`
		UpdatedAt string `json:"updated_at"`
		RuntimePlatform string `json:"runtime_platform"`
	}
	bindings := map[string]nodeState{}
	rows, err := a.store.db.QueryContext(r.Context(), `
		SELECT machine_code, COALESCE(template_id, ''), template_version,
		       config_sha256, source, updated_at
		FROM node_template_bindings
	`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取节点模板状态失败")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item nodeState
		if err := rows.Scan(&item.MachineCode, &item.TemplateID, &item.TemplateVersion,
			&item.ConfigSHA256, &item.Source, &item.UpdatedAt); err != nil {
			writeErr(w, http.StatusInternalServerError, "解析节点模板状态失败")
			return
		}
		bindings[item.MachineCode] = item
	}
	if err := rows.Err(); err != nil {
		writeErr(w, http.StatusInternalServerError, "遍历节点模板状态失败")
		return
	}
	codes := make([]string, 0)
	for key, value := range settings {
		if strings.HasPrefix(key, "agent_machine_") && value != "" && value != settings["agent_token"] {
			codes = append(codes, strings.TrimPrefix(key, "agent_machine_"))
		}
	}
	sort.Strings(codes)
	nodeConfigs, err := a.store.ListNodeConfigYAMLContext(r.Context(), codes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取节点配置以检查模板偏差失败")
		return
	}
	out := make([]nodeState, 0, len(codes))
	for _, code := range codes {
		item, exists := bindings[code]
		if !exists {
			item = nodeState{MachineCode: code, Source: "untracked", Status: "untracked"}
		}
		item.LatestVersion = profile.CurrentVersion
		if item.Source == "independent" {
			item.Status = "independent"
		} else if item.TemplateID != "" && item.TemplateID != id {
			item.Status = "other_template"
		} else if item.Source == "untracked" {
			item.Status = "untracked"
		} else if item.TemplateVersion < profile.CurrentVersion {
			item.Status = "outdated"
		} else {
			item.Status = "current"
		}
		if item.TemplateID == id && item.Source != "independent" && item.Source != "untracked" {
			if yamlText, found := nodeConfigs[code]; !found || hashConfig(yamlText) != item.ConfigSHA256 {
				item.Status = "drifted"
			}
		}
		var runtime struct {
			Platform string `json:"runtime_platform"`
		}
		if raw := strings.TrimSpace(settings["agent_status_"+code]); raw != "" {
			_ = json.Unmarshal([]byte(raw), &runtime)
		}
		item.RuntimePlatform = runtime.Platform
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"template_id": id, "platform_scope": profile.PlatformScope,
		"current_version": profile.CurrentVersion, "nodes": out,
	})
}

func (a *App) handleListMihomoTemplateProfiles(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.TemplateProfiles().List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取 Mihomo 模板列表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": items})
}

func (a *App) handleGetMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	item, err := a.store.TemplateProfiles().Get(r.Context(), id)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (a *App) handleCreateMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	var in struct {
		TemplateID string `json:"template_id"`
		DisplayName string `json:"display_name"`
		PlatformScope string `json:"platform_scope"`
		DraftYAML string `json:"draft_yaml"`
	}
	if err := decodeLimited(r, 2<<20, "2 MiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "模板创建请求无效或超过 2 MiB")
		return
	}
	in.TemplateID = strings.TrimSpace(in.TemplateID)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if !mihomoTemplateIDPattern.MatchString(in.TemplateID) {
		writeErr(w, http.StatusBadRequest, "模板 ID 必须为 1 至 64 位小写字母、数字、点、下划线或连字符，且以字母或数字开头")
		return
	}
	if in.DisplayName == "" || len([]rune(in.DisplayName)) > 128 {
		writeErr(w, http.StatusBadRequest, "模板名称不能为空且不得超过 128 个字符")
		return
	}
	if in.PlatformScope == "" { in.PlatformScope = "any" }
	if in.PlatformScope != "any" && in.PlatformScope != "linux_container" && in.PlatformScope != "routeros_container" {
		writeErr(w, http.StatusBadRequest, "模板平台范围无效")
		return
	}
	if strings.TrimSpace(in.DraftYAML) == "" {
		// A newly created profile must start from the same fail-closed baseline
		// as the built-in default profile, rather than opening as an empty editor.
		in.DraftYAML = defaultMihomoTemplate
	}
	if err := validateMihomoTemplate(in.DraftYAML); err != nil {
		writeErr(w, http.StatusBadRequest, "模板 YAML 无效: "+err.Error())
		return
	}
	err := a.store.TemplateProfiles().Create(r.Context(), postgresstore.TemplateProfile{
		TemplateID: in.TemplateID, DisplayName: in.DisplayName,
		PlatformScope: in.PlatformScope, DraftYAML: in.DraftYAML,
	})
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	item, err := a.store.TemplateProfiles().Get(r.Context(), in.TemplateID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "模板已创建，但读取模板信息失败")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (a *App) handleUpdateMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	var in struct {
		DisplayName string `json:"display_name"`
		PlatformScope string `json:"platform_scope"`
	}
	if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "模板信息请求 JSON 无效")
		return
	}
	if err := a.store.TemplateProfiles().UpdateMetadata(r.Context(), id, in.DisplayName, in.PlatformScope); err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	item, err := a.store.TemplateProfiles().Get(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "模板信息已更新，但读取结果失败")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (a *App) handleDeleteMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	if err := a.store.TemplateProfiles().Delete(r.Context(), id); err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template_id": id, "message": "模板已删除"})
}

func (a *App) handleSaveMihomoTemplateProfileDraft(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	var in struct { YAML string `json:"yaml"` }
	if err := decodeLimited(r, 2<<20, "2 MiB", &in); err != nil {
		writeErr(w, http.StatusBadRequest, "模板草稿请求 JSON 无效或超过 2 MiB")
		return
	}
	if err := validateMihomoTemplate(in.YAML); err != nil {
		writeErr(w, http.StatusBadRequest, "模板 YAML 无效: "+err.Error())
		return
	}
	if err := a.store.TemplateProfiles().SaveDraft(r.Context(), id, in.YAML); err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template_id": id, "message": "模板草稿已保存；尚未发布，也不会覆盖任何节点"})
}

func (a *App) handlePublishMihomoTemplateProfile(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	var in struct { Note string `json:"note"` }
	if r.Body != nil {
		if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
			writeErr(w, http.StatusBadRequest, "模板发布请求 JSON 无效")
			return
		}
	}
	item, err := a.store.TemplateProfiles().Get(r.Context(), id)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	if err := validateMihomoTemplate(item.DraftYAML); err != nil {
		writeErr(w, http.StatusBadRequest, "请先保存有效模板草稿: "+err.Error())
		return
	}
	version, err := a.store.TemplateProfiles().PublishDraft(r.Context(), id, item.DraftYAML, in.Note)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (a *App) handleListMihomoTemplateProfileVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	items, err := a.store.TemplateProfiles().ListVersions(r.Context(), id)
	if err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template_id": id, "versions": items})
}

func (a *App) handleDeleteMihomoTemplateProfileVersion(w http.ResponseWriter, r *http.Request) {
	unlock, ok := lockRequestContext(w, r, &a.configPublishMu, "等待模板生命周期锁超时")
	if !ok { return }
	defer unlock()
	id, ok := templateProfileID(r)
	if !ok {
		writeErr(w, http.StatusBadRequest, "模板 ID 格式无效")
		return
	}
	version, err := strconv.Atoi(strings.TrimSpace(r.PathValue("version")))
	if err != nil || version < 1 {
		writeErr(w, http.StatusBadRequest, "模板版本号无效")
		return
	}
	if err := a.store.TemplateProfiles().DeleteVersion(r.Context(), id, version); err != nil {
		writeTemplateProfileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template_id": id, "version": version, "message": "模板历史版本已删除"})
}
