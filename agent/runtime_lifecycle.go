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

const agentRuntimeStateSchemaVersion = 2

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
	LastKnownGoodSmartDNSSHA256 string `json:"last_known_good_smartdns_sha256"`
	LastKnownGoodGeneration uint64 `json:"last_known_good_generation"`
	AppliedSHA256 string `json:"applied_sha256,omitempty"`
	AppliedSmartDNSSHA256 string `json:"applied_smartdns_sha256,omitempty"`
	PendingRequestID string `json:"pending_request_id,omitempty"`
	PendingPolicySHA256 string `json:"pending_policy_sha256,omitempty"`
	PendingSmartDNSSHA256 string `json:"pending_smartdns_sha256,omitempty"`
	PendingFrom agentRuntimeMode `json:"pending_from,omitempty"`
	LastActivatedRequestID string `json:"last_activated_request_id,omitempty"`
	ActivationReceiptPending bool `json:"activation_receipt_pending,omitempty"`
	FailedApplyReceiptPending bool `json:"failed_apply_receipt_pending,omitempty"`
	FailedApplyGeneration uint64 `json:"failed_apply_generation,omitempty"`
	FailedApplyRequestID string `json:"failed_apply_request_id,omitempty"`
	FailedApplyPolicySHA256 string `json:"failed_apply_policy_sha256,omitempty"`
	FailedApplySmartDNSSHA256 string `json:"failed_apply_smartdns_sha256,omitempty"`
	FailedApplyAppliedSHA256 string `json:"failed_apply_applied_sha256,omitempty"`
	FailedApplyAppliedSmartDNSSHA256 string `json:"failed_apply_applied_smartdns_sha256,omitempty"`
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
	if !smartDNSFeatureSupported() { return "no_smartdns" }
	return "smartdns"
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
	if s.Capability != "smartdns" && s.Capability != "no_smartdns" && s.Capability != "routeros" {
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
			!validAgentRuntimeSHA256(s.FailedApplySmartDNSSHA256, true) ||
			!validAgentRuntimeSHA256(s.FailedApplyAppliedSHA256, true) ||
			!validAgentRuntimeSHA256(s.FailedApplyAppliedSmartDNSSHA256, true) ||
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
		!validAgentRuntimeSHA256(s.LastKnownGoodSmartDNSSHA256, true) ||
		!validAgentRuntimeSHA256(s.AppliedSHA256, true) ||
		!validAgentRuntimeSHA256(s.AppliedSmartDNSSHA256, true) ||
		!validAgentRuntimeSHA256(s.PendingPolicySHA256, true) ||
		!validAgentRuntimeSHA256(s.PendingSmartDNSSHA256, true) {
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
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state agentRuntimeLifecycleState
	if err := decoder.Decode(&state); err != nil {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err)
	}
	if err := validateAgentRuntimeLifecycleState(state); err != nil { return agentRuntimeLifecycleState{}, err }
	if state.Capability != currentAgentRuntimeCapability() {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: image capability changed from %s to %s", errAgentRuntimeStateCorrupt, state.Capability, currentAgentRuntimeCapability())
	}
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
	_, bindingErr := readSmartDNSFileNoFollow(filepath.Join(mihomoHome(), "agent.json"), 64<<10)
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


// validateAgentConfigGenerationForLifecycle keeps legacy generation-zero
// compatibility limited to a never-managed Bootstrap Direct installation.
// Once an Agent has entered Managed (or is recovering/locked/pending), an old
// controller must not be able to bypass the generation and ACK protocol.
func validateAgentConfigGenerationForLifecycle(generation uint64) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return fmt.Errorf("cannot validate controller config generation against Agent lifecycle state: %w", err)
	}
	if generation == 0 {
		if state.Mode != agentRuntimeBootstrapDirect || state.EverManaged || state.PolicyActivated {
			return fmt.Errorf("legacy generation-zero config is forbidden outside first-install Bootstrap Direct mode")
		}
		return nil
	}
	if state.Mode == agentRuntimeManagedPending && generation != state.Generation {
		return fmt.Errorf("Agent has an unresolved policy transaction; only its exact generation may be resumed")
	}
	if state.Mode == agentRuntimeLocked {
		if state.FailedApplyGeneration == generation && state.FailedApplyRequestID != "" {
			return nil // Only the exact terminal failed Apply may be acknowledged/replayed.
		}
		return fmt.Errorf("Agent runtime is Locked; refusing config apply until explicit recovery")
	}
	return nil
}

