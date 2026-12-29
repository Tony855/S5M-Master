#!/usr/bin/env node
'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const moduleSource = fs.readFileSync('server/web/admin-proxy-import.js', 'utf8');
const sandbox = {
  window: {},
  URLSearchParams,
  btoa: globalThis.btoa,
  unescape,
  encodeURIComponent
};
vm.runInNewContext(moduleSource, sandbox);
const parseJSON = sandbox.window.S5MAdminProxyImport.parseJSON;
assert.equal(typeof parseJSON, 'function', 'proxy import module must expose its JSON parser');
const proxyModuleSource = fs.readFileSync('server/web/admin-proxies.js', 'utf8');
const htmlSource = fs.readFileSync('server/web/index.html', 'utf8');
assert.ok(proxyModuleSource.includes('windowRef.S5MAdminProxyImport.parseJSON(content)'),
  'file upload UI must delegate JSON conversion to the extracted parser');
assert.ok(proxyModuleSource.includes("parsed.links.join('\\n')"),
  'parsed proxy links must be joined with actual newline characters');
assert.ok(htmlSource.indexOf('/admin-proxy-import.js') < htmlSource.indexOf('/admin-proxies.js')
  && htmlSource.indexOf('/admin-proxies.js') < htmlSource.indexOf('/app.js'),
  'proxy import parser and proxy domain must load before the Vue application');

const config = {
  outbounds: [
    {
      tag: 'VLESS Reality',
      protocol: 'vless',
      settings: { vnext: [{ address: 'edge.example.test', port: 443, users: [{ id: 'vless-uuid', flow: 'xtls-rprx-vision' }] }] },
      streamSettings: {
        network: 'tcp',
        security: 'reality',
        realitySettings: { serverName: 'www.example.test', publicKey: 'public-key', shortId: 'abcd', fingerprint: 'chrome' }
      }
    },
    {
      tag: 'VMess WS TLS',
      protocol: 'vmess',
      settings: { vnext: [{ address: 'vmess.example.test', port: 8443, users: [{ id: 'vmess-uuid', alterId: 0, security: 'auto' }] }] },
      streamSettings: { network: 'ws', security: 'tls', tlsSettings: { serverName: 'cdn.example.test' }, wsSettings: { path: '/ws', headers: { Host: 'cdn.example.test' } } }
    },
    {
      tag: 'VMess TCP HTTP',
      protocol: 'vmess',
      settings: { vnext: [{ address: 'tcp.example.test', port: 443, users: [{ id: 'tcp-uuid', alterId: 0, security: 'auto' }] }] },
      streamSettings: {
        network: 'tcp', security: 'tls',
        tlsSettings: { serverName: 'sni.example.test', alpn: ['h2', 'http/1.1'], fingerprint: 'chrome' },
        tcpSettings: { header: { type: 'http', request: { path: ['/edge'], headers: { Host: ['cdn.example.test'] } } } }
      }
    },
    {
      tag: 'VMess gRPC',
      protocol: 'vmess',
      settings: { vnext: [{ address: 'grpc.example.test', port: 443, users: [{ id: 'grpc-uuid', alterId: 0, security: 'auto' }] }] },
      streamSettings: { network: 'grpc', grpcSettings: { serviceName: 'grpc-service' } }
    },
    {
      tag: 'SS node',
      protocol: 'shadowsocks',
      settings: { servers: [{ address: 'ss.example.test', port: 8388, method: '2022-blake3-aes-128-gcm', password: 'ss-secret' }] }
    }
  ]
};

