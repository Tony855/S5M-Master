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
