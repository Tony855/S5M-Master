'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const appSource = fs.readFileSync('server/web/app.js', 'utf8');
const telemetrySource = fs.readFileSync('server/web/admin-telemetry.js', 'utf8');
const agentSnapshotSource = fs.readFileSync('server/web/admin-agent-snapshot.js', 'utf8');
const agentModuleSource = fs.readFileSync('server/web/admin-agents.js', 'utf8');
const realtimeModuleSource = fs.readFileSync('server/web/admin-realtime.js', 'utf8');
const coreModuleSource = fs.readFileSync('server/web/admin-core.js', 'utf8');
const source = [appSource, telemetrySource, agentSnapshotSource, agentModuleSource, realtimeModuleSource, coreModuleSource].join('\n');
const agentMarkup = fs.readFileSync('agent/index.html', 'utf8');
assert.match(agentMarkup, /授权状态[\s\S]*id="authorizationStatus"/,
  'Agent UI must expose one authorization status');
assert.match(agentMarkup, /连接状态[\s\S]*id="connectionStatus"/,
  'Agent UI must expose one connection status');
assert.doesNotMatch(agentMarkup, /statusDot|Agent 在线|Agent 离线|服务器地址\s*[:：]/,
  'Agent UI must not show a duplicate top-level connection badge or server address field');
const instanceMarkup = fs.readFileSync('server/web/index.html', 'utf8');
const instanceStatusMarkup = instanceMarkup.match(/<div v-if="page === 'instances'" class="agent-workspace">[\s\S]*?<div v-if="page === 'config'">/);
assert.match(instanceStatusMarkup?.[0] || '', /selectedAgent\.telemetryStreamStale[\s\S]*超过 15 秒未收到新的遥测帧/,
  'detail copy must reserve the 15-second message for a stale Master receive stream');
assert.match(instanceStatusMarkup?.[0] || '', /Master 仍收到 Agent 遥测帧，但 Agent 最近一次 Mihomo 采样已过期/,
  'detail copy must identify Agent-side sampling staleness separately');
assert.ok(instanceStatusMarkup, 'Master Agent device workspace must exist');
assert.match(instanceStatusMarkup[0], /授权状态[\s\S]*item\.authorized \? '已授权'/,
  'Master device list must display authorization state, not registration state');
assert.match(instanceStatusMarkup[0], /连接状态[\s\S]*item\.connectionState === 'unknown'[\s\S]*'状态未知'/,
  'Master device list must distinguish online, offline and unknown connection states');
assert.match(instanceStatusMarkup[0], /el-option label="状态未知" value="unknown"/,
  'Agent status filters must expose unknown separately from offline');
assert.match(instanceMarkup, /remote-node-statuses[\s\S]*node\.connection_state === 'unknown'[\s\S]*'状态未知'/,
  'mobile remote-node cards must show unknown connection state instead of stale online/offline values');
assert.doesNotMatch(instanceStatusMarkup[0], /item\.registered|已注册|Agent 在线|Agent 离线/,
  'Master device workspace must not expose a separate registration status or duplicate connection badges');
assert.doesNotMatch(source, /smartdns/i, 'Master UI must not expose retired SmartDNS functionality');
const helper = source.match(/const isTelemetryFresh = \(node, now = serverNowMilliseconds\(\)\) => \{[\s\S]*?\n    \};/);
assert.ok(helper, 'dashboard telemetry freshness helper must exist');
const context = { TELEMETRY_FRESHNESS_MS: 15000, serverNowMilliseconds: () => 1_800_000_000_000 };
vm.runInNewContext(helper[0] + '\nthis.isTelemetryFresh = isTelemetryFresh;', context);
const isFresh = context.isTelemetryFresh;
const now = 1_800_000_000_000;

assert.equal(isFresh({ telemetryUpdatedAt: now - 15_000 }, now), true, '15-second boundary is fresh');
assert.equal(isFresh({ telemetryUpdatedAt: now - 15_001 }, now), false, 'older telemetry is stale');
assert.equal(isFresh({ telemetryUpdatedAt: now + 1 }, now), false, 'future receive timestamps are rejected');
assert.equal(isFresh({ telemetryUpdatedAt: now - 1, telemetryStale: true }, now), false, 'Agent stale flag wins');
assert.equal(isFresh({ last_seen: Math.floor(now / 1000) }, now), false, 'heartbeat alone never makes telemetry fresh');
assert.equal(isFresh({ telemetrySampledAt: now - 1 }, now), false, 'Agent wall-clock sample time is not trusted');
assert.equal(isFresh({}, now), false, 'missing receive timestamp is stale');

assert.match(source, /Number\(status\.telemetry_received_at_ms\)/,
  'status updates may advance freshness only with the server receive timestamp');
assert.match(source, /telemetryUpdatedAt: timestamp/,
  'normalized telemetry must retain the server receive timestamp without substituting heartbeat time');
assert.doesNotMatch(source, /telemetryUpdatedAt: Number\(lastSeen\)/,
  'heartbeat last_seen must never be copied into telemetry freshness');
