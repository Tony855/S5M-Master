'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const configSource = fs.readFileSync('server/web/admin-config.js', 'utf8');
const configSandbox = { window: {} };
vm.runInNewContext(configSource, configSandbox, { filename: 'admin-config.js' });
assert.equal(typeof configSandbox.window.S5MAdminConfig.createConfig, 'function',
  'admin config module must expose an explicit factory');
const yaml = configSandbox.window.S5MAdminConfig.createConfig();

const source = fs.readFileSync('server/web/app.js', 'utf8');
const html = fs.readFileSync('server/web/index.html', 'utf8');
const nodeConfigSource = fs.readFileSync('server/web/admin-node-config.js', 'utf8');
const templateSource = fs.readFileSync('server/web/admin-templates.js', 'utf8');


assert.equal(yaml.yamlIndent('    enable: true'), 4);
assert.equal(yaml.yamlIndent('root: true'), 0);
const yamlDocument = [
  'ipv6: true # root comment',
  'dns:',
  '  enable: true # keep this comment',
  '  nameserver:',
  '    - https://dns.example/dns-query',
  'tun:',
  '  enable: false'
].join('\n');
assert.equal(yaml.readYamlScalar(yamlDocument, 'dns', 'enable'), 'true');
assert.equal(yaml.readYamlRootScalar(yamlDocument, 'ipv6'), 'true');
const changedDns = yaml.setYamlScalar(yamlDocument, 'dns', 'enable', 'false');
assert.match(changedDns, /  enable: false # keep this comment/,
  'updating a child scalar must preserve indentation and its inline comment');
assert.equal(yaml.readYamlScalar(changedDns, 'dns', 'enable'), 'false');
const addedDnsScalar = yaml.setYamlScalar(yamlDocument, 'dns', 'ipv6', 'true');
assert.match(addedDnsScalar, /dns:\n  ipv6: true\n  enable: true/,
  'a missing child scalar must be inserted at the existing child indentation');
const addedSection = yaml.setYamlScalar('mixed-port: 7890', 'tun', 'enable', 'true');
assert.match(addedSection, /mixed-port: 7890\n\ntun:\n  enable: true/,
  'a missing section must be appended without joining the previous root scalar');
const changedRoot = yaml.setYamlRootScalar(yamlDocument, 'ipv6', 'false');
assert.match(changedRoot, /^ipv6: false # root comment/m,
  'updating a root scalar must preserve its inline comment');
assert.equal(yaml.readYamlRootScalar(changedRoot, 'ipv6'), 'false');
const addedRoot = yaml.setYamlRootScalar('mixed-port: 7890', 'ipv6', 'true');
assert.match(addedRoot, /^ipv6: true\nmixed-port: 7890/);
assert.equal(yaml.readYamlScalar('dns:\n  enable: "true" # quoted', 'dns', 'enable'), 'true');
assert.throws(
  () => yaml.assertUniqueYamlSections(['tun:', '  enable: true', 'tun:'], ['tun']),
  /YAML 存在重复的顶层 tun 配置块/,
  'duplicate top-level sections must be rejected before editing'
);

assert.doesNotMatch(source, /configDnsNameservers|defaultConfigDnsNameservers/,
  'ordinary DNS upstreams must not be maintained as per-device quick settings');
assert.doesNotMatch(html, /v-model="configDnsNameservers"/,
  'node YAML editor must not expose a duplicate ordinary DNS default pool');
assert.match(templateSource, /const loadDnsSettings = async \(\) => \{[\s\S]*settings\.get[\s\S]*mihomo_dns_nameservers/,
  'Master DNS settings must be loaded from the authenticated settings API');
assert.match(templateSource, /const saveDnsSettings = async \(\) => \{[\s\S]*api\('\/api\/v1\/settings'[\s\S]*mihomo_dns_nameservers/,
  'Master DNS settings must be saved through the validated settings API');
assert.match(html, /主控 DNS 策略/,
  'system page must expose the Master DNS policy section');
assert.match(html, /每行一个 IP、udp:\/\/ 或 tcp:\/\/ 地址/,
  'Master DNS UI must document plaintext IP and explicit UDP/TCP resolver formats');
assert.match(html, /v-model="dnsProxyEnabled"/,
  'Master DNS UI must expose the shared DNS proxy egress switch');
assert.match(templateSource, /mihomo_dns_proxy_enabled/,
  'Master DNS proxy switch must load and persist through settings API');
assert.match(html, /v-model="dnsDefaultResolversText"/,
  'system page must expose the Master ordinary DNS resolver pool');
assert.match(html, /v-model="dnsBootstrapResolversText"/,
  'system page must expose the separate Bootstrap DNS pool');
assert.match(html, /不会自动覆盖设备配置或自动 Apply/,
  'Master DNS edits must explain the manual review and Apply boundary');

const quickSettings = nodeConfigSource.match(/const applyConfigQuickSettings = \(\) => \{[\s\S]*?\n    \};/);
assert.ok(quickSettings, 'per-node TUN/DNS enable quick settings must remain available');
assert.match(quickSettings[0], /setYamlScalar\(yaml, 'dns', 'enable'/,
  'per-node DNS module toggle must remain');
assert.doesNotMatch(quickSettings[0], /nameserver/,
  'per-node quick settings must not write the Master-managed ordinary resolver pool');

console.log('PASS Master DNS settings and per-node quick settings regression tests');
