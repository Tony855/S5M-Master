package app

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"strings"
	"time"
)


func TestValidateAgentAuthorizationRevocationClaim(t *testing.T) {
	validDuration := 30 * time.Second
	cases := []struct {
		name string
		machineCode string
		limit int
		lease time.Duration
		wantErr bool
	}{
		{"valid", "agent-1", 10, validDuration, false},
		{"empty machine code", "", 10, validDuration, true},
		{"whitespace machine code", "  ", 10, validDuration, true},
		{"oversized machine code", strings.Repeat("a", 129), 10, validDuration, true},
		{"zero limit", "agent-1", 0, validDuration, true},
		{"excessive limit", "agent-1", 101, validDuration, true},
		{"lease too short", "agent-1", 10, 4 * time.Second, true},
		{"lease too long", "agent-1", 10, 6 * time.Minute, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAgentAuthorizationRevocationClaim(tc.machineCode, tc.limit, tc.lease)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validation error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidateAgentAuthorizationRevocationReceipt(t *testing.T) {
	proof := sha256.Sum256([]byte("services stopped and durable fence fsynced"))
	valid := AgentAuthorizationRevocationReceipt{
		ProtocolVersion: 2,
		LeaseToken: "123e4567-e89b-42d3-a456-426614174002",
		EventID: "123e4567-e89b-42d3-a456-426614174000",
		AgentID: "123e4567-e89b-42d3-a456-426614174001",
		MachineCode: "agent-1",
		RevokeEpoch: 3,
		AuthorizationRevision: 7,
		Isolated: true,
		IsolationSHA256: hex.EncodeToString(proof[:]),
	}
	if err := validateAgentAuthorizationRevocationReceipt(valid); err != nil {
		t.Fatalf("valid receipt rejected: %v", err)
	}
	cases := []struct {
		name string
		mutate func(*AgentAuthorizationRevocationReceipt)
	}{
		{"wrong protocol version", func(r *AgentAuthorizationRevocationReceipt) { r.ProtocolVersion = 1 }},
		{"missing lease token", func(r *AgentAuthorizationRevocationReceipt) { r.LeaseToken = "" }},
		{"missing event", func(r *AgentAuthorizationRevocationReceipt) { r.EventID = "" }},
		{"missing identity", func(r *AgentAuthorizationRevocationReceipt) { r.AgentID = "" }},
		{"missing machine code", func(r *AgentAuthorizationRevocationReceipt) { r.MachineCode = "" }},
		{"zero epoch", func(r *AgentAuthorizationRevocationReceipt) { r.RevokeEpoch = 0 }},
		{"zero revision", func(r *AgentAuthorizationRevocationReceipt) { r.AuthorizationRevision = 0 }},
		{"not isolated", func(r *AgentAuthorizationRevocationReceipt) { r.Isolated = false }},
		{"malformed proof digest", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationSHA256 = "not-a-digest" }},
		{"short proof digest", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationSHA256 = "abcd" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			receipt := valid
			tc.mutate(&receipt)
			if err := validateAgentAuthorizationRevocationReceipt(receipt); err == nil {
				t.Fatal("invalid receipt accepted")
			}
		})
	}
}

func TestNewRevocationLeaseTokenIsUUID(t *testing.T) {
	token, err := newRevocationLeaseToken()
	if err != nil {
		t.Fatalf("newRevocationLeaseToken(): %v", err)
	}
	if len(token) != 36 || token[8] != '-' || token[13] != '-' || token[18] != '-' || token[23] != '-' {
		t.Fatalf("lease token is not a UUID: %q", token)
	}
	raw, err := hex.DecodeString(token[:8] + token[9:13] + token[14:18] + token[19:23] + token[24:])
	if err != nil || len(raw) != 16 {
		t.Fatalf("lease token UUID encoding invalid: %q (%v)", token, err)
	}
	if raw[6]>>4 != 4 || raw[8]>>6 != 2 {
		t.Fatalf("lease token must be RFC 4122 version 4: %q", token)
	}
}
