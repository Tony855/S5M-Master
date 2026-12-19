package main

import (
	"errors"
	"strings"
	"testing"
)

func TestFailStopRouteRefreshLocksAndPreservesCause(t *testing.T) {
	cause := errors.New("Mihomo reload failed")
	called := 0
	got := failStopRouteRefresh(cause, func(reason string) error {
		called++
		if reason != "dynamic route refresh failed" { t.Fatalf("unexpected lock reason: %q", reason) }
		return nil
	})
	if !errors.Is(got, cause) { t.Fatalf("cause was not preserved: %v", got) }
	if called != 1 { t.Fatalf("lock called %d times, want 1", called) }
	if !strings.Contains(got.Error(), "locked") { t.Fatalf("error does not report Locked state: %v", got) }
}

func TestFailStopRouteRefreshReportsLockPersistenceFailure(t *testing.T) {
	cause := errors.New("candidate committed but route state write failed")
	lockErr := errors.New("lifecycle state write failed")
	got := failStopRouteRefresh(cause, func(string) error { return lockErr })
	if !errors.Is(got, cause) { t.Fatalf("cause was not preserved: %v", got) }
	if !strings.Contains(got.Error(), lockErr.Error()) { t.Fatalf("lock persistence failure not reported: %v", got) }
}

func TestFailStopRouteRefreshDoesNotPanicWithoutLock(t *testing.T) {
	cause := errors.New("reload failed")
	got := failStopRouteRefresh(cause, nil)
	if !errors.Is(got, cause) { t.Fatalf("cause was not preserved: %v", got) }
}
