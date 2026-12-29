package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"s5m-server/internal/domain"
	postgresstore "s5m-server/internal/persistence/postgres"
)

var ErrAgentCommandPending = errors.New("pending command already exists")

type Store struct{ db *postgresDB }

// TemplateProfiles exposes the single PostgreSQL repository for profile
// lifecycle and binding operations. Handlers should not issue profile-table SQL.
func (s *Store) TemplateProfiles() *postgresstore.TemplateProfileRepository {
	return postgresstore.NewTemplateProfileRepository(s.db.DB)
}

type User = domain.User
type Instance = domain.Instance
type Proxy = domain.Proxy
type AgentApplySnapshot = domain.AgentApplySnapshot









func OpenStore(databaseURL string) (*Store, error) {
	rawDB, err := postgresstore.Open(databaseURL)
	if err != nil {
		return nil, err
	}
	s := &Store{db: &postgresDB{DB: rawDB}}
	if err := s.initializeSettings(); err != nil {
		_ = rawDB.Close()
		return nil, fmt.Errorf("初始化数据库设置失败: %w", err)
	}
	return s, nil
}

const databaseProductIdentity = postgresstore.DatabaseProductIdentity

func (s *Store) validateProductIdentity() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return postgresstore.ValidateProductIdentity(ctx, s.db.DB)
}

func (s *Store) migrate() error {
	return postgresstore.Migrate(s.db.DB)
}

func (s *Store) initializeSettings() error {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("生成 Agent 注册密钥失败: %w", err)
	}
	token := fmt.Sprintf("s5m-%x", buf)
	if _, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES('agent_token',?)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value
		WHERE BTRIM(settings.value) = ''`, token); err != nil {
		return fmt.Errorf("保存 Agent 注册密钥失败: %w", err)
	}
	var savedToken string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key='agent_token'`).Scan(&savedToken); err != nil {
		return fmt.Errorf("验证 Agent 注册密钥失败: %w", err)
	}
	if strings.TrimSpace(savedToken) == "" {
		return fmt.Errorf("Agent 注册密钥初始化后仍为空")
	}
	return nil
}



// AgentMachineCredential reads only the two settings needed to validate one
// Agent JWT. It deliberately avoids loading the complete settings table on
// every heartbeat and WebSocket reconnect.


// AgentMachineCredentialContext makes WebSocket authorization checks cancellable.




// GetSettingsContext makes settings reads cancellable while a WebSocket operation
// holds the per-Agent serialization lock.


// DashboardOverviewSnapshot contains only the data required to render the
// initial dashboard. Counts, Agent settings, and registered identities are
// fetched in one database round trip instead of three sequential queries.
type DashboardOverviewSnapshot struct {
	ProxyTotal          int
	ProxyEnabled        int
	AgentSettings       map[string]string
	RegisteredAgentCodes map[string]bool
}



// GetAgentSettings reads only the settings consumed by Agent lists and dashboard telemetry.
// Avoid scanning unrelated application settings on every admin-page refresh.


// ListNodeConfigYAML loads all requested node configs in one query for Agent-list rendering.


// CreateSettingIfAbsent 原子创建配置项；若 key 已存在，不覆盖已有值。


// CreateSettingIfAbsentContext makes one-time setting creation cancellable by
// the request that needs the setting.


// queueAuthorizedAgentCommandContext serializes authorization checks and command
// insertion with binding revocation while honoring the requesting operation's
// cancellation and deadline.


// queueAuthorizedAgentCommand preserves the legacy non-request API.


// QueueAuthorizedAgentCommand atomically verifies the Agent binding and inserts
// an Agent command using the same revocation-safe authorization boundary.


// QueueAuthorizedAgentCommandContext is the cancellable request-scoped variant.


// SaveAgentHostIsolationDesiredState atomically persists desired policy, queues
// the matching Agent command, and records the administrator audit event. The
// credential row lock shares the same revocation boundary as command delivery.












// InvalidateRestoredSecurityState prevents an older database backup from
// reviving pre-restore browser sessions, Agent credentials and grants, replaying
// commands, or redelivering unresolved Apply transactions. It is safe to call
// only on the isolated candidate database before it replaces the live store.




// UpdateSettingsContext commits a settings batch while honoring request cancellation.


// AckAgentCommand atomically commits a command result and removes only the matching
// pending command. A retry is accepted only when the persisted result has the same ID.
// matched=false means the command was replaced or no longer exists.






// AckAgentCommandWithConfigContext bounds database-pool and row-lock waits to the
// caller's context so an Agent WebSocket cannot hold its per-node lock forever.




// CountEnabledAdmins verifies that a restored database retains at least one
// account that can pass the application's current admin authorization gate.




// CreateInitialAdmin marks only the newly bootstrapped administrator for a
// mandatory password change. Existing accounts are never changed by startup.






// UpdatePassword atomically replaces the password only if the previously
// verified hash is still current, and increments auth_version to revoke every
// JWT issued before this change.


// UpdatePasswordContext binds the credential update to the initiating request.








// ListMachineProxyModes returns one routing mode for every Agent that is
// visible in the admin device list. A device without an explicit setting uses
// the same safe "rule" default as GetMachineProxyMode; proxy authorization is
// deliberately not consulted because routing mode exists independently of
// whether any proxy node has been assigned to that device.




