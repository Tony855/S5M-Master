'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const source = fs.readFileSync('server/web/app.js', 'utf8');
const realtimeModuleSource = fs.readFileSync('server/web/admin-realtime.js', 'utf8');
const websocketTransportSource = fs.readFileSync('server/web/admin-ws-transport.js', 'utf8');
const adminCoreSource = fs.readFileSync('server/web/admin-core.js', 'utf8');
const proxyModuleSource = fs.readFileSync('server/web/admin-proxies.js', 'utf8');
const templateModuleSource = fs.readFileSync('server/web/admin-templates.js', 'utf8');
const systemModuleSource = fs.readFileSync('server/web/admin-system.js', 'utf8');
const agentModuleSource = fs.readFileSync('server/web/admin-agents.js', 'utf8');
const telemetrySource = fs.readFileSync('server/web/admin-telemetry.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const css = fs.readFileSync('server/web/admin-theme.css', 'utf8');
const appCss = fs.readFileSync('server/web/app.css', 'utf8');
const router = fs.readFileSync('server/internal/app/router.go', 'utf8');
const browserWS = fs.readFileSync('server/internal/app/agent_websocket.go', 'utf8');

const selfClosingVueComponents = html.match(/<(?:el-[a-z][\w-]*|component|[A-Z][\w-]*)(?:"[^"]*"|'[^']*'|[^'">])*\/>/g) || [];
assert.deepEqual(selfClosingVueComponents, [],
  'in-DOM Vue templates must explicitly close custom components; the browser HTML parser ignores self-closing syntax on non-void tags');

const deviceProxyModeSelect = html.match(/<el-select[^>]*aria-label="当前设备代理模式"[^>]*>([\s\S]*?)<\/el-select>/);
assert.ok(deviceProxyModeSelect, 'device proxy mode select must exist');
const deviceProxyModeValues = [...deviceProxyModeSelect[1].matchAll(/<el-option\b[^>]*value="([^"]+)"[^>]*><\/el-option>/g)]
  .map(match => match[1]);
assert.deepEqual(deviceProxyModeValues, ['rule', 'split', 'global', 'return', 'game'],
  'device proxy mode options must remain five explicit sibling component declarations in the intended order');

const browserSocketHandler = realtimeModuleSource.match(/const onMessage = \(event\) => \{[\s\S]*?\n    \};/);
assert.ok(browserSocketHandler, 'browser WebSocket business message handler must exist');
assert.match(browserSocketHandler[0], /const message = envelope;/,
  'the already-decoded WebSocket envelope must be reused as the event message');
assert.equal((browserSocketHandler[0].match(/JSON\.parse\(event\.data\)/g) || []).length, 1,
  'each WebSocket event payload must be JSON-decoded exactly once');
