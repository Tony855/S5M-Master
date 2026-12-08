package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// AgentAuthorizationRevocation is a leased, durable revocation event ready for
// delivery to the authenticated Agent identified by MachineCode.
type AgentAuthorizationRevocation struct {
	EventID              string    `json:"event_id"`
	AgentID              string    `json:"agent_id"`
	MachineCode          string    `json:"machine_code"`
	EventType            string    `json:"event_type"`
	RevokeEpoch          int64     `json:"revoke_epoch"`
	AuthorizationRevision int64    `json:"authorization_revision"`
	RevokedProxyIDs      []int64   `json:"revoked_proxy_ids"`
	LeaseToken           string    `json:"-"`
	LeaseExpiresAt       time.Time `json:"-"`
	DeliveryAttempts     int       `json:"-"`
}

// AgentAuthorizationRevocationReceipt is the Agent's durable isolation proof.
// IsolationSHA256 is the digest of the Agent's canonical, persisted isolation
// evidence, not a digest supplied by the controller.
type AgentAuthorizationRevocationReceipt struct {
	EventID               string `json:"event_id"`
	AgentID               string `json:"agent_id"`
	MachineCode           string `json:"machine_code"`
	RevokeEpoch           int64  `json:"revoke_epoch"`
	AuthorizationRevision int64  `json:"authorization_revision"`
	Isolated              bool   `json:"isolated"`
	IsolationSHA256       string `json:"isolation_sha256"`
}

func newRevocationLeaseToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("生成撤权租约令牌失败: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

// ClaimAgentAuthorizationRevocations atomically leases due events. Expired
// leases are reclaimable, and SKIP LOCKED lets multiple dispatchers share work
// without delivering the same live lease twice.
func validateAgentAuthorizationRevocationClaim(machineCode string, limit int, leaseDuration time.Duration) error {
	if strings.TrimSpace(machineCode) == "" || len(machineCode) > 128 {
		return fmt.Errorf("撤权事件领取 Agent machine_code 无效")
	}
	if limit < 1 || limit > 100 {
		return fmt.Errorf("撤权事件领取数量必须在 1-100 之间")
	}
	if leaseDuration < 5*time.Second || leaseDuration > 5*time.Minute {
		return fmt.Errorf("撤权事件租约时长必须在 5 秒至 5 分钟之间")
	}
	return nil
}

// ClaimAgentAuthorizationRevocations atomically leases due events for exactly
// one authenticated Agent. Expired leases are reclaimable, and SKIP LOCKED lets
// multiple dispatchers share work without delivering another Agent's event.
func claimAgentAuthorizationRevocationsTx(ctx context.Context, tx *postgresTx, machineCode string, limit int, leaseDuration time.Duration) ([]AgentAuthorizationRevocation, error) {
	if err := validateAgentAuthorizationRevocationClaim(machineCode, limit, leaseDuration); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT event_id::text, agent_id::text, machine_code, event_type,
		       revoke_epoch, authorization_revision, revoked_proxy_ids::text,
		       delivery_attempts
		  FROM agent_authorization_revocation_outbox
		 WHERE machine_code = ?
		   AND delivery_state = 'pending'
		   AND next_attempt_at <= CURRENT_TIMESTAMP
		   AND (lease_token IS NULL OR lease_expires_at <= CURRENT_TIMESTAMP)
		 ORDER BY next_attempt_at, created_at, event_id
		 LIMIT ?
		 FOR UPDATE SKIP LOCKED
	`, machineCode, limit)
	if err != nil {
		return nil, fmt.Errorf("查询待领取撤权事件失败: %w", err)
	}
	type candidate struct {
		event AgentAuthorizationRevocation
		proxyJSON string
	}
	candidates := make([]candidate, 0, limit)
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.event.EventID, &item.event.AgentID, &item.event.MachineCode,
			&item.event.EventType, &item.event.RevokeEpoch, &item.event.AuthorizationRevision,
			&item.proxyJSON, &item.event.DeliveryAttempts); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("读取待领取撤权事件失败: %w", err)
		}
		if err := json.Unmarshal([]byte(item.proxyJSON), &item.event.RevokedProxyIDs); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("解析撤权代理列表失败: %w", err)
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("遍历待领取撤权事件失败: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("关闭撤权事件结果失败: %w", err)
	}

	out := make([]AgentAuthorizationRevocation, 0, len(candidates))
	for _, item := range candidates {
		token, err := newRevocationLeaseToken()
		if err != nil {
			return nil, err
		}
		err = tx.QueryRowContext(ctx, `
			UPDATE agent_authorization_revocation_outbox
			   SET lease_token = ?::uuid,
			       lease_expires_at = CURRENT_TIMESTAMP + (? * INTERVAL '1 second'),
			       delivery_attempts = delivery_attempts + 1,
			       last_attempt_at = CURRENT_TIMESTAMP,
			       next_attempt_at = CURRENT_TIMESTAMP + (? * INTERVAL '1 second')
			 WHERE event_id = ?::uuid
			   AND machine_code = ?
			   AND delivery_state = 'pending'
			RETURNING delivery_attempts, lease_expires_at
		`, token, leaseDuration.Seconds(), leaseDuration.Seconds(), item.event.EventID, machineCode).Scan(&item.event.DeliveryAttempts, &item.event.LeaseExpiresAt)
		if err != nil {
			return nil, fmt.Errorf("写入撤权事件租约失败: %w", err)
		}
		item.event.LeaseToken = token
		out = append(out, item.event)
	}

	return out, nil
}

func (s *Store) ClaimAgentAuthorizationRevocations(ctx context.Context, machineCode string, limit int, leaseDuration time.Duration) ([]AgentAuthorizationRevocation, error) {
	if ctx == nil { return nil, fmt.Errorf("撤权事件领取上下文不能为空") }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return nil, fmt.Errorf("开启撤权事件领取事务失败: %w", err) }
	defer tx.Rollback()
	out, err := claimAgentAuthorizationRevocationsTx(ctx, tx, machineCode, limit, leaseDuration)
	if err != nil { return nil, err }
	if err := tx.Commit(); err != nil { return nil, fmt.Errorf("提交撤权事件租约失败: %w", err) }
	return out, nil
}

func (s *Store) ClaimAgentAuthorizationRevocationsWithTicket(ctx context.Context, ticket string, limit int, leaseDuration time.Duration) ([]AgentAuthorizationRevocation, error) {
	if ctx == nil { return nil, fmt.Errorf("撤权事件领取上下文不能为空") }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return nil, fmt.Errorf("开启恢复凭据撤权领取事务失败: %w", err) }
	defer tx.Rollback()
	agentID, machineCode, err := lookupAgentRecoveryTicketTx(ctx, tx, ticket)
	if err != nil { return nil, err }
	out, err := claimAgentAuthorizationRevocationsTx(ctx, tx, machineCode, limit, leaseDuration)
	if err != nil { return nil, err }
	for _, event := range out {
		if event.AgentID != agentID || event.MachineCode != machineCode {
			return nil, fmt.Errorf("recovery ticket claim returned an event for another Agent identity")
		}
	}
	if err := tx.Commit(); err != nil { return nil, fmt.Errorf("提交恢复凭据撤权领取事务失败: %w", err) }
	return out, nil
}

func validateAgentAuthorizationRevocationReceipt(receipt AgentAuthorizationRevocationReceipt) error {
	if strings.TrimSpace(receipt.EventID) == "" || strings.TrimSpace(receipt.AgentID) == "" ||
		strings.TrimSpace(receipt.MachineCode) == "" || receipt.RevokeEpoch < 1 ||
		receipt.AuthorizationRevision < 1 || !receipt.Isolated {
		return fmt.Errorf("撤权隔离回执字段无效或未确认隔离")
	}
	digest, err := hex.DecodeString(receipt.IsolationSHA256)
	if err != nil || len(digest) != sha256.Size {
		return fmt.Errorf("撤权隔离证明 SHA-256 无效")
	}
	return nil
}

// AcknowledgeAgentAuthorizationRevocation accepts only a receipt matching the
// current event and lease. The canonical receipt and its SHA-256 are persisted
// atomically with the acknowledged state.
func acknowledgeAgentAuthorizationRevocationTx(ctx context.Context, tx *postgresTx, leaseToken string, receipt AgentAuthorizationRevocationReceipt) error {
	if ctx == nil || strings.TrimSpace(leaseToken) == "" {
		return fmt.Errorf("撤权 ACK 上下文或租约令牌无效")
	}
	if err := validateAgentAuthorizationRevocationReceipt(receipt); err != nil {
		return err
	}
	payload, err := json.Marshal(receipt)
	if err != nil {
		return fmt.Errorf("序列化撤权隔离回执失败: %w", err)
	}
	digest := sha256.Sum256(payload)

	// A committed ACK may have lost its WebSocket response. Accept an exact
	// replay idempotently, but never let a different receipt replace it.
	var currentState string
	var currentDigest []byte
	lookupErr := tx.QueryRowContext(ctx, `
		SELECT delivery_state, ack_sha256
		  FROM agent_authorization_revocation_outbox
		 WHERE event_id = ?::uuid
		   AND agent_id = ?::uuid
		   AND machine_code = ?
		   AND revoke_epoch = ?
		   AND authorization_revision = ?
		 FOR UPDATE
	`, receipt.EventID, receipt.AgentID, receipt.MachineCode, receipt.RevokeEpoch, receipt.AuthorizationRevision).Scan(&currentState, &currentDigest)
	if lookupErr != nil {
		return fmt.Errorf("读取撤权 ACK 当前事件失败: %w", lookupErr)
	}
	if currentState == "acknowledged" {
		if bytes.Equal(currentDigest, digest[:]) { return nil }
		return fmt.Errorf("撤权事件已确认，但重放回执摘要不一致")
	}
	if currentState != "pending" {
		return fmt.Errorf("撤权事件状态不允许确认: %s", currentState)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_outbox
		   SET delivery_state = 'acknowledged',
		       acknowledged_at = CURRENT_TIMESTAMP,
		       ack_payload = ?::jsonb,
		       ack_sha256 = ?,
		       ack_received_at = CURRENT_TIMESTAMP,
		       lease_token = NULL,
		       lease_expires_at = NULL
		 WHERE event_id = ?::uuid
		   AND agent_id = ?::uuid
		   AND machine_code = ?
		   AND revoke_epoch = ?
		   AND authorization_revision = ?
		   AND delivery_state = 'pending'
		   AND lease_token = ?::uuid
		   AND lease_expires_at > CURRENT_TIMESTAMP
	`, string(payload), digest[:], receipt.EventID, receipt.AgentID, receipt.MachineCode,
		receipt.RevokeEpoch, receipt.AuthorizationRevision, leaseToken)
	if err != nil { return fmt.Errorf("保存撤权隔离回执失败: %w", err) }
	affected, err := result.RowsAffected()
	if err != nil { return fmt.Errorf("读取撤权 ACK 更新结果失败: %w", err) }
	if affected != 1 { return fmt.Errorf("撤权 ACK 与当前事件、授权版本或有效租约不匹配") }
	return nil
}

