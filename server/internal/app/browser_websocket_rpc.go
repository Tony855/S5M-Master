package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

func (a *App) runBrowserHTTPHandler(client *browserEventClient, requestID string, handler http.HandlerFunc, req *http.Request) {
	rec := httptest.NewRecorder()
	started := time.Now()
	handler(rec, req)
	if rec.Code < 200 || rec.Code >= 300 {
		fmt.Printf("browser_ws: rpc failed user=%q request_id=%q status=%d duration_ms=%d path=%q\n", client.username, requestID, rec.Code, time.Since(started).Milliseconds(), req.URL.Path)
	}
	var payload any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		payload = map[string]any{"error": "服务器返回了无效 JSON"}
	}
	// A handler may return after its deadline (for example, after an
	// uninterruptible downstream call). In that case the worker owns the
	// single timeout/unknown-outcome response; never race it with a late
	// success or failure response carrying the same request_id.
	if req.Context().Err() != nil {
		fmt.Printf("browser_ws: suppress late rpc response user=%q request_id=%q path=%q context_err=%v\n",
			client.username, requestID, req.URL.Path, req.Context().Err())
		return
	}
	reply := map[string]any{"type": "request.result", "request_id": requestID, "ok": rec.Code >= 200 && rec.Code < 300}
	if rec.Code >= 200 && rec.Code < 300 {
		reply["data"] = payload
	} else if object, ok := payload.(map[string]any); ok {
		if errText, ok := object["error"].(string); ok {
			reply["error"] = errText
		} else {
			reply["error"] = "读取数据失败"
		}
	} else {
		reply["error"] = "读取数据失败"
	}
	if err := client.writeJSON(reply); err != nil {
		fmt.Printf("browser_ws: rpc response write failed user=%q request_id=%q path=%q: %v\n", client.username, requestID, req.URL.Path, err)
	}
}

func newBrowserRPCJob(parent context.Context, requestID, rpcType string, timeout time.Duration, fn func(context.Context)) browserRPCJob {
	jobCtx, cancel := context.WithTimeout(parent, timeout)
	return browserRPCJob{
		requestID: requestID, rpcType: rpcType, readOnly: isBrowserRPCReadOnly(rpcType),
		ctx: jobCtx, cancel: cancel, deadlineResponseOnce: &sync.Once{}, enqueuedAt: time.Now(), run: fn,
	}
}

func (a *App) enqueueBrowserRPC(client *browserEventClient, requestID, rpcType string, fn func(context.Context)) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// The deadline starts when the message enters the queue, not when a worker
	// eventually obtains a global RPC slot. Queue and ordering-barrier waits count.
	// The upgraded WebSocket itself does not hold Store access. Lease the
	// Store for each RPC so restore waits for handlers already using it, while
	// queued/cancelled work cannot touch a pool after the restore completes.
	leasedRun := func(jobCtx context.Context) {
		a.storeAccessMu.RLock()
		defer a.storeAccessMu.RUnlock()
		if a.storeRestoreInProgress.Load() || a.webSocketsClosing.Load() || jobCtx.Err() != nil {
			return
		}
		fn(jobCtx)
	}
	job := newBrowserRPCJob(ctx, requestID, rpcType, browserEventsRPCTimeout, leasedRun)
	select {
	case <-ctx.Done():
		job.cancel()
		return
	case client.rpcQueue <- job:
	default:
		job.cancel()
		_ = client.writeJSON(map[string]any{
			"type": "request.result", "request_id": requestID, "ok": false,
			"error": "实时请求队列已满，请稍后重试",
		})
	}
}

func isBrowserRPCReadOnly(rpcType string) bool {
	switch rpcType {
	case "monitor.overview.get", "agents.list.get", "proxies.list.get",
		"settings.get", "mihomo.template.get", "mihomo.template.nodes.get",
		"system.logs.get":
		return true
	default:
		return false
	}
}

func (a *App) runBrowserRPCWorker(client *browserEventClient, slots chan struct{}) {
	a.runBrowserRPCWorkerWithSlots(client, slots, slots)
}

