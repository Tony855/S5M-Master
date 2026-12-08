package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var agentRecoveryTicketLimiter loginAttemptLimiter

var errAgentRecoveryTicketInvalid = errors.New("Agent recovery ticket is revoked or unknown")
var errAgentRecoveryTicketIdentityMismatch = errors.New("Agent recovery ticket cannot authorize another Agent identity")

// lookupAgentRecoveryTicketTx locks the active ticket generation until the
// caller's outbox claim/ACK transaction commits. Ticket rotation cannot race
// between authentication and the protected recovery operation.
func lookupAgentRecoveryTicketTx(ctx context.Context, tx *postgresTx, ticket string) (agentID, machineCode string, err error) {
	if ctx == nil || tx == nil || len(ticket) < 32 || len(ticket) > 128 {
		return "", "", errAgentRecoveryTicketInvalid
	}
	digest := sha256.Sum256([]byte(ticket))
	err = tx.QueryRowContext(ctx, `
		SELECT t.agent_id::text,i.machine_code
		  FROM agent_authorization_recovery_tickets t
		  JOIN agent_identities i ON i.agent_id=t.agent_id
		 WHERE t.ticket_sha256=? AND t.ticket_state='active'
		 FOR SHARE OF t
	`, digest[:]).Scan(&agentID, &machineCode)
	if err != nil {
		if err == sql.ErrNoRows { return "", "", errAgentRecoveryTicketInvalid }
		return "", "", fmt.Errorf("validate Agent recovery ticket: %w", err)
	}
	return agentID, machineCode, nil
}

// IssueAgentAuthorizationRecoveryTicket rotates the independent recovery
// credential for a registered Agent. Only its SHA-256 is persisted; the raw
// bearer is returned exactly once to the enrollment client.
func (s *Store) IssueAgentAuthorizationRecoveryTicket(ctx context.Context, machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if ctx == nil || machineCode == "" || len(machineCode) > 128 || machineCode == "__GLOBAL__" {
		return "", fmt.Errorf("Agent recovery ticket identity is invalid")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate Agent recovery ticket: %w", err)
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(ticket))
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin recovery ticket transaction: %w", err)
	}
	defer tx.Rollback()
	var agentID string
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id::text FROM agent_identities
		 WHERE machine_code=? AND registered_at IS NOT NULL
		 FOR UPDATE
	`, machineCode).Scan(&agentID); err != nil {
		if err == sql.ErrNoRows {
			return "", fmt.Errorf("Agent is not registered; refusing recovery ticket")
		}
		return "", fmt.Errorf("lock Agent identity for recovery ticket: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE agent_authorization_recovery_tickets
		   SET ticket_state='revoked', revoked_at=CURRENT_TIMESTAMP
		 WHERE agent_id=?::uuid AND ticket_state='active'
	`, agentID); err != nil {
		return "", fmt.Errorf("revoke previous Agent recovery ticket: %w", err)
	}
	var generation int64
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(ticket_generation),0)+1
		  FROM agent_authorization_recovery_tickets
		 WHERE agent_id=?::uuid
	`, agentID).Scan(&generation); err != nil {
		return "", fmt.Errorf("allocate Agent recovery ticket generation: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agent_authorization_recovery_tickets
		    (agent_id,ticket_generation,ticket_sha256,ticket_state)
		VALUES(?::uuid,?,?, 'active')
	`, agentID, generation, digest[:]); err != nil {
		return "", fmt.Errorf("persist Agent recovery ticket digest: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit Agent recovery ticket: %w", err)
	}
	return ticket, nil
}

// lookupAgentRecoveryTicket resolves only active recovery credentials. It does
// not consult the operational per-Agent token, which may already be deleted.
func (s *Store) lookupAgentRecoveryTicket(ctx context.Context, ticket string) (agentID, machineCode string, err error) {
	if ctx == nil || len(ticket) < 32 || len(ticket) > 128 {
		return "", "", fmt.Errorf("Agent recovery ticket is invalid")
	}
	digest := sha256.Sum256([]byte(ticket))
	err = s.db.QueryRowContext(ctx, `
		SELECT t.agent_id::text,i.machine_code
		  FROM agent_authorization_recovery_tickets t
		  JOIN agent_identities i ON i.agent_id=t.agent_id
	 WHERE t.ticket_sha256=? AND t.ticket_state='active'
	 LIMIT 1
	`, digest[:]).Scan(&agentID, &machineCode)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", "", errAgentRecoveryTicketInvalid
		}
		return "", "", fmt.Errorf("validate Agent recovery ticket: %w", err)
	}
	return agentID, machineCode, nil
}

