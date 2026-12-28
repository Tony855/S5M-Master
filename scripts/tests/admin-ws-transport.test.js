'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const window = {};
vm.runInNewContext(fs.readFileSync('server/web/admin-ws-transport.js', 'utf8'), { window, AbortController, Math });
const timers = new Map(); let id = 0;
const setTimeoutFake = (fn, ms) => { const key = ++id; timers.set(key, { fn, ms }); return key; };
const clearTimeoutFake = key => timers.delete(key);
const fire = key => { const item = timers.get(key); if (item) { timers.delete(key); item.fn(); } };
let token = true, retries = 0, disconnects = 0; const statuses = [];
const transport = window.S5MAdminWSTransport.createTransport({
 getToken: () => token, onStatus: value => statuses.push(value), onRetry: () => retries++,
 onDisconnect: () => disconnects++, setTimeout: setTimeoutFake, clearTimeout: clearTimeoutFake, random: () => 0.5
});
const generation = transport.beginAttempt();
assert.equal(transport.beginAttempt(), null, 'duplicate attempt must be single-flight');
const ticket = transport.beginTicket(generation); assert.ok(ticket.signal); transport.finishTicket(ticket);
const socket = { readyState: 0, closeCount: 0, close() { this.closeCount++; if (this.onclose) this.onclose(); } };
let opened = 0, messages = 0, closed = 0;
transport.attachSocket(generation, socket, { open: () => opened++, message: () => messages++, close: () => closed++ });
const connectTimer = [...timers.entries()].find(([,v]) => v.ms === 10000)[0];
socket.readyState = 1; socket.onopen(); socket.onmessage({});
assert.equal(opened, 1); assert.equal(messages, 1); assert.equal(transport.getSocket(), socket);
assert.equal(timers.has(connectTimer), false, 'open clears connect deadline');
const stable = [...timers.entries()].find(([,v]) => v.ms === 30000)[0]; fire(stable);
socket.onclose(); assert.equal(closed, 1); assert.equal(transport.getSocket(), null);
assert.equal(statuses.at(-1), 'reconnecting');
assert.equal(timers.size, 1, 'only one retry timer remains after close');
const retry = [...timers.keys()][0]; fire(retry); assert.equal(retries, 1);
transport.stop(); assert.equal(disconnects, 1); assert.equal(timers.size, 0);
assert.equal(transport.getSocket(), null);

// A new explicit start after stop opens a fresh generation; stop detaches its callbacks.
transport.resume();
const nextGeneration = transport.beginAttempt();
const nextSocket = { readyState: 0, close() { if (this.onclose) this.onclose(); } };
let nextMessages = 0;
transport.attachSocket(nextGeneration, nextSocket, { message: () => nextMessages++ });
transport.stop();
assert.equal(timers.size, 0, 'stop clears every timer');
assert.equal(nextSocket.onmessage, null, 'stop detaches stale socket handlers');
assert.equal(disconnects, 2);
// Ticket timeout aborts the request controller; stop also clears the deadline.
transport.resume();
const ticketGeneration = transport.beginAttempt();
const pendingTicket = transport.beginTicket(ticketGeneration);
const ticketDeadline = [...timers.entries()].find(([,v]) => v.ms === 10000)[0];
fire(ticketDeadline);
assert.equal(pendingTicket.signal.aborted, true, 'ticket deadline aborts fetch');
transport.stop();
assert.equal(timers.size, 0);

// A socket that never opens is closed at the connect deadline and schedules one retry.
transport.resume();
const connectGeneration = transport.beginAttempt();
const stalledSocket = { readyState: 0, closeCount: 0, close() { this.closeCount++; if (this.onclose) this.onclose(); } };
transport.attachSocket(connectGeneration, stalledSocket, { close: () => closed++ });
const openDeadline = [...timers.entries()].find(([,v]) => v.ms === 10000)[0];
fire(openDeadline);
assert.equal(stalledSocket.closeCount, 1);
assert.equal(transport.getSocket(), null);
const retryDeadline = [...timers.entries()].find(([,v]) => v.ms === 1000)[0];
assert.ok(retryDeadline, 'first reconnect delay uses the one-second base');
transport.stop();

// Late callbacks from an old generation cannot mutate a replacement socket.
transport.resume();
const oldGeneration = transport.beginAttempt();
const oldSocket = { readyState: 1, close() { if (this.onclose) this.onclose(); } };
let staleMessages = 0;
transport.attachSocket(oldGeneration, oldSocket, { message: () => staleMessages++ });
oldSocket.onopen();
const staleMessage = oldSocket.onmessage;
const staleClose = oldSocket.onclose;
staleClose();
const pendingRetry = [...timers.keys()][0];
fire(pendingRetry);
const replacementGeneration = transport.beginAttempt();
const replacementSocket = { readyState: 0, close() { if (this.onclose) this.onclose(); } };
transport.attachSocket(replacementGeneration, replacementSocket, {});
staleMessage({});
staleClose();
assert.equal(staleMessages, 0);
assert.equal(transport.getSocket(), replacementSocket);
transport.stop();
assert.equal(timers.size, 0);
console.log('admin websocket transport lifecycle tests passed');
