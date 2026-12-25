package app

import (
	"context"
	"net/http"
	"sync"
)

// contextMutex is a zero-value-safe, cancellable mutex. It intentionally does
// not promise FIFO fairness; callers must preserve their existing lock ordering.
type contextMutex struct {
	mu sync.Mutex
	gate chan struct{}
}

// Lock and Unlock retain sync.Mutex-compatible behavior for existing internal
// tests and synchronous callers. Request handlers should use LockContext.
func (m *contextMutex) Lock() {
	m.mu.Lock()
	if m.gate == nil { m.gate = make(chan struct{}, 1) }
	gate := m.gate
	m.mu.Unlock()
	gate <- struct{}{}
}

func (m *contextMutex) Unlock() {
	m.mu.Lock()
	gate := m.gate
	m.mu.Unlock()
	if gate == nil { panic("unlock of unlocked contextMutex") }
	<-gate
}

func (m *contextMutex) LockContext(ctx context.Context) (func(), error) {
	if ctx == nil { ctx = context.Background() }
	m.mu.Lock()
	if m.gate == nil { m.gate = make(chan struct{}, 1) }
	gate := m.gate
	m.mu.Unlock()
	select {
	case gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-gate
			return nil, err
		}
		var once sync.Once
		return func() { once.Do(func() { <-gate }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func lockRequestContext(w http.ResponseWriter, r *http.Request, lock *contextMutex, message string) (func(), bool) {
	unlock, err := lock.LockContext(r.Context())
	if err != nil {
		if r.Context().Err() == nil { writeErr(w, http.StatusRequestTimeout, message) }
		return nil, false
	}
	return unlock, true
}
