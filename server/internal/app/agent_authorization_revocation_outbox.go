package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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

// AgentAuthorizationRevocationNetworkEvidence describes only resources in the
// Agent container network namespace. It makes no claim about host-owned ingress.
type AgentAuthorizationRevocationNetworkEvidence struct {
	Scope               string `json:"scope"`
	TunEnabled          bool   `json:"tun_enabled"`
	TunDevice           string `json:"tun_device,omitempty"`
	TunInterfaceAbsent  bool   `json:"tun_interface_absent"`
	TunIPv4RoutesAbsent bool   `json:"tun_ipv4_routes_absent"`
	TunIPv6RoutesAbsent bool     `json:"tun_ipv6_routes_absent"`
	ListenerPorts       []uint16 `json:"listener_ports"`
	ListenersAbsent     bool     `json:"listeners_absent"`
}

// AgentAuthorizationRevocationIsolationEvidence is the versioned canonical
// payload whose SHA-256 is bound to the revocation ACK.
type AgentAuthorizationRevocationIsolationEvidence struct {
	Version               int                                         `json:"protocol_version"`
	EventID               string                                      `json:"event_id"`
	AgentID               string                                      `json:"agent_id"`
	MachineCode           string                                      `json:"machine_code"`
	RevokeEpoch           uint64                                      `json:"revoke_epoch"`
	AuthorizationRevision uint64                                      `json:"authorization_revision"`
	FenceSHA256           string                                      `json:"fence_sha256"`
	StoppedServices       []string                                    `json:"stopped_services"`
	Network               AgentAuthorizationRevocationNetworkEvidence `json:"network"`
}

// AgentAuthorizationRevocationReceipt is the Agent's durable isolation proof.
// IsolationSHA256 is the digest of the Agent's canonical, persisted isolation
// evidence, not a digest supplied by the controller.
type AgentAuthorizationRevocationReceipt struct {
	ProtocolVersion       int    `json:"protocol_version"`
	LeaseToken            string `json:"lease_token"`
	EventID               string `json:"event_id"`
	AgentID               string `json:"agent_id"`
	MachineCode           string `json:"machine_code"`
	RevokeEpoch           int64  `json:"revoke_epoch"`
	AuthorizationRevision int64  `json:"authorization_revision"`
	Isolated              bool   `json:"isolated"`
	IsolationSHA256       string `json:"isolation_sha256"`
	IsolationEvidence     AgentAuthorizationRevocationIsolationEvidence `json:"isolation_evidence"`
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


func rejectDuplicateAgentRevocationJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil { return err }
	delim, ok := token.(json.Delim)
	if !ok { return nil }
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil { return err }
			key, ok := keyToken.(string)
			if !ok { return fmt.Errorf("JSON object member name is not a string") }
			if _, exists := seen[key]; exists { return fmt.Errorf("duplicate JSON object member %q", key) }
			seen[key] = struct{}{}
			if err := rejectDuplicateAgentRevocationJSONValue(decoder); err != nil { return err }
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim('}') { return fmt.Errorf("unterminated JSON object") }
	case '[':
		for decoder.More() {
			if err := rejectDuplicateAgentRevocationJSONValue(decoder); err != nil { return err }
		}
		end, err := decoder.Token()
		if err != nil || end != json.Delim(']') { return fmt.Errorf("unterminated JSON array") }
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}

func decodeAgentAuthorizationRevocationIsolationEvidence(raw json.RawMessage) (AgentAuthorizationRevocationIsolationEvidence, error) {
	var evidence AgentAuthorizationRevocationIsolationEvidence
	if len(raw) == 0 || len(raw) > 8<<10 { return evidence, fmt.Errorf("撤权隔离证据缺失或超出大小限制") }
	duplicateDecoder := json.NewDecoder(bytes.NewReader(raw))
	if err := rejectDuplicateAgentRevocationJSONValue(duplicateDecoder); err != nil { return evidence, fmt.Errorf("撤权隔离证据 JSON 无效: %w", err) }
	if _, err := duplicateDecoder.Token(); err != io.EOF { return evidence, fmt.Errorf("撤权隔离证据包含尾随 JSON") }
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&evidence); err != nil { return evidence, fmt.Errorf("撤权隔离证据字段无效: %w", err) }
	if err := decoder.Decode(new(any)); err != io.EOF { return evidence, fmt.Errorf("撤权隔离证据包含尾随 JSON") }
	return evidence, nil
}

