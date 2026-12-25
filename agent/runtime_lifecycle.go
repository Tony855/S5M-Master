package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type agentRuntimeMode string

const (
	agentRuntimeBootstrapDirect agentRuntimeMode = "bootstrap_direct"
	agentRuntimeManagedPending agentRuntimeMode = "managed_pending"
	agentRuntimeManaged agentRuntimeMode = "managed"
	agentRuntimeManagedRecovery agentRuntimeMode = "managed_recovery"
	agentRuntimeLocked agentRuntimeMode = "locked"
)

const agentRuntimeStateSchemaVersion = 3

// resolveAgentConfigResponseRequestID accepts a controller-assigned immutable
// transaction ID on first delivery. Once the Agent has a local pending Apply,
// a different ID is a protocol conflict and must fail closed.
func resolveAgentConfigResponseRequestID(requestID, responseID, responseType string, state agentRuntimeLifecycleState) (string, error) {
	requestID = strings.TrimSpace(requestID)
	responseID = strings.TrimSpace(responseID)
	if responseID == "" {
		return "", fmt.Errorf("服务器配置响应缺少 request ID")
	}
	if responseID == requestID {
		return requestID, nil
	}
	if responseType != "config.sync" {
		return "", fmt.Errorf("WebSocket 配置响应 ID 不匹配")
	}
	if state.Mode == agentRuntimeManagedPending || strings.TrimSpace(state.PendingRequestID) != "" {
		return "", fmt.Errorf("服务器 pending Apply request ID 与本地事务不匹配；Agent 必须锁定并拒绝替换")
	}
	return responseID, nil
}

type agentRuntimeLifecycleState struct {
	SchemaVersion int `json:"schema_version"`
	Mode agentRuntimeMode `json:"mode"`
	EverManaged bool `json:"ever_managed"`
	PolicyActivated bool `json:"policy_activated"`
	Generation uint64 `json:"generation"`
	AppliedGeneration uint64 `json:"applied_generation"`
	AcknowledgedGeneration uint64 `json:"acknowledged_generation"`
	ActivatedGeneration uint64 `json:"activated_generation"`
	PolicySHA256 string `json:"policy_sha256"`
	LastKnownGoodSHA256 string `json:"last_known_good_sha256"`
	LastKnownGoodGeneration uint64 `json:"last_known_good_generation"`
	AppliedSHA256 string `json:"applied_sha256,omitempty"`
	PendingRequestID string `json:"pending_request_id,omitempty"`
	PendingPolicySHA256 string `json:"pending_policy_sha256,omitempty"`
	PendingFrom agentRuntimeMode `json:"pending_from,omitempty"`
	LastActivatedRequestID string `json:"last_activated_request_id,omitempty"`
	ActivationReceiptPending bool `json:"activation_receipt_pending,omitempty"`
	FailedApplyReceiptPending bool `json:"failed_apply_receipt_pending,omitempty"`
	FailedApplyGeneration uint64 `json:"failed_apply_generation,omitempty"`
	FailedApplyRequestID string `json:"failed_apply_request_id,omitempty"`
	FailedApplyPolicySHA256 string `json:"failed_apply_policy_sha256,omitempty"`
	FailedApplyAppliedSHA256 string `json:"failed_apply_applied_sha256,omitempty"`
	FailedApplyRollbackState string `json:"failed_apply_rollback_state,omitempty"`
	FailedApplyMessage string `json:"failed_apply_message,omitempty"`
	LockReason string `json:"lock_reason,omitempty"`
	Capability string `json:"capability"`
}

var errAgentRuntimeStateCorrupt = errors.New("Agent runtime lifecycle state is corrupt")

func agentRuntimeLifecycleStatePath() string {
	return filepath.Join(mihomoHome(), ".s5m-runtime-state.json")
}

func currentAgentRuntimeCapability() string {
	if isRouterOSRuntime() { return "routeros" }
	return "mihomo"
}

func validAgentRuntimeSHA256(value string, optional bool) bool {
	if value == "" { return optional }
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && value == stringLowerHex(value)
}

