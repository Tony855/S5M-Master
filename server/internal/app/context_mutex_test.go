package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestContextMutexWaitCanBeCancelled(t *testing.T) {
	var lock contextMutex
	unlock, err := lock.LockContext(context.Background())
	if err != nil { t.Fatalf("first lock: %v", err) }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := lock.LockContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		unlock()
		t.Fatalf("waiting lock error=%v, want deadline exceeded", err)
	}
	unlock()
	next, err := lock.LockContext(context.Background())
	if err != nil { t.Fatalf("lock after cancelled waiter: %v", err) }
	next()
}

func TestContextMutexPreCancelledContextDoesNotAcquire(t *testing.T) {
	var lock contextMutex
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := lock.LockContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled lock error=%v, want context.Canceled", err)
	}
	unlock, err := lock.LockContext(context.Background())
	if err != nil { t.Fatalf("lock after pre-cancelled request: %v", err) }
	unlock()
}

func TestContextMutexUnlockIsIdempotent(t *testing.T) {
	var lock contextMutex
	unlock, err := lock.LockContext(context.Background())
	if err != nil { t.Fatal(err) }
	unlock()
	unlock()
	next, err := lock.LockContext(context.Background())
	if err != nil { t.Fatalf("lock after duplicate unlock: %v", err) }
	next()
}
