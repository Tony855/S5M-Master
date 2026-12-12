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
	"sort"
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

func enqueueProxyGrantRevocation(tx *postgresTx, agentID string, authorizationRevision int64, proxyIDs []int64) error {
	if len(proxyIDs) == 0 { return nil }
	sort.Slice(proxyIDs, func(i, j int) bool { return proxyIDs[i] < proxyIDs[j] })
	proxyIDs = compactProxyIDs(proxyIDs)
	var machineCode string
	if err := tx.QueryRow("SELECT machine_code FROM agent_identities WHERE agent_id=?::uuid FOR UPDATE", agentID).Scan(&machineCode); err != nil {
		return fmt.Errorf("读取稳定 Agent 标识失败: %w", err)
	}
	payload, err := json.Marshal(proxyIDs)
	if err != nil { return fmt.Errorf("序列化撤权代理列表失败: %w", err) }
	var revokeEpoch int64
	if err := tx.QueryRow(`
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
		VALUES(?::uuid,1)
		ON CONFLICT(agent_id) DO UPDATE
		   SET revoke_epoch=agent_authorization_revocation_state.revoke_epoch+1,
		       updated_at=CURRENT_TIMESTAMP
		RETURNING revoke_epoch
	`, agentID).Scan(&revokeEpoch); err != nil {
		return fmt.Errorf("递增撤权 epoch 失败: %w", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO agent_authorization_revocation_outbox
		    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
		VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
	`, agentID, machineCode, revokeEpoch, authorizationRevision, string(payload)); err != nil {
		return fmt.Errorf("写入撤权 outbox 失败: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       result_message='Proxy authorization revoked; pending Apply invalidated',
		       rollback_state='authorization_revoked',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE agent_id=?::uuid
		   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
	`, agentID); err != nil {
		return fmt.Errorf("使旧 Apply 失效失败: %w", err)
	}
	return nil
}

func compactProxyIDs(ids []int64) []int64 {
	if len(ids) < 2 { return ids }
	out := ids[:1]
	for _, id := range ids[1:] {
		if id != out[len(out)-1] { out = append(out, id) }
	}
	return out
}

// ListActiveProxyIDsForAgent resolves authorization exclusively through the
// explicit binding table. A newly registered Agent receives no implicit GLOBAL
// grant; legacy GLOBAL rows are frozen by the migration snapshot.
// ListProxiesWithAgentBindings returns proxies with active N:M grants.
// One additional query loads every grant, avoiding per-proxy lookups.
// ValidateProxyAgentCodes verifies every selected Agent before a batch operation starts.
// Grant transactions repeat these checks under row locks to close deletion races.


func ensureAgentIdentityTx(tx *postgresTx, machineCode string) (string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" || len(machineCode) > 128 {
		return "", fmt.Errorf("Agent machine_code 无效")
	}
	if _, err := tx.Exec(`
		INSERT INTO agent_identities(machine_code) VALUES(?)
		ON CONFLICT(machine_code) DO NOTHING
	`, machineCode); err != nil {
		return "", fmt.Errorf("创建 Agent 稳定身份失败: %w", err)
	}
	var agentID string
	if err := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code=? FOR UPDATE`, machineCode).Scan(&agentID); err != nil {
		return "", fmt.Errorf("读取 Agent 稳定身份失败: %w", err)
	}
	return agentID, nil
}

func registeredAgentIDsTx(tx *postgresTx) ([]string, error) {
	rows, err := tx.Query(`SELECT agent_id::text FROM agent_identities WHERE registered_at IS NOT NULL ORDER BY agent_id`)
	if err != nil { return nil, fmt.Errorf("读取已注册 Agent 授权目标失败: %w", err) }
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil { return nil, err }
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return ids, nil
}

func resolveProxyGrantTargetsTx(tx *postgresTx, machineCode string) ([]string, error) {
	machineCode = strings.TrimSpace(machineCode)
	if machineCode == "" { return []string{}, nil }
	if machineCode == "__GLOBAL__" { return registeredAgentIDsTx(tx) }
	id, err := ensureAgentIdentityTx(tx, machineCode)
	if err != nil { return nil, err }
	return []string{id}, nil
}

func bumpAgentAuthorizationRevisionTx(tx *postgresTx, agentID string) (int64, error) {
	var revision int64
	if err := tx.QueryRow(`
		UPDATE agent_identities
		   SET authorization_revision=authorization_revision+1
		 WHERE agent_id=?::uuid
		RETURNING authorization_revision
	`, agentID).Scan(&revision); err != nil {
		return 0, fmt.Errorf("递增 Agent 授权版本失败: %w", err)
	}
	return revision, nil
}

// syncProxyAgentGrantTargetsTx is the only write path for explicit proxy grants.
// It computes a deterministic diff, bumps each affected Agent revision once,
// and writes revocation Outbox events in the same transaction as the grant change.
func syncProxyAgentGrantTargetsTx(tx *postgresTx, targets map[int64][]string) error {
	proxyIDs := make([]int64, 0, len(targets))
	for id := range targets {
		if id <= 0 { return fmt.Errorf("代理 ID 无效") }
		proxyIDs = append(proxyIDs, id)
	}
	sort.Slice(proxyIDs, func(i, j int) bool { return proxyIDs[i] < proxyIDs[j] })

	removed := make(map[string][]int64)
	added := make(map[string][]int64)
	for _, proxyID := range proxyIDs {
		desired := make(map[string]struct{}, len(targets[proxyID]))
		for _, agentID := range targets[proxyID] {
			if strings.TrimSpace(agentID) == "" { return fmt.Errorf("目标 Agent ID 不能为空") }
			desired[agentID] = struct{}{}
		}
		rows, err := tx.Query(`
			SELECT agent_id::text, state
			  FROM proxy_agent_bindings
			 WHERE proxy_id=?
			 ORDER BY agent_id
			 FOR UPDATE
		`, proxyID)
		if err != nil { return fmt.Errorf("锁定代理授权关系失败: %w", err) }
		current := make(map[string]string)
		for rows.Next() {
			var agentID, state string
			if err := rows.Scan(&agentID, &state); err != nil { _ = rows.Close(); return err }
			current[agentID] = state
		}
		if err := rows.Err(); err != nil { _ = rows.Close(); return err }
		if err := rows.Close(); err != nil { return err }

		for agentID, state := range current {
			if state == "active" {
				if _, keep := desired[agentID]; !keep { removed[agentID] = append(removed[agentID], proxyID) }
			}
		}
		for agentID := range desired {
			if current[agentID] != "active" { added[agentID] = append(added[agentID], proxyID) }
		}
	}

	agentIDs := make([]string, 0, len(removed)+len(added))
	seen := make(map[string]struct{})
	for id := range removed { seen[id] = struct{}{} }
	for id := range added { seen[id] = struct{}{} }
	for id := range seen { agentIDs = append(agentIDs, id) }
	sort.Strings(agentIDs)
	for _, agentID := range agentIDs {
		removedIDs := removed[agentID]
		sort.Slice(removedIDs, func(i, j int) bool { return removedIDs[i] < removedIDs[j] })
		for _, proxyID := range removedIDs {
			if _, err := tx.Exec(`
				UPDATE proxy_agent_bindings
				   SET state='revoked', revoked_at=CURRENT_TIMESTAMP
				 WHERE proxy_id=? AND agent_id=?::uuid AND state='active'
			`, proxyID, agentID); err != nil {
				return fmt.Errorf("撤销代理授权关系失败: %w", err)
			}
		}
		addedIDs := added[agentID]
		sort.Slice(addedIDs, func(i, j int) bool { return addedIDs[i] < addedIDs[j] })
		for _, proxyID := range addedIDs {
			if _, err := tx.Exec(`
				INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state,created_at,revoked_at)
				VALUES(?,?::uuid,'active',CURRENT_TIMESTAMP,NULL)
				ON CONFLICT(proxy_id,agent_id) DO UPDATE
				   SET state='active', revoked_at=NULL
				 WHERE proxy_agent_bindings.state <> 'active'
			`, proxyID, agentID); err != nil {
				return fmt.Errorf("写入代理授权关系失败: %w", err)
			}
		}
		revision, err := bumpAgentAuthorizationRevisionTx(tx, agentID)
		if err != nil { return err }
		if len(removedIDs) > 0 {
			if err := enqueueProxyGrantRevocation(tx, agentID, revision, removedIDs); err != nil { return err }
		}
	}
	return nil
}