func validateAgentAuthorizationRevocationReceipt(receipt AgentAuthorizationRevocationReceipt) error {
	if receipt.ProtocolVersion != 2 || strings.TrimSpace(receipt.LeaseToken) == "" || strings.TrimSpace(receipt.EventID) == "" || strings.TrimSpace(receipt.AgentID) == "" ||
		strings.TrimSpace(receipt.MachineCode) == "" || receipt.RevokeEpoch < 1 ||
		receipt.AuthorizationRevision < 1 || !receipt.Isolated {
		return fmt.Errorf("撤权隔离回执字段无效或未确认隔离")
	}
	digest, err := hex.DecodeString(receipt.IsolationSHA256)
	if err != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != receipt.IsolationSHA256 {
		return fmt.Errorf("撤权隔离证明 SHA-256 无效")
	}
	evidence := receipt.IsolationEvidence
	if evidence.Version != 2 || evidence.EventID != receipt.EventID || evidence.AgentID != receipt.AgentID ||
		evidence.MachineCode != receipt.MachineCode || evidence.RevokeEpoch != uint64(receipt.RevokeEpoch) ||
		evidence.AuthorizationRevision != uint64(receipt.AuthorizationRevision) ||
		evidence.Network.Scope != "agent-container-network-namespace" ||
		!evidence.Network.TunInterfaceAbsent || !evidence.Network.TunIPv4RoutesAbsent || !evidence.Network.TunIPv6RoutesAbsent ||
		!evidence.Network.ListenersAbsent || evidence.Network.ListenerPorts == nil ||
		(evidence.Network.TunEnabled && (evidence.Network.TunDevice == "" || len(evidence.Network.TunDevice) > 15 || strings.ContainsAny(evidence.Network.TunDevice, "/\\\x00\n\r\t "))) ||
		(!evidence.Network.TunEnabled && evidence.Network.TunDevice != "") {
		return fmt.Errorf("撤权隔离证据身份或网络范围无效")
	}
	for i, port := range evidence.Network.ListenerPorts {
		if port == 0 || (i > 0 && evidence.Network.ListenerPorts[i-1] >= port) {
			return fmt.Errorf("撤权隔离证据监听端口列表无效")
		}
	}
	fenceDigest, err := hex.DecodeString(evidence.FenceSHA256)
	if err != nil || len(fenceDigest) != sha256.Size || hex.EncodeToString(fenceDigest) != evidence.FenceSHA256 {
		return fmt.Errorf("撤权隔离证据 Fence 摘要无效")
	}
	if len(evidence.StoppedServices) != 1 || evidence.StoppedServices[0] != "mihomo" {
		return fmt.Errorf("撤权隔离证据服务列表无效：当前仅支持 Mihomo 数据平面")
	}
	canonical, err := json.Marshal(evidence)
	if err != nil { return fmt.Errorf("序列化撤权隔离证据失败: %w", err) }
	computed := sha256.Sum256(canonical)
	if hex.EncodeToString(computed[:]) != receipt.IsolationSHA256 {
		return fmt.Errorf("撤权隔离证据摘要与实际证据不匹配")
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
	if receipt.LeaseToken != leaseToken { return fmt.Errorf("撤权 ACK receipt lease token 与当前租约不匹配") }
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
	return enqueueProxyGrantRevocationWithMessage(tx, agentID, authorizationRevision, proxyIDs, "Proxy authorization revoked; pending Apply invalidated")
}

func enqueueProxyGrantRevocationWithMessage(tx *postgresTx, agentID string, authorizationRevision int64, proxyIDs []int64, resultMessage string) error {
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
	`, agentID).Scan(&revokeEpoch); err != nil { return fmt.Errorf("递增撤权 epoch 失败: %w", err) }
	if _, err := tx.Exec(`
		INSERT INTO agent_authorization_revocation_outbox
		    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
		VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
	`, agentID, machineCode, revokeEpoch, authorizationRevision, string(payload)); err != nil { return fmt.Errorf("写入撤权 outbox 失败: %w", err) }
	if _, err := tx.Exec(`
		UPDATE agent_apply_transactions
		   SET apply_state='failed',
		       result_message=?,
		       rollback_state='authorization_revoked',
		       updated_at=CURRENT_TIMESTAMP
		 WHERE agent_id=?::uuid
		   AND (apply_state='pending' OR (apply_state='acknowledged' AND activation_state='pending'))
	`, resultMessage, agentID); err != nil { return fmt.Errorf("使旧 Apply 失效失败: %w", err) }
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