// validateAgentUnchangedConfigForLifecycle prevents an unchanged response from
// acknowledging a controller snapshot that is not the Agent's durably activated
// Managed generation. Bootstrap compatibility is limited to generation zero.
// validateAgentSmartDNSSnapshotPair rejects partial SmartDNS snapshots. A
// digest without bytes (or bytes without a digest) cannot be part of an immutable
// cross-component Apply transaction.
func validateAgentSmartDNSSnapshotPair(yamlPayload, digest string) error {
	hasPayload := strings.TrimSpace(yamlPayload) != ""
	hasDigest := strings.TrimSpace(digest) != ""
	if hasPayload != hasDigest {
		return fmt.Errorf("SmartDNS YAML and SHA-256 must be supplied together")
	}
	if hasDigest && !validAgentRuntimeSHA256(strings.TrimSpace(digest), false) {
		return fmt.Errorf("SmartDNS snapshot SHA-256 is invalid")
	}
	return nil
}

func validateAgentUnchangedConfigForLifecycle(generation uint64, policyDigest, smartDNSDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return fmt.Errorf("cannot validate unchanged config against Agent lifecycle state: %w", err)
	}
	if generation == 0 {
		if state.Mode != agentRuntimeBootstrapDirect || state.EverManaged || state.PolicyActivated {
			return fmt.Errorf("generation-zero unchanged config is forbidden outside first-install Bootstrap Direct mode")
		}
		return nil
	}
	if state.Mode != agentRuntimeManaged || state.Generation != generation ||
		state.AppliedGeneration != generation || state.AcknowledgedGeneration != generation ||
		state.ActivatedGeneration != generation || state.PolicySHA256 != policyDigest ||
		state.LastKnownGoodSHA256 != policyDigest || state.LastKnownGoodSmartDNSSHA256 != smartDNSDigest {
		return fmt.Errorf("controller unchanged response does not match the durably active Agent generation and digest set")
	}
	return nil
}

// beginAgentManagedPolicyApplySerialized shares the route-reconciliation lock,
// preventing a route failure from racing and clearing a pending Master ACK identity.
func beginAgentManagedPolicyApplySerialized(generation uint64, requestID, policyDigest, smartDNSDigest string) error {
	mihomoConfigApplyMu.Lock()
	defer mihomoConfigApplyMu.Unlock()
	return beginAgentManagedPolicyApply(generation, requestID, policyDigest, smartDNSDigest)
}