// GetMachineProxyModeContext propagates request cancellation to the routing-mode read.


// SetMachineProxyMode atomically changes only the selected machine's routing policy.
















// deleteProxiesWithRevocation commits proxy deletion and every affected Agent's
// authorization revision/outbox event in one transaction. The lock order is
// proxy rows -> dedicated credentials -> stable Agent identities -> binding rows,
// matching grant replacement and Agent credential revocation.






// DeleteAgentBinding atomically revokes a machine credential and clears live node status.
// The node's YAML is retained for audit/re-registration.


// DeleteAgentBindingContext atomically revokes an Agent binding and honors request cancellation.









// SaveApprovedNodeConfig commits the administrator-approved YAML, clears its
// review gate, and records independent-template provenance as one operation.
// A failure in any part leaves the previous draft, gate, binding and Apply state
// intact.


// SaveApprovedNodeConfigContext ties the approved config transaction to the
// initiating request while preserving atomic Apply invalidation and provenance.


// SaveNodeConfigIfUnchanged performs an optimistic write. It updates an existing
// row only when the YAML still matches the caller's snapshot; an absent row may
// be initialized only when expectedYAML is empty. This prevents background
// normalization from overwriting a newer manual edit.


// SaveNodeConfigIfUnchangedContext keeps optimistic normalization and pending
// Apply invalidation in one transaction cancellable by the initiating request.


// SaveNodeConfigIfEmpty 只初始化不存在或内容为空的节点配置。
// 已存在的非空 YAML 不会被自动同步覆盖。
// SaveNodeConfigs atomically replaces a batch of node configurations.
// If any write fails, the transaction rolls back so nodes cannot be left on a
// partially synchronized generation.


// SaveNodeConfigsIfUnchanged atomically refreshes a batch only when every row
// still matches the snapshot used to generate it. Any concurrent manual edit
// aborts the entire batch instead of being overwritten by stale generated YAML.





// AgentApplySnapshot is an immutable controller-side configuration snapshot.
// AgentID is the stable database identity; MachineCode remains a compatibility
// key used only to resolve the authenticated credential.




// AgentAuthorizationRevision returns the registered Agent's current authorization revision.

// ListRegisteredAgentMachineCodes returns only identities that completed the
// dedicated-token registration handshake. Token allocation alone is pending,
// not an authorized/registered Agent.




// PrepareAgentApplySnapshot allocates one immutable generation for an Agent.


// PrepareAgentApplySnapshotAtRevision rejects a candidate if authorization inputs changed.


// PrepareAgentApplySnapshotWithFence binds the candidate to the saved draft and authorization revision.


// PrepareAgentApplySnapshotWithFenceTx creates the immutable generation inside
// a caller-owned transaction. Use this when config YAML, template provenance,
// and the Apply generation must commit or roll back together.


// LatestAcknowledgedAgentApplySnapshot returns the latest durably activated policy.


// AckAgentApply records the exact immutable Apply receipt.


// ActivateAgentApply records the post-readiness activation receipt.


// RecordInterruptedAgentApplyFailure persists a restart-recovered terminal receipt.


// PendingAgentApplySnapshot returns the sole unresolved immutable transaction.


// AgentApplyTransactionByRequestID retrieves one Agent-scoped transaction receipt.




// AgentPolicyReview returns a non-empty reason while the stored approved YAML
// is stale relative to proxy authorization or routing inputs.


// AgentPolicyReviewContext allows browser RPC cancellation to reach the setting read.


// SetAgentPolicyReview marks an existing policy as requiring explicit review.
// An empty reason clears the marker after an administrator saves the policy.
// SetAgentPolicyReview marks or clears one Agent policy review state.


// SetAgentPolicyReviews applies a batch of policy review states atomically.
// Setting a non-empty reason also terminalizes unresolved Apply snapshots in
// the same transaction, so a previously delivered or redelivered stale
// snapshot cannot become Managed after the review gate is set.


// SetAgentPolicyReviewsContext atomically updates review gates and invalidates
// pending Apply snapshots using the caller's cancellation context.


// invalidatePendingAgentApplyTx terminalizes unresolved snapshots while the
// caller holds the same transaction used to replace or restore node config.
// Lock order matches Apply creation and authorization revocation.






// CreateProxyWithAgentBindings persists the proxy and its explicit grants in
// one transaction. A failed grant can never leave an orphan proxy row.




// CreateProxyWithAgentBindingsContext ties the proxy and grant transaction to
// the initiating request so a disconnected browser cannot leave DB work running.


// UpdateProxyWithOptionalAgentBindings keeps grants unchanged when machineCodes
// is nil; a non-nil empty slice explicitly revokes all grants.




// UpdateProxyWithOptionalAgentBindingsContext preserves the existing nil versus
// empty grant semantics while binding the transaction to the request context.




// Context-aware read methods are used by browser WebSocket RPC handlers so a
// disconnected browser can cancel database work instead of occupying an RPC slot.






// CountProxiesContext returns dashboard proxy counters without loading or decoding every proxy row.