func stringLowerHex(value string) string {
	out := []byte(value)
	for i := range out {
		if out[i] >= 'A' && out[i] <= 'F' { out[i] += 'a' - 'A' }
	}
	return string(out)
}

func validateAgentRuntimeLifecycleState(s agentRuntimeLifecycleState) error {
	if s.SchemaVersion != agentRuntimeStateSchemaVersion {
		return fmt.Errorf("%w: unsupported schema version %d", errAgentRuntimeStateCorrupt, s.SchemaVersion)
	}
	switch s.Mode {
	case agentRuntimeBootstrapDirect, agentRuntimeManagedPending, agentRuntimeManaged, agentRuntimeManagedRecovery, agentRuntimeLocked:
	default:
		return fmt.Errorf("%w: unknown mode %q", errAgentRuntimeStateCorrupt, s.Mode)
	}
	if s.Capability != "mihomo" && s.Capability != "routeros" {
		return fmt.Errorf("%w: invalid image capability", errAgentRuntimeStateCorrupt)
	}
	if s.PolicyActivated != s.EverManaged {
		return fmt.Errorf("%w: activation latch is inconsistent", errAgentRuntimeStateCorrupt)
	}
	if s.PolicyActivated && s.Mode == agentRuntimeBootstrapDirect {
		return fmt.Errorf("%w: activated policy cannot enter Bootstrap Direct", errAgentRuntimeStateCorrupt)
	}
	if s.ActivationReceiptPending && ((s.Mode != agentRuntimeManaged && s.Mode != agentRuntimeLocked) || s.ActivatedGeneration == 0 || s.LastActivatedRequestID == "" || s.PolicySHA256 == "") {
		return fmt.Errorf("%w: activation receipt retry state is incomplete", errAgentRuntimeStateCorrupt)
	}
	if len(s.LockReason) > 2048 {
		return fmt.Errorf("%w: lock reason exceeds size limit", errAgentRuntimeStateCorrupt)
	}
	if s.FailedApplyReceiptPending || s.FailedApplyGeneration > 0 || s.FailedApplyRequestID != "" {
		if s.Mode != agentRuntimeLocked || s.FailedApplyGeneration == 0 ||
			s.FailedApplyGeneration != s.Generation || s.FailedApplyRequestID == "" || len(s.FailedApplyRequestID) > 128 ||
			!validAgentRuntimeSHA256(s.FailedApplyPolicySHA256, false) ||
			!validAgentRuntimeSHA256(s.FailedApplyAppliedSHA256, true) ||
			(s.FailedApplyRollbackState != "succeeded" && s.FailedApplyRollbackState != "failed" && s.FailedApplyRollbackState != "not_attempted") ||
			len(s.FailedApplyMessage) > 2048 {
			return fmt.Errorf("%w: failed Apply receipt identity or disposition is invalid", errAgentRuntimeStateCorrupt)
		}
	}
	if s.AcknowledgedGeneration > s.AppliedGeneration || s.AppliedGeneration > s.Generation ||
		s.ActivatedGeneration > s.AcknowledgedGeneration || s.LastKnownGoodGeneration > s.ActivatedGeneration {
		return fmt.Errorf("%w: policy generation ordering is invalid", errAgentRuntimeStateCorrupt)
	}
	if !validAgentRuntimeSHA256(s.PolicySHA256, true) ||
		!validAgentRuntimeSHA256(s.LastKnownGoodSHA256, true) ||
		!validAgentRuntimeSHA256(s.AppliedSHA256, true) ||
		!validAgentRuntimeSHA256(s.PendingPolicySHA256, true) {
		return fmt.Errorf("%w: invalid policy digest", errAgentRuntimeStateCorrupt)
	}
	if s.Mode == agentRuntimeManaged && (!s.PolicyActivated || s.Generation == 0 ||
		s.AppliedGeneration == 0 || s.AppliedGeneration != s.AcknowledgedGeneration ||
		s.ActivatedGeneration != s.AppliedGeneration || s.PolicySHA256 == "" ||
		s.LastKnownGoodSHA256 != s.PolicySHA256 || s.LastKnownGoodGeneration != s.ActivatedGeneration) {
		return fmt.Errorf("%w: Managed mode lacks a fully acknowledged and activated generation", errAgentRuntimeStateCorrupt)
	}
	if s.Mode == agentRuntimeManagedPending {
		if s.PendingFrom != agentRuntimeBootstrapDirect && s.PendingFrom != agentRuntimeManaged && s.PendingFrom != agentRuntimeLocked {
			return fmt.Errorf("%w: invalid pending source mode", errAgentRuntimeStateCorrupt)
		}
		if s.PendingFrom == agentRuntimeBootstrapDirect && s.EverManaged {
			return fmt.Errorf("%w: Bootstrap cannot be re-entered after activation", errAgentRuntimeStateCorrupt)
		}
		if s.Generation == 0 || s.PendingRequestID == "" || s.PendingPolicySHA256 == "" {
			return fmt.Errorf("%w: pending transaction is missing request identity or digest", errAgentRuntimeStateCorrupt)
		}
	}
	return nil
}

