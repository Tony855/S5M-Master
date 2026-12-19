package main

import (
	"testing"
	"time"
)

// A lost clear ACK may be replayed only while its exact revoke tuple remains
// the latest cleared tuple. Once a newer revoke is durable, the old clear must
// never remove that newer Fence.
func TestAuthorizationRevocationFenceV2OldClearReplayCannotClearNewerRevoke(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())

	first := testAuthorizationRevocationV2Fence(2, 7, "123e4567-e89b-42d3-a456-426614174001")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, first); err != nil {
		t.Fatal(err)
	}
	clear := validAuthorizationRevocationV2Clear()
	now := time.Date(2026, 12, 10, 0, 1, 0, 0, time.UTC)
	if err := applyAuthorizationRevocationFenceV2Clear(clear, now); err != nil {
		t.Fatalf("clear first revoke: %v", err)
	}

	second := testAuthorizationRevocationV2Fence(3, 9, "123e4567-e89b-42d3-a456-426614174002")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, second); err != nil {
		t.Fatalf("persist newer revoke after clear: %v", err)
	}

	if err := applyAuthorizationRevocationFenceV2Clear(clear, now); err == nil {
		t.Fatal("replayed clear authorization removed a newer active Fence")
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil {
		t.Fatal(err)
	}
	if state.ActiveFence == nil || state.ActiveFence.EventID != second.EventID ||
		state.ActiveFence.RevokeEpoch != second.RevokeEpoch ||
		state.ActiveFence.AuthorizationRevision != second.AuthorizationRevision {
		t.Fatalf("newer revoke Fence was not preserved: %+v", state)
	}
	if state.ClearWatermark.EventID != first.EventID || state.ClearWatermark.RevokeEpoch != first.RevokeEpoch {
		t.Fatalf("clear watermark changed during rejected replay: %+v", state.ClearWatermark)
	}
}

// A revoke event at or below the durable clear watermark is stale even when
// no active Fence exists. This protects reconnects from delayed old events.
func TestAuthorizationRevocationFenceV2RejectsRevokeAtClearedWatermark(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())

	first := testAuthorizationRevocationV2Fence(4, 12, "123e4567-e89b-42d3-a456-426614174003")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, first); err != nil {
		t.Fatal(err)
	}
	clear := validAuthorizationRevocationV2Clear()
	clear.SupersedesEventID = first.EventID
	clear.SupersedesRevokeEpoch = first.RevokeEpoch
	clear.SupersedesAuthorizationRevision = first.AuthorizationRevision
	clear.CurrentAuthorizationRevision = first.AuthorizationRevision + 1
	now := time.Date(2026, 12, 10, 0, 1, 0, 0, time.UTC)
	if err := applyAuthorizationRevocationFenceV2Clear(clear, now); err != nil {
		t.Fatalf("clear revoke watermark: %v", err)
	}

	stale := testAuthorizationRevocationV2Fence(first.RevokeEpoch, first.AuthorizationRevision,
		"123e4567-e89b-42d3-a456-426614174004")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, stale); err == nil {
		t.Fatal("revoke at the cleared epoch was accepted")
	}
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err != nil {
		t.Fatalf("stale event must not reactivate the cleared Fence: %v", err)
	}
}
