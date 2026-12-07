package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const agentWSAuthorizationRevocationLeaseDuration = 2 * time.Minute

func (a *App) sendAgentWSAuthorizationRevocation(conn *websocket.Conn, machineCode, requestID string) error {
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("authorization revocation poll request ID is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// The Agent may need up to 45 seconds to observe service-wrapper shutdown.
	// Keep a larger lease so a valid isolation receipt is not rejected at the
	// timeout boundary; lost connections remain recoverable after lease expiry.
	events, err := a.store.ClaimAgentAuthorizationRevocations(ctx, machineCode, 1, agentWSAuthorizationRevocationLeaseDuration)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "authorization_revocation.none",
			"id": requestID,
		})
	}
	event := events[0]
	if err := writeAgentWSJSON(conn, machineCode, map[string]any{
		"type": "authorization_revoked",
		"id": requestID,
		"event_id": event.EventID,
		"agent_id": event.AgentID,
		"machine_code": event.MachineCode,
		"event_type": event.EventType,
		"revoke_epoch": event.RevokeEpoch,
		"authorization_revision": event.AuthorizationRevision,
		"revoked_proxy_ids": event.RevokedProxyIDs,
		"revocation_lease_token": event.LeaseToken,
		"lease_expires_at": event.LeaseExpiresAt,
	}); err != nil {
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer releaseCancel()
		if releaseErr := a.store.ReleaseAgentAuthorizationRevocationLease(releaseCtx, event.EventID, event.LeaseToken); releaseErr != nil {
			return fmt.Errorf("send revocation event failed (%v); releasing lease also failed: %w", err, releaseErr)
		}
		return fmt.Errorf("send revocation event failed; lease released for retry: %w", err)
	}
	return nil
}

func (a *App) ackAgentWSAuthorizationRevocation(machineCode string, msg agentWSMessage) error {
	if strings.TrimSpace(msg.ID) == "" {
		return fmt.Errorf("authorization revocation ACK request ID is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	receipt := AgentAuthorizationRevocationReceipt{
		EventID: strings.TrimSpace(msg.RevocationEventID),
		AgentID: strings.TrimSpace(msg.RevocationAgentID),
		MachineCode: machineCode,
		RevokeEpoch: msg.RevocationEpoch,
		AuthorizationRevision: msg.AuthorizationRevision,
		Isolated: msg.Isolated,
		IsolationSHA256: strings.TrimSpace(msg.IsolationSHA256),
	}
	if strings.TrimSpace(msg.RevocationLeaseToken) == "" {
		return fmt.Errorf("authorization revocation ACK lease token is required")
	}
	if err := a.store.AcknowledgeAgentAuthorizationRevocation(ctx, msg.RevocationLeaseToken, receipt); err != nil {
		return err
	}
	return nil
}
