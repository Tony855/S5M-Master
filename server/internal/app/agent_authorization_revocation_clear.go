package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// AgentAuthorizationRevocationClear is a one-use authorization to clear exactly
// one durable Agent Fence after a newer, acknowledged and activated Apply.
type AgentAuthorizationRevocationClear struct {
	ClearAuthorizationID string    `json:"clear_authorization_id"`
	AgentID string                `json:"agent_id"`
	MachineCode string             `json:"machine_code"`
	SupersedesEventID string       `json:"supersedes_event_id"`
	SupersedesRevokeEpoch int64    `json:"supersedes_revoke_epoch"`
	SupersedesAuthorizationRevision int64 `json:"supersedes_authorization_revision"`
	CurrentAuthorizationRevision int64    `json:"current_authorization_revision"`
	GrantSetSHA256 string          `json:"grant_set_sha256"`
	ApplyTransactionID string      `json:"apply_transaction_id"`
	ApplyRequestID string           `json:"apply_request_id"`
	ApplyGeneration uint64          `json:"apply_generation"`
	IssuedAt time.Time               `json:"issued_at"`
	ExpiresAt time.Time              `json:"expires_at"`
}

type AgentAuthorizationRevocationClearAck struct {
	ProtocolVersion int `json:"protocol_version"`
	ClearAuthorizationID string `json:"clear_authorization_id"`
	AgentID string `json:"agent_id"`
	MachineCode string `json:"machine_code"`
	SupersedesEventID string `json:"supersedes_event_id"`
	SupersedesRevokeEpoch int64 `json:"supersedes_revoke_epoch"`
	SupersedesAuthorizationRevision int64 `json:"supersedes_authorization_revision"`
	CurrentAuthorizationRevision int64 `json:"current_authorization_revision"`
	ApplyTransactionID string `json:"apply_transaction_id"`
	ApplyRequestID string `json:"apply_request_id"`
	ApplyGeneration uint64 `json:"apply_generation"`
}

func enqueueAgentAuthorizationRevocationClearTx(ctx context.Context, tx *sql.Tx, machineCode, agentID, applyTransactionID, applyRequestID string, generation uint64, applyAuthorizationRevision int64) error {
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT authorization_revision FROM agent_identities
		WHERE agent_id=$1::uuid AND machine_code=$2 AND registered_at IS NOT NULL
		FOR UPDATE
	`, agentID, machineCode).Scan(&currentRevision); err != nil {
		return fmt.Errorf("lock registered Agent authorization revision for clear: %w", err)
	}
	if applyAuthorizationRevision != currentRevision {
		return fmt.Errorf("Agent Apply authorization revision is stale: snapshot=%d current=%d", applyAuthorizationRevision, currentRevision)
	}
	// Multiple authenticated WebSocket sessions may lease different events for
	// the same Agent concurrently. A later revoke can be ACKed before an older
	// one; never clear the durable Fence until every event for this identity is
	// acknowledged. The identity row lock above serializes new revoke creation.
	var hasUnacknowledgedRevocations bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM agent_authorization_revocation_outbox
			WHERE agent_id=$1::uuid AND delivery_state<>'acknowledged'
		)
	`, agentID).Scan(&hasUnacknowledgedRevocations); err != nil {
		return fmt.Errorf("check all durable Agent revocations before clear: %w", err)
	}
	if hasUnacknowledgedRevocations {
		return nil
	}
	var eventID string
	var revokeEpoch, revokeRevision int64
	var deliveryState string
	err := tx.QueryRowContext(ctx, `
		SELECT event_id::text,revoke_epoch,authorization_revision,delivery_state
		FROM agent_authorization_revocation_outbox
		WHERE agent_id=$1::uuid
		ORDER BY revoke_epoch DESC LIMIT 1
		FOR UPDATE
	`, agentID).Scan(&eventID, &revokeEpoch, &revokeRevision, &deliveryState)
	if err != nil {
		if err == sql.ErrNoRows { return nil }
		return fmt.Errorf("read latest durable revoke before clear: %w", err)
	}
	if deliveryState != "acknowledged" || currentRevision <= revokeRevision {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT proxy_id FROM proxy_agent_bindings
		WHERE agent_id=$1::uuid AND state='active'
		ORDER BY proxy_id
	`, agentID)
	if err != nil { return fmt.Errorf("read active grant set for clear authorization: %w", err) }
	grantIDs := make([]int64,0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil { _ = rows.Close(); return fmt.Errorf("scan active grant set: %w",err) }
		grantIDs=append(grantIDs,id)
	}
	if err := rows.Err(); err != nil { _ = rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if len(grantIDs)==0 { return nil }
	grantJSON, err := json.Marshal(grantIDs)
	if err != nil { return fmt.Errorf("canonicalize active grant set: %w",err) }
	grantDigest := sha256.Sum256(grantJSON)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_clear_outbox(
			agent_id,machine_code,supersedes_event_id,supersedes_revoke_epoch,
			supersedes_authorization_revision,current_authorization_revision,grant_set_sha256,
			apply_transaction_id,apply_request_id,apply_generation
		) VALUES ($1::uuid,$2,$3::uuid,$4,$5,$6,$7,$8::uuid,$9,$10)
		ON CONFLICT(supersedes_event_id) DO NOTHING
	`, agentID,machineCode,eventID,revokeEpoch,revokeRevision,currentRevision,hex.EncodeToString(grantDigest[:]),applyTransactionID,applyRequestID,generation)
	if err != nil { return fmt.Errorf("persist one-time Agent revocation clear authorization: %w",err) }
	return nil
}