func readAgentRuntimeLifecycleState() (agentRuntimeLifecycleState, error) {
 path := agentRuntimeLifecycleStatePath()
 data, err := readTransactionFileNoFollow(path, 64<<10)
 if err != nil { return agentRuntimeLifecycleState{}, err }
 if err := rejectDuplicateJSONKeys(data); err != nil { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err) }
 var raw map[string]json.RawMessage
 if err := json.Unmarshal(data, &raw); err != nil { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err) }
 var version int
 if err := json.Unmarshal(raw["schema_version"], &version); err != nil { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: missing schema version", errAgentRuntimeStateCorrupt) }
 migrated := version == 2
 if version != 2 && version != agentRuntimeStateSchemaVersion { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: unsupported schema version %d", errAgentRuntimeStateCorrupt, version) }
 if migrated {
  var oldCapability string
  if err := json.Unmarshal(raw["capability"], &oldCapability); err != nil ||
   (oldCapability != "smartdns" && oldCapability != "no_smartdns" && oldCapability != "routeros") {
   return agentRuntimeLifecycleState{}, fmt.Errorf("%w: invalid legacy image capability", errAgentRuntimeStateCorrupt)
  }
  for _, key := range []string{"last_known_good_smartdns_sha256","applied_smartdns_sha256","pending_smartdns_sha256","failed_apply_smartdns_sha256","failed_apply_applied_smartdns_sha256"} { delete(raw,key) }
  raw["schema_version"], _ = json.Marshal(agentRuntimeStateSchemaVersion)
  raw["capability"], _ = json.Marshal(currentAgentRuntimeCapability())
 }
 normalized, err := json.Marshal(raw)
 if err != nil { return agentRuntimeLifecycleState{}, err }
 decoder := json.NewDecoder(bytes.NewReader(normalized))
 decoder.DisallowUnknownFields()
 var state agentRuntimeLifecycleState
 if err := decoder.Decode(&state); err != nil { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err) }
 if err := validateAgentRuntimeLifecycleState(state); err != nil { return agentRuntimeLifecycleState{}, err }
 if state.Capability != currentAgentRuntimeCapability() { return agentRuntimeLifecycleState{}, fmt.Errorf("%w: image capability changed from %s to %s", errAgentRuntimeStateCorrupt, state.Capability, currentAgentRuntimeCapability()) }
 if migrated { if err := writeAgentRuntimeLifecycleState(state); err != nil { return agentRuntimeLifecycleState{}, fmt.Errorf("persist migrated Agent lifecycle state: %w", err) } }
 return state, nil
}

