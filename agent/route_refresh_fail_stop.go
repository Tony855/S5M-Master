package main

import "fmt"

// failStopRouteRefresh preserves the committed candidate and locks policy
// execution when a dynamic route refresh fails after mutating runtime state.
func failStopRouteRefresh(cause error, lock func(string) error) error {
	if cause == nil { return nil }
	if lock == nil {
		return fmt.Errorf("dynamic route refresh failed and lifecycle lock is unavailable: %w", cause)
	}
	if err := lock("dynamic route refresh failed"); err != nil {
		return fmt.Errorf("%w; additionally failed to persist Locked lifecycle state: %v", cause, err)
	}
	return fmt.Errorf("Agent lifecycle locked after dynamic route refresh failure: %w", cause)
}
