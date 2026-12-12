package app

import "testing"

func TestIsAgentWSRequestMessageTypeIncludesAuthorizationRevocation(t *testing.T) {
	accepted := []string{
		"config.request",
		"command.request",
		"command.ack",
		"config.ack",
		"config.activated",
		"authorization_revocation.poll",
		"authorization_revocation.ack",
		"authorization_revocation.clear.ack",
	}
	for _, messageType := range accepted {
		t.Run(messageType, func(t *testing.T) {
			if !isAgentWSRequestMessageType(messageType) {
				t.Fatalf("message type %q must enter authenticated Agent request handler", messageType)
			}
		})
	}
	for _, messageType := range []string{"", "heartbeat", "authorization_revoked", "authorization_revocation.none", "unknown"} {
		t.Run("reject_"+messageType, func(t *testing.T) {
			if isAgentWSRequestMessageType(messageType) {
				t.Fatalf("message type %q must not enter Agent request handler", messageType)
			}
		})
	}
}

func TestAgentAuthorizationRevocationClearAckRequiresExactV2Tuple(t *testing.T) {
	valid := AgentAuthorizationRevocationClearAck{
		ProtocolVersion:2,
		ClearAuthorizationID:"123e4567-e89b-42d3-a456-426614174010",
		AgentID:"123e4567-e89b-42d3-a456-426614174000",
		MachineCode:"machine-001",
		SupersedesEventID:"123e4567-e89b-42d3-a456-426614174001",
		SupersedesRevokeEpoch:2,
		SupersedesAuthorizationRevision:7,
		CurrentAuthorizationRevision:8,
		ApplyTransactionID:"123e4567-e89b-42d3-a456-426614174011",
		ApplyRequestID:"apply-request-3",
		ApplyGeneration:3,
	}
	if err:=validateAgentAuthorizationRevocationClearAck(valid);err!=nil{t.Fatalf("valid clear ACK rejected: %v",err)}
	cases:=[]struct{name string; mutate func(*AgentAuthorizationRevocationClearAck)}{
		{"wrong protocol",func(a *AgentAuthorizationRevocationClearAck){a.ProtocolVersion=1}},
		{"missing clear id",func(a *AgentAuthorizationRevocationClearAck){a.ClearAuthorizationID=""}},
		{"missing agent",func(a *AgentAuthorizationRevocationClearAck){a.AgentID=""}},
		{"missing machine",func(a *AgentAuthorizationRevocationClearAck){a.MachineCode=""}},
		{"missing superseded event",func(a *AgentAuthorizationRevocationClearAck){a.SupersedesEventID=""}},
		{"non-advancing revision",func(a *AgentAuthorizationRevocationClearAck){a.CurrentAuthorizationRevision=7}},
		{"missing transaction",func(a *AgentAuthorizationRevocationClearAck){a.ApplyTransactionID=""}},
		{"missing request",func(a *AgentAuthorizationRevocationClearAck){a.ApplyRequestID=""}},
		{"missing generation",func(a *AgentAuthorizationRevocationClearAck){a.ApplyGeneration=0}},
	}
	for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){got:=valid;tc.mutate(&got);if err:=validateAgentAuthorizationRevocationClearAck(got);err==nil{t.Fatal("invalid clear ACK accepted")}})}
}
