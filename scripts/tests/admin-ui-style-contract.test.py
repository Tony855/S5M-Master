#!/usr/bin/env python3
"""Static contract tests for the S5M admin UI stylesheet baseline."""
from html.parser import HTMLParser
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[2]
CSS_PATH = ROOT / "server/web/app.css"
HTML_PATH = ROOT / "server/web/index.html"
THEME_CSS_PATH = ROOT / "server/web/admin-theme.css"

css = CSS_PATH.read_text(encoding="utf-8")
theme_css = THEME_CSS_PATH.read_text(encoding="utf-8")
html = HTML_PATH.read_text(encoding="utf-8")

def extract_css_blocks(source: str, prefix: str) -> list[str]:
    """Return complete balanced CSS blocks beginning with a selector or at-rule prefix."""
    blocks = []
    offset = 0
    while True:
        start = source.find(prefix, offset)
        if start < 0:
            break
        opening = source.find("{", start + len(prefix))
        if opening < 0:
            break
        depth = 1
        cursor = opening + 1
        while cursor < len(source) and depth:
            if source[cursor] == "{":
                depth += 1
            elif source[cursor] == "}":
                depth -= 1
            cursor += 1
        if depth == 0:
            blocks.append(source[opening + 1:cursor - 1])
            offset = cursor
        else:
            break
    return blocks


# Theme tokens must have one authoritative declaration, not late overrides.
assert len(re.findall(r"(?m)^\s*:root\s*\{", css)) == 0, "base design tokens must not be duplicated in app.css"
assert len(re.findall(r"(?m)^\s*:root\s*\{", theme_css)) == 1, "admin-theme.css must own the single base design-token block"
for token in (
    "--brand:", "--brand-strong:", "--brand-soft:", "--bg:", "--surface:",
    "--surface-muted:", "--text:", "--sub:", "--border:", "--success:",
    "--danger:", "--warning:", "--shadow:", "--radius:",
):
    assert token in theme_css, f"missing design token in authoritative theme file: {token}"

# Keyboard focus and reduced-motion preferences are global contracts.
assert ":focus-visible" in css, "keyboard focus indicator is missing"
assert ".admin-user-text" not in css and "admin-user-text" not in html, "unused administrator text markup/styles must not leave contradictory hidden/visible declarations"
assert len(re.findall(r"(?m)^\s*\.admin-avatar\s*\{", css)) == 1, "administrator avatar must have one authoritative desktop base rule"
assert re.search(r"@media\(max-width:760px\)[\s\S]*?\.admin-avatar\{width:32px;height:32px;border-radius:9px\}", css), "mobile administrator avatar must retain its compact 32px dimensions"
assert re.search(r"(?m)^\.admin-avatar\{width:36px;height:36px;", theme_css), "late-loaded desktop theme must restore the 36px administrator avatar"
assert re.search(r"@media\(max-width:760px\)\{\.admin-avatar\{width:32px;height:32px;border-radius:9px\}", theme_css), "late-loaded mobile theme must retain the compact 32px administrator avatar"
assert theme_css.count(".instance-summary-secondary{") == 1, "device summary grid must not redeclare the unchanged two-column mobile layout"
assert ".instance-actions .el-button{min-height:34px}" in theme_css, "mobile device actions must retain their 34px minimum height"
assert ".instance-actions .el-button{width:100%;min-height:34px}" not in theme_css, "mobile device actions must not redundantly redeclare the base full width"
assert "@media (prefers-reduced-motion: reduce)" in css, "reduced-motion support is missing"

# Verify the served HTML still loads the stylesheet and application bundle.
assert re.search(r'<link\s+rel="stylesheet"\s+href="/app\.css"', html)
assert re.search(r'<script[^>]+src="/app\.js"', html), "admin app bundle reference is missing"

# Catch accidental unbalanced CSS blocks after stylesheet edits.
without_comments = re.sub(r"/\*[\s\S]*?\*/", "", css)
depth = 0
for offset, char in enumerate(without_comments):
    if char == "{":
        depth += 1
    elif char == "}":
        depth -= 1
        assert depth >= 0, f"unexpected closing brace near character {offset}"
assert depth == 0, "unclosed CSS block"

# Application-shell accessibility and truthful connection-state presentation.
assert 'aria-label="后台主导航"' in html, "primary navigation needs an accessible label"
assert 'aria-label="后台内容区域"' in html, "main content needs an accessible label"
assert 'aria-live="polite"' in html, "realtime connection state should be announced politely"
assert re.search(r"\.topbar-dot\s*\{[^}]*background:\s*#98a2b3", css), "disconnected/unknown status must be neutral"
assert re.search(r"\.topbar-dot\.realtime-online\s*\{[^}]*background:\s*#16a34a", css), "connected state must be explicitly green"
assert re.search(r"\.aside\s*\{[^}]*border-right:\s*0", css), "mobile sidebar must remove the desktop divider"
assert ".aside .el-menu" in css and "overflow-x:auto" in css, "mobile navigation must remain horizontally scrollable"
assert ".aside .el-menu{display:flex;overflow-x:auto;gap:4px;padding:0 8px 8px" not in css, "shadowed early mobile navigation declaration must not return"
assert "flex-flow: row nowrap;" in css and "scrollbar-width: thin;" in css, "the authoritative mobile navigation rule must retain single-row scrolling and compact scrollbar"

