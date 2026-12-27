'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');

const source = fs.readFileSync('server/web/app.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');

assert.doesNotMatch(source, /configDnsNameservers|defaultConfigDnsNameservers/,
  'ordinary DNS upstreams must not be maintained as per-device quick settings');
assert.doesNotMatch(html, /v-model="configDnsNameservers"/,
  'node YAML editor must not expose a duplicate ordinary DNS default pool');
assert.match(source, /const loadDnsSettings = async \(\) => \{[\s\S]*settings\.get[\s\S]*mihomo_dns_nameservers/,
  'Master DNS settings must be loaded from the authenticated settings API');
assert.match(source, /const saveDnsSettings = async \(\) => \{[\s\S]*api\('\/api\/v1\/settings'[\s\S]*mihomo_dns_nameservers/,
  'Master DNS settings must be saved through the validated settings API');
assert.match(html, /主控 DNS 策略/,
  'system page must expose the Master DNS policy section');
assert.match(html, /v-model="dnsDefaultResolversText"/,
  'system page must expose the Master ordinary encrypted resolver pool');
assert.match(html, /v-model="dnsBootstrapResolversText"/,
  'system page must expose the separate Bootstrap DNS pool');
assert.match(html, /不会自动覆盖设备配置或自动 Apply/,
  'Master DNS edits must explain the manual review and Apply boundary');

const quickSettings = source.match(/const applyConfigQuickSettings = async? \(\) => \{[\s\S]*?\n    \};/);
assert.ok(quickSettings, 'per-node TUN/DNS enable quick settings must remain available');
assert.match(quickSettings[0], /setYamlScalar\(yaml, 'dns', 'enable'/,
  'per-node DNS module toggle must remain');
assert.doesNotMatch(quickSettings[0], /nameserver/,
  'per-node quick settings must not write the Master-managed ordinary resolver pool');

console.log('PASS Master DNS settings and per-node quick settings regression tests');