func writeAgentRuntimeLifecycleState(state agentRuntimeLifecycleState) error {
	if err := validateAgentRuntimeLifecycleState(state); err != nil { return err }
	if state.Capability != currentAgentRuntimeCapability() {
		return fmt.Errorf("refusing to write lifecycle state for a different image capability")
	}
	data, err := json.Marshal(state)
	if err != nil { return err }
	if len(data) == 0 || len(data) > 64<<10 { return fmt.Errorf("Agent runtime lifecycle state exceeds size limit") }
	return atomicWriteFile(agentRuntimeLifecycleStatePath(), data, 0600)
}

// initializeAgentRuntimeLifecycleState creates Bootstrap Direct only for a
// genuinely unbound first install. Missing state on an already-bound volume is
// ambiguous and must not grant direct egress.
func initializeAgentRuntimeLifecycleState() error {
	if err := os.MkdirAll(mihomoHome(), 0700); err != nil { return err }
	state, err := readAgentRuntimeLifecycleState()
	if err == nil {
		if state.Mode == agentRuntimeManagedPending {
			return finalizeInterruptedAgentManagedPolicyApply("not_attempted", "Agent restarted while a Managed Apply was pending; candidate retained and runtime Locked")
		}
		return nil
	}
	if !os.IsNotExist(err) { return fmt.Errorf("refusing to replace invalid Agent runtime state: %w", err) }
	_, bindingErr := readTransactionFileNoFollow(filepath.Join(mihomoHome(), "agent.json"), 64<<10)
	if bindingErr != nil && !os.IsNotExist(bindingErr) {
		return fmt.Errorf("cannot establish clean unbound installation: %w", bindingErr)
	}
	state = agentRuntimeLifecycleState{SchemaVersion: agentRuntimeStateSchemaVersion, Capability: currentAgentRuntimeCapability()}
	if bindingErr == nil {
		state.Mode = agentRuntimeLocked
		state.EverManaged = true
		state.PolicyActivated = true
	} else {
		state.Mode = agentRuntimeBootstrapDirect
	}
	return writeAgentRuntimeLifecycleState(state)
}

func agentRuntimeBootstrapAllowed() (bool, error) {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return false, err }
	return state.Mode == agentRuntimeBootstrapDirect && !state.EverManaged && !state.PolicyActivated, nil
}


// validateAgentConfigGenerationForLifecycle requires the V2 generation
// contract for every controller snapshot, including first-install bootstrap.
// The current Master always assigns a non-zero generation; generation zero is
// a retired legacy Apply compatibility path and must fail closed.
func validateAgentConfigGenerationForLifecycle(generation uint64) error {
	if generation == 0 {
		return errors.New("controller config generation must be non-zero")
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return fmt.Errorf("cannot validate controller config generation against Agent lifecycle state: %w", err)
	}
	if state.Mode == agentRuntimeManagedPending && generation != state.Generation {
		return fmt.Errorf("Agent has an unresolved policy transaction; only its exact generation may be resumed")
	}
	if state.Mode == agentRuntimeManaged && generation <= state.Generation {
		return fmt.Errorf("policy generation must be strictly greater than the activated generation")
	}
	if state.Mode == agentRuntimeLocked {
		if state.FailedApplyReceiptPending {
			if state.FailedApplyGeneration == generation && state.FailedApplyRequestID != "" {
				return nil // Only the exact terminal failed Apply receipt may be acknowledged/replayed.
			}
			return fmt.Errorf("Agent runtime is Locked; interrupted Apply receipt must be acknowledged before recovery")
		}
		if state.FailedApplyGeneration > 0 && generation > state.FailedApplyGeneration {
			return nil // An administrator-created higher generation is the explicit recovery action.
		}
		return fmt.Errorf("Agent runtime is Locked; refusing config apply until explicit higher-generation recovery")
	}
	return nil
}