// beginAgentManagedPolicyApply durably reserves a strictly newer generation
// and binds it to one request and both canonical payload digests before mutation.
func beginAgentManagedPolicyApply(generation uint64, requestID, policyDigest, smartDNSDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if requestID == "" || len(requestID) > 128 || !validAgentRuntimeSHA256(policyDigest, false) ||
		!validAgentRuntimeSHA256(smartDNSDigest, true) {
		return fmt.Errorf("policy transaction request identity or digest is invalid")
	}
	if state.Mode == agentRuntimeManagedPending {
		if state.Generation == generation && state.PendingRequestID == requestID &&
			state.PendingPolicySHA256 == policyDigest && state.PendingSmartDNSSHA256 == smartDNSDigest {
			return nil // Resume only the exact durable transaction after reconnect/restart.
		}
		return fmt.Errorf("a different Agent policy transaction is already pending")
	}
	if state.Mode == agentRuntimeLocked && state.FailedApplyReceiptPending {
		return fmt.Errorf("terminal failed Apply receipt must be acknowledged by Master before a higher-generation repair")
	}
	if generation == 0 || generation <= state.Generation {
		return fmt.Errorf("policy generation must be strictly greater than the persisted generation")
	}
	if state.Mode != agentRuntimeBootstrapDirect && state.Mode != agentRuntimeManaged && state.Mode != agentRuntimeLocked {
		return fmt.Errorf("Agent lifecycle mode %q does not accept a policy apply", state.Mode)
	}
	if state.Mode == agentRuntimeBootstrapDirect && state.EverManaged {
		return fmt.Errorf("Bootstrap Direct is permanently disabled after Managed activation")
	}
	if state.Mode == agentRuntimeLocked && state.FailedApplyGeneration > 0 {
		// The exact terminal receipt has already been acknowledged by Master.
		// Retire its identity only when a strictly higher repair generation is reserved.
		state.FailedApplyReceiptPending = false
		state.FailedApplyGeneration = 0
		state.FailedApplyRequestID = ""
		state.FailedApplyPolicySHA256 = ""
		state.FailedApplySmartDNSSHA256 = ""
		state.FailedApplyAppliedSHA256 = ""
		state.FailedApplyAppliedSmartDNSSHA256 = ""
		state.FailedApplyRollbackState = ""
		state.FailedApplyMessage = ""
	}
	state.PendingFrom = state.Mode
	state.LockReason = ""
	state.Mode = agentRuntimeManagedPending
	state.Generation = generation
	state.PendingRequestID = requestID
	state.PendingPolicySHA256 = policyDigest
	state.PendingSmartDNSSHA256 = smartDNSDigest
	return writeAgentRuntimeLifecycleState(state)
}

// markAgentManagedPolicyApplied records a successful local transaction only;
// it does not imply Master acknowledgement or Managed activation.
func markAgentManagedPolicyApplied(generation uint64, requestID, policyDigest, smartDNSDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if state.Mode != agentRuntimeManagedPending || state.Generation != generation ||
		state.PendingRequestID != requestID || state.PendingPolicySHA256 != policyDigest ||
		state.PendingSmartDNSSHA256 != smartDNSDigest {
		return fmt.Errorf("Applied transition does not match the pending Agent transaction")
	}
	state.AppliedGeneration = generation
	state.AppliedSHA256 = policyDigest
	state.AppliedSmartDNSSHA256 = smartDNSDigest
	return writeAgentRuntimeLifecycleState(state)
}

// acknowledgeAgentManagedPolicy records the Master-side durable receipt for
// the exact locally applied transaction.
func acknowledgeAgentManagedPolicy(generation uint64, requestID, policyDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if state.Mode != agentRuntimeManagedPending || state.AppliedGeneration != generation ||
		state.PendingRequestID != requestID || state.AppliedSHA256 != policyDigest ||
		state.AppliedSmartDNSSHA256 != state.PendingSmartDNSSHA256 {
		return fmt.Errorf("Master acknowledgement does not match the applied Agent transaction")
	}
	state.AcknowledgedGeneration = generation
	return writeAgentRuntimeLifecycleState(state)
}

// activateAgentManagedPolicy is a separate transition after the matching
// Applied acknowledgement and the caller's Managed readiness probes.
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
	state.LastKnownGoodSmartDNSSHA256 = state.AppliedSmartDNSSHA256
	state.LastKnownGoodGeneration = generation
	state.LastActivatedRequestID = requestID
	state.ActivationReceiptPending = true
	state.PendingRequestID = ""
	state.PendingPolicySHA256 = ""
	state.PendingSmartDNSSHA256 = ""
	return writeAgentRuntimeLifecycleState(state)
}

// acknowledgeAgentManagedActivationReceipt clears the retry latch only after the
// controller confirms this exact locally activated generation and digest pair.
func acknowledgeAgentManagedActivationReceipt(generation uint64, requestID, policyDigest, smartDNSDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if (state.Mode != agentRuntimeManaged && state.Mode != agentRuntimeLocked) || !state.ActivationReceiptPending ||
		state.ActivatedGeneration != generation || state.LastActivatedRequestID != requestID ||
		state.PolicySHA256 != policyDigest || state.LastKnownGoodSmartDNSSHA256 != smartDNSDigest {
		return fmt.Errorf("controller activation receipt acknowledgement does not match the locally activated generation")
	}
	state.ActivationReceiptPending = false
	return writeAgentRuntimeLifecycleState(state)
}

