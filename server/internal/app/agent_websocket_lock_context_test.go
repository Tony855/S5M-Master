package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAgentWSCommandLockWaitIsCancellableAndEvicted(t *testing.T) {
	app := &App{}
	unlock, err := app.lockAgentWSCommandContext(context.Background(), "same-node")
	if err != nil { t.Fatalf("first lock: %v", err) }
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if _, err := app.lockAgentWSCommandContext(ctx, "same-node"); !errors.Is(err, context.DeadlineExceeded) {
		unlock()
		t.Fatalf("waiting lock error=%v, want deadline exceeded", err)
	}
	unlock()
	app.agentWSCommandMu.Lock()
	defer app.agentWSCommandMu.Unlock()
	if got := len(app.agentWSCommandLocks); got != 0 { t.Fatalf("cancelled waiter retained %d lock entries", got) }
}

func TestAgentWSCommandLockCancellationDoesNotSplitLockDomain(t *testing.T) {
	app := &App{}
	first, err := app.lockAgentWSCommandContext(context.Background(), "same-node")
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := app.lockAgentWSCommandContext(ctx, "same-node"); !errors.Is(err, context.Canceled) {
		first()
		t.Fatalf("pre-cancelled lock error=%v, want context.Canceled", err)
	}
	secondStarted := make(chan struct{})
	go func() { second, err := app.lockAgentWSCommandContext(context.Background(), "same-node"); if err == nil { close(secondStarted); second() } }()
	select {
	case <-secondStarted: first(); t.Fatal("same-node lock split while first holder active")
	case <-time.After(25*time.Millisecond):
	}
	first()
	select { case <-secondStarted: case <-time.After(time.Second): t.Fatal("next waiter did not acquire after release") }
}