# The late-loaded theme stylesheet must not restore a fixed desktop sidebar on phones.
assert any(re.search(r"\.layout\{width:100%;min-width:0;flex-direction:column\}", block) for block in extract_css_blocks(theme_css, "@media(max-width:760px)")), "mobile theme must preserve the stacked application shell"
assert ".aside{width:100%!important;min-width:0;flex:0 0 auto!important" in theme_css, "mobile theme must let the sidebar span the viewport instead of retaining its desktop width"
assert ".main{width:100%;min-width:0;flex:1 1 auto}" in theme_css, "mobile theme must keep the main content full width"

# Desktop and mobile dashboard shell sizing must be owned by the final cascade rules.
assert ".top-bar{min-height:64px;margin:0 0 28px" in theme_css, "late-loaded desktop theme must not shrink the dashboard top bar below 64px"
assert ".top-bar{min-height:56px;margin-bottom:16px" in theme_css, "late-loaded mobile theme must retain the 56px dashboard top bar"
assert '.top-bar{display:flex;align-items:center;justify-content:space-between;gap:16px;min-height:64px' in css, "desktop dashboard top bar must retain its 64px minimum height"
assert '.stat-card{position:relative;overflow:hidden;padding:22px;}' in css, "desktop dashboard cards must retain 22px padding"
assert '.logo{font-size:20px;letter-spacing:-.7px;padding-top:28px}' in css, "desktop logo top spacing must remain explicit"
assert '.top-bar{min-height:56px;padding:8px 10px;margin-bottom:16px' in css, "mobile dashboard top bar must retain its authoritative sizing"
assert '.logo{padding:13px 16px 10px}' in css, "mobile logo must retain its authoritative padding"
assert '.logo{display:flex;align-items:center;gap:12px;padding:28px 22px 22px;' in theme_css, "late-loaded desktop theme must preserve the desktop logo spacing"
assert '.logo{padding:13px 16px 10px}' in theme_css, "late-loaded mobile theme must preserve the mobile logo spacing"
assert '.stat-card{padding:14px 13px;border-radius:13px}' in css, "mobile dashboard cards must retain compact padding"
assert '.stat-value{font-size:clamp(19px,5.6vw,24px)' in css, "mobile dashboard metric values must use responsive sizing"
for obsolete in (
    '.logo{padding:13px 16px;font-size:16px;border-bottom:0}',
    '.top-bar{margin-bottom:18px;padding-bottom:12px;min-height:42px}',
    '.stat-card{padding:15px}.stat-title{margin-bottom:10px}.stat-value{font-size:22px}',
):
    assert obsolete not in css, f"shadowed mobile dashboard declarations must be removed: {obsolete}"

# Dashboard metric sections keep node health separate from traffic telemetry.
assert 'aria-labelledby="dashboard-node-metrics-title"' in html, "node metric section is missing"
assert 'aria-labelledby="dashboard-traffic-metrics-title"' in html, "traffic metric section is missing"
assert 'dashboard-node-metrics' in html and 'dashboard-traffic-metrics' in html, "dashboard metric groups are missing"
assert re.search(r"\.dashboard-metric-grid\s*\{[^}]*grid-template-columns:\s*repeat\(3,\s*minmax\(0,1fr\)\)", css), "dashboard desktop metric grid is missing"
assert re.search(r"@media\s*\(max-width:\s*380px\)[^{]*\{[^}]*\.dashboard-metric-grid\s*\{[^}]*grid-template-columns:\s*minmax\(0,1fr\)", css), "dashboard narrow mobile layout is missing"

# Proxy group filters are native keyboard-operable buttons with an exposed selected state.
assert 'role="group" aria-label="代理节点分组筛选"' in html, "proxy group filters need an accessible group label"
assert 'class="group-tab"' in html and ':aria-pressed="activeGroup ===' in html, "proxy group filters must expose their selected state"
assert '<button type="button" class="group-tab' in html, "proxy group filters must be native buttons"
assert 'aria-label="代理节点列表"' in html, "desktop proxy table needs an accessible label"
assert 'role="region" aria-label="已选代理批量操作"' in html, "bulk proxy actions need a region label"
assert re.search(r"\.group-tab\s*\{[^}]*min-height:\s*40px", css), "proxy filter tabs need a usable touch target"
assert ".group-tab{min-height:40px;padding:7px 12px" in theme_css, "theme desktop/tablet proxy filters must retain 40px minimum height"
assert ".group-tab{min-height:40px;padding:6px 9px" in theme_css, "theme mobile proxy filters must retain 40px minimum height"
for obsolete in (".group-tab{min-height:36px", ".group-tab{min-height:34px", ".group-tab{min-height:32px"):
    assert obsolete not in theme_css, f"theme stylesheet must not shrink proxy filter touch targets: {obsolete}"
assert ".group-tab{min-height:36px;border-radius:8px;background:#f4f6fa;color:#65738a}" not in theme_css, "shadowed legacy proxy filter base rule must be removed"


