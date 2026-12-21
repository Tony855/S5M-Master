package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"strings"
	"time"
)


func testAgentAuthorizationRevocationReceipt(leaseToken, eventID, agentID, machineCode string, epoch, revision int64) AgentAuthorizationRevocationReceipt {
	fence := sha256.Sum256([]byte("durable Fence state"))
	evidence := AgentAuthorizationRevocationIsolationEvidence{
		Version: 2,
		EventID: eventID,
		AgentID: agentID,
		MachineCode: machineCode,
		RevokeEpoch: uint64(epoch),
		AuthorizationRevision: uint64(revision),
		FenceSHA256: hex.EncodeToString(fence[:]),
		StoppedServices: []string{"mihomo"},
		Network: AgentAuthorizationRevocationNetworkEvidence{
			Scope: "agent-container-network-namespace",
			TunInterfaceAbsent: true,
			TunIPv4RoutesAbsent: true,
			TunIPv6RoutesAbsent: true,
			ListenerPorts: []uint16{},
			ListenersAbsent: true,
		},
	}
	canonical, _ := json.Marshal(evidence)
	digest := sha256.Sum256(canonical)
	return AgentAuthorizationRevocationReceipt{
		ProtocolVersion: 2, LeaseToken: leaseToken, EventID: eventID, AgentID: agentID,
		MachineCode: machineCode, RevokeEpoch: epoch, AuthorizationRevision: revision,
		Isolated: true, IsolationSHA256: hex.EncodeToString(digest[:]), IsolationEvidence: evidence,
	}
}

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
	valid := testAgentAuthorizationRevocationReceipt(
		"123e4567-e89b-42d3-a456-426614174002",
		"123e4567-e89b-42d3-a456-426614174000",
		"123e4567-e89b-42d3-a456-426614174001",
		"agent-1", 3, 7,
	)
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
		{"missing network proof", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.TunInterfaceAbsent = false }},
		{"missing listener proof", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.ListenersAbsent = false }},
		{"unsorted listener ports", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.ListenerPorts = []uint16{8088, 5353} }},
		{"duplicate listener ports", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.ListenerPorts = []uint16{5353, 5353} }},
		{"zero listener port", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.ListenerPorts = []uint16{0} }},
		{"evidence identity mismatch", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.AgentID = "123e4567-e89b-42d3-a456-426614174099" }},
		{"unsupported network scope", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.Scope = "host-network" }},
		{"retired SmartDNS service evidence", func(r *AgentAuthorizationRevocationReceipt) {
			r.IsolationEvidence.StoppedServices = []string{"mihomo", "smartdns"}
			canonical, err := json.Marshal(r.IsolationEvidence)
			if err != nil { panic(err) }
			digest := sha256.Sum256(canonical)
			r.IsolationSHA256 = hex.EncodeToString(digest[:])
		}},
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

func TestDecodeAgentAuthorizationRevocationIsolationEvidenceStrictJSON(t *testing.T) {
	valid := testAgentAuthorizationRevocationReceipt(
		"123e4567-e89b-42d3-a456-426614174002",
		"123e4567-e89b-42d3-a456-426614174000",
		"123e4567-e89b-42d3-a456-426614174001",
		"agent-1", 3, 7,
	)
	raw, err := json.Marshal(valid.IsolationEvidence)
	if err != nil { t.Fatal(err) }
	if _, err := decodeAgentAuthorizationRevocationIsolationEvidence(raw); err != nil {
		t.Fatalf("valid evidence rejected: %v", err)
	}
	cases := []struct{name string; payload []byte}{
		{"missing", nil},
		{"duplicate member", []byte(`{"protocol_version":2,"protocol_version":2}`)},
		{"unknown member", []byte(`{"unknown":true}`)},
		{"trailing JSON", append(append([]byte(nil), raw...), []byte(` {}`)... )},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeAgentAuthorizationRevocationIsolationEvidence(tc.payload); err == nil {
				t.Fatal("invalid evidence JSON accepted")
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


func TestValidateAgentAuthorizationRevocationReceiptRejectsIncompleteTunAndSocketEvidence(t *testing.T) {
	valid := testAgentAuthorizationRevocationReceipt(
		"123e4567-e89b-42d3-a456-426614174002",
		"123e4567-e89b-42d3-a456-426614174000",
		"123e4567-e89b-42d3-a456-426614174001",
		"agent-1", 3, 7,
	)
	cases := []struct {
		name string
		mutate func(*AgentAuthorizationRevocationReceipt)
	}{
		{"missing IPv4 route probe", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.TunIPv4RoutesAbsent = false }},
		{"missing IPv6 route probe", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.TunIPv6RoutesAbsent = false }},
		{"TUN enabled without device", func(r *AgentAuthorizationRevocationReceipt) { r.IsolationEvidence.Network.TunEnabled = true }},
		{"TUN disabled with device", func(r *AgentAuthorizationRevocationReceipt) {
			r.IsolationEvidence.Network.TunDevice = "Meta"
		}},
		{"invalid TUN device name", func(r *AgentAuthorizationRevocationReceipt) {
			r.IsolationEvidence.Network.TunEnabled = true
			r.IsolationEvidence.Network.TunDevice = "bad/device"
		}},
		{"nil listener port evidence", func(r *AgentAuthorizationRevocationReceipt) {
			r.IsolationEvidence.Network.ListenerPorts = nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			receipt := valid
			tc.mutate(&receipt)
			canonical, err := json.Marshal(receipt.IsolationEvidence)
			if err != nil { t.Fatal(err) }
			digest := sha256.Sum256(canonical)
			receipt.IsolationSHA256 = hex.EncodeToString(digest[:])
			if err := validateAgentAuthorizationRevocationReceipt(receipt); err == nil {
				t.Fatal("incomplete or inconsistent network evidence accepted")
			}
		})
	}
}
