(function (global) {
  'use strict';

  const findProxyArray = (obj) => {
    if (Array.isArray(obj)) {
      if (obj.length > 0 && typeof obj[0] === 'object' && (obj[0].server || obj[0].address)) return obj;
      for (let item of obj) { const res = findProxyArray(item); if (res) return res; }
    } else if (obj !== null && typeof obj === 'object') {
      for (let key of ['proxies', 'nodes', 'servers', 'list', 'items', 'data']) {
        if (obj[key]) { const res = findProxyArray(obj[key]); if (res) return res; }
      }
      for (let key in obj) { if (Object.prototype.hasOwnProperty.call(obj, key)) { const res = findProxyArray(obj[key]); if (res) return res; } }
    }
    return null;
  };

  const v2rayNOutboundLinks = (root) => {
    const candidates = [];
    const walk = (value) => {
      if (!value || typeof value !== 'object') return;
      if (Array.isArray(value)) { value.forEach(walk); return; }
      if (Array.isArray(value.outbounds)) candidates.push(...value.outbounds);
      for (const child of Object.values(value)) if (child && typeof child === 'object') walk(child);
    };
    walk(root);
    // Older v2rayN exports use a root-level servers[] array with address/id
    // and omit both protocol and outbounds. Normalize that schema to the
    // same outbound converter so uploads and server-side imports agree.
    if (!candidates.length && root && !Array.isArray(root) && Array.isArray(root.servers)) {
      for (const server of root.servers) {
        if (!server || typeof server !== 'object') continue;
        const id = String(server.id || server.uuid || '').trim();
        const address = String(server.address || server.server || '').trim();
        const port = Number(server.port || server.server_port || 0);
        if (!id || !address || !Number.isInteger(port) || port < 1 || port > 65535) continue;
        const network = String(server.network || server.net || 'tcp').toLowerCase();
        const user = { id, alterId: server.alterId ?? server.aid ?? 0, security: server.security || server.cipher || 'auto' };
        const streamSettings = { network };
        if (network === 'ws') {
          streamSettings.wsSettings = { path: String(server.path || ''), headers: server.host ? { Host: String(server.host) } : {} };
        } else if (network === 'grpc') {
          streamSettings.grpcSettings = { serviceName: String(server.serviceName || server.path || '') };
        }
        candidates.push({
          tag: String(server.remarks || server.remark || server.name || ''),
          protocol: 'vmess',
          settings: { vnext: [{ address, port, users: [user] }] },
          streamSettings
        });
      }
    }
    const links = [];
    for (const [index, outbound] of candidates.entries()) {
      const protocol = String(outbound.protocol || outbound.type || '').toLowerCase();
      if (!['vmess', 'vless', 'trojan', 'shadowsocks', 'socks', 'http'].includes(protocol)) continue;
      const settings = outbound.settings || {};
      const endpoint = (settings.vnext || [])[0] || (settings.servers || [])[0] || {};
      const user = (endpoint.users || [])[0] || {};
      const server = String(endpoint.address || endpoint.server || '').trim();
      const port = Number(endpoint.port || 0);
      if (!server || !Number.isInteger(port) || port < 1 || port > 65535) continue;
      const host = server.includes(':') && !server.startsWith('[') ? '[' + server + ']' : server;
      const name = String(outbound.tag || outbound.name || `节点-${index + 1}`).replace(/[\r\n#]/g, ' ');
      const stream = outbound.streamSettings || {};
      const network = String(stream.network || 'tcp').toLowerCase();
      const security = String(stream.security || '').toLowerCase();
      const tls = stream.tlsSettings || {};
      const reality = stream.realitySettings || {};
      const sni = String(tls.serverName || reality.serverName || '');
      const query = new URLSearchParams();
      if (network) query.set('type', network);
      if (security === 'tls' || security === 'reality') query.set('security', security);
      if (sni) query.set('sni', sni);
      if (tls.fingerprint || reality.fingerprint) query.set('fp', tls.fingerprint || reality.fingerprint);
      if (user.flow) query.set('flow', user.flow);
      if (network === 'ws') {
        const ws = stream.wsSettings || {};
        if (ws.path) query.set('path', ws.path);
        const host = ws.headers && (ws.headers.Host || ws.headers.host);
        if (host) query.set('host', host);
      } else if (network === 'grpc') {
        const grpc = stream.grpcSettings || {};
        if (grpc.serviceName) query.set('serviceName', grpc.serviceName);
      }
      const fragment = encodeURIComponent(name);
      if (protocol === 'vmess') {
        const ws = stream.wsSettings || {};
        const tcpHeader = (stream.tcpSettings || {}).header || {};
        const tcpRequest = tcpHeader.request || {};
        const tcpHeaders = tcpRequest.headers || {};
        const tcpHost = tcpHeaders.Host || tcpHeaders.host || [];
        const grpc = stream.grpcSettings || {};
        const alpn = Array.isArray(tls.alpn) ? tls.alpn.join(',') : String(tls.alpn || '');
        const fingerprint = String(tls.fingerprint || '');
        const vmess = {
          v: '2', ps: name, add: server, port: String(port),
          id: String(user.id || ''), aid: String(user.alterId ?? 0),
          scy: String(user.security || 'auto'), net: network,
          type: String(tcpHeader.type || 'none'),
          tls: security === 'tls' ? 'tls' : '', sni,
          host: String(ws.headers?.Host || ws.headers?.host || tcpHost[0] || ''),
          path: String(ws.path || (Array.isArray(tcpRequest.path) ? tcpRequest.path[0] : tcpRequest.path) || grpc.serviceName || ''),
          alpn, fp: fingerprint
        };
        if (!vmess.id) continue;
        links.push('vmess://' + btoa(unescape(encodeURIComponent(JSON.stringify(vmess)))));
      } else if (protocol === 'vless') {
        const id = String(user.id || '');
        if (!id) continue;
        if (security === 'reality') {
          if (reality.publicKey) query.set('pbk', reality.publicKey);
          if (reality.shortId) query.set('sid', reality.shortId);
        }
        links.push('vless://' + encodeURIComponent(id) + '@' + host + ':' + port + '?' + query.toString() + '#' + fragment);
      } else if (protocol === 'trojan') {
        const password = String(endpoint.password || '');
        if (!password) continue;
        links.push('trojan://' + encodeURIComponent(password) + '@' + host + ':' + port + '?' + query.toString() + '#' + fragment);
      } else if (protocol === 'shadowsocks') {
        const method = String(endpoint.method || '');
        const password = String(endpoint.password || '');
        if (!method || !password) continue;
        const auth = btoa(unescape(encodeURIComponent(method + ':' + password)));
        links.push('ss://' + auth + '@' + host + ':' + port + '#' + fragment);
      } else {
        const users = endpoint.users || [];
        const auth = users[0] ? encodeURIComponent(String(users[0].user || '')) + ':' + encodeURIComponent(String(users[0].pass || '')) + '@' : '';
        links.push((protocol === 'socks' ? 'socks5' : 'http') + '://' + auth + host + ':' + port + '#' + fragment);
      }
    }
    return links;
  };

  const parseJSON = (content) => {
    const parsedJSON = typeof content === 'string' ? JSON.parse(content) : content;
    const v2rayLinks = v2rayNOutboundLinks(parsedJSON);
    if (v2rayLinks.length) return { links: v2rayLinks, format: 'v2rayn' };

    const arr = findProxyArray(parsedJSON);
    if (!arr || !arr.length) throw new Error('找不到包含 server/address 的节点数组');
    const inheritedProtocol = String(parsedJSON && !Array.isArray(parsedJSON) ? (parsedJSON.protocol || parsedJSON.type || parsedJSON.scheme || '') : '').trim().toLowerCase();
    const lines = arr.map((item, index) => {
      const name = String(item.name || item.remark || item.remarks || item.proxy_name || item.ps || `节点-${index + 1}`).trim().replace(/[\r\n#]/g, ' ');
      const directURI = String(item.uri || item.url || item.link || item.proxy || item.vmess_link || item.vmessLink || '').trim();
      if (directURI && /^(socks5|socks|http|https|ss|vmess|vless|trojan):\/\//i.test(directURI)) {
        return directURI.includes('#') ? directURI : directURI + '#' + encodeURIComponent(name);
      }
      let type = String(item.type || item.protocol || item.scheme || item.configType || item.config_type || item.protocolType || inheritedProtocol || '').trim().toLowerCase();
      // Legacy v2rayN export: {version, remarks, servers:[{address,port,id,alterId,security,network,path}]}
      // does not declare a protocol. An id plus VMess transport fields identifies VMess.
      if (!type && (item.id || item.uuid) && (item.alterId !== undefined || item.aid !== undefined || item.network || item.net)) type = 'vmess';
      if (type === 'socks') type = 'socks5';
      if (type === 'https') type = 'http';
      const server = String(item.server || item.address || item.host || item.add || '').trim();
      const port = Number(item.port || item.server_port || item.serverPort || 0);
      if (!server || !Number.isInteger(port) || port < 1 || port > 65535) return '';
      if (!['socks5', 'socks', 'http', 'https', 'ss', 'vmess', 'vless', 'trojan'].includes(type)) return '';
      const host = server.includes(':') && !server.startsWith('[') ? '[' + server + ']' : server;
      const fragment = encodeURIComponent(name);
      const username = item.username == null ? '' : String(item.username);
      const password = item.password == null ? '' : String(item.password);
      const tls = item.tls === true || String(item.tls).toLowerCase() === 'true' || ['tls', 'reality'].includes(String(item.security || item.streamSecurity || '').toLowerCase());
      if (type === 'vmess') {
        const ws = item['ws-opts'] || item.wsOpts || {};
        const headers = ws.headers || {};
        const uuid = String(item.uuid || item.id || '');
        if (!uuid) return '';
        const vmess = {
          v: '2', ps: name, add: server, port: String(port),
          id: uuid, aid: String(item.alterId ?? item.aid ?? 0),
          scy: String(item.cipher || item.scy || (['tls', 'reality'].includes(String(item.security || '').toLowerCase()) ? 'auto' : (item.security || 'auto'))),
          net: String(item.network || item.net || 'tcp'),
          type: String(item.headerType || 'none'),
          tls: tls ? 'tls' : '',
          sni: String(item.servername || item.sni || ''),
          host: String(headers.Host || headers.host || item.host || item.requestHost || ''),
          path: String(ws.path || item.path || '')
        };
        const encoded = btoa(unescape(encodeURIComponent(JSON.stringify(vmess))));
        return 'vmess://' + encoded;
      }
      if (type === 'ss') {
        const cipher = String(item.cipher || item.method || '');
        if (!cipher || !password) return '';
        const auth = btoa(unescape(encodeURIComponent(cipher + ':' + password)));
        return 'ss://' + auth + '@' + host + ':' + port + '#' + fragment;
      }
      const query = new URLSearchParams();
      const network = String(item.network || item.net || '');
      if (network) query.set('type', network);
      if (tls) query.set('security', item.security || item.streamSecurity || 'tls');
      const sni = String(item.servername || item.sni || '');
      if (sni) query.set('sni', sni);
      const publicKey = String(item.publicKey || item.public_key || item.pbk || '');
      const shortId = String(item.shortId || item.short_id || item.sid || '');
      const fingerprint = String(item.fingerprint || item.fp || '');
      if (publicKey) query.set('pbk', publicKey);
      if (shortId) query.set('sid', shortId);
      if (fingerprint) query.set('fp', fingerprint);
      const flow = String(item.flow || '');
      if (flow) query.set('flow', flow);
      const ws = item['ws-opts'] || item.wsOpts || {};
      const headers = ws.headers || {};
      if (network === 'ws') {
        if (headers.Host || headers.host || item.requestHost) query.set('host', headers.Host || headers.host || item.requestHost);
        if (ws.path || item.path) query.set('path', ws.path || item.path);
      }
      const auth = type === 'vless'
        ? encodeURIComponent(String(item.uuid || item.id || username))
        : (type === 'trojan'
          ? encodeURIComponent(password || username)
          : ((username || password) ? encodeURIComponent(username) + ':' + encodeURIComponent(password) : ''));
      const queryString = query.toString();
      return type + '://' + auth + (auth ? '@' : '') + host + ':' + port + (queryString ? '?' + queryString : '') + '#' + fragment;
    }).filter(Boolean);
    if (!lines.length) throw new Error('无法识别代理协议或缺少有效服务器/端口。请确保 JSON 节点包含 type/protocol，或提供完整代理链接。');
    return { links: lines, format: 'generic' };
  };

  global.S5MAdminProxyImport = Object.freeze({ parseJSON });
})(window);