# Proxy editor and import dialogs retain their bindings while exposing responsive structure.
assert 'class="proxy-editor-dialog"' in html, "proxy editor dialog needs a scoped layout hook"
assert 'class="proxy-editor-form"' in html, "proxy editor form needs a scoped responsive layout hook"
assert 'class="proxy-json-input"' in html and 'proxy-field-help' in html, "advanced JSON field and help text need dedicated styling hooks"
assert 'class="proxy-import-dialog"' in html and 'class="proxy-import-tabs"' in html, "proxy import dialog needs scoped layout hooks"
assert 'class="proxy-import-file"' in html and 'aria-label="选择代理导入文件"' in html, "file upload control needs an accessible label"
assert 'proxy-import-security-note' in html, "import flow must warn that source data can contain credentials"
assert re.search(r"\.proxy-editor-dialog \.el-dialog__body,\s*\.proxy-import-dialog \.el-dialog__body\s*\{[^}]*max-height:", css), "proxy dialogs need bounded scrollable bodies"
assert "@media(max-width:600px)" in css and ".proxy-editor-form .el-form-item{display:block" in css, "proxy editor labels must stack on narrow screens"
assert re.search(r"\.proxy-json-input textarea[^}]*font-family:\s*ui-monospace", css), "advanced JSON editor needs a monospace font"


# Agent device management uses an accessible, responsive table-based workspace.
assert 'class="agent-device-table"' in html and 'aria-label="Agent 设备列表"' in html, "Agent device table needs an accessible label"
assert 'class="agent-workspace-filters"' in html and 'v-model="agentSearch"' in html, "Agent workspace search must remain available"
assert 'v-model="agentStatusFilter"' in html, "Agent workspace status filter must remain available"
for heading in ("设备名称", "机器码", "授权状态", "连接状态", "配置状态"):
    assert heading in html, f"Agent device table column is missing: {heading}"
for section in ("设备信息", "授权详情", "连接详情", "配置详情"):
    assert section in html, f"Selected-device detail section is missing: {section}"
assert 'aria-label="当前设备代理模式"' in html, "per-device proxy mode selector needs an accessible label"
assert 'role="group" aria-label="SmartDNS 管理"' not in html, "obsolete SmartDNS controls must be removed"
assert "agent-workspace-grid" in theme_css and "@media(max-width:760px)" in theme_css, "Agent workspace must provide a responsive mobile layout"
assert "agent-device-table{min-width:660px}" in theme_css, "Agent table must remain horizontally scrollable on phones"
assert 'agentSessionHistory' in html and '设备状态历史及操作结果' in html, "workspace must expose current-session status and operation history"


# Per-node YAML configuration controls retain accessible labels and mobile layouts.
assert 'class="config-node-selector" role="group" aria-label="选择配置目标节点"' in html, "configuration target selector needs an accessible group"
assert 'aria-label="当前配置节点"' in html, "selected configuration node needs an accessible label"
assert 'class="node-config-toolbar" role="group"' in html, "node config refresh controls need a semantic group"
assert 'class="config-network-grid" role="group" aria-label="基础网络设置"' in html, "basic network settings need a semantic group"
assert 'class="node-yaml-editor" aria-label="当前节点完整 Mihomo YAML 配置"' in html, "node YAML editor needs an accessible label"
assert 'class="smartdns-yaml-editor"' not in html, "obsolete SmartDNS YAML editor must be removed"
assert 'role="group" aria-label="SmartDNS 运行状态详情"' not in html, "obsolete SmartDNS status summary must be removed"
assert 'role="group" aria-label="节点配置保存与策略复核操作"' in html, "node config save and sync actions need a semantic group"
assert 'role="group" aria-label="SmartDNS 配置操作"' not in html, "obsolete SmartDNS actions must be removed"
assert '@media(max-width:600px)' in css and '.config-node-selector{display:grid!important' in css, "node selector must stack on mobile"
assert '@media(max-width:600px)' in css and '.node-config-actions{display:grid!important' in css, "node config actions must stack on mobile"
assert '.config-node-selector{display:flex;gap:10px;align-items:center;flex-wrap:wrap}' in css, "desktop configuration target selector must remain horizontal"
assert '.config-node-select{flex:1 1 240px;min-width:240px}' in css, "desktop configuration target select must retain its readable minimum width"
assert '.node-config-toolbar{display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin:14px 0}' in css, "desktop configuration toolbar must remain horizontal"
assert '.node-config-actions{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-top:16px}' in css, "desktop configuration actions must remain horizontal"
assert re.search(r"@media\(max-width:600px\)\{[^}]*\.config-node-selector\{display:grid!important", css), "mobile configuration selector override must remain breakpoint-scoped"
assert re.search(r"@media\(max-width:600px\)\{[\s\S]*?\.node-config-actions\{display:grid!important", css), "mobile configuration action stacking must remain breakpoint-scoped"
toolbar_button_rules = re.findall(r"\.node-config-toolbar>\.el-button\s*\{([^}]*)\}", css)
assert len(toolbar_button_rules) == 2, "node config toolbar must keep one base mobile sizing rule and one later width-only override"
assert sum("min-height:40px" in rule for rule in toolbar_button_rules) == 1, "node config toolbar min-height must not be redundantly redeclared"
assert sum("width:100%" in rule for rule in toolbar_button_rules) == 1, "mobile node config toolbar width must have one authoritative declaration"
assert '.node-yaml-editor textarea{min-height:360px}' in css, "node YAML editor needs a readable minimum height"
assert '.config-dns-input,.node-yaml-editor,.node-yaml-editor textarea,.node-yaml-editor textarea' not in css, "node YAML textarea selector must not be duplicated in a selector group"
assert '.machine-proxy-mode,.instance-identity-top{' not in css, "instance identity selector must not be repeated in the shared selector group"