// validateAgentCommandAllowedInLifecycle prevents commands from changing
// business-plane state while a terminal failed Apply keeps the runtime Locked.
func validateAgentCommandAllowedInLifecycle(state agentRuntimeLifecycleState, commandType string) error {
	if state.Mode == agentRuntimeLocked && commandType != "read_smartdns_config" {
		return fmt.Errorf("Agent runtime is Locked; refusing state-changing command %q", commandType)
	}
	return nil
}

// agentRuntimeConfigRequestID reuses the durable identity for pending or
// terminal failed transactions. A failed generation is never assigned a new ID.
func agentRuntimeConfigRequestID(state agentRuntimeLifecycleState, freshID string) string {
	if state.Mode == agentRuntimeManagedPending && state.PendingRequestID != "" {
		return state.PendingRequestID
	}
	if state.Mode == agentRuntimeLocked && state.FailedApplyGeneration > 0 && state.FailedApplyRequestID != "" {
		return state.FailedApplyRequestID
	}
	return freshID
}

// agentManagedPolicyFailureReceiptMatches identifies the exact failed Apply
// whose terminal receipt must be retried; it never authorizes another apply.
func agentManagedPolicyFailureReceiptMatches(state agentRuntimeLifecycleState, generation uint64, requestID, policyDigest, smartDNSDigest string) bool {
	return state.Mode == agentRuntimeLocked && state.FailedApplyGeneration == generation &&
		state.FailedApplyRequestID == requestID && state.FailedApplyPolicySHA256 == policyDigest &&
		state.FailedApplySmartDNSSHA256 == smartDNSDigest
}

// recordAgentManagedPolicyFailure persists the terminal failure identity before
// the WebSocket ACK is sent. A disconnect therefore cannot cause the candidate
// to be applied again under the same generation.
func recordAgentManagedPolicyFailure(generation uint64, requestID, policyDigest, smartDNSDigest,
	appliedDigest, appliedSmartDNSSHA256, disposition, message string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if state.Mode != agentRuntimeManagedPending || state.Generation != generation ||
		state.PendingRequestID != requestID || state.PendingPolicySHA256 != policyDigest ||
		state.PendingSmartDNSSHA256 != smartDNSDigest {
		return fmt.Errorf("failed Apply receipt does not match the pending Agent transaction")
	}
	if (disposition != "succeeded" && disposition != "failed" && disposition != "not_attempted") ||
		!validAgentRuntimeSHA256(appliedDigest, true) || !validAgentRuntimeSHA256(appliedSmartDNSSHA256, true) {
		return fmt.Errorf("failed Apply receipt digest or disposition is invalid")
	}
	message = strings.TrimSpace(message)
	if len(message) > 2048 { message = message[:2048] }
	state.Mode = agentRuntimeLocked
	state.FailedApplyReceiptPending = true
	state.FailedApplyGeneration = generation
	state.FailedApplyRequestID = requestID
	state.FailedApplyPolicySHA256 = policyDigest
	state.FailedApplySmartDNSSHA256 = smartDNSDigest
	state.FailedApplyAppliedSHA256 = appliedDigest
	state.FailedApplyAppliedSmartDNSSHA256 = appliedSmartDNSSHA256
	state.FailedApplyRollbackState = disposition
	state.FailedApplyMessage = message
	state.LockReason = message
	state.PendingFrom = ""
	state.PendingRequestID = ""
	state.PendingPolicySHA256 = ""
	state.PendingSmartDNSSHA256 = ""
	return writeAgentRuntimeLifecycleState(state)
}

// acknowledgeAgentManagedPolicyFailure clears only the retry latch. The Agent
// remains Locked and retains the exact terminal receipt for idempotent reconnects.
func acknowledgeAgentManagedPolicyFailure(generation uint64, requestID, policyDigest, smartDNSDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if !agentManagedPolicyFailureReceiptMatches(state, generation, requestID, policyDigest, smartDNSDigest) {
		return fmt.Errorf("Master failed Apply acknowledgement does not match the durable Agent receipt")
	}
	if !state.FailedApplyReceiptPending {
		return nil // Duplicate terminal confirmation is idempotent.
	}
	state.FailedApplyReceiptPending = false
	return writeAgentRuntimeLifecycleState(state)
}

