package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type agentRuntimeMode string

const (
	agentRuntimeBootstrapDirect agentRuntimeMode = "bootstrap_direct"
	agentRuntimeManagedPending  agentRuntimeMode = "managed_pending"
	agentRuntimeManaged         agentRuntimeMode = "managed"
	agentRuntimeManagedRecovery agentRuntimeMode = "managed_recovery"
	agentRuntimeLocked          agentRuntimeMode = "locked"
)

const agentRuntimeStateSchemaVersion = 1

type agentRuntimeLifecycleState struct {
	SchemaVersion       int             `json:"schema_version"`
	Mode                agentRuntimeMode `json:"mode"`
	EverManaged         bool            `json:"ever_managed"`
	PolicyActivated     bool            `json:"policy_activated"`
	Generation          uint64          `json:"generation"`
	AppliedGeneration   uint64          `json:"applied_generation"`
	AcknowledgedGeneration uint64       `json:"acknowledged_generation"`
	PolicySHA256        string          `json:"policy_sha256"`
	LastKnownGoodSHA256 string          `json:"last_known_good_sha256"`
	PendingFrom         agentRuntimeMode `json:"pending_from,omitempty"`
	Capability          string          `json:"capability"`
}

var errAgentRuntimeStateCorrupt = errors.New("Agent runtime lifecycle state is corrupt")

func agentRuntimeLifecycleStatePath() string {
	return filepath.Join(mihomoHome(), ".s5m-runtime-state.json")
}

func currentAgentRuntimeCapability() string {
	if isRouterOSRuntime() {
		return "routeros"
	}
	if !smartDNSFeatureSupported() {
		return "no_smartdns"
	}
	return "smartdns"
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
	if s.AcknowledgedGeneration > s.AppliedGeneration || s.AppliedGeneration > s.Generation {
		return fmt.Errorf("%w: policy generation ordering is invalid", errAgentRuntimeStateCorrupt)
	}
	if s.Mode == agentRuntimeManaged && (!s.PolicyActivated || s.Generation == 0 || s.PolicySHA256 == "") {
		return fmt.Errorf("%w: Managed mode lacks an activated policy generation", errAgentRuntimeStateCorrupt)
	}
	if s.Mode == agentRuntimeManagedPending {
		if s.PendingFrom != agentRuntimeBootstrapDirect && s.PendingFrom != agentRuntimeManaged && s.PendingFrom != agentRuntimeLocked {
			return fmt.Errorf("%w: invalid pending source mode", errAgentRuntimeStateCorrupt)
		}
		if s.PendingFrom == agentRuntimeBootstrapDirect && s.EverManaged {
			return fmt.Errorf("%w: Bootstrap cannot be re-entered after activation", errAgentRuntimeStateCorrupt)
		}
	}
	return nil
}

func readAgentRuntimeLifecycleState() (agentRuntimeLifecycleState, error) {
	path := agentRuntimeLifecycleStatePath()
	data, err := readTransactionFileNoFollow(path, 64<<10)
	if err != nil {
		return agentRuntimeLifecycleState{}, err
	}
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state agentRuntimeLifecycleState
	if err := decoder.Decode(&state); err != nil {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: %v", errAgentRuntimeStateCorrupt, err)
	}
	if err := validateAgentRuntimeLifecycleState(state); err != nil {
		return agentRuntimeLifecycleState{}, err
	}
	if state.Capability != currentAgentRuntimeCapability() {
		return agentRuntimeLifecycleState{}, fmt.Errorf("%w: image capability changed from %s to %s", errAgentRuntimeStateCorrupt, state.Capability, currentAgentRuntimeCapability())
	}
	return state, nil
}

