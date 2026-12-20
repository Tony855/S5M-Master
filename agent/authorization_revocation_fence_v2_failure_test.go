package main

import (
	"os"
	"testing"
)

// A failed read of the existing Fence must never be treated as permission to
// replace it. This protects the durable authorization boundary from silently
// overwriting corrupt state during a later revoke delivery.
func TestAuthorizationRevocationFenceV2WriterPreservesCorruptState(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	path := authorizationRevocationFenceV2Path()
	original := []byte("{corrupt-existing-fence")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}

	next := testAuthorizationRevocationV2Fence(3, 8, "123e4567-e89b-42d3-a456-426614174002")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, next); err == nil {
		t.Fatal("writer accepted corrupt existing Fence state")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original corrupt state: %v", err)
	}
	if string(got) != string(original) {
		t.Fatalf("writer changed corrupt state: got %q, want original %q", got, original)
	}
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err == nil {
		t.Fatal("corrupt Fence state must continue to fail closed")
	}
}