# System operations expose navigable logs and clearly grouped destructive/maintenance actions.
assert 'class="system-log-viewer" role="region" aria-label="最近 100 行 S5M 系统日志" tabindex="0"' in html, "system log viewer needs a keyboard-accessible region"
assert 'class="backup-actions" role="group" aria-label="数据库备份与恢复操作"' in html, "backup and restore actions need a semantic group"
assert 'aria-label="选择用于恢复的 PostgreSQL 数据库备份文件"' in html, "database restore file input needs an accessible label"
assert "main-mihomo-status-grid" not in html and "main-mihomo-actions" not in html, "controller-local Mihomo dashboard must be removed"
assert "main-mihomo-status-grid" not in css and "main-mihomo-actions" not in css, "controller-local Mihomo dashboard styles must be removed"
assert '@media(max-width:600px)' in css and '.backup-actions{display:grid!important' in css, "backup controls must stack on mobile"
assert '.system-log-viewer:focus-visible' in css, "system log viewer needs a visible keyboard focus state"


# Repeated static inline styles are represented by shared semantic classes.
assert html.count('class="admin-retry-action"') == 5, "retry action spacing should use one shared class"
assert html.count('class="proxy-field-full-width"') == 4, "proxy editor full-width controls should use a shared class"
assert html.count("node-config-load-state") == 2, "node config loading/error states should use a shared class"
assert html.count("node-config-spaced") == 2, "node config explanatory sections should use a shared class"
assert ".admin-retry-action{margin-top:10px}" in css, "shared retry spacing class is missing"
assert ".proxy-field-full-width{width:100%}" in css, "shared proxy control width class is missing"
assert ".node-config-load-state{margin:10px 0}" in css, "shared node config state spacing class is missing"
assert ".node-config-spaced{margin-top:10px}" in css, "shared node config spacing class is missing"

# Agent device management: desktop/tablet two-column workspace and mobile stacked panels.
assert ".agent-workspace-grid{display:grid;grid-template-columns:minmax(0,1.08fr) minmax(420px,.92fr)" in theme_css, "desktop device workspace must retain its list/detail columns"
assert "@media(max-width:1100px){.agent-workspace-grid{grid-template-columns:minmax(0,1fr)}" in theme_css, "tablet device workspace must stack list and detail"
assert ".agent-workspace-filters{display:flex;align-items:center" in theme_css, "desktop/tablet device filters must remain horizontal"
assert "@media(max-width:760px){" in theme_css and ".agent-workspace-filters{display:grid;grid-template-columns:minmax(0,1fr) minmax(112px,.7fr)" in theme_css, "mobile device filters must use the compact grid"
assert ".agent-device-table-wrap,.agent-history-table-wrap{width:100%;min-width:0;overflow:auto}" in theme_css, "device and history tables must scroll inside shrinkable wrappers"
assert ".agent-device-table{min-width:660px}" in theme_css and ".agent-history-table{min-width:560px}" in theme_css, "mobile tables must retain readable minimum widths inside their scroll wrappers"
assert ".agent-detail-sections{grid-template-columns:repeat(2,minmax(0,1fr))}" in theme_css, "desktop/tablet device details must use two columns"
assert ".agent-detail-sections{grid-template-columns:minmax(0,1fr)}" in theme_css, "mobile device details must stack"
assert ".agent-detail-actions{display:flex;flex-wrap:wrap" in theme_css and ".agent-detail-actions{display:grid;grid-template-columns:repeat(2,minmax(0,1fr))}" in theme_css, "device actions must have separate desktop and mobile layouts"

# System operations: log viewer has distinct desktop/mobile height limits and wraps long lines.
assert ".system-log-viewer{max-height:55vh;min-height:180px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere" in css, "desktop system log viewer must be bounded and wrap long lines"
assert ".system-log-viewer{max-height:45dvh!important;min-height:160px!important" in css, "mobile system log viewer must use viewport-relative height"
assert ".system-log-viewer:focus-visible" in css, "system log viewer keyboard focus treatment must remain present"

# Proxy bulk controls: horizontal desktop layout and full-width mobile controls.
assert ".proxy-bulk-controls{display:flex;align-items:center;gap:10px" in theme_css, "desktop proxy bulk controls must remain horizontal"
assert ".proxy-bulk-agent-select{min-width:260px}" in css, "desktop proxy Agent selector must retain its readable minimum width"
assert ".proxy-bulk-controls{align-items:stretch" in theme_css, "mobile proxy bulk controls must stretch their children"
assert re.search(r"\.docker-controls\s*\{\s*display:flex;\s*flex-direction:column;\s*align-items:stretch;\s*gap:10px", css), "mobile docker/proxy bulk controls must stack vertically"
assert ".proxy-bulk-agent-select{width:100%;min-width:0}" in css, "mobile proxy Agent selector must release desktop width constraints"
assert re.search(r"\.docker-controls\s+\.el-select\s*,\s*\.docker-controls\s+\.el-button\s*\{", css), "mobile bulk controls must size selectors and buttons to the available row"