// validateAgentUnchangedConfigForLifecycle prevents an unchanged response from
// acknowledging a controller snapshot that is not the Agent's durably activated
// Managed generation. Generation zero is not accepted by the V2 lifecycle.
func validateAgentUnchangedConfigForLifecycle(generation uint64, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return fmt.Errorf("cannot validate unchanged config against Agent lifecycle state: %w", err) }
 if generation == 0 { return fmt.Errorf("controller config generation must be non-zero") }
 if state.Mode != agentRuntimeManaged || state.Generation != generation ||
  state.AppliedGeneration != generation || state.AcknowledgedGeneration != generation ||
  state.ActivatedGeneration != generation || state.PolicySHA256 != policyDigest ||
  state.LastKnownGoodSHA256 != policyDigest {
  return fmt.Errorf("controller unchanged response does not match the durably active Agent generation and digest")
 }
 return nil
}

func beginAgentManagedPolicyApplySerialized(generation uint64, requestID, policyDigest string) error {
 mihomoConfigApplyMu.Lock()
 defer mihomoConfigApplyMu.Unlock()
 return beginAgentManagedPolicyApply(generation, requestID, policyDigest)
}

func beginAgentManagedPolicyApply(generation uint64, requestID, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if requestID == "" || len(requestID) > 128 || !validAgentRuntimeSHA256(policyDigest, false) {
  return fmt.Errorf("policy transaction request identity or digest is invalid")
 }
 if state.Mode == agentRuntimeManagedPending {
  if state.Generation == generation && state.PendingRequestID == requestID && state.PendingPolicySHA256 == policyDigest { return nil }
  return fmt.Errorf("a different Agent policy transaction is already pending")
 }
 if state.Mode == agentRuntimeLocked && state.FailedApplyReceiptPending {
  return fmt.Errorf("terminal failed Apply receipt must be acknowledged by Master before a higher-generation repair")
 }
 if generation == 0 || generation <= state.Generation { return fmt.Errorf("policy generation must be strictly greater than the persisted generation") }
 if state.Mode != agentRuntimeBootstrapDirect && state.Mode != agentRuntimeManaged && state.Mode != agentRuntimeLocked {
  return fmt.Errorf("Agent lifecycle mode %q does not accept a policy apply", state.Mode)
 }
 if state.Mode == agentRuntimeBootstrapDirect && state.EverManaged { return fmt.Errorf("Bootstrap Direct is permanently disabled after Managed activation") }
 if state.Mode == agentRuntimeLocked && state.FailedApplyGeneration > 0 {
  state.FailedApplyReceiptPending = false
  state.FailedApplyGeneration = 0
  state.FailedApplyRequestID = ""
  state.FailedApplyPolicySHA256 = ""
  state.FailedApplyAppliedSHA256 = ""
  state.FailedApplyRollbackState = ""
  state.FailedApplyMessage = ""
 }
 state.PendingFrom = state.Mode
 state.LockReason = ""
 state.Mode = agentRuntimeManagedPending
 state.Generation = generation
 state.PendingRequestID = requestID
 state.PendingPolicySHA256 = policyDigest
 return writeAgentRuntimeLifecycleState(state)
}

func markAgentManagedPolicyApplied(generation uint64, requestID, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManagedPending || state.Generation != generation ||
  state.PendingRequestID != requestID || state.PendingPolicySHA256 != policyDigest {
  return fmt.Errorf("Applied transition does not match the pending Agent transaction")
 }
 state.AppliedGeneration = generation
 state.AppliedSHA256 = policyDigest
 return writeAgentRuntimeLifecycleState(state)
}

func acknowledgeAgentManagedPolicy(generation uint64, requestID, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManagedPending || state.AppliedGeneration != generation ||
  state.PendingRequestID != requestID || state.AppliedSHA256 != policyDigest {
  return fmt.Errorf("Master acknowledgement does not match the applied Agent transaction")
 }
 state.AcknowledgedGeneration = generation
 return writeAgentRuntimeLifecycleState(state)
}