// abortAgentManagedPolicyApply restores Bootstrap only before first activation.
// A previously Managed policy returns to Managed only if the caller supplies
// the exact verified LKG digest; otherwise the runtime remains Locked.
func abortAgentManagedPolicyApply(rollbackSucceeded bool, restoredDigest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil { return err }
	if state.Mode != agentRuntimeManagedPending { return fmt.Errorf("no Managed policy apply is pending") }
	if !rollbackSucceeded {
		state.Mode = agentRuntimeLocked
	} else if state.PendingFrom == agentRuntimeBootstrapDirect && !state.EverManaged {
		state.Mode = agentRuntimeBootstrapDirect
	} else if state.PendingFrom == agentRuntimeManaged && state.LastKnownGoodSHA256 != "" &&
		restoredDigest == state.LastKnownGoodSHA256 {
		state.Mode = agentRuntimeManaged
		state.AppliedGeneration = state.LastKnownGoodGeneration
		state.AppliedSHA256 = state.LastKnownGoodSHA256
		state.AppliedSmartDNSSHA256 = state.LastKnownGoodSmartDNSSHA256
		state.AcknowledgedGeneration = state.LastKnownGoodGeneration
		state.ActivatedGeneration = state.LastKnownGoodGeneration
		state.PolicySHA256 = state.LastKnownGoodSHA256
	} else {
		state.Mode = agentRuntimeLocked
	}
	state.PendingFrom = ""
	state.PendingRequestID = ""
	state.PendingPolicySHA256 = ""
	state.PendingSmartDNSSHA256 = ""
	return writeAgentRuntimeLifecycleState(state)
}

func currentAgentAppliedDigests() (string, string) {
	appliedDigest, smartDNSSHA256 := "", ""
	if currentConfig, err := configHashSource(); err == nil {
		appliedDigest = controllerConfigHash(currentConfig)
	}
	if smartDNSFeatureSupported() {
		if currentSmartDNS, err := readSmartDNSFileNoFollow(smartDNSConfigPath, 8<<10); err == nil && len(currentSmartDNS) > 0 {
			smartDNSSHA256 = controllerConfigHash(currentSmartDNS)
		}
	}
	return appliedDigest, smartDNSSHA256
}

// finalizeInterruptedAgentManagedPolicyApply closes an abandoned Pending
// generation with a durable terminal receipt. The disposition describes only
// whether the existing transaction recovery restored its prior snapshot;
// this function never changes runtime files or attempts a restore.
func finalizeInterruptedAgentManagedPolicyApply(disposition, reason string) error {
	state, err := readAgentRuntimeLifecycleState()
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read lifecycle state for interrupted Apply: %w", err)
	}
	if state.Mode == agentRuntimeLocked && state.FailedApplyGeneration > 0 {
		return nil // The exact terminal receipt is already durable.
	}
	if state.Mode != agentRuntimeManagedPending {
		return nil
	}
	appliedDigest, smartDNSSHA256 := currentAgentAppliedDigests()
	if strings.TrimSpace(reason) == "" {
		reason = "Agent restarted while a Managed Apply was pending; runtime Locked"
	}
	return recordAgentManagedPolicyFailure(
		state.Generation, state.PendingRequestID, state.PendingPolicySHA256,
		state.PendingSmartDNSSHA256, appliedDigest, smartDNSSHA256, disposition, reason,
	)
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
		appliedDigest, smartDNSSHA256 := currentAgentAppliedDigests()
		return recordAgentManagedPolicyFailure(
			state.Generation, state.PendingRequestID, state.PendingPolicySHA256,
			state.PendingSmartDNSSHA256, appliedDigest, smartDNSSHA256, "not_attempted", reason,
		)
	}
	state.Mode = agentRuntimeLocked
	state.PendingFrom = ""
	state.PendingRequestID = ""
	state.PendingPolicySHA256 = ""
	state.PendingSmartDNSSHA256 = ""
	state.LockReason = reason
	return writeAgentRuntimeLifecycleState(state)
}