# Template workspace: three summary columns and separate desktop/mobile action layouts.
assert ".template-summary-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr))" in css, "desktop template summary must retain three metric columns"
assert ".template-summary-grid>div{display:flex;flex-direction:column" in css, "template summary cards must retain their content hierarchy"
assert ".template-action-row,.template-version-actions,.template-node-toolbar{display:flex;align-items:center" in css, "desktop template actions and toolbars must remain horizontal"
assert "@media(max-width:680px){" in css and ".template-summary-grid>div{padding:9px}" in css, "mobile template summary cards must use compact padding"
assert re.search(r"\.template-action-row\s*\{[^}]*display:grid;[^}]*grid-template-columns:minmax\(0,1fr\)", css), "mobile template primary actions must stack"
assert ".template-action-row>.el-button{width:100%;min-height:40px}" in css, "mobile template primary actions must remain full width with touch-friendly height"
assert ".template-version-row,.template-node-row{align-items:stretch;flex-direction:column" in css, "mobile template cards must stack their content"
assert ".template-version-actions{display:grid;grid-template-columns:minmax(0,1fr);width:100%}" in css, "mobile template version actions must stack"
assert ".template-version-actions>.el-button{width:100%;min-height:38px" in css, "mobile template version actions must retain touch height"

# Reduced-motion and workspace sizing contracts remain explicit.
assert len(re.findall(r"@media\s*\(prefers-reduced-motion:\s*reduce\)", css)) == 1, "app reduced-motion rules should remain consolidated"
assert len(re.findall(r"@media\s*\(prefers-reduced-motion:\s*reduce\)", theme_css)) == 1, "theme reduced-motion rules should be consolidated"
for selector in (".config-network-grid", ".config-network-card-heading", ".config-network-card-hint", ".dns-resolver-grid", ".dns-settings-label", ".dns-settings-actions"):
    assert selector in css, f"extracted static layout class is missing: {selector}"
assert 'style="margin:0;padding:14px;background:var(--panel,rgba(127,127,127,.06));"' not in html, "repeated network-card layout must not remain inline"
assert 'style="display:flex;justify-content:space-between;align-items:center;gap:12px;"' not in html, "repeated network-card heading layout must not remain inline"
assert 'style="display:block;font-weight:600;margin-bottom:8px;"' not in html, "DNS field labels must use the shared class"
assert "animation-duration: .01ms !important" in css and "transition-duration: .01ms !important" in css, "global reduced-motion overrides must remain intact"
assert "agent-workspace-grid" in theme_css and "agent-device-table-wrap" in theme_css, "Agent workspace layout and bounded table wrapper styles must remain present"
assert "agent-detail-sections" in theme_css and "agent-history-table-wrap" in theme_css, "Agent detail and history layout styles must remain present"


# Responsive breakpoint contracts: keep tablet, compact-phone, and narrow-phone layouts distinct.
assert ".backup-actions>.el-button,.backup-actions>label.el-button;\\n@media" not in css, "orphaned backup selector must not remain before the mobile media query"
assert not re.search(r"@media\s*\([^)]*\)\s*\{\s*\}", css), "empty media queries should be removed"
assert "@media(min-width:761px) and (max-width:1100px){.aside{width:218px!important;flex:0 0 218px}}" in theme_css, "tablet sidebar width must override the desktop theme width"
assert '@media(max-width:1100px){.dashboard-metric-grid{grid-template-columns:repeat(2,minmax(0,1fr))}}' in css, "dashboard metrics must use two columns at tablet widths"
assert '@media(max-width:380px){.dashboard-metric-grid{grid-template-columns:minmax(0,1fr)}}' in css, "dashboard metrics must collapse to one column on narrow phones"
# The later mobile main rule owns all padding sides, so earlier same-breakpoint padding overrides are dead declarations.
assert '.main{width:100%;padding:14px 12px calc(28px + env(safe-area-inset-bottom));overflow-x:hidden;overflow-y:visible}' in css, "mobile main container must keep the authoritative safe-area padding"
assert '.main{padding:16px 12px 28px}' not in css, "shadowed mobile main padding shorthand must be removed"
assert '.main{padding-top:14px}' not in css, "shadowed mobile main top padding must be removed"
assert '.proxy-editor-dialog .el-dialog__body,' in css and 'max-height:calc(100dvh - 190px)' in css, "proxy dialogs must fit within mobile viewport height"


# UI-only template changes must preserve critical Vue bindings and business event handlers.
for binding in (
    'v-model="proxyForm.extra_json"',
    '@click="saveProxy"',
    '@click="importProxies"',
    '@change="handleFileUpload"',
    '@click="safeCopy(selectedAgent.code)"',
    '@click="loadSystemLogs"',
    '@change="restoreBackup"',
    '@input="syncConfigQuickSettingsFromYaml"',
    'v-model="selectedConfigNode"',
):
    assert binding in html, f"Critical Vue binding must remain unchanged: {binding}"


# The database restore picker must remain keyboard reachable inside its visible label.
assert 'class="backup-file-input-visually-hidden" type="file"' in html, "restore file picker must use a visually-hidden, focusable input"
assert 'aria-label="选择用于恢复的 PostgreSQL 数据库备份文件"' in html, "restore file picker needs an accessible name"
assert 'style="display:none;"' not in html[html.find('aria-label="选择用于恢复的 PostgreSQL 数据库备份文件"')-120:html.find('aria-label="选择用于恢复的 PostgreSQL 数据库备份文件"')+260], "restore file picker must not be removed from keyboard navigation"
assert '.backup-actions>label.el-button:focus-within' in css, "restore picker label needs a visible focus indicator"