func activateAgentManagedPolicy(generation uint64, requestID, digest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManagedPending || state.Generation != generation ||
  state.AcknowledgedGeneration != generation || state.PendingRequestID != requestID ||
  state.AppliedSHA256 != digest || state.PendingPolicySHA256 != digest {
  return fmt.Errorf("Managed activation does not match the acknowledged pending generation")
 }
 state.Mode = agentRuntimeManaged
 state.PendingFrom = ""
 state.EverManaged = true
 state.PolicyActivated = true
 state.ActivatedGeneration = generation
 state.PolicySHA256 = digest
 state.LastKnownGoodSHA256 = digest
 state.LastKnownGoodGeneration = generation
 state.LastActivatedRequestID = requestID
 state.ActivationReceiptPending = true
 state.PendingRequestID = ""
 state.PendingPolicySHA256 = ""
 return writeAgentRuntimeLifecycleState(state)
}

// rejectAgentManagedActivationReceipt consumes a durable controller rejection
// for an activation transaction that was invalidated before Master activation.
// It locks the runtime before clearing the retry latch; it never unlocks Managed.
func rejectAgentManagedActivationReceipt(generation uint64, requestID, policyDigest, reason string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return err
	}
	if !state.ActivationReceiptPending || state.ActivatedGeneration != generation ||
		state.LastActivatedRequestID != requestID || state.PolicySHA256 != policyDigest {
		return fmt.Errorf("controller activation rejection does not match the locally pending receipt")
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Master invalidated the Apply transaction before activation"
	}
	if err := lockAgentRuntimeLifecycle(reason); err != nil {
		return err
	}
	return acknowledgeAgentManagedActivationReceipt(generation, requestID, policyDigest)
}

func acknowledgeAgentManagedActivationReceipt(generation uint64, requestID, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if (state.Mode != agentRuntimeManaged && state.Mode != agentRuntimeLocked) || !state.ActivationReceiptPending ||
  state.ActivatedGeneration != generation || state.LastActivatedRequestID != requestID ||
  state.PolicySHA256 != policyDigest {
  return fmt.Errorf("controller activation receipt acknowledgement does not match the locally activated generation")
 }
 state.ActivationReceiptPending = false
 return writeAgentRuntimeLifecycleState(state)
}

func recordAgentManagedActivationFailure(generation uint64, requestID, policyDigest, appliedDigest, message string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManaged || !state.ActivationReceiptPending ||
  state.ActivatedGeneration != generation || state.LastActivatedRequestID != requestID ||
  state.PolicySHA256 != policyDigest {
  return fmt.Errorf("activation failure does not match the durable activated generation")
 }
 if !validAgentRuntimeSHA256(appliedDigest, true) { return fmt.Errorf("activation failure applied digest is invalid") }
 message = strings.TrimSpace(message)
 if message == "" { message = "Mihomo failed runtime readiness after authorized activation" }
 if len(message) > 2048 { message = message[:2048] }
 state.Mode = agentRuntimeLocked
 state.FailedApplyReceiptPending = true
 state.FailedApplyGeneration = generation
 state.FailedApplyRequestID = requestID
 state.FailedApplyPolicySHA256 = policyDigest
 state.FailedApplyAppliedSHA256 = appliedDigest
 state.FailedApplyRollbackState = "not_attempted"
 state.FailedApplyMessage = message
 state.LockReason = message
 state.ActivationReceiptPending = false
 return writeAgentRuntimeLifecycleState(state)
}

func validateAgentCommandAllowedInLifecycle(state agentRuntimeLifecycleState, commandType string) error {
 if state.Mode == agentRuntimeLocked { return fmt.Errorf("Agent runtime is Locked; refusing state-changing command %q", commandType) }
 return nil
}

func agentRuntimeConfigRequestID(state agentRuntimeLifecycleState, freshID string) string {
 if state.Mode == agentRuntimeManagedPending && state.PendingRequestID != "" { return state.PendingRequestID }
 if state.Mode == agentRuntimeLocked && state.FailedApplyReceiptPending && state.FailedApplyGeneration > 0 && state.FailedApplyRequestID != "" { return state.FailedApplyRequestID }
 return freshID
}

func agentManagedPolicyFailureReceiptMatches(state agentRuntimeLifecycleState, generation uint64, requestID, policyDigest string) bool {
 return state.Mode == agentRuntimeLocked && state.FailedApplyGeneration == generation &&
  state.FailedApplyRequestID == requestID && state.FailedApplyPolicySHA256 == policyDigest
}