// PendingAgentAuthorizationRevocationClear refreshes the short delivery window
// for the same durable authorization. Reconnects therefore receive the exact
// same clear ID and tuple until an exact ACK is committed.
func (s *Store) PendingAgentAuthorizationRevocationClear(ctx context.Context, machineCode string) (*AgentAuthorizationRevocationClear,error) {
	machineCode=strings.TrimSpace(machineCode)
	if machineCode=="" { return nil,fmt.Errorf("Agent machine_code is required for clear delivery") }
	tx,err:=s.db.BeginTxx(ctx,nil)
	if err!=nil { return nil,err }
	defer tx.Rollback()
	var out AgentAuthorizationRevocationClear
	err=tx.QueryRowContext(ctx,`
		UPDATE agent_authorization_revocation_clear_outbox
		SET issued_at=CURRENT_TIMESTAMP, expires_at=CURRENT_TIMESTAMP + INTERVAL '5 minutes'
		WHERE clear_authorization_id=(
			SELECT clear_authorization_id FROM agent_authorization_revocation_clear_outbox
			WHERE machine_code=? AND delivery_state='pending'
			  AND supersedes_event_id=(
				SELECT event_id FROM agent_authorization_revocation_outbox
				WHERE agent_id=?::uuid
				ORDER BY revoke_epoch DESC LIMIT 1
			  )
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE
		)
		RETURNING clear_authorization_id::text,agent_id::text,machine_code,supersedes_event_id::text,
			supersedes_revoke_epoch,supersedes_authorization_revision,current_authorization_revision,
			grant_set_sha256,apply_transaction_id::text,apply_request_id,apply_generation,issued_at,expires_at
	`,machineCode).Scan(&out.ClearAuthorizationID,&out.AgentID,&out.MachineCode,&out.SupersedesEventID,
		&out.SupersedesRevokeEpoch,&out.SupersedesAuthorizationRevision,&out.CurrentAuthorizationRevision,
		&out.GrantSetSHA256,&out.ApplyTransactionID,&out.ApplyRequestID,&out.ApplyGeneration,&out.IssuedAt,&out.ExpiresAt)
	if err==sql.ErrNoRows { return nil,nil }
	if err!=nil { return nil,fmt.Errorf("claim pending Agent revocation clear authorization: %w",err) }
	if err:=tx.Commit();err!=nil{return nil,err}
	return &out,nil
}