# Proxy table and mobile cards must expose useful named regions to assistive technology.
assert 'class="proxy-table-region" role="region" aria-label="代理节点列表" tabindex="0"' in html, "desktop proxy table needs a named keyboard-scrollable region"
assert 'class="proxy-mobile-card" role="group" :aria-label="\'代理 \' + item.name"' in html, "mobile proxy cards need a named group role"
assert '.proxy-table-region:focus-visible' in css, "desktop proxy table region needs a visible focus indicator"
# The late-loaded theme owns proxy-card presentation; app.css keeps only the desktop hide state and shared row typography.
assert '.proxy-mobile-card{display:none}' in css, "base proxy card rule must only own its desktop hidden state"
assert '.proxy-mobile-row{font-size:13px}' in css, "base proxy row must retain shared typography without obsolete flex layout"
assert '.proxy-mobile-card{display:none;background:' not in css, "base proxy card must not duplicate theme-owned presentation"
assert '.proxy-mobile-row{display:flex;gap:10px;margin-bottom:9px;font-size:13px}' not in css, "obsolete flex-row spacing must not leak into mobile grid rows"
assert '.proxy-mobile-label{color:var(--sub);width:78px;flex-shrink:0}' not in css, "obsolete fixed label width must not conflict with the mobile grid"
assert '.proxy-mobile-value{color:var(--text);overflow-wrap:anywhere;flex:1}' not in css, "obsolete flex value sizing must not conflict with the mobile grid"
assert '.proxy-mobile-card{margin:10px 0;padding:14px;border:1px solid var(--theme-border,var(--border))' in theme_css, "theme layer must own proxy card presentation"
assert '.proxy-mobile-row{display:grid;grid-template-columns:minmax(88px, .38fr) minmax(0,1fr);gap:12px;padding:7px 0' in theme_css, "theme layer must own proxy row grid layout"
assert '.proxy-mobile-label{color:var(--theme-sub,var(--sub));font-size:12px}' in theme_css, "theme layer must own mobile proxy label typography"
assert '.proxy-mobile-value{min-width:0;color:var(--theme-text,var(--text));font-size:13px;overflow-wrap:anywhere}' in theme_css, "theme layer must own shrinkable mobile proxy values"


# Static HTML attribute integrity: Vue :class bindings are allowed, duplicate plain class attributes are not.
for tag in re.findall(r"<[^>]+>", html, re.DOTALL):
    static_class_attrs = re.findall(r"(?<![:\w-])class\s*=", tag)
    assert len(static_class_attrs) <= 1, f"duplicate static class attributes in tag: {tag[:240]}"


class DuplicateAttributeParser(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=False)
        self.duplicates = []

    def _check_attributes(self, tag, attrs):
        names = [name.lower() for name, _ in attrs]
        repeated = sorted({name for name in names if names.count(name) > 1})
        if repeated:
            self.duplicates.append((tag, repeated))

    def handle_starttag(self, tag, attrs):
        self._check_attributes(tag, attrs)

    def handle_startendtag(self, tag, attrs):
        self._check_attributes(tag, attrs)


attribute_parser = DuplicateAttributeParser()
attribute_parser.feed(html)
assert not attribute_parser.duplicates, (
    f"duplicate HTML/Vue attributes found: {attribute_parser.duplicates[:10]}"
)

class SelfClosingComponentParser(HTMLParser):
    """Detect custom/Vue components written with HTML-invalid self-closing syntax."""
    VOID_ELEMENTS = {
        "area", "base", "br", "col", "embed", "hr", "img", "input",
        "link", "meta", "param", "source", "track", "wbr",
    }

    def __init__(self):
        super().__init__(convert_charrefs=False)
        self.invalid_self_closing = []

    def handle_startendtag(self, tag, attrs):
        normalized = tag.lower()
        if normalized not in self.VOID_ELEMENTS:
            self.invalid_self_closing.append(normalized)


self_closing_parser = SelfClosingComponentParser()
self_closing_parser.feed(html)
assert not self_closing_parser.invalid_self_closing, (
    "in-DOM Vue template must use explicit closing tags for all non-void elements; "
    f"found self-closing custom/components: {self_closing_parser.invalid_self_closing[:20]}"
)

# Secondary text tokens must satisfy WCAG AA for normal-size text on both theme surface families.
assert "--theme-sub:#657287" in theme_css
assert "--theme-sub:#c0ccdd" in theme_css
assert "--theme-sub:#657168" in theme_css
assert "--theme-sub:#587188" in theme_css

# Source-routing helper copy must use the semantic text token, never the muted surface token.
assert ".agent-source-pool-row small{color:var(--theme-sub,var(--sub))}" in theme_css
assert ".agent-source-pool-row code{font-size:12px;font-weight:400;line-height:1.45;overflow-wrap:anywhere}" in theme_css, "source pool reserved and assigned CIDR text must use compact, normal-weight typography"
assert ".agent-source-routing-preview>p{color:var(--theme-sub,var(--sub));font-size:12px}" in theme_css
assert ".agent-source-pool-row small{color:var(--theme-muted" not in theme_css
assert ".agent-source-routing-preview>p{color:var(--theme-muted" not in theme_css