assert.match(websocketTransportSource, /nextSocket\.onmessage = event => \{[\s\S]*?handlers\.message\(event\)/,
  'the isolated WebSocket transport must forward each current socket message to the business handler');

const overview = realtimeModuleSource.match(/const loadOverview = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(overview, 'dashboard overview loader must exist');
assert.match(realtimeModuleSource, /let overviewReloadQueued = false;/,
  'dashboard refreshes must have a single-flight follow-up flag');
assert.match(overview[0], /if \(loadingOverview\.value\) \{[\s\S]*overviewReloadQueued = true;[\s\S]*return;/,
  'concurrent overview refreshes must coalesce rather than overlap or disappear');
assert.match(overview[0], /else \{[\s\S]*overviewReloadQueued = true;/,
  'a snapshot invalidated by a newer live event must schedule a fresh snapshot');
assert.match(overview[0], /if \(overviewReloadQueued\) \{[\s\S]*overviewReloadQueued = false;[\s\S]*loadOverview\(\)/,
  'the coalesced overview refresh must run after the active request releases its lock');
assert.match(overview[0], /const snapshot = result\.data/);
assert.match(overview[0], /!snapshot \|\| typeof snapshot !== 'object' \|\| Array\.isArray\(snapshot\)/,
  'malformed dashboard responses must be rejected');
assert.match(overview[0], /remote_nodes.*!Array\.isArray\(snapshot\.remote_nodes\)/,
  'a malformed remote-node collection must not replace the dashboard snapshot');
assert.match(overview[0], /overviewLoadError\.value = e\.message/);

const agents = agentModuleSource.match(/const loadAgentsData = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(agents, 'Agent list loader must exist');
assert.match(agentModuleSource, /let agentListReloadQueued = false;/,
  'concurrent Agent list refreshes must retain one follow-up request');
assert.match(agents[0], /if \(agentLoading\.value \|\| agentRefreshing\.value\) \{[\s\S]*agentListReloadQueued = true;[\s\S]*return;/,
  'a refresh arriving during an active Agent list request must be queued');
assert.match(agents[0], /retryAfterRevocation \|\| retryAfterStatusEvent \|\| agentListReloadQueued/,
  'queued refreshes must run after the active Agent list request releases its loading state');
assert.doesNotMatch(agents[0], /await loadMachineProxyModes\(list\)/,
  'secondary proxy-mode loading must not block the Agent list first render');
assert.match(agents[0], /Promise\.resolve\(\)\.then\(\(\) => \{[\s\S]*loadMachineProxyModes\(list\)[\s\S]*loadAgentConfigDetails\(list\)[\s\S]*\}\)/,
  'proxy-mode and config detail data must load asynchronously after the Agent list snapshot is accepted');
assert.match(agents[0], /const data = result\.data/);
assert.match(agents[0], /!data \|\| typeof data !== 'object' \|\| Array\.isArray\(data\)/,
  'malformed Agent list responses must not be treated as an empty list');
assert.match(agents[0], /if \(!hasExistingData\) \{[\s\S]*agentLoadError\.value/);
assert.match(agents[0], /else \{\s*consoleRef\.warn\('静默刷新实例失败，保留现有列表'/,
  'a failed background refresh must preserve the last known Agent list');

const logs = systemModuleSource.match(/const loadSystemLogs = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(logs, 'system log loader must exist');
assert.match(logs[0], /if \(loadingSystemLogs\.value\) \{[\s\S]*systemLogsReloadQueued = true;[\s\S]*return;/,
  'concurrent system log loads must coalesce into one follow-up request');
assert.match(logs[0], /if \(systemLogsReloadQueued\) \{[\s\S]*systemLogsReloadQueued = false;[\s\S]*loadSystemLogs\(\)/,
  'a queued system log refresh must run after the active request releases its lock');
assert.match(logs[0], /typeof data\.logs !== 'string'/,
  'missing or malformed logs must be a read failure, not an empty log result');
assert.match(logs[0], /systemLogs\.value = data\.logs/);

const password = adminCoreSource.match(/const changeAdminPassword = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(password, 'password change handler must exist');
assert.match(password[0], /result\.ok !== true/,
  'password change must require an explicit successful WebSocket result');
assert.match(password[0], /服务器未确认密码修改成功/);

const token = agentModuleSource.match(/const generateAgentToken = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(token, 'Agent token generation handler must exist');
assert.match(token[0], /typeof data\.token !== 'string' \|\| !data\.token\.trim\(\)/,
  'token generation must reject missing or malformed token values');
assert.match(token[0], /finally \{ generating\.value = false; \}/,
  'token generation busy state must always be released');

const hostIsolationOpen = agentModuleSource.match(/const openAgentHostIsolation = async \(code\) => \{[\s\S]*?\n    \};/);
assert.ok(hostIsolationOpen, 'Host Isolation dialog loader must exist');
assert.match(hostIsolationOpen[0], /host-isolation\/audit\?limit=30/,
  'Host Isolation dialog must load the durable per-Agent audit history');
assert.match(hostIsolationOpen[0], /hostIsolationState\.value = stateData/,
  'Host Isolation desired state must be rendered from the API response');

const hostIsolationSave = agentModuleSource.match(/const saveAgentHostIsolation = async \(enabled = true\) => \{[\s\S]*?\n    \};/);
assert.ok(hostIsolationSave, 'Host Isolation save handler must exist');
assert.match(hostIsolationSave[0], /expected_generation:/,
  'Host Isolation writes must carry optimistic generation fencing');
assert.match(hostIsolationSave[0], /enabled,/,
  'The UI must submit the explicit enable/disable value');
assert.match(hostIsolationSave[0], /windowRef\.confirm/,
  'Disabling Host Isolation must require explicit administrator confirmation');
assert.match(hostIsolationSave[0], /parsed\.ipv4\.length === 0 && parsed\.ipv6\.length === 0/,
  'The UI must refuse to enable Host Isolation with an empty allowlist');

const hostIsolationRetry = agentModuleSource.match(/const retryAgentHostIsolation = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(hostIsolationRetry, 'Host Isolation retry handler must exist');
assert.match(hostIsolationRetry[0], /host-isolation\/retry/,
  'The retry button must call the explicit retry endpoint');

assert.match(html, /@click="openAgentHostIsolation\(selectedAgent\.code\)">主机白名单/,
  'The selected Agent detail must expose its Host Isolation editor');
assert.match(html, /hostIsolationAudit/,
  'The Host Isolation dialog must render administrator audit history');
assert.match(html, /@click="saveAgentHostIsolation\(false\)">关闭隔离/,
  'The Host Isolation dialog must expose an explicit disable action');
assert.match(html, /白名单为空时网络隔离保持关闭/,
  'The UI must explain that an empty allowlist keeps Host Isolation disabled');

assert.match(html, /rotateAgentSubscriptionToken\(selectedAgent\.code\)/, 'the selected device detail must retain subscription token rotation');
assert.match(html, /saveMachineProxyMode\(selectedAgent\.code\)/, 'the selected device detail must retain per-device proxy mode controls');


const templateNavigation = source.match(/const navItems = \[[\s\S]*?\];/);
assert.ok(templateNavigation, 'admin navigation must exist');
assert.match(templateNavigation[0], /key: 'templates'.*Mihomo 模板/,
  'Mihomo template management must be reachable from the admin navigation');
assert.match(source, /const PAGES = \[[^\]]*'templates'/,
  'template page must be included in the allowed page routes');
assert.match(source, /if \(v === 'templates'\) \{[^}]*loadMihomoTemplate\(\)[^}]*loadDnsSettings\(\)[^}]*\}/,
  'opening the template page must load the authoritative template and node snapshots');
assert.match(realtimeModuleSource, /if \(page\.value === 'templates'\) \{[^}]*loadMihomoTemplate\(\)[^}]*loadDnsSettings\(\)[^}]*\}/,
  'reconnecting the browser WebSocket while on the template page must refresh its snapshots');

const templateRoutes = [
  'GET /api/v1/mihomo/templates',
  'POST /api/v1/mihomo/templates',
  'GET /api/v1/mihomo/templates/{templateID}',
  'PUT /api/v1/mihomo/templates/{templateID}',
  'PUT /api/v1/mihomo/templates/{templateID}/draft',
  'POST /api/v1/mihomo/templates/{templateID}/publish',
  'GET /api/v1/mihomo/templates/{templateID}/versions',
  'GET /api/v1/mihomo/templates/{templateID}/nodes',
  'POST /api/v1/mihomo/templates/{templateID}/apply-batch',
  'DELETE /api/v1/mihomo/templates/{templateID}/versions/{version}',
  'POST /api/v1/nodes/{code}/template/rollback'
];
for (const route of templateRoutes) {
  assert.ok(router.includes('"' + route + '"'), 'Profile REST route must remain mounted: ' + route);
}
for (const retiredRPC of [
  'mihomo.template.get', 'mihomo.template.nodes.get', 'mihomo.template.validate',
  'mihomo.template.save', 'mihomo.template.publish', 'mihomo.template.apply',
  'mihomo.template.rollback', 'mihomo.template.delete'
]) {
  assert.ok(!source.includes("type: '" + retiredRPC + "'"),
    'template UI must not issue retired Browser WebSocket RPC ' + retiredRPC);
}
assert.match(adminCoreSource, /const createRevisionClock = \(\) => \{/,
  'admin core must provide one shared monotonic revision clock for Agent and realtime coordination');
assert.match(source, /const agentRevisions = adminCore\.createRevisionClock\(\)/,
  'the composition root must instantiate one revision owner for Agent list fencing');
assert.match(realtimeModuleSource, /revisions\.bumpBindingRevision\(\)[\s\S]*revisions\.bumpStatusRevision\(\)/,
  'realtime events must advance the shared revision clock rather than own a parallel counter');
assert.doesNotMatch(source, /getAgentBindingRevision: \(\) => adminRealtime/,
  'Agent and realtime factories must not form a deferred construction cycle');
assert.match(adminCoreSource, /const createSessionState = \(\{ ref, reactive \}\)/,
  'admin core must own the single persistent authentication state set');
assert.match(source, /adminCore\.createSessionState\(/,
  'the Vue entrypoint must consume the single session state from admin core');
assert.doesNotMatch(source, /const token = ref\(safeStorage\.get\('s5m_next_token'\)\)/,
  'the Vue entrypoint must not duplicate session token ownership');
assert.doesNotMatch(source, /const doLogin = async \(\) => \{/,
  'login actions must remain in admin core rather than the Vue entrypoint');
assert.match(adminCoreSource, /const createNavigation = \(\{ ref, computed, watch, documentRef = windowRef\.document, navItems \}\)/,
  'admin core must own theme state and navigation metadata');
assert.match(adminCoreSource, /const createSessionActions = \(\{[\s\S]*?const logout = \(\) => \{[\s\S]*storage\.remove\('s5m_next_token'\)/,
  'admin core must own login, password and logout session actions');
assert.match(source, /adminCore\.createNavigation\(/,
  'the Vue entrypoint must compose its navigation through admin core');
assert.match(source, /adminCore\.createSessionActions\(/,
  'the Vue entrypoint must compose its authentication actions through admin core');
assert.match(adminCoreSource, /async function api\(path, opts\)/,
  'the core module must own the authenticated API helper');
assert.match(adminCoreSource, /opts\.headers = authHeaders\(opts\.headers \|\| \{\}\)/,
  'the API client must preserve authenticated header injection');
assert.match(adminCoreSource, /if \(res\.status === 401\)[\s\S]*onUnauthorized\(\)[\s\S]*throw new Error\('登录已失效'\)/,
  'HTTP 401 must invoke the injected logout callback and reject the request');
assert.match(source, /const adminApi = createApiClient\([\s\S]*getToken: \(\) => token\.value[\s\S]*onUnauthorized: \(\) => logout\(\)[\s\S]*fetchImpl: \(path, opts\) => window\.fetch\(path, opts\)/,
  'the app must inject its single token state, logout callback and browser fetch into the API client');
assert.match(source, /const \{ authHeaders, api \} = adminApi/,
  'the existing page handlers must consume the shared authenticated API client');
assert.ok(templateModuleSource.includes('const templateEligibleNodes = computed(() =>'),
  'template page must derive eligible nodes from the selected template platform scope');
assert.ok(templateModuleSource.includes('const preserveLocalDraft = loadedTemplateID.value === selectedTemplateID.value && templateDraftYaml.value !== templateSavedYaml.value'),
  'only the same selected template may preserve its unsaved local draft');
assert.ok(templateModuleSource.includes("api('/api/v1/mihomo/templates')"),
  'template list must be loaded from the Profile REST collection');
assert.ok(templateModuleSource.includes("api('/api/v1/mihomo/templates/' + encodedID + '/versions')"),
  'published versions must be loaded from the selected Profile REST resource');
assert.ok(templateModuleSource.includes("api('/api/v1/mihomo/templates/' + encodedID + '/nodes')"),
  'node bindings and runtime platforms must be loaded from the selected Profile REST resource');
assert.ok(templateModuleSource.includes("typeof profile.draft_yaml !== 'string' || !Array.isArray(versions.versions) || !Array.isArray(nodes.nodes)"),
  'template profile, version and node REST responses must be shape-validated');
assert.ok(templateModuleSource.includes('node.runtime_platform === scope'),
  'platform-scoped templates must filter nodes by the Profile nodes REST runtime platform');
const publishStart = templateModuleSource.indexOf('const publishMihomoTemplate = async () => {');
const publishEnd = templateModuleSource.indexOf('const toggleTemplateNodeSelection', publishStart);
const publishHandler = templateModuleSource.slice(publishStart, publishEnd);
assert.ok(publishStart >= 0 && publishEnd > publishStart, 'template publish handler must exist');
assert.ok(publishHandler.indexOf('/api/v1/mihomo/template/validate') >= 0
  && publishHandler.indexOf('/draft') > publishHandler.indexOf('/api/v1/mihomo/template/validate')
  && publishHandler.indexOf('/publish') > publishHandler.indexOf('/draft'),
  'publishing must validate and save the exact draft before creating a new immutable version');
const applyStart = templateModuleSource.indexOf('const applyMihomoTemplateToNode = async (version) => {');
const applyEnd = templateModuleSource.indexOf('const rollbackMihomoNodeTemplate', applyStart);
const applyHandler = templateModuleSource.slice(applyStart, applyEnd);
assert.ok(applyStart >= 0 && applyEnd > applyStart, 'batch Apply handler must exist');
assert.ok(applyHandler.includes('ElementPlus.ElMessageBox.confirm')
  && applyHandler.includes('/apply-batch')
  && applyHandler.includes('machine_codes: codes')
  && applyHandler.includes('confirm: true'),
  'batch Apply must require explicit confirmation and submit only explicitly selected devices');
assert.ok(applyHandler.includes('templateBatchResults.value = Array.isArray(data.results) ? data.results : []'),
  'the UI must retain the per-device batch Apply result list');
const rollbackStart = templateModuleSource.indexOf('const rollbackMihomoNodeTemplate = async () => {');
const rollbackEnd = templateModuleSource.indexOf('const deleteMihomoTemplateVersion', rollbackStart);
const rollbackHandler = templateModuleSource.slice(rollbackStart, rollbackEnd);
assert.ok(rollbackStart >= 0 && rollbackEnd > rollbackStart, 'template rollback handler must exist');
assert.ok(rollbackHandler.includes('ElementPlus.ElMessageBox.confirm')
  && rollbackHandler.includes("'/api/v1/nodes/' + encodeURIComponent(code) + '/template/rollback'")
  && rollbackHandler.includes('confirm: true'),
  'rollback must require confirmation and use the node-scoped REST endpoint');
assert.match(html, /@click="loadMihomoTemplate"[^>]*:disabled="templateBusy"/,
  'manual template refresh must not overlap template lifecycle writes');
assert.match(html, /page === 'templates'[\s\S]*Mihomo 模板管理[\s\S]*templateDraftYaml/,
  'template page must expose the YAML editor');
assert.match(html, /validateMihomoTemplateDraft[\s\S]*saveMihomoTemplateDraft[\s\S]*publishMihomoTemplate/,
  'template page must expose validate, save and publish actions');
assert.match(html, /templateVersions[\s\S]*applyMihomoTemplateToNode[\s\S]*deleteMihomoTemplateVersion/,
  'published template versions must expose apply and protected delete actions');
assert.match(html, /templateNodes[\s\S]*rollbackMihomoNodeTemplate/,
  'node template status must expose explicit rollback');
assert.match(appCss, /\.mihomo-template-workspace[\s\S]*@media\(max-width:680px\)/,
  'template management layout must include a mobile responsive layout');

console.log('PASS admin page response contract regression tests');

const desktopProxyLayout = html.match(/<div v-if="!isCompactViewport" class="proxy-table-region proxy-server-table-region"[^>]*>/);
assert.ok(desktopProxyLayout, 'each server-group proxy table must be conditionally mounted only on desktop widths');
const mobileProxyLayout = html.match(/<div v-else class="proxy-mobile-group" v-loading="loadingProxies">/);
assert.ok(mobileProxyLayout, 'mobile proxy cards must be conditionally mounted only on compact widths');
assert.ok(html.includes('v-for="group in proxyServerGroups"') && html.includes('<details open class="proxy-server-group-details">'),
  'server groups must be rendered as initially expanded sections');
assert.ok(html.includes('id="proxy-device-filter"') && html.includes('id="proxy-server-filter"'),
  'device and server selectors must be placed together above the grouped list');
assert.match(html, /:ref="el => setProxyTableRef\(group\.key, el\)"/,
  'each desktop server group must register its own table ref');
assert.match(html, /@selection-change="rows => onProxySelectionChange\(rows, group\.key\)"/,
  'selection changes must be scoped to the active server table');
assert.match(source, /const isCompactViewport = ref\(typeof window !== 'undefined' && window\.innerWidth <= 760\)/,
  'proxy layout selection must use the same 760px responsive breakpoint as CSS');
assert.match(source, /window\.addEventListener\('resize', updateCompactViewport, \{ passive: true \}\)/,
  'proxy layout must follow viewport changes without a blocking resize listener');
assert.match(proxyModuleSource, /watch\(isCompactViewport, compact => \{[\s\S]*if \(!compact\) syncDesktopProxySelection\(\)/,
  'selected mobile proxy IDs must be restored when the desktop table remounts');
assert.match(proxyModuleSource, /const proxyTableRefs = new Map\(\)/,
  'grouped desktop tables must maintain per-server table refs for selection restoration');
assert.match(proxyModuleSource, /watch\(\(\) => \[activeGroup\.value, activeServer\.value\], \(\) => syncDesktopProxySelection\(\)\)/,
  'changing either filter must restore selected rows in the newly visible server groups');
assert.match(source, /window\.removeEventListener\('resize', updateCompactViewport\)/,
  'viewport listener must be released when the app unmounts');

assert.match(html, /v-else-if="!isCompactViewport" class="remote-mihomo-table-wrap desktop-remote-table"/,
  'dashboard desktop node table must be mounted only on desktop widths');
assert.match(html, /v-if="isCompactViewport && overview\.remote_nodes && overview\.remote_nodes\.length" class="remote-node-cards"/,
  'dashboard mobile node cards must be mounted only on compact widths');

assert.match(proxyModuleSource, /const selectedProxyIdSet = computed\(\(\) => new Set\(selectedProxyIds\.value\.map\(Number\)\)\)/,
  'proxy selection lookups must use a Set rather than repeated linear includes scans');
assert.match(proxyModuleSource, /filteredProxies\.value\.every\(row => selectedProxyIdSet\.value\.has\(Number\(row\.id\)\)\)/,
  'select-all state must use constant-time membership checks');
assert.match(html, /selectedProxyIdSet\.has\(Number\(item\.id\)\)/,
  'mobile proxy cards must use constant-time selection membership checks');

const machineProxyModes = agentModuleSource.match(/const loadMachineProxyModes = async \(items\) => \{[\s\S]*?\n    \};/);
assert.ok(machineProxyModes, 'machine proxy mode loader must exist');
assert.match(machineProxyModes[0], /if \(machineProxyModesRequestActive\) \{[\s\S]*machineProxyModesQueuedCodes\.add\(code\)/,
  'overlapping proxy-mode batches must be coalesced instead of issuing duplicate requests');
assert.match(machineProxyModes[0], /machineProxyModesQueuedCodes\.has\(code\)/,
  'a queued follow-up must retain loading state for codes awaiting the next batch');
assert.match(machineProxyModes[0], /if \(machineProxyModesQueuedCodes\.size > 0\) \{[\s\S]*machineProxyModesQueuedCodes\.clear\(\)[\s\S]*loadMachineProxyModes\(/,
  'queued proxy-mode codes must be fetched after the active batch releases its lock');
assert.match(machineProxyModes[0], /machineProxyModeLoadGeneration\[code\] === generations\[code\]/,
  'proxy-mode generation fencing must remain in place to reject stale responses');


const agentWorkspace = html.match(/<div v-if="page === 'instances'" class="agent-workspace">[\s\S]*?<div v-if="page === 'config'">/);
assert.ok(agentWorkspace, 'Agent device management must use the dedicated workspace layout');
assert.match(agentWorkspace[0], /agent-workspace-filters[\s\S]*v-model="agentSearch"[\s\S]*v-model="agentStatusFilter"/,
  'Agent device search and status filters must be grouped in the workspace toolbar');
assert.match(agentWorkspace[0], /agent-device-table[\s\S]*设备名称[\s\S]*机器码[\s\S]*授权状态[\s\S]*连接状态[\s\S]*配置状态/,
  'the device list must expose the five requested columns');
assert.match(agentWorkspace[0], /设备信息[\s\S]*授权详情[\s\S]*连接详情[\s\S]*配置详情/,
  'the selected device detail must separate device, authorization, connection and configuration');
assert.match(agentWorkspace[0], /设备状态历史及操作结果[\s\S]*agentSessionHistory/,
  'the bottom workspace must show session status history and operation results');
assert.ok(agentModuleSource.includes('const selectedAgent = computed(() => filteredAgentEntries.value.find'),
  'selected device detail must stay inside the active search and filter result');
assert.ok(agentModuleSource.includes('watch(filteredAgentEntries, (items) => {'),
  'selection must move to a visible device or clear when filters hide the current device');
assert.ok(telemetrySource.includes('const normalizeTelemetryFields = (status, receivedAt) => {') && telemetrySource.includes('isTelemetryFresh({ telemetryUpdatedAt: timestamp })'),
  'initial and live telemetry must share freshness normalization');
assert.ok(agentModuleSource.includes('const agentMihomoStatus = (item) => {'),
  'Mihomo status must distinguish unknown from explicitly stopped or unhealthy');
assert.ok(source.slice(source.lastIndexOf('return {')).includes('agentMihomoStatus'),
  'the Mihomo status formatter must be exposed to the Vue device-detail template');
assert.ok(realtimeModuleSource.includes('invalidateAgentConfigDetail(message.machine_code)'),
  'binding changes must invalidate cached per-device configuration status');
assert.ok(agentModuleSource.includes('loadedAt: Date.now()'),
  'configuration detail must record when the server state was last read');
assert.ok(agentWorkspace[0].includes('重新读取配置状态'),
  'configuration detail must allow an explicit refresh after a successful read');
assert.match(agentModuleSource, /const visibleAgentEntries = computed\(\(\) => filteredAgentEntries\.value\.slice\(0, visibleAgentCount\.value\)\)/,
  'the device table must retain bounded initial rendering');
assert.match(agentModuleSource, /const loadAgentConfigDetail = \(code, options = \{\}\) => \{[\s\S]*node\.config\.get/,
  'configuration status must be read from the authoritative node configuration endpoint');
assert.match(agentModuleSource, /const loadAgentConfigDetails = \(items\) => \{/,
  'visible authorized devices must be loaded through the bounded batch scheduler');
assert.match(agentModuleSource, /AGENT_CONFIG_MAX_CONCURRENCY = 3/,
  'configuration status reads must have a fixed concurrency ceiling');
assert.match(agentModuleSource, /needsReview: data\.needs_review === true/,
  'configuration review state must only be displayed when the server explicitly reports it');
assert.ok(realtimeModuleSource.includes('appendAgentCommandHistory(code, queued, commandID'),
  'command events must be recorded even when the device is not in the loaded list');
assert.ok(realtimeModuleSource.includes('telemetryUpdatedAtLabel: telemetryUpdatedAt'),
  'telemetry events must not overwrite the last authenticated heartbeat time');
assert.match(agentModuleSource, /const agentEntryIndexes = new WeakMap\(\);[\s\S]*const findAgentEntryIndex = \(machineCode\) => \{[\s\S]*agentEntryIndexes\.get\(entries\)/,
  'live Agent event lookups must use an array-identity index cache');
assert.equal((realtimeModuleSource.match(/findAgentEntryIndex\(code\)/g) || []).length, 3,
  'heartbeat, telemetry and command events must share the cached Agent lookup');
assert.doesNotMatch(realtimeModuleSource, /agentEntries\.value\.findIndex\(item => item\.code === code\)/,
  'high-frequency Agent events must not linearly scan the full device list');
assert.match(realtimeModuleSource, /const overviewRemoteNodeIndexes = new WeakMap\(\);[\s\S]*const findOverviewRemoteNodeIndex = \(nodes, machineCode\) => \{[\s\S]*overviewRemoteNodeIndexes\.get\(nodes\)/,
  'dashboard remote-node lookups must use an array-identity index cache');
assert.equal((realtimeModuleSource.match(/findOverviewRemoteNodeIndex\((?:overviewNodes|remoteNodes), code\)/g) || []).length, 2,
  'heartbeat and telemetry events must share the cached dashboard lookup');
assert.doesNotMatch(realtimeModuleSource, /(?:overviewNodes|remoteNodes)\.findIndex\(node => String\(node\.machine_code \|\| ''\) === code\)/,
  'high-frequency dashboard events must not linearly scan remote_nodes');
assert.match(realtimeModuleSource, /const expireStaleAgentEntries = \(entries, now, onExpired\) => \{[\s\S]*let updatedEntries = null;[\s\S]*for \(let index = 0; index < entries\.length; index\+\+\)/,
  'Agent heartbeat expiry must be implemented by a single-pass helper');
assert.ok(telemetrySource.includes('const expireStaleRemoteNodes = (nodes, now) => {'),
  'dashboard expiry and online/healthy aggregates must be calculated in one pass');
assert.ok(realtimeModuleSource.includes('const expiry = expireStaleRemoteNodes(current.remote_nodes, now);') &&
  realtimeModuleSource.includes('agent_online: expiry.online') && realtimeModuleSource.includes('mihomo_healthy: expiry.mihomoHealthy'),
  'dashboard stale timer must publish the combined expiry and aggregate result');
assert.match(realtimeModuleSource, /const currentEntries = agentEntries\.value;[\s\S]*const updatedEntries = expireStaleAgentEntries\(currentEntries, now,/,
  'the heartbeat expiry timer must delegate to the helper and preserve the current array when no row expires');
assert.doesNotMatch(realtimeModuleSource, /agentEntries\.value\.some\(item => item\.online && !isAgentHeartbeatOnline[\s\S]{0,600}agentEntries\.value\.forEach\([\s\S]{0,600}agentEntries\.value = agentEntries\.value\.map/,
  'the heartbeat expiry timer must not scan the Agent list three times per tick');
assert.ok(agentWorkspace[0].includes('aria-pressed="selectedAgentCode === item.code"'),
  'device selection must be keyboard-operable through a semantic button');
assert.ok(agentWorkspace[0].includes("selectedAgent.telemetryStale ? '数据已过期'"),
  'expired telemetry must not be presented as live zero-valued traffic');
assert.ok(agentWorkspace[0].includes('selectedAgent.trafficError') && agentWorkspace[0].includes('selectedAgent.connectionsError'),
  'Agent detail must expose separate traffic and connection collection diagnostics');
assert.ok(agentWorkspace[0].includes('尚未收到有效遥测样本。') && agentWorkspace[0].includes('超过 15 秒未收到新的遥测帧。') &&
  agentWorkspace[0].includes('Master 仍收到 Agent 遥测帧，但 Agent 最近一次 Mihomo 采样已过期。'),
  'Agent detail must distinguish missing samples, expired server-received telemetry, and expired Agent samples');
assert.ok(telemetrySource.includes("trafficError: String(status.traffic_error || '')") &&
  telemetrySource.includes("connectionsError: String(status.connections_error || '')"),
  'telemetry normalization must preserve each collection error independently');
assert.ok(agentWorkspace[0].includes('最后心跳') && agentWorkspace[0].includes('最后遥测'),
  'heartbeat and telemetry timestamps must be displayed as separate facts');
assert.ok(agentWorkspace[0].includes('未授权或待授权'),
  'the authorization filter label must match the states included by its predicate');
assert.match(css, /\.agent-workspace-grid[\s\S]*@media\(max-width:760px\)/,
  'Agent device workspace must adapt to narrow screens');
