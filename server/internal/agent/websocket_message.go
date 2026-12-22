package agent

import "encoding/json"

type WebSocketMessage struct {
	Type                    string         `json:"type"`
	ID                      string         `json:"id,omitempty"`
	Status                  map[string]any `json:"status,omitempty"`
	ConfigHash              string         `json:"config_sha256,omitempty"`
	FailedApplyReceiptPending bool          `json:"failed_apply_receipt_pending,omitempty"`
	FailedApplyGeneration   uint64          `json:"failed_apply_generation,omitempty"`
	FailedApplyRequestID    string          `json:"failed_apply_request_id,omitempty"`
	FailedApplyPolicySHA256 string          `json:"failed_apply_policy_sha256,omitempty"`
	FailedApplyAppliedSHA256 string         `json:"failed_apply_applied_sha256,omitempty"`
	FailedApplyRollbackState string         `json:"failed_apply_rollback_state,omitempty"`
	FailedApplyMessage      string          `json:"failed_apply_message,omitempty"`
	ConfigGeneration        uint64         `json:"config_generation,omitempty"`
	ApplyState              string         `json:"apply_state,omitempty"`
	AppliedSHA256           string         `json:"applied_sha256,omitempty"`
	RollbackState           string         `json:"rollback_state,omitempty"`
	CommandStatus           string         `json:"command_status,omitempty"`
	Message                 string         `json:"message,omitempty"`
	Config                  string         `json:"config,omitempty"`
	ProtocolVersion         int            `json:"protocol_version,omitempty"`
	LeaseToken              string         `json:"lease_token,omitempty"`
	RevocationEventID       string         `json:"revocation_event_id,omitempty"`
	RevocationAgentID       string         `json:"revocation_agent_id,omitempty"`
	ClearAgentID            string         `json:"agent_id,omitempty"`
	RevocationEpoch         int64          `json:"revoke_epoch,omitempty"`
	AuthorizationRevision   int64          `json:"authorization_revision,omitempty"`
	IsolationSHA256         string         `json:"isolation_sha256,omitempty"`
	IsolationEvidence       json.RawMessage `json:"isolation_evidence,omitempty"`
	Isolated                bool           `json:"isolated,omitempty"`
	ClearAuthorizationID    string         `json:"clear_authorization_id,omitempty"`
	SupersedesEventID       string         `json:"supersedes_event_id,omitempty"`
	SupersedesRevokeEpoch   int64          `json:"supersedes_revoke_epoch,omitempty"`
	SupersedesAuthorizationRevision int64  `json:"supersedes_authorization_revision,omitempty"`
	CurrentAuthorizationRevision int64     `json:"current_authorization_revision,omitempty"`
	GrantSetSHA256          string         `json:"grant_set_sha256,omitempty"`
	ApplyTransactionID      string         `json:"apply_transaction_id,omitempty"`
	ApplyRequestID          string         `json:"apply_request_id,omitempty"`
	ApplyGeneration         uint64         `json:"apply_generation,omitempty"`
}

