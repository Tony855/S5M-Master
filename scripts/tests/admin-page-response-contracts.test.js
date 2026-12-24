'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const source = fs.readFileSync('server/web/app.js', 'utf8');

const overview = source.match(/const loadOverview = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(overview, 'dashboard overview loader must exist');
assert.match(overview[0], /const snapshot = result\.data/);
assert.match(overview[0], /!snapshot \|\| typeof snapshot !== 'object' \|\| Array\.isArray\(snapshot\)/,
  'malformed dashboard responses must be rejected');
assert.match(overview[0], /remote_nodes.*!Array\.isArray\(snapshot\.remote_nodes\)/,
  'a malformed remote-node collection must not replace the dashboard snapshot');
assert.match(overview[0], /overviewLoadError\.value = e\.message/);

const agents = source.match(/const loadAgentsData = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(agents, 'Agent list loader must exist');
assert.match(agents[0], /const data = result\.data/);
assert.match(agents[0], /!data \|\| typeof data !== 'object' \|\| Array\.isArray\(data\)/,
  'malformed Agent list responses must not be treated as an empty list');
assert.match(agents[0], /if \(!hasExistingData\) \{[\s\S]*agentLoadError\.value/);
assert.match(agents[0], /else \{\s*console\.warn\('静默刷新实例失败，保留现有列表'/,
  'a failed background refresh must preserve the last known Agent list');

const logs = source.match(/const loadSystemLogs = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(logs, 'system log loader must exist');
assert.match(logs[0], /typeof data\.logs !== 'string'/,
  'missing or malformed logs must be a read failure, not an empty log result');
assert.match(logs[0], /systemLogs\.value = data\.logs/);

const password = source.match(/const changeAdminPassword = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(password, 'password change handler must exist');
assert.match(password[0], /result\.ok !== true/,
  'password change must require an explicit successful WebSocket result');
assert.match(password[0], /服务器未确认密码修改成功/);

const token = source.match(/const generateAgentToken = async \(\) => \{[\s\S]*?\n    \};/);
assert.ok(token, 'Agent token generation handler must exist');
assert.match(token[0], /typeof data\.token !== 'string' \|\| !data\.token\.trim\(\)/,
  'token generation must reject missing or malformed token values');
assert.match(token[0], /finally \{ generating\.value = false; \}/,
  'token generation busy state must always be released');

console.log('PASS admin page response contract regression tests');