const parsed = parseJSON(JSON.stringify(config));
assert.equal(parsed.format, 'v2rayn');
const links = parsed.links;
assert.equal(links.length, 5, 'all supported outbound protocols should be converted');
assert.ok(links[0].startsWith('vless://vless-uuid@edge.example.test:443?'));
assert.match(links[0], /security=reality/);
assert.match(links[0], /pbk=public-key/);
assert.match(links[0], /sid=abcd/);
assert.ok(links[1].startsWith('vmess://'));
const vmess = JSON.parse(Buffer.from(links[1].slice('vmess://'.length), 'base64').toString('utf8'));
assert.equal(vmess.id, 'vmess-uuid');
assert.equal(vmess.net, 'ws');
assert.equal(vmess.host, 'cdn.example.test');
assert.equal(vmess.path, '/ws');
assert.equal(vmess.tls, 'tls');
assert.ok(links[2].startsWith('vmess://'));
const vmessTCP = JSON.parse(Buffer.from(links[2].slice('vmess://'.length), 'base64').toString('utf8'));
assert.equal(vmessTCP.type, 'http');
assert.equal(vmessTCP.host, 'cdn.example.test');
assert.equal(vmessTCP.path, '/edge');
assert.equal(vmessTCP.alpn, 'h2,http/1.1');
assert.equal(vmessTCP.fp, 'chrome');
assert.ok(links[3].startsWith('vmess://'));
const vmessGRPC = JSON.parse(Buffer.from(links[3].slice('vmess://'.length), 'base64').toString('utf8'));
assert.equal(vmessGRPC.net, 'grpc');
assert.equal(vmessGRPC.path, 'grpc-service');
assert.ok(links[4].startsWith('ss://'));
// Exact legacy v2rayN export shape used by the user's 80-node file:
 // top-level protocol is absent; endpoints use address/id/alterId/security/network/path.
const legacyConfig = {
  version: '1.0',
  remarks: 'Mihomo IPv6 配置',
  servers: Array.from({ length: 80 }, (_, index) => ({
    address: '109.176.19.70',
    port: 24580 + index,
    id: 'legacy-vmess-uuid',
    alterId: 0,
    security: 'auto',
    network: 'ws',
    path: '/ws',
    remarks: `Mihomo-IPv6-${24580 + index}`
  }))
};
const legacyParsed = parseJSON(JSON.stringify(legacyConfig));
assert.equal(legacyParsed.format, 'v2rayn');
const legacyLinks = legacyParsed.links;
assert.equal(legacyLinks.length, 80, 'legacy v2rayN servers JSON must convert all 80 VMess nodes');
const legacyFirst = JSON.parse(Buffer.from(legacyLinks[0].slice('vmess://'.length), 'base64').toString('utf8'));
assert.equal(legacyFirst.add, '109.176.19.70');
assert.equal(legacyFirst.port, '24580');
assert.equal(legacyFirst.id, 'legacy-vmess-uuid');
assert.equal(legacyFirst.net, 'ws');
assert.equal(legacyFirst.path, '/ws');
assert.equal(legacyFirst.ps, 'Mihomo-IPv6-24580');

const genericParsed = parseJSON(JSON.stringify({
  groups: [{
    protocol: 'vless',
    proxies: [
      { name: 'IPv6 VLESS', type: 'vless', server: '2001:db8::10', port: 443, uuid: 'generic-uuid', network: 'ws', tls: true, sni: 'edge.example.test', path: '/vless', requestHost: 'cdn.example.test' },
      { name: 'SOCKS auth', type: 'socks', server: 'socks.example.test', port: 1080, username: 'user name', password: 'p@ss' },
      { name: 'Direct URI', uri: 'trojan://secret@node.example.test:443?security=tls' }
    ]
  }]
}));
assert.equal(genericParsed.format, 'generic');
assert.equal(genericParsed.links.length, 3, 'nested generic proxy arrays must preserve all supported entries');
assert.ok(genericParsed.links[0].startsWith('vless://generic-uuid@[2001:db8::10]:443?'));
assert.ok(genericParsed.links[1].startsWith('socks5://user%20name:p%40ss@socks.example.test:1080#'));
assert.equal(genericParsed.links[2], 'trojan://secret@node.example.test:443?security=tls#Direct%20URI');
assert.throws(() => parseJSON('{invalid json'), error => error && error.name === 'SyntaxError',
  'invalid JSON must be rejected even when the parser runs in a separate VM realm');
assert.throws(() => parseJSON(JSON.stringify({ unrelated: [{ value: 1 }] })), /找不到包含 server\/address 的节点数组/);

console.log('Proxy import parser tests passed.');