print("Admin UI stylesheet contract: PASS")


# Desktop and mobile layout contracts for the extracted admin markup.
assert 'class="config-node-selector" role="group" aria-label="选择配置目标节点"' in html
assert 'class="config-node-select"' in html and '.config-node-select{flex:1 1 240px;min-width:240px}' in css
assert '@media(max-width:600px)' in css and '.config-node-select{width:100%;min-width:0}' in css
assert '.node-config-action-button{flex:1 1 180px;min-width:0}' in css
assert '.node-config-action-button{width:100%;min-height:42px}' in css
assert "template-selector-toolbar" in html and 'class="template-node-select"' in html
assert '.template-node-select{display:grid;gap:4px;min-width:220px;padding:0;border:0;background:transparent;color:var(--text);text-align:left;cursor:pointer}' in css and '.template-node-select{width:100%;min-width:0}' in css
assert css.count(".template-node-select{display:grid;gap:4px;min-width:220px;padding:0;border:0;background:transparent;color:var(--text);text-align:left;cursor:pointer}") == 1, "template node selector base layout must own the desktop minimum width"
assert '.template-node-select{min-width:220px}' not in css, "redundant later desktop template selector width override must be removed"
assert css.count(".template-node-select{width:100%;min-width:0}") == 1, "mobile template selector full-width override must have one declaration"
def extract_css_blocks(source: str, marker: str) -> list[str]:
    """Return balanced CSS blocks that begin with the given at-rule marker."""
    blocks = []
    cursor = 0
    while True:
        start = source.find(marker, cursor)
        if start < 0:
            break
        opening = source.find("{", start + len(marker) - 1)
        if opening < 0:
            break
        depth = 0
        for offset in range(opening, len(source)):
            if source[offset] == "{":
                depth += 1
            elif source[offset] == "}":
                depth -= 1
                if depth == 0:
                    blocks.append(source[opening + 1:offset])
                    cursor = offset + 1
                    break
        else:
            raise AssertionError(f"unclosed CSS block for {marker}")
    return blocks


mobile_template_blocks = extract_css_blocks(css, "@media(max-width:760px)")
assert any(
    re.search(r"\.template-node-select\s*\{[^}]*width:\s*100%;\s*min-width:\s*0", block)
    for block in mobile_template_blocks
), "template selector full-width override must remain scoped to the mobile breakpoint"
assert "@media(max-width:680px)" in css and ".template-version-row,.template-node-row{align-items:stretch;flex-direction:column;gap:10px}" in css, "mobile template cards must stack their node content"

assert 'class="system-log-viewer"' in html and 'max-height:55vh' in css
assert '@media(max-width:600px)' in css and '.system-log-viewer{max-height:45dvh!important;min-height:160px!important;padding:11px!important;font-size:11px!important}' in css
assert 'class="backup-actions"' in html and '.backup-actions{display:flex;gap:10px;flex-wrap:wrap;align-items:center}' in css
assert '.backup-actions{display:grid!important;grid-template-columns:minmax(0,1fr);gap:9px!important}' in css
assert len(re.findall(r"\.backup-actions>\.el-button,\.backup-actions>label\.el-button\{width:100%;min-height:42px;display:flex;align-items:center;justify-content:center\}", css)) == 1, "mobile backup button sizing rule must be declared once"
assert '.config-node-selector{display:grid;grid-template-columns:minmax(0,1fr);gap:9px}' not in css, "shadowed duplicate mobile node-selector rule must be removed"
assert '.node-config-toolbar{align-items:stretch}' not in css, "shadowed duplicate mobile toolbar alignment must be removed"
assert '.system-log-viewer{max-height:45dvh;min-height:160px;padding:11px;font-size:11px}' not in css, "shadowed duplicate mobile log sizing must be removed"
assert '.backup-actions{display:grid;grid-template-columns:minmax(0,1fr);gap:9px}' not in css, "shadowed duplicate mobile backup layout must be removed"
assert "proxy-desktop-table" in html and '.proxy-desktop-table{width:100%}' in css
assert '@media(max-width:760px)' in css and '.proxy-desktop-table{min-width:720px}' in css
assert 'class="proxy-empty-state"' in html and '.proxy-empty-state{text-align:center;padding:20px;color:var(--sub)}' in css
assert 'class="section-hint node-config-spaced"' in html, "node config status hint must not contain duplicate class attributes"


