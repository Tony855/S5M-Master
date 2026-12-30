'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const agentModule = fs.readFileSync('server/web/admin-agents.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const loader = agentModule.match(/const loadMachineProxyModes = async \(items\) => \{[\s\S]*?\n    \};/);
assert.ok(loader, 'machine proxy mode loader must exist');
assert.match(loader[0], /machineProxyModeLoadErrors\[code\] = message/,
  'failed mode loads must be represented per machine');
assert.match(loader[0], /if \(isCurrent\(code\) && !machineProxyModesQueuedCodes\.has\(code\)\) machineProxyModeLoading\[code\] = false/,
  'per-machine loading state must be cleared unless a queued follow-up is still pending');
assert.match(loader[0], /!data \|\| typeof data !== 'object' \|\| Array\.isArray\(data\)/,
  'invalid response shapes must not silently look like successful defaults');
assert.match(loader[0], /codes\.some\(code => typeof data\[code\] !== 'string'\)/,
  'missing per-machine mode values must not be replaced with a guessed default');
assert.match(html, /读取代理模式失败：\{\{ machineProxyModeLoadErrors\[selectedAgent\.code\] \}\}/,
  'the selected-device detail must show the mode load error');
assert.match(html, /@click="loadMachineProxyModes\(\[\{ code: selectedAgent\.code \}\]\)"/,
  'the selected-device detail must provide a retry action');
assert.match(agentModule, /machineProxyModeLoading\[machineCode\] \|\| machineProxyModeLoadErrors\[machineCode\]/,
  'saving must be blocked while the mode is loading or failed');
assert.match(html, /:disabled="machineProxyModeLoading\[selectedAgent\.code\] \|\| Boolean\(machineProxyModeLoadErrors\[selectedAgent\.code\]\)"/,
  'mode selector and save action must stay disabled until a valid value is loaded');
assert.match(agentModule, /page\.value === 'instances'\) Promise\.resolve\(\)\.then\(\(\) => \{[\s\S]*loadMachineProxyModes\(list\)[\s\S]*loadAgentConfigDetails\(list\)[\s\S]*\}\)/,
  'proxy modes must load asynchronously only for the instances page, without blocking unrelated Agent list refreshes');
assert.match(agentModule, /generation !== hostIsolationLoadGeneration \|\| hostIsolationMachineCode\.value !== machineCode/,
  'late host-isolation responses must not overwrite another Agent dialog');
assert.match(agentModule, /generation !== kernelUpdateLoadGeneration \|\| kernelUpdateMachineCode\.value !== machineCode/,
  'late Mihomo update-info responses must not overwrite another Agent dialog');
assert.match(agentModule, /if \(generation !== kernelUpdateLoadGeneration \|\| kernelUpdateMachineCode\.value !== machineCode\) return;/,
  'the update confirmation must remain bound to the Agent whose info was loaded');

assert.match(loader[0], /machineProxyModeLoadGeneration\[code\] = generations\[code\]/,
  'each reload must advance a per-machine request generation');
assert.match(loader[0], /if \(!isCurrent\(code\)\) return/,
  'stale proxy-mode responses must not overwrite newer results');
assert.match(loader[0], /if \(isCurrent\(code\) && !machineProxyModesQueuedCodes\.has\(code\)\) machineProxyModeLoading\[code\] = false/,
  'stale requests must not release a newer request loading lock, and queued requests must retain loading state');

console.log('PASS admin instance proxy-mode feedback regression tests');
