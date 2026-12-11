package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// sendAgentWSAuthorizationRevocation returns the next durable revocation event
// for this authenticated machine, or a stable identity-only empty response.
// The existing per-Agent WebSocket is the only delivery transport.
func (a *App) sendAgentWSAuthorizationRevocation(conn *websocket.Conn, machineCode, requestID string) error {
	if conn == nil || strings.TrimSpace(machineCode) == "" || strings.TrimSpace(requestID) == "" {
		return fmt.Errorf("Agent 撤权轮询参数无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	agentID, err := a.store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil {
		return fmt.Errorf("读取 Agent 撤权稳定身份失败: %w", err)
	}
	events, err := a.store.ClaimAgentAuthorizationRevocations(ctx, machineCode, 1, 45*time.Second)
	if err != nil {
		return fmt.Errorf("领取 Agent 撤权事件失败: %w", err)
	}
	if len(events) == 0 {
		return writeAgentWSJSON(conn, machineCode, map[string]any{
			"type": "authorization_revocation.none",
			"id": requestID,
			"agent_id": agentID,
			"machine_code": machineCode,
		})
	}
	event := events[0]
	if event.AgentID != agentID || event.MachineCode != machineCode ||
		strings.TrimSpace(event.LeaseToken) == "" || event.LeaseExpiresAt.IsZero() {
		return fmt.Errorf("撤权 Outbox 返回的 Agent 身份或租约不匹配")
	}
	return writeAgentWSJSON(conn, machineCode, map[string]any{
		"type": "authorization_revoked",
		"id": requestID,
		"agent_id": event.AgentID,
		"machine_code": event.MachineCode,
		"event_id": event.EventID,
		"event_type": event.EventType,
		"revoke_epoch": event.RevokeEpoch,
		"authorization_revision": event.AuthorizationRevision,
		"revoked_proxy_ids": event.RevokedProxyIDs,
		"revocation_lease_token": event.LeaseToken,
		"lease_expires_at": event.LeaseExpiresAt.UTC().Format(time.RFC3339Nano),
	})
}

// ackAgentWSAuthorizationRevocation accepts only the lease-bound proof emitted
// after the Agent has durably fenced authorization and verified process stop.
func agentAuthorizationRevocationReceiptFromWSMessage(machineCode string, msg agentWSMessage) (string, AgentAuthorizationRevocationReceipt, error) {
	receipt := AgentAuthorizationRevocationReceipt{
		EventID: msg.RevocationEventID,
		AgentID: msg.RevocationAgentID,
		MachineCode: machineCode,
		RevokeEpoch: msg.RevokeEpoch,
		AuthorizationRevision: msg.AuthorizationRevision,
		Isolated: msg.Isolated,
		IsolationSHA256: msg.IsolationSHA256,
	}
	if strings.TrimSpace(msg.ID) == "" || strings.TrimSpace(receipt.EventID) == "" ||
		strings.TrimSpace(receipt.AgentID) == "" || receipt.RevokeEpoch < 1 ||
		receipt.AuthorizationRevision < 1 || !receipt.Isolated ||
		strings.TrimSpace(msg.RevocationLeaseToken) == "" {
		return "", AgentAuthorizationRevocationReceipt{}, fmt.Errorf("Agent 撤权隔离 ACK 字段无效")
	}
	if msg.ID != "revoke-ack-"+receipt.EventID {
		return "", AgentAuthorizationRevocationReceipt{}, fmt.Errorf("Agent 撤权隔离 ACK request ID 与 event ID 不匹配")
	}
	if err := validateAgentAuthorizationRevocationReceipt(receipt); err != nil {
		return "", AgentAuthorizationRevocationReceipt{}, err
	}
	return msg.RevocationLeaseToken, receipt, nil
}

func (a *App) ackAgentWSAuthorizationRevocation(machineCode string, msg agentWSMessage) error {
	leaseToken, receipt, err := agentAuthorizationRevocationReceiptFromWSMessage(machineCode, msg)
	if err != nil { return err }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.store.AcknowledgeAgentAuthorizationRevocation(ctx, leaseToken, receipt); err != nil {
		return fmt.Errorf("持久化 Agent 撤权隔离证明失败: %w", err)
	}
	return nil
}
