'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('server/web/admin-ws-rpc.js', 'utf8');
const window = {};
vm.runInNewContext(source, { window });
const createRequestManager = window.S5MAdminWSRPC.createRequestManager;

function fixture() {
  let sequence = 0;
  let timerSequence = 0;
  const timers = new Map();
  const cleared = [];
  const sent = [];
  const socket = {
    readyState: 1,
    send(value) {
      if (this.throwOnSend) throw new Error('socket closed');
      sent.push(JSON.parse(value));
    }
  };
  let connected = true;
  const manager = createRequestManager({
    getSocket: () => socket,
    isConnected: () => connected,
    openState: 1,
    createRequestId: () => 'request-' + (++sequence),
    timeoutMs: 36000,
    setTimeoutFn: callback => {
      const id = ++timerSequence;
      timers.set(id, () => {
        timers.delete(id);
        callback();
      });
      return id;
    },
    clearTimeoutFn: id => {
      cleared.push(id);
      timers.delete(id);
    }
  });
  return { manager, socket, sent, timers, cleared, setConnected: value => { connected = value; } };
}

async function main() {
  {
    const f = fixture();
    f.setConnected(false);
    await assert.rejects(f.manager.send({ type: 'agents.list.get' }), /实时通道未连接/);
    assert.equal(f.manager.pendingCount, 0);
    assert.equal(f.timers.size, 0);
  }

  {
    const f = fixture();
    const pending = f.manager.send({ type: 'agents.list.get', scope: 'all' });
    assert.equal(f.manager.pendingCount, 1);
    assert.equal(f.sent.length, 1);
    assert.deepEqual(f.sent[0], { type: 'agents.list.get', scope: 'all', request_id: 'request-1' });
    const response = { type: 'request.result', request_id: 'request-1', ok: true, data: { ok: true } };
    assert.equal(f.manager.resolve(response), true);
    assert.equal(await pending, response);
    assert.equal(f.manager.pendingCount, 0);
    assert.equal(f.timers.size, 0);
    assert.equal(f.manager.resolve(response), false, 'duplicate/late responses are ignored');
  }

  {
    const f = fixture();
    const pending = f.manager.send({ type: 'agent.binding.update' });
    const response = { type: 'request.result', request_id: 'request-1', ok: false, error: 'denied', bound_nodes: ['node-a'] };
    assert.equal(f.manager.resolve(response), true);
    await assert.rejects(pending, error => error.message === 'denied' && error.bound_nodes[0] === 'node-a');
    assert.equal(f.manager.pendingCount, 0);
  }

  {
    const f = fixture();
    const pending = f.manager.send({ type: 'agents.list.get' });
    const timer = Array.from(f.timers.keys())[0];
    f.timers.get(timer)();
    await assert.rejects(pending, /实时操作等待超时/);
    assert.equal(f.manager.pendingCount, 0);
    assert.equal(f.timers.size, 0);
  }

  {
    const f = fixture();
    f.socket.throwOnSend = true;
    await assert.rejects(f.manager.send({ type: 'agents.list.get' }), /发送实时操作失败：socket closed/);
    assert.equal(f.manager.pendingCount, 0);
    assert.equal(f.timers.size, 0);
  }

  {
    const f = fixture();
    const first = f.manager.send({ type: 'agents.list.get' });
    const second = f.manager.send({ type: 'proxies.list.get' });
    assert.equal(f.manager.rejectAll('实时通道已断开，操作结果未确认'), 2);
    await assert.rejects(first, /操作结果未确认/);
    await assert.rejects(second, /操作结果未确认/);
    assert.equal(f.manager.pendingCount, 0);
    assert.equal(f.timers.size, 0);
  }

  {
    const f = fixture();
    const pending = f.manager.send({ type: 'agents.list.get' });
    assert.equal(f.manager.resolve({ type: 'request.result', request_id: 'unknown', ok: true }), false);
    assert.equal(f.manager.pendingCount, 1);
    f.manager.rejectAll('test cleanup');
    await assert.rejects(pending, /test cleanup/);
  }

  console.log('admin websocket RPC request manager tests passed');
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
