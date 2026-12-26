package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const agentWSAuthorizationRevocationLeaseDuration = 2 * time.Minute

func isAgentWSRequestMessageType(messageType string) bool {
	switch messageType {
	case "config.request", "command.request", "command.ack", "config.ack", "config.activated",
		"authorization_revocation.poll", "authorization_revocation.ack", "authorization_revocation.clear.ack":
		return true
	default:
		return false
	}
}

func (a *App) sendAgentWSAuthorizationRevocation(conn *websocket.Conn, machineCode, requestID string) error {
	return a.sendAgentWSAuthorizationRevocationContext(context.Background(), conn, machineCode, requestID)
}

func (a *App) sendAgentWSAuthorizationRevocationContext(parent context.Context, conn *websocket.Conn, machineCode, requestID string) error {
	if strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("authorization revocation poll request ID is required")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	agentID, err := a.store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil {
		return fmt.Errorf("resolve stable Agent identity for revocation polling: %w", err)
	}
	events, err := a.store.ClaimAgentAuthorizationRevocations(ctx, machineCode, 1, agentWSAuthorizationRevocationLeaseDuration)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		sentClear, clearErr := a.store.sendPendingAgentAuthorizationRevocationClear(ctx, machineCode, func(clearAuth *AgentAuthorizationRevocationClear) error {
			return writeAgentWSJSON(conn, machineCode, map[string]any{
				"type": "authorization_revocation.clear", "protocol_version": 2, "id": requestID,
				"agent_id": clearAuth.AgentID, "machine_code": clearAuth.MachineCode,
				"clear_authorization_id": clearAuth.ClearAuthorizationID,
				"supersedes_event_id": clearAuth.SupersedesEventID,
				"supersedes_revoke_epoch": clearAuth.SupersedesRevokeEpoch,
				"supersedes_authorization_revision": clearAuth.SupersedesAuthorizationRevision,
				"current_authorization_revision": clearAuth.CurrentAuthorizationRevision,
				"grant_set_sha256": clearAuth.GrantSetSHA256,
				"apply_transaction_id": clearAuth.ApplyTransactionID,
				"apply_request_id": clearAuth.ApplyRequestID,
				"apply_generation": clearAuth.ApplyGeneration,
				"issued_at": clearAuth.IssuedAt.UTC().Format(time.RFC3339Nano),
				"expires_at": clearAuth.ExpiresAt.UTC().Format(time.RFC3339Nano),
			})
		})
		if clearErr != nil { return clearErr }
		if sentClear { return nil }
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "authorization_revocation.none",
			"protocol_version": 2,
			"id": requestID,
			"agent_id": agentID,
			"machine_code": machineCode,
		})
	}
	event := events[0]
	if err := writeAgentWSJSON(conn, machineCode, map[string]any{
		"type": "authorization_revoked",
		"protocol_version": 2,
		"id": requestID,
		"event_id": event.EventID,
		"agent_id": event.AgentID,
		"machine_code": event.MachineCode,
		"event_type": event.EventType,
		"revoke_epoch": event.RevokeEpoch,
		"authorization_revision": event.AuthorizationRevision,
		"revoked_proxy_ids": event.RevokedProxyIDs,
		"lease_token": event.LeaseToken,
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

func (a *App) ackAgentWSAuthorizationRevocationClear(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSAuthorizationRevocationClearContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSAuthorizationRevocationClearContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if msg.ProtocolVersion != 2 || strings.TrimSpace(msg.ID) == "" {
		return fmt.Errorf("authorization revocation clear ACK protocol version or request ID is invalid")
	}
	ctx,cancel:=context.WithTimeout(parent,10*time.Second)
	defer cancel()
	return a.store.AcknowledgeAgentAuthorizationRevocationClear(ctx,AgentAuthorizationRevocationClearAck{
		ProtocolVersion:msg.ProtocolVersion,
		ClearAuthorizationID:strings.TrimSpace(msg.ClearAuthorizationID),
		AgentID:strings.TrimSpace(msg.ClearAgentID),
		MachineCode:machineCode,
		SupersedesEventID:strings.TrimSpace(msg.SupersedesEventID),
		SupersedesRevokeEpoch:msg.SupersedesRevokeEpoch,
		SupersedesAuthorizationRevision:msg.SupersedesAuthorizationRevision,
		CurrentAuthorizationRevision:msg.CurrentAuthorizationRevision,
		ApplyTransactionID:strings.TrimSpace(msg.ApplyTransactionID),
		ApplyRequestID:strings.TrimSpace(msg.ApplyRequestID),
		ApplyGeneration:msg.ApplyGeneration,
	})
}

func (a *App) ackAgentWSAuthorizationRevocation(machineCode string, msg agentWSMessage) error {
	return a.ackAgentWSAuthorizationRevocationContext(context.Background(), machineCode, msg)
}

func (a *App) ackAgentWSAuthorizationRevocationContext(parent context.Context, machineCode string, msg agentWSMessage) error {
	if msg.ProtocolVersion != 2 || strings.TrimSpace(msg.ID) == "" {
		return fmt.Errorf("authorization revocation ACK protocol version or request ID is invalid")
	}
	evidence, err := decodeAgentAuthorizationRevocationIsolationEvidence(msg.IsolationEvidence)
	if err != nil { return err }
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	receipt := AgentAuthorizationRevocationReceipt{
		ProtocolVersion: msg.ProtocolVersion,
		LeaseToken: strings.TrimSpace(msg.LeaseToken),
		EventID: strings.TrimSpace(msg.RevocationEventID),
		AgentID: strings.TrimSpace(msg.RevocationAgentID),
		MachineCode: machineCode,
		RevokeEpoch: msg.RevocationEpoch,
		AuthorizationRevision: msg.AuthorizationRevision,
		Isolated: msg.Isolated,
		IsolationSHA256: strings.TrimSpace(msg.IsolationSHA256),
		IsolationEvidence: evidence,
	}
	if strings.TrimSpace(msg.LeaseToken) == "" {
		return fmt.Errorf("authorization revocation ACK lease token is required")
	}
	return a.store.AcknowledgeAgentAuthorizationRevocation(ctx, msg.LeaseToken, receipt)
}
