package app

import (
	"strings"
	"testing"
)

// Duplicate object members must be rejected recursively, including objects
// nested in arrays and keys that become equal after JSON escape decoding.
func TestDecodeAgentAuthorizationRevocationIsolationEvidenceRejectsNestedDuplicateMembers(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{
			name:    "nested object",
			payload: `{"network":{"scope":"agent-container-network-namespace","scope":"host"}}`,
		},
		{
			name:    "object inside array",
			payload: `{"stopped_services":[{"name":"mihomo","name":"smartdns"}]}`,
		},
		{
			name:    "escaped duplicate key",
			payload: `{"network":{"scope":"agent-container-network-namespace","\\u0073cope":"host"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeAgentAuthorizationRevocationIsolationEvidence([]byte(tc.payload)); err == nil {
				t.Fatalf("duplicate JSON member was accepted: %s", tc.payload)
			}
		})
	}
}

func TestDecodeAgentAuthorizationRevocationIsolationEvidenceRejectsOversizedPayload(t *testing.T) {
	payload := []byte(`{"padding":"` + strings.Repeat("x", 8<<10) + `"}`)
	if _, err := decodeAgentAuthorizationRevocationIsolationEvidence(payload); err == nil {
		t.Fatal("oversized isolation evidence was accepted")
	}
}
