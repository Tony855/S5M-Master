package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeAgentWSAuthorizationRevocationPoll(t *testing.T) {
	msg, err := decodeAgentWSMessage([]byte(`{"type":"authorization_revocation.poll","id":"poll-1"}`))
	if err != nil { t.Fatal(err) }
	if msg.Type != "authorization_revocation.poll" || msg.ID != "poll-1" {
		t.Fatalf("decoded poll = %#v", msg)
	}
}

func TestDecodeAgentWSAuthorizationRevocationACK(t *testing.T) {
	payload := map[string]any{
		"type":"authorization_revocation.ack",
		"id":"revoke-ack-123e4567-e89b-42d3-a456-426614174000",
		"revocation_event_id":"123e4567-e89b-42d3-a456-426614174000",
		"revocation_agent_id":"123e4567-e89b-42d3-a456-426614174001",
		"revoke_epoch":3,
		"authorization_revision":9,
		"revocation_lease_token":"123e4567-e89b-42d3-a456-426614174002",
		"isolated":true,
		"isolation_sha256":strings.Repeat("a",64),
	}
	data, err := json.Marshal(payload)
	if err != nil { t.Fatal(err) }
	msg, err := decodeAgentWSMessage(data)
	if err != nil { t.Fatal(err) }
	token, receipt, err := agentAuthorizationRevocationReceiptFromWSMessage("agent-1",msg)
	if err != nil { t.Fatal(err) }
	if token != payload["revocation_lease_token"] || receipt.EventID != payload["revocation_event_id"] ||
		receipt.AgentID != payload["revocation_agent_id"] || receipt.MachineCode != "agent-1" ||
		!receipt.Isolated || receipt.AuthorizationRevision != 9 || receipt.RevokeEpoch != 3 {
		t.Fatalf("decoded receipt mismatch: token=%q receipt=%#v",token,receipt)
	}
}

func TestAgentWSAuthorizationRevocationACKRejectsUnprovenOrMismatchedReceipts(t *testing.T) {
	base := agentWSMessage{
		Type:"authorization_revocation.ack",
		ID:"revoke-ack-123e4567-e89b-42d3-a456-426614174000",
		RevocationEventID:"123e4567-e89b-42d3-a456-426614174000",
		RevocationAgentID:"123e4567-e89b-42d3-a456-426614174001",
		RevokeEpoch:3,
		AuthorizationRevision:9,
		RevocationLeaseToken:"123e4567-e89b-42d3-a456-426614174002",
		Isolated:true,
		IsolationSHA256:strings.Repeat("a",64),
	}
	cases := []struct{name string; mutate func(*agentWSMessage)}{
		{"not isolated",func(m *agentWSMessage){m.Isolated=false}},
		{"wrong request id",func(m *agentWSMessage){m.ID="revoke-ack-other"}},
		{"missing lease",func(m *agentWSMessage){m.RevocationLeaseToken=""}},
		{"bad digest",func(m *agentWSMessage){m.IsolationSHA256="bad"}},
		{"missing revision",func(m *agentWSMessage){m.AuthorizationRevision=0}},
	}
	for _,tc:=range cases { t.Run(tc.name,func(t *testing.T){ msg:=base;tc.mutate(&msg);if _,_,err:=agentAuthorizationRevocationReceiptFromWSMessage("agent-1",msg);err==nil{t.Fatal("invalid revocation receipt was accepted")} }) }
}