func recoveryTicketFromRequest(r *http.Request) string {
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

// handleAgentRecoveryPoll is deliberately a narrow recovery-only endpoint.
// A valid ticket can only claim this Agent's pending authorization revocation.
func (a *App) handleAgentRecoveryPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	key := "agent-recovery-poll:" + loginClientKey(r)
	if allowed, retryAfter := agentRecoveryTicketLimiter.allowWithLimit(key, time.Now(), 600); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 { seconds = 1 }
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeErr(w, http.StatusTooManyRequests, "Agent recovery polling is rate limited")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ticket := recoveryTicketFromRequest(r)
	agentID, machineCode, err := a.store.lookupAgentRecoveryTicket(ctx, ticket)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "Agent recovery ticket is invalid")
		return
	}
	if allowed, retryAfter := agentRecoveryTicketLimiter.allowWithLimit("agent-recovery-poll-ticket:"+recoveryTicketDigestForAudit(ticket), time.Now(), 120); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 { seconds = 1 }
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeErr(w, http.StatusTooManyRequests, "Agent recovery ticket polling is rate limited")
		return
	}
	events, err := a.store.ClaimAgentAuthorizationRevocations(ctx, machineCode, 1, agentWSAuthorizationRevocationLeaseDuration)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Unable to claim Agent revocation event")
		return
	}
	if len(events) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"event": nil})
		return
	}
	event := events[0]
	if event.AgentID != agentID || event.MachineCode != machineCode {
		_ = a.store.ReleaseAgentAuthorizationRevocationLease(ctx, event.EventID, event.LeaseToken)
		writeErr(w, http.StatusInternalServerError, "Recovery ticket event identity mismatch")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event": map[string]any{
			"event_id": event.EventID, "agent_id": event.AgentID,
			"machine_code": event.MachineCode, "event_type": event.EventType,
			"revoke_epoch": event.RevokeEpoch, "authorization_revision": event.AuthorizationRevision,
			"revoked_proxy_ids": event.RevokedProxyIDs, "revocation_lease_token": event.LeaseToken,
			"lease_expires_at": event.LeaseExpiresAt,
		},
	})
}

// handleAgentRecoveryAck accepts only the isolated receipt for the ticket's own
// Agent identity. It cannot perform ordinary Agent commands or restore access.
func (a *App) handleAgentRecoveryAck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	key := "agent-recovery-ack:" + loginClientKey(r)
	if allowed, retryAfter := agentRecoveryTicketLimiter.allowWithLimit(key, time.Now(), 600); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 { seconds = 1 }
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeErr(w, http.StatusTooManyRequests, "Agent recovery ACK is rate limited")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	ticket := recoveryTicketFromRequest(r)
	agentID, machineCode, err := a.store.lookupAgentRecoveryTicket(ctx, ticket)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "Agent recovery ticket is invalid")
		return
	}
	if allowed, retryAfter := agentRecoveryTicketLimiter.allowWithLimit("agent-recovery-ack-ticket:"+recoveryTicketDigestForAudit(ticket), time.Now(), 120); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 { seconds = 1 }
		w.Header().Set("Retry-After", fmt.Sprint(seconds))
		writeErr(w, http.StatusTooManyRequests, "Agent recovery ticket ACK is rate limited")
		return
	}
	var in struct {
		LeaseToken string `json:"lease_token"`
		Receipt AgentAuthorizationRevocationReceipt `json:"receipt"`
	}
	if err := decodeLimited(r, 16<<10, "16 KiB", &in); err != nil {
		writeErr(w, decodeErrorStatus(err), "Invalid Agent recovery ACK")
		return
	}
	if in.Receipt.AgentID != agentID || in.Receipt.MachineCode != machineCode {
		writeErr(w, http.StatusForbidden, "Recovery ticket cannot ACK another Agent")
		return
	}
	if err := a.store.AcknowledgeAgentAuthorizationRevocation(ctx, in.LeaseToken, in.Receipt); err != nil {
		writeErr(w, http.StatusConflict, "Agent recovery ACK rejected")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// recoveryTicketDigestForAudit exposes only a non-secret digest in diagnostics.
func recoveryTicketDigestForAudit(ticket string) string {
	digest := sha256.Sum256([]byte(ticket))
	return hex.EncodeToString(digest[:])
}