// sendPendingAgentAuthorizationRevocationClear holds the stable Agent identity
// lock through the bounded WebSocket write. This serializes clear delivery with
// new grant revocations and prevents a leased-but-unacknowledged event from
// being bypassed when another session polls the same Agent.
func (s *Store) sendPendingAgentAuthorizationRevocationClear(
	ctx context.Context,
	machineCode string,
	send func(*AgentAuthorizationRevocationClear) error,
) (bool, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || send == nil {
		return false, fmt.Errorf("Agent machine_code and clear delivery callback are required")
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var agentID string
	if err := tx.QueryRowContext(ctx, `
		SELECT agent_id::text FROM agent_identities
		WHERE machine_code=?
		FOR UPDATE
	`, machineCode).Scan(&agentID); err != nil {
		return false, fmt.Errorf("lock Agent identity before clear delivery: %w", err)
	}

	var hasUnacknowledged bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM agent_authorization_revocation_outbox
			WHERE agent_id=?::uuid AND delivery_state<>'acknowledged'
		)
	`, agentID).Scan(&hasUnacknowledged); err != nil {
		return false, fmt.Errorf("check outstanding revocations before clear delivery: %w", err)
	}
	if hasUnacknowledged {
		return false, nil
	}

	var out AgentAuthorizationRevocationClear
	err = tx.QueryRowContext(ctx, `
		UPDATE agent_authorization_revocation_clear_outbox
		SET issued_at=CURRENT_TIMESTAMP, expires_at=CURRENT_TIMESTAMP + INTERVAL '5 minutes'
		WHERE clear_authorization_id=(
			SELECT clear_authorization_id FROM agent_authorization_revocation_clear_outbox
			WHERE machine_code=? AND delivery_state='pending'
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE
		)
		RETURNING clear_authorization_id::text,agent_id::text,machine_code,supersedes_event_id::text,
			supersedes_revoke_epoch,supersedes_authorization_revision,current_authorization_revision,
			grant_set_sha256,apply_transaction_id::text,apply_request_id,apply_generation,issued_at,expires_at
	`, machineCode, agentID).Scan(&out.ClearAuthorizationID,&out.AgentID,&out.MachineCode,&out.SupersedesEventID,
		&out.SupersedesRevokeEpoch,&out.SupersedesAuthorizationRevision,&out.CurrentAuthorizationRevision,
		&out.GrantSetSHA256,&out.ApplyTransactionID,&out.ApplyRequestID,&out.ApplyGeneration,&out.IssuedAt,&out.ExpiresAt)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load pending Agent revocation clear authorization: %w", err)
	}
	if err := send(&out); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit Agent revocation clear delivery: %w", err)
	}
	return true, nil
}

func validateAgentAuthorizationRevocationClearAck(ack AgentAuthorizationRevocationClearAck) error {
	if ack.ProtocolVersion!=2 || strings.TrimSpace(ack.ClearAuthorizationID)=="" ||
		strings.TrimSpace(ack.AgentID)=="" || strings.TrimSpace(ack.MachineCode)=="" ||
		strings.TrimSpace(ack.SupersedesEventID)=="" || ack.SupersedesRevokeEpoch<1 ||
		ack.SupersedesAuthorizationRevision<1 || ack.CurrentAuthorizationRevision<=ack.SupersedesAuthorizationRevision ||
		strings.TrimSpace(ack.ApplyTransactionID)=="" || strings.TrimSpace(ack.ApplyRequestID)=="" || ack.ApplyGeneration==0 {
		return fmt.Errorf("Agent revocation clear ACK tuple is invalid")
	}
	return nil
}

func (s *Store) AcknowledgeAgentAuthorizationRevocationClear(ctx context.Context, ack AgentAuthorizationRevocationClearAck) error {
	if err := validateAgentAuthorizationRevocationClearAck(ack); err != nil {
		return err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize clear ACK with every new proxy-grant revocation. Revocation
	// transactions lock this stable identity before advancing its revision and
	// appending the next durable event.
	var currentRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT authorization_revision
		FROM agent_identities
		WHERE agent_id=?::uuid AND machine_code=? AND registered_at IS NOT NULL
		FOR UPDATE
	`, ack.AgentID, ack.MachineCode).Scan(&currentRevision); err != nil {
		return fmt.Errorf("clear ACK Agent identity is not registered: %w", err)
	}

	var state string
	var currentDigest []byte
	err = tx.QueryRowContext(ctx, `
		SELECT delivery_state,ack_sha256
		FROM agent_authorization_revocation_clear_outbox
		WHERE clear_authorization_id=?::uuid AND agent_id=?::uuid AND machine_code=?
		 AND supersedes_event_id=?::uuid AND supersedes_revoke_epoch=?
		 AND supersedes_authorization_revision=? AND current_authorization_revision=?
		 AND apply_transaction_id=?::uuid AND apply_request_id=? AND apply_generation=?
		FOR UPDATE
	`, ack.ClearAuthorizationID, ack.AgentID, ack.MachineCode, ack.SupersedesEventID,
		ack.SupersedesRevokeEpoch, ack.SupersedesAuthorizationRevision,
		ack.CurrentAuthorizationRevision, ack.ApplyTransactionID, ack.ApplyRequestID,
		ack.ApplyGeneration).Scan(&state, &currentDigest)
	if err != nil {
		return fmt.Errorf("clear ACK does not match a persisted authorization: %w", err)
	}
	// Exact retries remain idempotent even if a later revocation has since
	// committed. They do not consume or acknowledge any newer event.
	if state == "acknowledged" {
		if bytes.Equal(currentDigest, digest[:]) {
			return tx.Commit()
		}
		return fmt.Errorf("clear authorization already acknowledged with a different receipt")
	}
	if state != "pending" {
		return fmt.Errorf("clear authorization state is invalid: %s", state)
	}
	if currentRevision != ack.CurrentAuthorizationRevision {
		return fmt.Errorf("clear authorization is stale: Agent authorization revision advanced")
	}

	var latestEventID, latestDeliveryState string
	var latestEpoch, latestRevision int64
	if err := tx.QueryRowContext(ctx, `
		SELECT event_id::text,revoke_epoch,authorization_revision,delivery_state
		FROM agent_authorization_revocation_outbox
		WHERE agent_id=?::uuid
		ORDER BY revoke_epoch DESC
		LIMIT 1
		FOR UPDATE
	`, ack.AgentID).Scan(&latestEventID, &latestEpoch, &latestRevision, &latestDeliveryState); err != nil {
		return fmt.Errorf("read latest durable revocation for clear ACK: %w", err)
	}
	if latestEventID != ack.SupersedesEventID ||
		latestEpoch != ack.SupersedesRevokeEpoch ||
		latestRevision != ack.SupersedesAuthorizationRevision ||
		latestDeliveryState != "acknowledged" {
		return fmt.Errorf("clear authorization no longer matches the latest acknowledged revocation")
	}
	var hasUnacknowledged bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM agent_authorization_revocation_outbox
			WHERE agent_id=?::uuid AND delivery_state<>'acknowledged'
		)
	`, ack.AgentID).Scan(&hasUnacknowledged); err != nil {
		return fmt.Errorf("check outstanding revocations before clear ACK: %w", err)
	}
	if hasUnacknowledged {
		return fmt.Errorf("clear authorization cannot be acknowledged while a newer revocation is pending")
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_clear_outbox
		SET delivery_state='acknowledged',ack_payload=?::jsonb,ack_sha256=?,acknowledged_at=CURRENT_TIMESTAMP
		WHERE clear_authorization_id=?::uuid AND delivery_state='pending' AND expires_at>CURRENT_TIMESTAMP
	`, string(payload), digest[:], ack.ClearAuthorizationID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("clear authorization expired or was concurrently consumed")
	}
	return tx.Commit()
}

