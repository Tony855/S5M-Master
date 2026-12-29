(function (root) {
  'use strict';
  function createTransport(options) {
    const getToken = options.getToken;
    const onStatus = options.onStatus || function () {};
    const onDisconnect = options.onDisconnect || function () {};
    const onRetry = options.onRetry || function () {};
    const createAbortController = options.createAbortController || (() => new AbortController());
    const setTimer = options.setTimeout || ((fn, ms) => setTimeout(fn, ms));
    const clearTimer = options.clearTimeout || (id => clearTimeout(id));
    const random = options.random || Math.random;
    let socket = null, stopped = false, connecting = false, generation = 0, retryAttempt = 0;
    let retryTimer = null, stableTimer = null, ticket = null, connectTimer = null;
    const clear = name => { if (name !== null) clearTimer(name); };
    const clearRetry = () => { clear(retryTimer); retryTimer = null; };
    const clearStable = () => { clear(stableTimer); stableTimer = null; };
    const clearConnect = () => { clear(connectTimer); connectTimer = null; };
    const scheduleRetry = () => {
      if (stopped || !getToken() || retryTimer !== null) return;
      retryAttempt += 1;
      const base = Math.min(30000, 1000 * Math.pow(2, Math.min(retryAttempt - 1, 5)));
      retryTimer = setTimer(() => { retryTimer = null; if (!stopped && getToken()) onRetry(); },
        Math.min(30000, Math.floor(base * (0.8 + random() * 0.4))));
    };
    const isCurrent = value => value === generation && !stopped && Boolean(getToken());
    return {
      resume() { stopped = false; },
      beginAttempt() {
        if (!getToken() || socket || stopped || connecting) return null;
        clearRetry();
        connecting = true; generation += 1; onStatus('connecting'); return generation;
      },
      beginTicket(value) {
        if (!isCurrent(value)) return null;
        const controller = createAbortController();
        const item = { controller, timer: null, signal: controller.signal };
        ticket = item;
        item.timer = setTimer(() => { item.timer = null; controller.abort(); }, 10000);
        return item;
      },
      finishTicket(item) {
        if (!item) return;
        clear(item.timer); item.timer = null;
        if (ticket === item) ticket = null;
      },
      attachSocket(value, nextSocket, handlers) {
        if (!isCurrent(value)) { try { nextSocket.close(); } catch (_) {} return false; }
        connecting = false; socket = nextSocket;
        connectTimer = setTimer(() => {
          connectTimer = null;
          if (isCurrent(value) && socket === nextSocket && nextSocket.readyState === 0) {
            try { nextSocket.close(); } catch (_) {}
          }
        }, 10000);
        nextSocket.onopen = () => {
          if (!isCurrent(value) || socket !== nextSocket) { try { nextSocket.close(); } catch (_) {} return; }
          clearConnect(); onStatus('connected'); clearStable();
          stableTimer = setTimer(() => { stableTimer = null; retryAttempt = 0; }, 30000);
          clearRetry();
          if (handlers && handlers.open) handlers.open();
        };
        nextSocket.onmessage = event => {
          if (isCurrent(value) && socket === nextSocket && handlers && handlers.message) handlers.message(event);
        };
        nextSocket.onerror = () => { try { nextSocket.close(); } catch (_) {} };
        nextSocket.onclose = () => {
          if (value !== generation) return;
          clearConnect();
          const wasCurrent = socket === nextSocket;
          if (wasCurrent) socket = null;
          if (!wasCurrent) return;
          if (handlers && handlers.close) handlers.close();
          if (stopped || !getToken()) return;
          clearStable(); onStatus('reconnecting'); scheduleRetry();
        };
        return true;
      },
      isCurrent,
      fail(value) {
        if (!isCurrent(value)) return;
        connecting = false; onStatus('reconnecting'); scheduleRetry();
      },
      getSocket() { return socket; },
      stop() {
        stopped = true; retryAttempt = 0; generation += 1; connecting = false;
        clearStable(); clearConnect(); clearRetry();
        if (ticket) { clear(ticket.timer); ticket.controller.abort(); ticket = null; }
        onStatus('disconnected'); onDisconnect();
        if (socket) {
          const current = socket; socket = null;
          current.onopen = null; current.onmessage = null; current.onerror = null; current.onclose = null;
          try { current.close(); } catch (_) {}
        }
      }
    };
  }
  root.S5MAdminWSTransport = { createTransport };
})(window);