func recordAgentManagedPolicyFailure(generation uint64, requestID, policyDigest, appliedDigest, disposition, message string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManagedPending || state.Generation != generation ||
  state.PendingRequestID != requestID || state.PendingPolicySHA256 != policyDigest {
  return fmt.Errorf("failed Apply receipt does not match the pending Agent transaction")
 }
 if (disposition != "succeeded" && disposition != "failed" && disposition != "not_attempted") ||
  !validAgentRuntimeSHA256(appliedDigest, true) {
  return fmt.Errorf("failed Apply receipt digest or disposition is invalid")
 }
 message = strings.TrimSpace(message)
 if len(message) > 2048 { message = message[:2048] }
 state.Mode = agentRuntimeLocked
 state.FailedApplyReceiptPending = true
 state.FailedApplyGeneration = generation
 state.FailedApplyRequestID = requestID
 state.FailedApplyPolicySHA256 = policyDigest
 state.FailedApplyAppliedSHA256 = appliedDigest
 state.FailedApplyRollbackState = disposition
 state.FailedApplyMessage = message
 state.LockReason = message
 state.PendingFrom = ""
 state.PendingRequestID = ""
 state.PendingPolicySHA256 = ""
 return writeAgentRuntimeLifecycleState(state)
}

func acknowledgeAgentManagedPolicyFailure(generation uint64, requestID, policyDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if !agentManagedPolicyFailureReceiptMatches(state, generation, requestID, policyDigest) {
  return fmt.Errorf("Master failed Apply acknowledgement does not match the durable Agent receipt")
 }
 if !state.FailedApplyReceiptPending { return nil }
 state.FailedApplyReceiptPending = false
 return writeAgentRuntimeLifecycleState(state)
}

func abortAgentManagedPolicyApply(rollbackSucceeded bool, restoredDigest string) error {
 state, err := readAgentRuntimeLifecycleState()
 if err != nil { return err }
 if state.Mode != agentRuntimeManagedPending { return fmt.Errorf("no Managed policy apply is pending") }
 if !rollbackSucceeded { state.Mode = agentRuntimeLocked
 } else if state.PendingFrom == agentRuntimeBootstrapDirect && !state.EverManaged { state.Mode = agentRuntimeBootstrapDirect
 } else if state.PendingFrom == agentRuntimeManaged && state.LastKnownGoodSHA256 != "" && restoredDigest == state.LastKnownGoodSHA256 {
  state.Mode = agentRuntimeManaged
  state.AppliedGeneration = state.LastKnownGoodGeneration
  state.AppliedSHA256 = state.LastKnownGoodSHA256
  state.AcknowledgedGeneration = state.LastKnownGoodGeneration
  state.ActivatedGeneration = state.LastKnownGoodGeneration
  state.PolicySHA256 = state.LastKnownGoodSHA256
 } else { state.Mode = agentRuntimeLocked }
 state.PendingFrom = ""
 state.PendingRequestID = ""
 state.PendingPolicySHA256 = ""
 return writeAgentRuntimeLifecycleState(state)
}

func currentAgentAppliedDigest() string {
 if currentConfig, err := configHashSource(); err == nil { return controllerConfigHash(currentConfig) }
 return ""
}

func finalizeInterruptedAgentManagedPolicyApply(disposition, reason string) error {
 state, err := readAgentRuntimeLifecycleState()
 if os.IsNotExist(err) { return nil }
 if err != nil { return fmt.Errorf("read lifecycle state for interrupted Apply: %w", err) }
 if state.Mode == agentRuntimeLocked && state.FailedApplyGeneration > 0 { return nil }
 if state.Mode != agentRuntimeManagedPending { return nil }
 appliedDigest := currentAgentAppliedDigest()
 if strings.TrimSpace(reason) == "" { reason = "Agent restarted while a Managed Apply was pending; runtime Locked" }
 return recordAgentManagedPolicyFailure(state.Generation, state.PendingRequestID, state.PendingPolicySHA256, appliedDigest, disposition, reason)
}