func (a *App) runBrowserRPCWorkerWithSlots(client *browserEventClient, readGlobalSlots, writeGlobalSlots chan struct{}) {
	ctx := client.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	readSlots := make(chan struct{}, browserEventsRPCReadsPerConnection)
	// Track the per-connection read barrier with a closeable channel rather
	// than spawning a goroutine for WaitGroup.Wait on every write. A write
	// waiting behind a permanently blocked read can then exit immediately on
	// disconnect without leaving an orphaned waiter goroutine behind.
	var readBarrierMu sync.Mutex
	activeReadCount := 0
	readsDrained := make(chan struct{})
	close(readsDrained)
	startRead := func() {
		readBarrierMu.Lock()
		if activeReadCount == 0 {
			readsDrained = make(chan struct{})
		}
		activeReadCount++
		readBarrierMu.Unlock()
	}
	finishRead := func() {
		readBarrierMu.Lock()
		activeReadCount--
		if activeReadCount == 0 {
			close(readsDrained)
		}
		readBarrierMu.Unlock()
	}
	currentReadsDrained := func() <-chan struct{} {
		readBarrierMu.Lock()
		defer readBarrierMu.Unlock()
		return readsDrained
	}

	finishExpired := func(job browserRPCJob) {
		expired := job.ctx != nil && errors.Is(job.ctx.Err(), context.DeadlineExceeded)
		if job.cancel != nil {
			job.cancel()
		}
		if expired && ctx.Err() == nil {
			send := func() {
				_ = client.writeJSON(map[string]any{
					"type": "request.result", "request_id": job.requestID, "ok": false,
					"error": "实时请求超过服务器处理时限，操作结果尚未确认；请刷新状态后再决定是否重试",
				})
			}
			// finishExpired can be reached by both the worker and a read-slot
			// waiter. A running handler may also return after the worker has
			// already reported its deadline. Share one guard across job copies
			// so exactly one timeout result is emitted for this request_id.
			if job.deadlineResponseOnce != nil {
				job.deadlineResponseOnce.Do(send)
			} else {
				send()
			}
		}
	}

	run := func(job browserRPCJob) {
		defer func() {
			if job.cancel != nil {
				job.cancel()
			}
		}()
		globalSlots := writeGlobalSlots
		if job.readOnly {
			globalSlots = readGlobalSlots
		}
		select {
		case <-job.ctx.Done():
			finishExpired(job)
			return
		case globalSlots <- struct{}{}:
		}
		defer func() { <-globalSlots }()
		if job.ctx.Err() != nil {
			finishExpired(job)
			return
		}
		started := time.Now()
		// Run the handler separately so the worker can publish the deadline
		// result promptly even when a downstream call is slow to observe
		// cancellation. Keep the global slot and ordering barrier until the
		// handler actually exits; timing out must not admit overlapping writes.
		handlerDone := make(chan struct{})
		go func() {
			defer close(handlerDone)
			job.run(job.ctx)
		}()
		select {
		case <-handlerDone:
		case <-job.ctx.Done():
			finishExpired(job)
			<-handlerDone
		}
		if errors.Is(job.ctx.Err(), context.DeadlineExceeded) {
			finishExpired(job)
		}
		if elapsed := time.Since(started); elapsed >= 2*time.Second {
			fmt.Printf("browser_ws: slow rpc user=%q type=%q request_id=%q duration_ms=%d queue_depth=%d total_ms=%d\n",
				client.username, job.rpcType, job.requestID, elapsed.Milliseconds(), len(client.rpcQueue), time.Since(job.enqueuedAt).Milliseconds())
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case job := <-client.rpcQueue:
			if job.ctx == nil {
				job = newBrowserRPCJob(ctx, job.requestID, job.rpcType, browserEventsRPCTimeout, job.run)
			}
			if job.readOnly {
				// Acquire the per-connection read permit before creating a goroutine.
				// Acquiring it inside the goroutine bounded active handlers but still
				// allowed a burst of queued reads to create an unbounded number of
				// goroutines waiting for the same four permits.
				select {
				case <-job.ctx.Done():
					finishExpired(job)
					continue
				case readSlots <- struct{}{}:
				}
				startRead()
				go func(job browserRPCJob) {
					defer finishRead()
					defer func() { <-readSlots }()
					run(job)
				}(job)
				continue
			}

			// A write waits for all earlier reads; the job deadline covers this
			// ordering barrier as well as the global slot wait and handler execution.
			readsDone := currentReadsDrained()
			select {
			case <-ctx.Done():
				if job.cancel != nil {
					job.cancel()
				}
				return
			case <-job.ctx.Done():
				finishExpired(job)
				continue
			case <-readsDone:
			}
			run(job)
		}
	}
}

func browserRPCContext(ctx context.Context, user any, client *browserEventClient) context.Context {
	ctx = context.WithValue(ctx, userKey, user)
	return context.WithValue(ctx, browserEventClientContextKey{}, client)
}

func (a *App) runBrowserHTTPHandlerWithContext(ctx context.Context, user any, client *browserEventClient, requestID string, handler http.HandlerFunc, req *http.Request) {
	a.runBrowserHTTPHandler(client, requestID, handler, req.WithContext(browserRPCContext(ctx, user, client)))
}