assert.match(source, /if \(updated\.online === true && !isTelemetryFresh\(updated\)/,
  'stale timer must expire live telemetry while heartbeat remains online');

const expireEntriesHelper = source.match(/const expireStaleAgentEntries = \(entries, now, onExpired\) => \{[\s\S]*?\n    \};/);
assert.ok(expireEntriesHelper, 'Agent heartbeat expiry must be isolated as a testable single-pass helper');
const expiryContext = { isAgentHeartbeatOnline: (lastSeen, current) => Number(lastSeen) > 0 && current - Number(lastSeen) <= 90 };
vm.runInNewContext(expireEntriesHelper[0] + '\nthis.expireStaleAgentEntries = expireStaleAgentEntries;', expiryContext);
const stableEntries = [{ code: 'online', online: true, last_seen: 995, mihomoRunning: true }];
let expiryCallbacks = 0;
const unchangedEntries = expiryContext.expireStaleAgentEntries(stableEntries, 1000, () => { expiryCallbacks++; });
assert.equal(unchangedEntries, stableEntries, 'fresh Agent snapshots retain their original array identity');
assert.equal(expiryCallbacks, 0, 'fresh Agent rows do not emit expiry callbacks');
const mixedEntries = [
  { code: 'fresh', online: true, last_seen: 995, mihomoRunning: true },
  { code: 'stale', online: true, last_seen: 800, mihomoRunning: true }
];
const expiredCodes = [];
const expiredEntries = expiryContext.expireStaleAgentEntries(mixedEntries, 1000, item => expiredCodes.push(item.code));
assert.notEqual(expiredEntries, mixedEntries, 'expired rows publish a replacement array');
assert.deepEqual(expiredCodes, ['stale'], 'expiry callback runs only for stale online rows');
assert.equal(expiredEntries[0], mixedEntries[0], 'fresh rows retain object identity');
assert.equal(expiredEntries[1].online, false, 'expired rows transition offline');
assert.equal(expiredEntries[1].connectionState, 'offline', 'confirmed heartbeat expiry records offline certainty');
assert.equal(expiredEntries[1].mihomoRunning, false, 'expired rows do not retain a running Mihomo status');
assert.equal(mixedEntries[1].online, true, 'expiry does not mutate the previous snapshot');

assert.match(source, /if \(eventAtMs < previousAtMs[\s\S]*previous\.lastCommandStatus !== 'queued'\)/,
  'older command events and duplicate queued events must not downgrade a terminal command result');
assert.match(source, /lastCommandAtMs: eventAtMs/,
  'dashboard retains millisecond server event ordering metadata');
const websocketSource = [
  fs.readFileSync('server/internal/app/agent_websocket_session.go', 'utf8'),
  fs.readFileSync('server/internal/app/agent_websocket_commands.go', 'utf8'),
  fs.readFileSync('server/internal/app/handlers_agent_mihomo_update.go', 'utf8')
].join('\n');
assert.match(websocketSource, /"type": "agent\.command\.queued"[^\r\n]*"at_ms": now\.UnixMilli\(\)/,
  'queued command events must include millisecond server timestamps');
assert.match(websocketSource, /"type": "agent\.command\.updated"[^\r\n]*"at_ms": now\.UnixMilli\(\)/,
  'completed command events must include millisecond server timestamps');


const telemetryHelper = source.match(/const normalizeTelemetryFields = \(status, receivedAt\) => \{[\s\S]*?\n    \};/);
assert.ok(telemetryHelper, 'shared telemetry normalizer must exist');
vm.runInNewContext(telemetryHelper[0] + '\nthis.normalizeTelemetryFields = normalizeTelemetryFields;', context);
const normalizeTelemetry = context.normalizeTelemetryFields;
const freshFields = normalizeTelemetry({
  connections: 9, upload_speed: 120, download_speed: 240,
  upload_total: 5000, download_total: 7000,
  telemetry_stale: false, telemetry_sampled_at_ms: 1234,
  traffic_error: '', connections_error: ''
}, now);
assert.equal(freshFields.connections, 9);
assert.equal(freshFields.uploadSpeed, 120);
assert.equal(freshFields.downloadSpeed, 240);
assert.equal(freshFields.uploadTotal, 5000);
assert.equal(freshFields.downloadTotal, 7000);
assert.equal(freshFields.telemetryUpdatedAt, now);
const staleFields = normalizeTelemetry({
  connections: 9, upload_speed: 120, download_speed: 240,
  upload_total: 5000, download_total: 7000,
  telemetry_stale: true, telemetry_sampled_at_ms: 1234,
  traffic_error: 'timeout', connections_error: ''
}, now);
assert.equal(staleFields.connections, 0);
assert.equal(staleFields.uploadSpeed, 0);
assert.equal(staleFields.downloadSpeed, 0);
assert.equal(staleFields.uploadTotal, 5000, 'stale telemetry retains cumulative totals');
assert.equal(staleFields.telemetryStale, true);
assert.equal(staleFields.telemetrySampleStale, true, 'Agent sample freshness is tracked separately');
assert.equal(staleFields.telemetryStreamStale, false, 'a recently received frame is not a stale transport');
assert.equal(staleFields.telemetryError, 'timeout');
assert.equal(staleFields.trafficError, 'timeout', 'traffic collection diagnostics must remain separately available');
assert.equal(staleFields.connectionsError, '', 'connection collection diagnostics must remain separately available');
const sourceStaleFields = normalizeTelemetry({
  connections: 9, upload_speed: 120, download_speed: 240,
  telemetry_stale: true, telemetry_sampled_at_ms: 1234,
  traffic_error: '', connections_error: ''
}, now);
assert.equal(sourceStaleFields.telemetryStale, true);
assert.equal(sourceStaleFields.telemetryStreamStale, false, 'freshly received stale frames must not be misreported as a transport outage');
assert.equal(sourceStaleFields.telemetrySampleStale, true, 'Agent-side stale sampling must be visible independently');
const expiredFields = normalizeTelemetry({
  connections: 9, upload_speed: 120, download_speed: 240,
  telemetry_stale: false
}, now - 15001);
assert.equal(expiredFields.telemetryStale, true, 'persisted telemetry older than the receive-time freshness window is stale');
assert.equal(expiredFields.telemetryStreamStale, true, 'old server receive time identifies a stale telemetry stream');
assert.equal(expiredFields.telemetrySampleStale, false, 'missing sample-stale flag does not imply an Agent sampling failure');
assert.equal(expiredFields.connections, 0);
assert.equal(expiredFields.uploadSpeed, 0);
assert.equal(expiredFields.downloadSpeed, 0);

const mihomoStatusHelper = source.match(/const agentMihomoStatus = \(item\) => \{[\s\S]*?\n    \};/);
assert.ok(mihomoStatusHelper, 'Agent workspace Mihomo status formatter must exist');
vm.runInNewContext(mihomoStatusHelper[0] + '\nthis.agentMihomoStatus = agentMihomoStatus;', context);
const formatMihomoStatus = context.agentMihomoStatus;
assert.equal(formatMihomoStatus({ online: true }), '状态未知', 'missing Mihomo evidence must remain unknown');
assert.equal(formatMihomoStatus({ online: true, mihomoProcessReported: true, mihomoRunning: false }), '进程未运行',
  'an explicit stopped process report must be distinguished from missing evidence');
assert.equal(formatMihomoStatus({ online: true, mihomoProcessReported: true, mihomoRunning: true }), '进程运行中，API 状态未知',
  'a running process without API evidence must not be called healthy');
assert.equal(formatMihomoStatus({ online: true, mihomoProcessReported: true, mihomoRunning: true, mihomoApiReported: true, mihomoApiHealthy: false }), '进程运行中，API 健康检查未通过');
assert.equal(formatMihomoStatus({ online: false, mihomoProcessReported: true, mihomoRunning: true }), '设备离线，状态未知');

const countsHelper = source.match(/const withRemoteNodeCounts = \(current, nodes\) => \{[\s\S]*?\n    \};/);
assert.ok(countsHelper, 'shared remote node counters helper must exist');
vm.runInNewContext(countsHelper[0] + '\nthis.withRemoteNodeCounts = withRemoteNodeCounts;', context);
const withCounts = context.withRemoteNodeCounts;
const counted = withCounts({ proxy_total: 4 }, [
  { online: true, healthy: true }, { online: true, healthy: false }, { online: false, healthy: true }
]);
assert.equal(counted.proxy_total, 4, 'unrelated overview fields are preserved');
assert.equal(counted.agent_online, 2);
assert.equal(counted.remote_online, 2);
assert.equal(counted.mihomo_healthy, 1);
assert.equal(counted.remote_mihomo_healthy, 1);
const countedWithUnknown = withCounts({}, [
  { online: true, healthy: true, connection_state: 'online' },
  { online: true, healthy: true, connection_state: 'unknown' }
]);
assert.equal(countedWithUnknown.agent_online, 1, 'unknown Agent states are excluded from confirmed online aggregates');
assert.equal(countedWithUnknown.mihomo_healthy, 1, 'unknown Agent states are excluded from confirmed Mihomo aggregates');

const remoteExpiryHelper = source.match(/const expireStaleRemoteNodes = \(nodes, now\) => \{[\s\S]*?\n    \};/);
assert.ok(remoteExpiryHelper, 'dashboard expiry and aggregate counters must share a single-pass helper');
const remoteExpiryContext = {
  isAgentHeartbeatOnline: (lastSeen, current) => Number(lastSeen) > 0 && current - Number(lastSeen) <= 90,
  isTelemetryFresh: node => node.telemetryFresh === true
};
vm.runInNewContext(remoteExpiryHelper[0] + '\nthis.expireStaleRemoteNodes = expireStaleRemoteNodes;', remoteExpiryContext);
const expireRemoteNodes = remoteExpiryContext.expireStaleRemoteNodes;
const remoteStable = [
  { machine_code: 'a', online: true, healthy: true, last_seen: 995, telemetryFresh: true, connections: 3 },
  { machine_code: 'b', online: false, healthy: true, last_seen: 800 }
];
const stableExpiry = expireRemoteNodes(remoteStable, 1000);
assert.equal(stableExpiry.changed, false, 'fresh dashboard nodes retain the original snapshot');
assert.equal(stableExpiry.nodes, remoteStable, 'unchanged dashboard nodes preserve array identity');
assert.equal(stableExpiry.online, 1, 'online aggregate is computed during the expiry pass');
assert.equal(stableExpiry.mihomoHealthy, 1, 'healthy aggregate is computed during the expiry pass');
const remoteMixed = [
  { machine_code: 'fresh', online: true, healthy: true, last_seen: 995, telemetryFresh: true, connections: 3 },
  { machine_code: 'heartbeat-stale', online: true, healthy: true, last_seen: 800, telemetryFresh: true, connections: 4 },
  { machine_code: 'telemetry-stale', online: true, healthy: true, last_seen: 995, telemetryFresh: false, connections: 5, uploadSpeed: 7, downloadSpeed: 8 }
];
const mixedExpiry = expireRemoteNodes(remoteMixed, 1000);
assert.equal(mixedExpiry.changed, true, 'stale dashboard rows publish one replacement snapshot');
assert.equal(mixedExpiry.nodes[0], remoteMixed[0], 'fresh dashboard rows retain object identity');
assert.equal(mixedExpiry.nodes[1].online, false, 'heartbeat expiry marks the dashboard node offline');
assert.equal(mixedExpiry.nodes[1].healthy, false, 'heartbeat expiry clears Mihomo health');
assert.equal(mixedExpiry.nodes[1].mihomo_api_online, false, 'heartbeat expiry clears Mihomo API state');
assert.equal(mixedExpiry.nodes[1].connection_state, 'offline', 'heartbeat expiry records confirmed offline certainty');
assert.equal(mixedExpiry.nodes[2].telemetryStale, true, 'telemetry expiry is independent from heartbeat state');
assert.equal(mixedExpiry.nodes[2].online, true, 'stale telemetry does not mark a live Agent offline');
assert.equal(mixedExpiry.nodes[2].connections, 0, 'stale telemetry clears current connection count');
assert.equal(mixedExpiry.nodes[2].uploadSpeed, 0, 'stale telemetry clears upload speed');
assert.equal(mixedExpiry.nodes[2].downloadSpeed, 0, 'stale telemetry clears download speed');
assert.equal(mixedExpiry.online, 2, 'post-expiry online aggregate excludes heartbeat-stale nodes');
// Telemetry expiry is not a heartbeat failure: the node stays online and healthy, so it remains in the healthy count.
assert.equal(mixedExpiry.mihomoHealthy, 2, 'post-expiry healthy aggregate excludes heartbeat-stale nodes but retains healthy Agents with stale telemetry');
assert.equal(remoteMixed[1].online, true, 'dashboard expiry does not mutate the prior snapshot');
assert.equal(remoteMixed[2].connections, 5, 'telemetry expiry does not mutate the prior snapshot');
const unknownRemote = [
  { machine_code: 'master-unknown-fresh', online: true, connection_state: 'unknown', healthy: true, last_seen: 995, telemetryFresh: true },
  { machine_code: 'master-unknown-stale', online: true, connection_state: 'unknown', healthy: true, last_seen: 800, telemetryFresh: true }
];
const reconciledUnknown = expireRemoteNodes(unknownRemote, 1000);
assert.equal(reconciledUnknown.nodes[0].connection_state, 'online', 'fresh heartbeat restores online after Master realtime recovers');
assert.equal(reconciledUnknown.nodes[1].connection_state, 'offline', 'stale heartbeat becomes offline only after Master realtime recovers');
assert.equal(reconciledUnknown.nodes[1].online, false);
assert.match(remoteExpiryHelper[0], /for \(let index = 0; index < nodes\.length; index\+\+\)/,
  'dashboard expiry and aggregate counters must use one indexed pass');
assert.equal(remoteExpiryHelper[0].includes('withRemoteNodeCounts'), false,
  'dashboard expiry must not trigger a second full-list aggregate pass');

const countHelperStart = source.indexOf('const withRemoteNodeCounts = (current, nodes) => {');
const countHelperEnd = source.indexOf('const expireStaleRemoteNodes =', countHelperStart);
assert.ok(countHelperStart >= 0 && countHelperEnd > countHelperStart, 'remote node counters helper must exist');
const countHelperSource = source.slice(countHelperStart, countHelperEnd);
assert.equal(countHelperSource.includes('.filter('), false,
  'live node aggregate counters must not allocate separate filtered arrays');
assert.equal(countHelperSource.includes('for (const node of nodes)'), true,
  'live node aggregate counters must use one pass over the node list');

assert.doesNotMatch(source, /const getMachineCount =/);
assert.doesNotMatch(source, /const proxyCountForMachine =/);
assert.match(source, /getMachineProxyCount/);
const proxyCountHelper = coreModuleSource.match(/const buildMachineProxyCounts = items => \{[\s\S]*?\n    \};/);
assert.ok(proxyCountHelper, 'instance proxy counts must use a shared reverse index');
vm.runInNewContext(proxyCountHelper[0] + '\nthis.buildMachineProxyCounts = buildMachineProxyCounts;', context);
const buildProxyCounts = context.buildMachineProxyCounts;
assert.deepEqual(
  { ...buildProxyCounts([
    { machine_codes: ['node-a', 'node-b'] },
    { machine_codes: ['node-a', 'node-a'] },
    { machine_codes: [] },
    { machine_codes: [' node-b '] },
    {}
  ]) },
  { 'node-a': 2, 'node-b': 2 },
  'proxy counts must be built in one pass and count each proxy once per machine'
);
assert.deepEqual({ ...buildProxyCounts(null) }, {}, 'missing proxy lists must produce an empty index');
assert.match(source, /const machineProxyCounts = computed\(\(\) => buildMachineProxyCounts\(proxies\.value\)\)/,
  'proxy count index must be recomputed only when the proxy list changes');


const timestampHelper = source.match(/const formatAgentTimestamp = \(unixSeconds\) => \{[\s\S]*?\n    \};/);
assert.ok(timestampHelper, 'one canonical Agent timestamp formatter must exist');
vm.runInNewContext(timestampHelper[0] + String.fromCharCode(10) + 'this.formatAgentTimestamp = formatAgentTimestamp;', context);
const formatTimestamp = context.formatAgentTimestamp;
assert.match(formatTimestamp(1793700000), /^[0-9]{4}[/][0-9]{2}[/][0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}$/, 'report timestamps use one stable local format');
assert.equal(formatTimestamp(0), '', 'missing timestamps remain empty');
assert.equal(formatTimestamp('invalid'), '', 'invalid timestamps remain empty');

const heartbeatBranch = source.match(/if \(message\.type === 'agent\.status\.updated'[\s\S]*?(?=else if \(message\.type === 'agent\.telemetry\.updated')/);
assert.ok(heartbeatBranch, 'live Agent heartbeat event handler must exist');
for (const field of ['connections:', 'uploadSpeed:', 'downloadSpeed:']) {
  assert.equal(heartbeatBranch[0].includes(field), false,
    `heartbeat cached telemetry must not overwrite live ${field.replace(':', '')} values`);
}

assert.match(heartbeatBranch[0], /if \(receivedAt < latestKnownHeartbeat\) return;/,
  'older heartbeat events must not overwrite newer per-Agent state');
assert.match(heartbeatBranch[0], /Math\.max\([\s\S]*currentEntry[\s\S]*currentOverviewNode/,
  'heartbeat ordering compares both the Agent list and dashboard overview timestamps');
assert.match(heartbeatBranch[0], /authorized: true,[\s\S]*tokenConfigured: true/,
  'an authenticated live heartbeat must promote the in-memory authorization state');
assert.doesNotMatch(heartbeatBranch[0], /\\bregistered:/,
  'the browser state must not expose a separate registration status');
const heartbeatAckAt = websocketSource.indexOf('"type": "heartbeat.ack"');
const browserStatusEventAt = websocketSource.indexOf('"type": "agent.status.updated"');
assert.ok(heartbeatAckAt >= 0 && browserStatusEventAt > heartbeatAckAt,
  'Agent heartbeat ACK must be written before browser event fan-out');
const handlersSource = fs.readFileSync('server/internal/app/handlers_agent_registration.go', 'utf8');
const registerHandler = handlersSource.match(/func \(a \*App\) handleAgentRegister[\s\S]*?\n}\n/);
assert.ok(registerHandler, 'Agent registration handler must exist');
assert.match(registerHandler[0], /CompleteAgentRegistration[\s\S]*writeJSON\(w, 200[\s\S]*agent\.binding\.updated/,
  'successful registration must notify the controller only after durable registration');

const telemetryBranch = source.match(/else if \(message\.type === 'agent\.telemetry\.updated'[\s\S]*?(?=else if \(\(message\.type === 'agent\.command\.updated')/);
assert.ok(telemetryBranch, 'live telemetry event handler must exist');
assert.match(telemetryBranch[0], /const telemetryFields = normalizeTelemetryFields\(status, receivedAt\)/,
  'only timestamped telemetry events may update live Agent-list metrics');
assert.equal(telemetryBranch[0].split('normalizeTelemetryFields(status, receivedAt)').length - 1, 1,
  'each telemetry event must normalize metrics only once for both views');
assert.match(telemetryBranch[0], /if \(remoteIndex >= 0 \|\| index >= 0\)[\s\S]*revisions\.bumpStatusRevision\(\)/,
  'telemetry that updates only the Agent list must invalidate an in-flight list snapshot');
const commandBranch = source.match(/else if \(\(message\.type === 'agent\.command\.updated'[\s\S]*?(?=\n    \};)/);
assert.ok(commandBranch, 'command event handler must exist');
assert.match(commandBranch[0], /revisions\.bumpStatusRevision\(\)/,
  'queued/completed command events must invalidate an in-flight Agent list snapshot');
assert.equal(commandBranch[0].includes("const matchesPending = Boolean(pending && (!commandID || !pendingID || pendingID === commandID));"), true,
  'a terminal command event must match the exact pending command before clearing it');
assert.equal(commandBranch[0].includes('pendingCommand,') && commandBranch[0].includes('commandResult,'), true,
  'command events must update both pending and terminal result state in the live instance');
assert.equal(telemetryBranch[0].includes('online: true'), false, 'telemetry must never mark an Agent online');
assert.equal(telemetryBranch[0].includes('last_seen:'), false, 'telemetry must never advance heartbeat last_seen');
assert.equal(telemetryBranch[0].includes('telemetryUpdatedAtLabel: telemetryUpdatedAt'), true,
  'telemetry refreshes the last-report time without overwriting the authenticated heartbeat time');
assert.equal(agentSnapshotSource.includes('updated_at: helpers.formatAgentTimestamp(last)'), true,
  'initial Agent list projection uses authenticated heartbeat time for last report');
assert.equal(source.includes('updated_at: formatAgentTimestamp(receivedAt)'), true,
  'live heartbeat uses server heartbeat receive time');
assert.equal(source.includes('const telemetryUpdatedAt = formatAgentTimestamp(Math.floor(receivedAt / 1000))'), true,
  'live telemetry derives the last-report display time from server receive time');
assert.equal(source.includes('new Date(receivedAt).toLocaleString()'), false,
  'telemetry timestamps must not use a second display format');


const heartbeatHelper = source.match(/const isAgentHeartbeatOnline = \(lastSeen, now\) => \{[\s\S]*?\n    \};/);
assert.ok(heartbeatHelper, 'Agent list must use a shared heartbeat freshness helper');
vm.runInNewContext(heartbeatHelper[0] + '\nthis.isAgentHeartbeatOnline = isAgentHeartbeatOnline;', context);
const isHeartbeatOnline = context.isAgentHeartbeatOnline;
assert.equal(isHeartbeatOnline(1800000000 - 90, 1800000000), true, '90-second heartbeat boundary is inclusive');
assert.equal(isHeartbeatOnline(1800000000 - 91, 1800000000), false, 'stale heartbeat is offline');
assert.equal(isHeartbeatOnline(1800000000 + 30, 1800000000), true, '30-second future clock skew is tolerated');
assert.equal(isHeartbeatOnline(1800000000 + 31, 1800000000), false, 'excessive future clock skew is rejected');
assert.equal(isHeartbeatOnline(0, 1800000000), false, 'missing heartbeat is offline');

console.log('PASS dashboard telemetry freshness regression tests');


const staleTimer = source.match(/const startStaleStatusTimer = \(\) => \{[\s\S]*?\n    \};/);
assert.ok(staleTimer, 'Agent stale-status timer must exist');
assert.match(source, /const expireStaleAgentEntries = \(entries, now, onExpired\) => \{/,
  'Agent-list timeout must use the canonical single-pass expiry helper');
assert.match(staleTimer[0], /const currentEntries = agentEntries\.value;/,
  'stale timer must capture the current Agent snapshot once');
assert.match(staleTimer[0], /const updatedEntries = expireStaleAgentEntries\(currentEntries, now,/,
  'stale timer must use the single-pass Agent expiry helper');
assert.match(staleTimer[0], /if \(updatedEntries !== currentEntries\) \{[\s\S]*agentEntries\.value = updatedEntries/,
  'stale timer must avoid reactive list replacement when no Agent expires');
assert.match(staleTimer[0], /expireStaleRemoteNodes\(current\.remote_nodes, now\)/,
  'dashboard overview expiry must use the single-pass expiry and aggregate helper');
assert.match(agentSnapshotSource, /const online = helpers\.isAgentHeartbeatOnline\(last, now\)/,
  'initial Agent list status must use the canonical heartbeat freshness rule');
assert.match(staleTimer[0], /let statusChanged = false;/,
  'stale timer tracks whether it mutates Agent status');
assert.match(staleTimer[0], /if \(expiry\.changed\) \{[\s\S]*statusChanged = true;[\s\S]*agent_online: expiry\.online[\s\S]*mihomo_healthy: expiry\.mihomoHealthy/,
  'overview expiry must update status and aggregate counters from the same pass');
assert.match(staleTimer[0], /if \(statusChanged\) revisions\.bumpStatusRevision\(\)/,
  'timeout mutations must invalidate in-flight Agent-list and overview snapshots');


const telemetryTimestampState = source.match(/const receivedAt = Number\(message\.received_at_ms\);[\s\S]*?telemetryLastRenderAt\.set\(code, renderedAt\);/);
assert.ok(telemetryTimestampState, 'telemetry handler must separate server ordering from local render throttling');
assert.match(telemetryTimestampState[0], /!Number\.isFinite\(receivedAt\) \|\| receivedAt <= 0/,
  'missing or invalid server receive timestamps must be rejected, not replaced with browser time');
assert.match(telemetryTimestampState[0], /eventSeq <= lastEventSeq/,
  'duplicate and out-of-order telemetry events must be rejected by server sequence');
assert.ok(
  telemetryTimestampState[0].indexOf('telemetryLastSeq.set(code, eventSeq)') <
    telemetryTimestampState[0].indexOf('if (renderedAt - (telemetryLastRenderAt.get(code) || 0) < 450) return'),
  'sequence watermark must advance before render throttling so skipped newer events still fence older arrivals'
);
assert.match(telemetryTimestampState[0], /const renderedAt = Date\.now\(\);[\s\S]*renderedAt - \(telemetryLastRenderAt\.get\(code\) \|\| 0\) < 450/,
  '450ms rendering throttle must use local arrival time rather than server time');
assert.match(source, /const telemetryLastSeq = new Map\(\);/,
  'server sequence ordering must have independent per-Agent state');
const revokedBindingBranch = source.match(/if \(message\.type === 'agent\.binding\.revoked'[\s\S]*?return;/);
assert.ok(revokedBindingBranch, 'binding revocation event handler must exist');
assert.match(revokedBindingBranch[0], /telemetryLastRenderAt\.delete\(revokedCode\)/,
  'revoking an Agent binding must clear its render throttle state');
  const socketOpenBranch = source.match(/const onOpen = \(\) => \{[\s\S]*?\n[ \t]*\};/);
assert.ok(socketOpenBranch, 'WebSocket reconnect handler must exist');
assert.match(socketOpenBranch[0], /telemetryLastRenderAt\.clear\(\)/,
  'a new WebSocket event-stream epoch must reset local render throttles');
assert.match(socketOpenBranch[0], /if \(page\.value === 'dashboard'\) loadOverview\(\)/,
  'dashboard reconnect must load its own overview snapshot');
assert.doesNotMatch(socketOpenBranch[0], /loadAgentsData\(\);\s*loadOverview\(\);/,
  'dashboard reconnect must not unconditionally load the full Agent inventory');
assert.match(socketOpenBranch[0], /if \(page\.value === 'instances'\) \{[\s\S]*?loadAgentsData\(\);[\s\S]*?loadProxies\(\);[\s\S]*?if \(selectedAgentCode\.value\) loadAgentSourceRouting\(selectedAgentCode\.value\);[\s\S]*?\}/,
  'instance reconnect must reload Agent, proxy, and selected-device source-routing data');
assert.match(socketOpenBranch[0], /if \(page\.value === 'proxies'\) \{ loadProxies\(\); loadAgentsData\(\); \}/,
  'proxy reconnect must reload both proxy and Agent data');
assert.match(socketOpenBranch[0], /if \(page\.value === 'config'\) loadAgentsData\(\)/,
  'configuration reconnect must reload its Agent selector data');
assert.match(socketOpenBranch[0], /if \(page\.value === 'system'\) loadSystemLogs\(\)/,
  'system reconnect must reload system logs only when that page is active');
assert.doesNotMatch(socketOpenBranch[0], /if \(page\.value === 'system'\)[^\n]*loadDnsSettings\(\)/,
  'Master DNS settings must not be reloaded from the system page after moving to Mihomo templates');
assert.match(socketOpenBranch[0], /if \(page\.value === 'templates'\) \{ loadMihomoTemplate\(\); loadDnsSettings\(\); \}/,
  'template reconnect must reload both template and Master DNS settings');
assert.doesNotMatch(source, /fetch\('\/api\/v1\/auth\/me'/,
  'startup must not duplicate the authenticated WebSocket ticket session check');



const dashboardStatusHelperStart = source.indexOf('const updateDashboardAgentStatus = (code, status, lastSeen, nodeIndex) => {');
const dashboardStatusHelperEnd = source.indexOf('\n    };', dashboardStatusHelperStart);
const dashboardStatusHelper = dashboardStatusHelperStart >= 0 && dashboardStatusHelperEnd > dashboardStatusHelperStart
  ? source.slice(dashboardStatusHelperStart, dashboardStatusHelperEnd)
  : '';
assert.ok(dashboardStatusHelper, 'dashboard heartbeat updater must accept a precomputed overview index');
assert.equal(dashboardStatusHelper.includes('findIndex('), false,
  'dashboard heartbeat updater must not rescan the overview collection');
assert.equal(dashboardStatusHelper.includes('nodes[nodeIndex]'), true,
  'dashboard heartbeat updater must reuse the resolved overview index');
assert.equal(heartbeatBranch[0].includes('findAgentEntryIndex(code)'), true,
  'heartbeat handling must use the cached Agent list index');
assert.equal(heartbeatBranch[0].includes('findOverviewRemoteNodeIndex(overviewNodes, code)'), true,
  'heartbeat handling must use the cached overview index');
const telemetryBranchForLookup = source.match(/else if \(message\.type === 'agent\.telemetry\.updated'[\s\S]*?(?=else if \(\(message\.type === 'agent\.command\.updated')/);
assert.ok(telemetryBranchForLookup, 'live telemetry event handler must exist for cached lookup');
assert.equal(telemetryBranchForLookup[0].includes('findAgentEntryIndex(code)'), true,
  'telemetry handling must use the cached Agent list index');
assert.equal(telemetryBranchForLookup[0].includes('findOverviewRemoteNodeIndex(remoteNodes, code)'), true,
  'telemetry handling must use the cached overview index');
assert.equal(heartbeatBranch[0].includes('updateDashboardAgentStatus(code, status, receivedAt, overviewIndex)'), true,
  'heartbeat handling must pass the resolved overview index to the dashboard updater');
assert.equal(heartbeatBranch[0].includes('agentEntries.value.splice(agentIndex, 1, updated)'), true,
  'heartbeat handling must reuse the resolved Agent list index for mutation');

const agentIndexHelper = source.match(/const agentEntryIndexes = new WeakMap\(\);[\s\S]*?const findAgentEntryIndex = \(machineCode\) => \{[\s\S]*?\n    \};/);
assert.ok(agentIndexHelper, 'Agent list index cache must exist');
const agentIndexContext = { agentEntries: { value: [{ code: 'node-a' }, { code: 'node-b' }, { code: 'node-a' }] } };
vm.runInNewContext(agentIndexHelper[0] + '\nthis.findAgentEntryIndex = findAgentEntryIndex;', agentIndexContext);
assert.equal(agentIndexContext.findAgentEntryIndex('node-b'), 1, 'Agent cache resolves the matching row');
assert.equal(agentIndexContext.findAgentEntryIndex('node-a'), 0, 'Agent cache preserves first-match behavior for duplicate codes');
agentIndexContext.agentEntries.value = [{ code: 'node-c' }];
assert.equal(agentIndexContext.findAgentEntryIndex('node-c'), 0, 'replacing the Agent snapshot rebuilds its index');
assert.equal(agentIndexContext.findAgentEntryIndex('node-a'), -1, 'replaced Agent snapshots do not leak old index entries');

const overviewIndexHelper = source.match(/const overviewRemoteNodeIndexes = new WeakMap\(\);[\s\S]*?const findOverviewRemoteNodeIndex = \(nodes, machineCode\) => \{[\s\S]*?\n    \};/);
assert.ok(overviewIndexHelper, 'overview remote-node index cache must exist');
const overviewIndexContext = {};
vm.runInNewContext(overviewIndexHelper[0] + '\nthis.findOverviewRemoteNodeIndex = findOverviewRemoteNodeIndex;', overviewIndexContext);
const overviewRows = [{ machine_code: 'node-x' }, { machine_code: 'node-y' }];
assert.equal(overviewIndexContext.findOverviewRemoteNodeIndex(overviewRows, 'node-y'), 1, 'overview cache resolves the matching node');
assert.equal(overviewIndexContext.findOverviewRemoteNodeIndex(overviewRows, 'missing'), -1, 'overview cache reports missing nodes');
assert.equal(overviewIndexContext.findOverviewRemoteNodeIndex([{ machine_code: 'node-z' }], 'node-z'), 0,
  'replacement overview snapshots receive independent indexes');

assert.equal(telemetryBranch[0].includes('loadAgentsData()'), false,
  'telemetry events must not trigger full Agent inventory reads; binding/heartbeat lifecycle owns list refreshes');

assert.equal(heartbeatBranch[0].includes('loadAgentsData()'), false,
  'heartbeat events must not trigger full Agent inventory reads when the dashboard inventory is not loaded');


// Agent inventory snapshot projection is a pure, dependency-injected transformation.
const snapshotWindow = {};
vm.runInNewContext(agentSnapshotSource, { window: snapshotWindow });
assert.equal(typeof snapshotWindow.S5MAdminAgentSnapshot.project, 'function',
  'Agent snapshot module must expose its projection API');
const projectionCalls = { heartbeat: 0, telemetry: 0, version: 0, timestamp: 0 };
const projectionHelpers = {
  isAgentHeartbeatOnline(lastSeen, now) {
    projectionCalls.heartbeat++;
    const age = Number(now) - Number(lastSeen);
    return Number(lastSeen) > 0 && age >= -30 && age <= 90;
  },
  normalizeTelemetryFields(status, receivedAt) {
    projectionCalls.telemetry++;
    return { telemetryUpdatedAt: Number(receivedAt) || 0, telemetrySampledAt: Number(status.telemetry_sampled_at_ms) || 0,
      telemetryStale: status.telemetry_stale === true, connections: Number(status.connections) || 0 };
  },
  normalizeMihomoVersion(value) {
    projectionCalls.version++;
    return String(value || '').trim();
  },
  formatAgentTimestamp(value) {
    projectionCalls.timestamp++;
    return Number(value) > 0 ? 'ts:' + Number(value) : '';
  }
};
const command = { id: 'cmd-1', status: 'queued' };
const result = {
  'node-old': { last_seen: 800, authorized: false, token_configured: false, status: { hostname: 'old-host', received_at: 1 } },
  'node-new': {
    last_seen: 1000, remark: 'primary', authorized: true, token_configured: true, _enabled: true,
    pending_command: command, command_result: { id: 'cmd-0', status: 'success' },
    status: {
      received_at: 900, hostname: 'host-a', os: 'linux', arch: 'amd64', mihomo_version: ' v1.2 ',
      telemetry_received_at_ms: 700000, telemetry_sampled_at_ms: 699000, connections: 7,
      mihomo_process_running: true, mihomo_api_healthy: true, runtime_platform: 'linux/amd64',
      tun_supported: true, _image_included: true, _available: true, _control_supported: true,
      _running: true, _enabled: false, _domestic_listener: true, _dns_healthy: true,
      _last_error: 'none', _version: 'runtime-2', _config_sha256: 'abc'
    }
  },
  'node-process-failed': {
    last_seen: 999, status: { received_at: 900, mihomo_process_running: false, last_error: 'process stopped' }
  },
  'node-api-failed': {
    last_seen: 998, status: { received_at: 900, hostname: 'api-host', mihomo_api_healthy: false }
  },
  'node-no-status': { last_seen: 0, status: null }
};
const originalResult = JSON.stringify(result);
const projected = snapshotWindow.S5MAdminAgentSnapshot.project(result, 1000, projectionHelpers);
assert.deepEqual(Array.from(projected, item => item.code), [
  'node-new', 'node-process-failed', 'node-api-failed', 'node-old', 'node-no-status'
], 'Agent snapshots must be sorted by last_seen descending');
const newest = projected[0];
assert.equal(newest.authorized, true);
assert.equal(newest.tokenConfigured, true);
assert.equal(newest.online, true);
assert.equal(newest.hostname, 'host-a');
assert.equal(newest.mihomoVersion, 'v1.2');
assert.equal(newest.mihomoRunning, true);
assert.equal(newest.mihomoApiHealthy, true);
assert.equal(newest.runtimePlatformReported, true);
assert.equal(newest.tunSupported, true);
assert.equal(newest.ImageIncludedReported, true);
assert.equal(newest.ImageIncluded, true);
assert.equal(newest.CapabilityReported, true);
assert.equal(newest.ControlSupported, true);
assert.equal(newest.Running, true);
assert.equal(newest.Enabled, true, 'top-level _enabled retains precedence over status._enabled');
assert.equal(newest.DNSHealthy, true);
assert.equal(newest.LastError, 'none');
assert.equal(newest.Version, 'runtime-2');
assert.equal(newest.ConfigHash, 'abc');
assert.equal(newest.telemetryUpdatedAt, 700000);
assert.equal(newest.telemetrySampledAt, 699000);
assert.equal(newest.updated_at, 'ts:1000');
assert.equal(newest.telemetryUpdatedAtLabel, 'ts:700');
assert.equal(newest.pendingCommand, command);
assert.equal(newest.commandResult.status, 'success');
assert.equal(projected[1].runtimeMessage, 'process stopped',
  'Mihomo process failure must preserve the Agent-provided diagnostic');
assert.equal(projected[2].runtimeMessage, 'Mihomo API 健康检查未通过',
  'Mihomo API failure must have a distinct diagnostic');
assert.equal(projected[3].online, false, 'expired heartbeat must be offline');
assert.equal(projected[3].runtimeMessage, '运行状态已记录，但心跳已超时；请检查 Agent 进程和网络连接');
assert.equal(projected[4].runtimeMessage, '尚无通信记录；请检查 Agent 是否启动、绑定 Token 和主控地址');
assert.equal(JSON.stringify(result), originalResult, 'projection must not mutate the source Agent map');
assert.equal(projectionCalls.heartbeat, 5);
assert.equal(projectionCalls.telemetry, 5);
assert.equal(projectionCalls.version, 5);
assert.equal(projectionCalls.timestamp, 6,
  'heartbeat timestamp formatting runs for every row, while telemetry formatting runs only for positive receive timestamps');
const emptyProjection = snapshotWindow.S5MAdminAgentSnapshot.project({}, 1000, projectionHelpers);
assert.equal(emptyProjection.length, 0, 'empty Agent maps must produce an empty snapshot');
assert.throws(() => snapshotWindow.S5MAdminAgentSnapshot.project([], 1000, projectionHelpers),
  /Agent snapshot data must be an object map/,
  'invalid array payloads must be rejected at the pure module boundary');