func writeAgentRuntimeLifecycleState(state agentRuntimeLifecycleState) error {
	if err := validateAgentRuntimeLifecycleState(state); err != nil {
		return err
	}
	if state.Capability != currentAgentRuntimeCapability() {
		return fmt.Errorf("refusing to write lifecycle state for a different image capability")
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > 64<<10 {
		return fmt.Errorf("Agent runtime lifecycle state exceeds size limit")
	}
	return atomicWriteFile(agentRuntimeLifecycleStatePath(), data, 0600)
}

// initializeAgentRuntimeLifecycleState creates Bootstrap Direct only for a
// genuinely unbound first install. Missing state on an already-bound volume is
// ambiguous and must not grant direct egress.
func initializeAgentRuntimeLifecycleState() error {
	if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
		return err
	}
	state, err := readAgentRuntimeLifecycleState()
	if err == nil {
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("refusing to replace invalid Agent runtime state: %w", err)
	}
	_, bindingErr := readSmartDNSFileNoFollow(filepath.Join(mihomoHome(), "agent.json"), 64<<10)
	if bindingErr != nil && !os.IsNotExist(bindingErr) {
		return fmt.Errorf("cannot establish clean unbound installation: %w", bindingErr)
	}
	state = agentRuntimeLifecycleState{
		SchemaVersion: agentRuntimeStateSchemaVersion,
		Capability:    currentAgentRuntimeCapability(),
	}
	if bindingErr == nil {
		// Existing bound volumes predate the lifecycle record. Never infer
		// Bootstrap permission from missing metadata: quarantine them until a
		// fresh, higher-generation Master policy is validated and applied.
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
	if err != nil {
		return false, err
	}
	return state.Mode == agentRuntimeBootstrapDirect && !state.EverManaged && !state.PolicyActivated, nil
}

func beginAgentManagedPolicyApply(generation uint64) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return err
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
	state.PendingFrom = state.Mode
	state.Mode = agentRuntimeManagedPending
	state.Generation = generation
	return writeAgentRuntimeLifecycleState(state)
}

func activateAgentManagedPolicy(generation uint64, digest string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return err
	}
	if state.Mode != agentRuntimeManagedPending || state.Generation != generation || digest == "" {
		return fmt.Errorf("Managed activation does not match the pending policy generation")
	}
	state.Mode = agentRuntimeManaged
	state.PendingFrom = ""
	state.EverManaged = true
	state.PolicyActivated = true
	state.AppliedGeneration = generation
	state.AcknowledgedGeneration = generation
	state.PolicySHA256 = digest
	state.LastKnownGoodSHA256 = digest
	return writeAgentRuntimeLifecycleState(state)
}

// abortAgentManagedPolicyApply is permitted to restore Bootstrap only before
// the first successful Managed activation and only after transaction rollback
// has independently succeeded.
func abortAgentManagedPolicyApply(rollbackSucceeded bool) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return err
	}
	if state.Mode != agentRuntimeManagedPending {
		return fmt.Errorf("no Managed policy apply is pending")
	}
	if !rollbackSucceeded {
		state.Mode = agentRuntimeLocked
		state.PendingFrom = ""
		return writeAgentRuntimeLifecycleState(state)
	}
	if state.PendingFrom == agentRuntimeLocked {
		state.Mode = agentRuntimeLocked
		state.PendingFrom = ""
		return writeAgentRuntimeLifecycleState(state)
	}
	if state.EverManaged || state.PolicyActivated || state.PendingFrom != agentRuntimeBootstrapDirect {
		state.Mode = agentRuntimeManagedRecovery
		state.PendingFrom = ""
		return writeAgentRuntimeLifecycleState(state)
	}
	state.Mode = agentRuntimeBootstrapDirect
	state.PendingFrom = ""
	state.Generation = state.AppliedGeneration
	return writeAgentRuntimeLifecycleState(state)
}

func lockAgentRuntimeLifecycle(reason string) error {
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		return err
	}
	state.Mode = agentRuntimeLocked
	state.PendingFrom = ""
	if reason == "" {
		reason = "unspecified"
	}
	_ = reason // The reason is emitted by the caller; never store arbitrary payloads in the state record.
	return writeAgentRuntimeLifecycleState(state)
}