func (s *Store) AcknowledgeAgentAuthorizationRevocation(ctx context.Context, leaseToken string, receipt AgentAuthorizationRevocationReceipt) error {
	if ctx == nil { return fmt.Errorf("撤权 ACK 上下文不能为空") }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return fmt.Errorf("开启撤权 ACK 事务失败: %w", err) }
	defer tx.Rollback()
	if err := acknowledgeAgentAuthorizationRevocationTx(ctx, tx, leaseToken, receipt); err != nil { return err }
	if err := tx.Commit(); err != nil { return fmt.Errorf("提交撤权 ACK 失败: %w", err) }
	return nil
}

func (s *Store) AcknowledgeAgentAuthorizationRevocationWithTicket(ctx context.Context, ticket, leaseToken string, receipt AgentAuthorizationRevocationReceipt) error {
	if ctx == nil { return fmt.Errorf("撤权 ACK 上下文不能为空") }
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil { return fmt.Errorf("开启恢复凭据撤权 ACK 事务失败: %w", err) }
	defer tx.Rollback()
	agentID, machineCode, err := lookupAgentRecoveryTicketTx(ctx, tx, ticket)
	if err != nil { return err }
	if receipt.AgentID != agentID || receipt.MachineCode != machineCode {
		return errAgentRecoveryTicketIdentityMismatch
	}
	if err := acknowledgeAgentAuthorizationRevocationTx(ctx, tx, leaseToken, receipt); err != nil { return err }
	if err := tx.Commit(); err != nil { return fmt.Errorf("提交恢复凭据撤权 ACK 事务失败: %w", err) }
	return nil
}

// ReleaseAgentAuthorizationRevocationLease releases a failed delivery attempt
// and schedules bounded exponential retry. A stale dispatcher cannot release a
// newer lease because the update is fenced by the exact lease token.
func (s *Store) ReleaseAgentAuthorizationRevocationLease(ctx context.Context, eventID, leaseToken string) error {
	if ctx == nil || strings.TrimSpace(eventID) == "" || strings.TrimSpace(leaseToken) == "" {
		return fmt.Errorf("撤权事件 ID、租约令牌或上下文无效")
	}
	result, err := s.db.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_outbox
		   SET lease_token = NULL,
		       lease_expires_at = NULL,
		       next_attempt_at = CURRENT_TIMESTAMP
		           + make_interval(secs => LEAST(900, power(2, LEAST(delivery_attempts, 9)))::integer)
		 WHERE event_id = ?::uuid
		   AND delivery_state = 'pending'
		   AND lease_token = ?::uuid
		   AND lease_expires_at > CURRENT_TIMESTAMP
	`, eventID, leaseToken)
	if err != nil {
		return fmt.Errorf("释放撤权事件租约失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("读取撤权租约释放结果失败: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("撤权租约已过期、被替换或事件已确认")
	}
	return nil
}
