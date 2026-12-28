(function (global) {
  'use strict';

  const createRequestManager = (options) => {
    const config = options || {};
    if (typeof config.getSocket !== 'function' || typeof config.isConnected !== 'function' ||
        typeof config.createRequestId !== 'function' || typeof config.setTimeoutFn !== 'function' && config.setTimeoutFn !== undefined ||
        typeof config.clearTimeoutFn !== 'function' && config.clearTimeoutFn !== undefined) {
      throw new TypeError('WebSocket RPC request manager dependencies are required');
    }
    const openState = config.openState;
    const timeoutMs = Number(config.timeoutMs) > 0 ? Number(config.timeoutMs) : 36000;
    const setTimeoutFn = config.setTimeoutFn || setTimeout;
    const clearTimeoutFn = config.clearTimeoutFn || clearTimeout;
    const pending = new Map();

    const send = payload => new Promise((resolve, reject) => {
      const socket = config.getSocket();
      if (!socket || socket.readyState !== openState || !config.isConnected()) {
        reject(new Error('实时通道未连接；请等待 WebSocket 恢复后重试'));
        return;
      }
      const requestId = config.createRequestId();
      const timeout = setTimeoutFn(() => {
        pending.delete(requestId);
        reject(new Error('实时操作等待超时，请刷新节点状态后确认任务是否已排队'));
      }, timeoutMs);
      pending.set(requestId, {
        resolve: value => { clearTimeoutFn(timeout); resolve(value); },
        reject: error => { clearTimeoutFn(timeout); reject(error); }
      });
      try {
        socket.send(JSON.stringify({ ...payload, request_id: requestId }));
      } catch (error) {
        clearTimeoutFn(timeout);
        pending.delete(requestId);
        reject(new Error('发送实时操作失败：' + (error.message || 'WebSocket 已断开')));
      }
    });

    const resolve = envelope => {
      if (!envelope || envelope.type !== 'request.result' || !envelope.request_id) return false;
      const request = pending.get(envelope.request_id);
      if (!request) return false;
      pending.delete(envelope.request_id);
      if (envelope.ok) request.resolve(envelope);
      else {
        const error = new Error(envelope.error || '实时操作失败');
        if (Array.isArray(envelope.bound_nodes)) error.bound_nodes = envelope.bound_nodes;
        request.reject(error);
      }
      return true;
    };

    const rejectAll = message => {
      const reason = String(message || '实时通道已断开，请重新连接后重试');
      let rejected = 0;
      for (const [requestId, request] of pending.entries()) {
        pending.delete(requestId);
        request.reject(new Error(reason));
        rejected++;
      }
      return rejected;
    };

    return Object.freeze({
      send,
      resolve,
      rejectAll,
      get pendingCount() { return pending.size; }
    });
  };

  global.S5MAdminWSRPC = Object.freeze({ createRequestManager });
})(window);