# Login, proxy import, and template results keep explicit desktop/mobile sizing.
assert 'class="login-user-input"' in html and '.login-user-input{margin-bottom:20px}' in css
assert 'class="login-password-input"' in html and '.login-password-input{margin-bottom:25px}' in css
assert 'class="login-submit-button"' in html and '.login-submit-button{width:100%;height:40px;font-size:16px}' in css
assert '@media(max-width:600px)' in css and '.login-submit-button{min-height:44px;height:auto}' in css
# Login presentation keeps separate desktop, mobile, and narrow-phone sizing contracts.
assert '.login-card{width:min(100%,430px);padding:clamp(24px,6vw,40px)' in css, "desktop login card sizing must remain bounded and responsive"
assert '@media(max-width:760px)' in css and '.login-card{padding:26px 22px;border-radius:20px}' in css, "mobile login card must use compact padding"
assert '@media(max-width:380px){.login-card{padding:28px 22px}.login-mark{width:46px;height:46px;flex-basis:46px}.login-title{font-size:22px}' in css, "narrow-phone login card, mark, and title must use compact sizing"
assert css.count(".login-card{padding:28px 22px}") == 1, "narrow-phone login card padding must have one authoritative declaration"
mobile_login_padding_index = css.find(".login-card{padding:26px 22px;border-radius:20px}")
narrow_login_padding_index = css.find("@media(max-width:380px){.login-card{padding:28px 22px}")
assert mobile_login_padding_index >= 0 and narrow_login_padding_index > mobile_login_padding_index, "narrow-phone login override must follow the regular mobile rule in the cascade"
assert "@media(max-width:380px){.grid-cards{grid-template-columns:1fr}.login-card{padding:28px 22px}}" not in css, "shadowed early narrow-phone login padding must be removed"
assert '@media(max-width:760px)' in css and '.login-title{font-size:24px}' in css, "regular mobile login title must remain 24px"
assert 'class="proxy-import-button"' in html and '.proxy-import-button{margin-right:10px}' in css
assert '.proxy-import-button{margin-right:0}' in css
assert "template-batch-results" in html and '.template-batch-results{margin-top:14px}' in css
assert '.template-batch-results{margin-top:10px}' in css
assert len(re.findall(r'\sstyle="', html)) == 0, "all static inline styles should be extracted from the admin template"

# Late-loaded theme CSS must preserve dashboard card padding at desktop/tablet and mobile breakpoints.
assert theme_css.count(".stat-card{padding:22px}") == 1, "theme desktop/tablet dashboard cards must retain 22px padding"
assert theme_css.count(".stat-card{padding:14px 13px}") == 1, "theme mobile dashboard cards must retain 14px vertical and 13px horizontal padding"
assert ".stat-card{padding:19px 20px}" not in theme_css, "shadowed desktop theme dashboard padding must not override the app layout"
assert ".stat-card{padding:14px}" not in theme_css, "shadowed mobile theme dashboard padding must not override the app layout"

# Obsolete base login declarations are superseded by the refined login component styles.
assert '.login-card{width:min(100%,420px);padding:36px;' not in css, "shadowed legacy login card declaration must be removed"
assert '.login-card{width:min(100%,430px);padding:clamp(24px,6vw,40px)' in css, "refined login card sizing must remain authoritative"
assert '.login-title{text-align:left}' in css, "login title alignment must be preserved when removing shadowed typography"
assert '.login-title{text-align:left;font-size:25px;font-weight:800' not in css, "shadowed legacy login title typography must be removed"
assert '.login-title:after{content:"S5M Proxy Control"' not in css, "obsolete login title pseudo-element must be removed"
assert css.count('.login-title:after{content:none}') == 1, "login title pseudo-element must have one authoritative disabled rule"

# The base content-panel padding is owned by later visual/theme rules at each breakpoint.
assert '.card-panel{margin-bottom:20px}' in css, "base content-panel spacing must remain"
assert '.card-panel{padding:22px;margin-bottom:20px}' not in css, "shadowed base content-panel padding must be removed"
assert '.card-panel{padding:24px}' in css, "refined desktop content-panel padding must remain"
assert '.card-panel{padding:15px}' in theme_css, "mobile theme content-panel padding must remain"


# Legacy light-only card surfaces must resolve through semantic theme tokens.
for selector in (
    "[data-s5m-theme] .instance-panel,",
    "[data-s5m-theme] .docker-mobile-card,",
    "[data-s5m-theme] .remote-node-card,",
    "[data-s5m-theme] .docker-table-wrap,",
    "[data-s5m-theme] .remote-mihomo-table-wrap,",
    "[data-s5m-theme] .docker-bulk-toolbar",
):
    assert selector in theme_css, f"theme-aware card surface override is missing: {selector}"
assert "background:var(--theme-surface);" in theme_css[theme_css.index("/* Dark-theme card contrast:"):]
assert "[data-s5m-theme] .docker-mobile-field strong" in theme_css, "mobile container card values must use semantic primary text"
assert "[data-s5m-theme] .remote-node-metrics strong" in theme_css, "mobile remote-node metric values must use semantic primary text"
assert "[data-s5m-theme] .docker-mobile-field span" in theme_css, "mobile container card labels must use semantic secondary text"
assert "[data-s5m-theme] .docker-table-wrap .el-table th.el-table__cell" in theme_css, "container table headers must use the theme-muted surface"
assert "[data-s5m-theme] .remote-mihomo-table td" in theme_css, "remote Mihomo table cells must use theme surface and text tokens"


# The administrator account dropdown is teleported; it needs an explicit theme class.
assert ':popper-class="\'admin-account-menu-popper admin-account-menu-popper--\' + theme"' in html, "administrator account dropdown must carry its active theme outside the app subtree"
for theme_name in ("light", "dark", "soft", "ocean"):
    assert f".admin-account-menu-popper--{theme_name}" in theme_css, f"account dropdown theme is missing: {theme_name}"
assert ".admin-account-menu-popper .el-dropdown-menu__item:not(.is-disabled):hover" in theme_css, "account dropdown hover text and surface must use paired theme tokens"
assert ".admin-account-menu-popper .el-dropdown-menu__item.is-divided" in theme_css, "account dropdown divider must follow theme border color"