// validateAgentDataPlaneStart permits the supervised proxy process to start only
// when the durable lifecycle state is in a traffic-authorized mode. Pending and
// Locked states must never be restarted into an unverified candidate policy.
func validateAuthorizationRevocationFenceV2BeforeDataPlaneStart() error {
	identity, identityConfigured, identityErr := currentAgentAuthorizationRevocationIdentity()
	if identityErr != nil {
		return fmt.Errorf("cannot verify local Agent revocation identity; refusing data-plane startup: %w", identityErr)
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if errors.Is(err, os.ErrNotExist) {
		if identityConfigured {
			return errors.New("registered Agent has no durable revocation identity state; refusing data-plane startup")
		}
		if _, legacyErr := os.Lstat(filepath.Join(mihomoHome(), "authorization-revocation.fence")); legacyErr == nil {
			return errors.New("legacy v1 authorization Fence exists; refusing data-plane startup")
		} else if !errors.Is(legacyErr, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy authorization Fence: %w", legacyErr)
		}
		return nil // Pre-v2 installations remain compatible until the first authenticated identity poll.
	}
	if err != nil {
		return fmt.Errorf("authorization revocation v2 state is invalid; refusing data-plane startup: %w", err)
	}
	if !identityConfigured || state.Identity != identity {
		return errors.New("durable revocation identity is missing or mismatched; refusing data-plane startup")
	}
	if state.ActiveFence != nil {
		return errAuthorizationRevocationFenceV2Active
	}
	return nil
}

// validateAgentDataPlaneLive is checked continuously by both image supervisors.
// Pending and Locked states must stop the existing process; candidate policy
// must never carry traffic before Master ACK and durable Activation.
func validateAgentDataPlaneLive() error {
	if err := validateAuthorizationRevocationFenceV2BeforeDataPlaneStart(); err != nil {
		return fmt.Errorf("authorization revocation Fence blocks data-plane runtime: %w", err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return fmt.Errorf("cannot verify Agent lifecycle during data-plane runtime: %w", err) }
	switch state.Mode {
	case agentRuntimeBootstrapDirect, agentRuntimeManaged:
		return nil
	case agentRuntimeLocked:
		return fmt.Errorf("Agent runtime is Locked; stopping live data-plane service")
	default:
		return fmt.Errorf("Agent runtime mode %q is not permitted to keep the data plane running", state.Mode)
	}
}

func validateAgentDataPlaneStart() error {
	if err := validateAuthorizationRevocationFenceV2BeforeDataPlaneStart(); err != nil {
		return fmt.Errorf("authorization revocation Fence blocks data-plane startup: %w", err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return fmt.Errorf("cannot verify Agent lifecycle before data-plane startup: %w", err) }
	switch state.Mode {
	case agentRuntimeBootstrapDirect, agentRuntimeManaged:
		return nil
	case agentRuntimeManagedPending, agentRuntimeLocked:
		return fmt.Errorf("Agent runtime is %s; data-plane service startup is forbidden until a higher-generation policy is activated", state.Mode)
	default:
		return fmt.Errorf("Agent runtime mode %q is not permitted to start the data plane", state.Mode)
	}
}

func lockAgentRuntimeLifecycle(reason string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if strings.TrimSpace(reason) == "" { reason = "unspecified" }
	if len(reason) > 2048 { reason = reason[:2048] }
	if state.Mode == agentRuntimeManagedPending {
		appliedDigest := currentAgentAppliedDigest()
		return recordAgentManagedPolicyFailure(
			state.Generation, state.PendingRequestID, state.PendingPolicySHA256,
			appliedDigest, "not_attempted", reason,
		)
	}
	state.Mode = agentRuntimeLocked
	state.PendingFrom = ""
	state.PendingRequestID = ""
	state.PendingPolicySHA256 = ""
	state.LockReason = reason
	return writeAgentRuntimeLifecycleState(state)
}
