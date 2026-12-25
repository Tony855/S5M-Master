package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

func ensureAuthorizationRevocationFenceV2Identity(identity authorizationRevocationV2Identity) error {
	authorizationRevocationFenceV2WriteMu.Lock()
	defer authorizationRevocationFenceV2WriteMu.Unlock()
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return err
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if errors.Is(err, os.ErrNotExist) {
		if _, legacyErr := os.Lstat(filepath.Join(mihomoHome(), "authorization-revocation.fence")); legacyErr == nil {
			return errors.New("legacy v1 authorization Fence exists; explicit migration is required")
		} else if !errors.Is(legacyErr, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy authorization Fence: %w", legacyErr)
		}
		return writeAuthorizationRevocationFenceV2State(authorizationRevocationFenceV2State{
			Version: 2,
			Identity: identity,
		})
	}
	if err != nil {
		return fmt.Errorf("existing authorization revocation identity state is invalid: %w", err)
	}
	if state.Identity != identity {
		return errors.New("Master-provided Agent identity does not match locally persisted revocation identity")
	}
	return nil
}


// persistInitialAuthorizationRevocationIdentity commits the authenticated
// identity in a crash-safe order. agent.json is written first; if the process
// stops before the Fence state is created, the data-plane guard remains
// fail-closed and the next authenticated poll can safely complete the Fence.
func persistInitialAuthorizationRevocationIdentity(cfg *Config, bindingGeneration uint64, identity authorizationRevocationV2Identity) error {
	authorizationRevocationFenceV2WriteMu.Lock()
	defer authorizationRevocationFenceV2WriteMu.Unlock()

	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return err
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if errors.Is(err, os.ErrNotExist) {
		if _, legacyErr := os.Lstat(filepath.Join(mihomoHome(), "authorization-revocation.fence")); legacyErr == nil {
			return errors.New("legacy v1 authorization Fence exists; explicit migration is required")
		} else if !errors.Is(legacyErr, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy authorization Fence: %w", legacyErr)
		}
		if err := persistAgentAuthorizationRevocationIdentity(cfg, bindingGeneration, identity); err != nil {
			return err
		}
		return writeAuthorizationRevocationFenceV2State(authorizationRevocationFenceV2State{
			Version: 2,
			Identity: identity,
		})
	}
	if err != nil {
		return fmt.Errorf("existing authorization revocation identity state is invalid: %w", err)
	}
	if state.Identity != identity {
		return errors.New("Master-provided Agent identity does not match locally persisted revocation identity")
	}
	return persistAgentAuthorizationRevocationIdentity(cfg, bindingGeneration, identity)
}

func persistAgentAuthorizationRevocationIdentity(cfg *Config, bindingGeneration uint64, identity authorizationRevocationV2Identity) error {
	if cfg == nil {
		return errors.New("Agent config is nil")
	}
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return err
	}
	unlock := lockAgentBind()
	defer unlock()
	if agentBindingGeneration.Load() != bindingGeneration {
		return errors.New("Agent binding changed while persisting revocation identity")
	}
	path := filepath.Join(mihomoHome(), "agent.json")
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open local Agent binding without following links: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat local Agent binding: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return errors.New("local Agent binding file type or permissions are unsafe")
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil || len(data) == 0 || len(data) > 1<<20 {
		return errors.New("local Agent binding file is unreadable or exceeds size limit")
	}
	var current Config
	if err := jsonUnmarshalStrictAgentConfig(data, &current); err != nil {
		return fmt.Errorf("decode local Agent binding: %w", err)
	}
	if current.Token != cfg.Token || current.CentralURL != cfg.CentralURL {
		return errors.New("local Agent binding changed before revocation identity commit")
	}
	if current.MachineCode != "" && current.MachineCode != identity.MachineCode {
		return errors.New("Master revocation identity machine_code conflicts with local Agent binding")
	}
	if current.AgentID != "" && current.AgentID != identity.AgentID {
		return errors.New("Master revocation identity agent_id conflicts with local Agent binding")
	}
	current.AgentID = identity.AgentID
	current.MachineCode = identity.MachineCode
	encoded, err := json.Marshal(current)
	if err != nil {
		return fmt.Errorf("encode Agent revocation identity: %w", err)
	}
	if err := atomicWriteFile(path, encoded, 0600); err != nil {
		return fmt.Errorf("persist Agent revocation identity: %w", err)
	}
	cfg.AgentID = identity.AgentID
	cfg.MachineCode = identity.MachineCode
	return nil
}

func jsonUnmarshalStrictAgentConfig(data []byte, cfg *Config) error {
	if err := rejectDuplicateAuthorizationRevocationV2JSONMembers(data); err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(cfg); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("Agent config contains trailing or malformed JSON")
	}
	return nil
}

func currentAgentAuthorizationRevocationIdentity() (authorizationRevocationV2Identity, bool, error) {
	var identity authorizationRevocationV2Identity
	path := filepath.Join(mihomoHome(), "agent.json")
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return identity, false, nil
	}
	if err != nil {
		return identity, false, fmt.Errorf("open Agent binding for revocation identity: %w", err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return identity, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return identity, false, errors.New("Agent binding file type or permissions are unsafe")
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return identity, false, err
	}
	if len(data) == 0 || len(data) > 1<<20 {
		return identity, false, errors.New("Agent binding file size is invalid")
	}
	var cfg Config
	if err := jsonUnmarshalStrictAgentConfig(data, &cfg); err != nil {
		return identity, false, fmt.Errorf("decode Agent binding for revocation identity: %w", err)
	}
	if cfg.AgentID == "" {
		// Existing bindings are upgraded after the first authenticated poll.
		return identity, false, nil
	}
	if cfg.MachineCode == "" {
		return identity, false, errors.New("Agent revocation identity is only partially persisted")
	}
	identity = authorizationRevocationV2Identity{AgentID: cfg.AgentID, MachineCode: cfg.MachineCode}
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return identity, false, err
	}
	return identity, true, nil
}

func processAgentAuthorizationRevocationV2(conn *websocket.Conn, cfg *Config, bindingGeneration uint64) error {
	if conn == nil || cfg == nil {
		return errors.New("Agent revocation WebSocket or config is nil")
	}
	requestID := fmt.Sprintf("revoke-poll-%d", time.Now().UnixNano())
	if err := writeAgentWSJSON(conn, map[string]any{
		"type": "authorization_revocation.poll",
		"protocol_version": 2,
		"id": requestID,
	}); err != nil {
		return fmt.Errorf("send authorization revocation poll: %w", err)
	}
	var response struct {
		ProtocolVersion int `json:"protocol_version"`
		Type string `json:"type"`
		ID string `json:"id"`
		AgentID string `json:"agent_id"`
		MachineCode string `json:"machine_code"`
		EventID string `json:"event_id"`
		EventType string `json:"event_type"`
		RevokeEpoch uint64 `json:"revoke_epoch"`
		AuthorizationRevision uint64 `json:"authorization_revision"`
		RevokedProxyIDs []int64 `json:"revoked_proxy_ids"`
		LeaseToken string `json:"lease_token"`
		LeaseExpiresAt string `json:"lease_expires_at"`
		ClearAuthorizationID string `json:"clear_authorization_id"`
		SupersedesEventID string `json:"supersedes_event_id"`
		SupersedesRevokeEpoch uint64 `json:"supersedes_revoke_epoch"`
		SupersedesAuthorizationRevision uint64 `json:"supersedes_authorization_revision"`
		CurrentAuthorizationRevision uint64 `json:"current_authorization_revision"`
		GrantSetSHA256 string `json:"grant_set_sha256"`
		ApplyTransactionID string `json:"apply_transaction_id"`
		ApplyRequestID string `json:"apply_request_id"`
		ApplyGeneration uint64 `json:"apply_generation"`
		IssuedAt string `json:"issued_at"`
		ExpiresAt string `json:"expires_at"`
		Message string `json:"message"`
	}
	if err := readAgentWSJSONStrict(conn, &response, 30*time.Second); err != nil {
		return fmt.Errorf("read authorization revocation poll response: %w", err)
	}
	if response.ProtocolVersion != 2 {
		return fmt.Errorf("unsupported authorization revocation protocol version %d", response.ProtocolVersion)
	}
	if response.ID != requestID {
		return errors.New("authorization revocation poll response ID mismatch")
	}
	if response.Type == "error" {
		return controllerWebSocketResponseError("authorization revocation poll", response.Message)
	}
	if response.Type != "authorization_revocation.none" && response.Type != "authorization_revoked" && response.Type != "authorization_revocation.clear" {
		return fmt.Errorf("unexpected authorization revocation response type %q", response.Type)
	}
	localMachineCode, err := getMachineID()
	if err != nil {
		return fmt.Errorf("read local machine identity: %w", err)
	}
	identity := authorizationRevocationV2Identity{AgentID: response.AgentID, MachineCode: response.MachineCode}
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return fmt.Errorf("Master returned invalid Agent identity: %w", err)
	}
	if localMachineCode != identity.MachineCode {
		return errors.New("Master revocation identity does not match this device's machine_code")
	}
	if cfg.MachineCode != "" && cfg.MachineCode != identity.MachineCode {
		return errors.New("Master revocation identity conflicts with local machine_code")
	}
	if cfg.AgentID != "" && cfg.AgentID != identity.AgentID {
		return errors.New("Master revocation identity conflicts with locally pinned agent_id")
	}
	if response.Type == "authorization_revocation.none" {
		return persistInitialAuthorizationRevocationIdentity(cfg, bindingGeneration, identity)
	}
	if response.Type == "authorization_revocation.clear" {
		auth := authorizationRevocationV2ClearAuthorization{
			ProtocolVersion: response.ProtocolVersion,
			ClearAuthorizationID: response.ClearAuthorizationID,
			AgentID: response.AgentID,
			MachineCode: response.MachineCode,
			SupersedesEventID: response.SupersedesEventID,
			SupersedesRevokeEpoch: response.SupersedesRevokeEpoch,
			SupersedesAuthorizationRevision: response.SupersedesAuthorizationRevision,
			CurrentAuthorizationRevision: response.CurrentAuthorizationRevision,
			GrantSetSHA256: response.GrantSetSHA256,
			ApplyTransactionID: response.ApplyTransactionID,
			ApplyRequestID: response.ApplyRequestID,
			ApplyGeneration: response.ApplyGeneration,
			IssuedAt: response.IssuedAt,
			ExpiresAt: response.ExpiresAt,
		}
		lifecycle, err := readAgentRuntimeLifecycleState()
		if err != nil { return fmt.Errorf("read Agent lifecycle before revocation clear: %w", err) }
		if err := validateAuthorizationRevocationV2ClearApplyBinding(auth, lifecycle); err != nil { return err }
		appliedDigest := currentAgentAppliedDigest()
		if appliedDigest != lifecycle.PolicySHA256 {
			return errors.New("authorization revocation v2 clear rejected: live config digest differs from the activated Apply")
		}
		if err := applyAuthorizationRevocationFenceV2Clear(auth, time.Now()); err != nil { return err }
		ackID := "revoke-clear-ack-" + auth.ClearAuthorizationID
		if err := writeAgentWSJSON(conn, map[string]any{
			"type": "authorization_revocation.clear.ack", "protocol_version": 2, "id": ackID,
			"clear_authorization_id": auth.ClearAuthorizationID,
			"agent_id": auth.AgentID, "machine_code": auth.MachineCode,
			"supersedes_event_id": auth.SupersedesEventID,
			"supersedes_revoke_epoch": auth.SupersedesRevokeEpoch,
			"supersedes_authorization_revision": auth.SupersedesAuthorizationRevision,
			"current_authorization_revision": auth.CurrentAuthorizationRevision,
			"apply_transaction_id": auth.ApplyTransactionID, "apply_request_id": auth.ApplyRequestID, "apply_generation": auth.ApplyGeneration,
		}); err != nil { return fmt.Errorf("send revocation clear ACK: %w", err) }
		var ack struct { ProtocolVersion int `json:"protocol_version"`; Type string `json:"type"`; ID string `json:"id"`; ClearAuthorizationID string `json:"clear_authorization_id"`; OK bool `json:"ok"`; Message string `json:"message"` }
		if err := readAgentWSJSONStrict(conn, &ack, 30*time.Second); err != nil { return fmt.Errorf("read revocation clear ACK confirmation: %w", err) }
		if ack.ProtocolVersion != 2 || ack.Type != "authorization_revocation.clear.acknowledged" || ack.ID != ackID || ack.ClearAuthorizationID != auth.ClearAuthorizationID || !ack.OK {
			return fmt.Errorf("Master revocation clear ACK confirmation invalid: %s", ack.Message)
		}
		return nil
	}

	event := authorizationRevocationV2Event{
		ProtocolVersion: response.ProtocolVersion,
		EventID: response.EventID,
		AgentID: response.AgentID,
		MachineCode: response.MachineCode,
		EventType: response.EventType,
		RevokeEpoch: response.RevokeEpoch,
		AuthorizationRevision: response.AuthorizationRevision,
		RevokedProxyIDs: response.RevokedProxyIDs,
		LeaseToken: response.LeaseToken,
		LeaseExpiresAt: response.LeaseExpiresAt,
	}
	receipt, err := applyAuthorizationRevocationV2(
		event, identity, time.Now(),
		stopAuthorizationRevocationV2Service,
		listAuthorizationRevocationV2Processes,
		45*time.Second,
	)
	if err != nil {
		return fmt.Errorf("apply durable authorization revocation isolation: %w", err)
	}
	// The active Fence and process-stop proof are durable before the local
	// binding is updated; a crash in between therefore remains fail-closed.
	if err := persistAgentAuthorizationRevocationIdentity(cfg, bindingGeneration, identity); err != nil {
		return err
	}
	ackID := "revoke-ack-" + event.EventID
	if err := writeAgentWSJSON(conn, map[string]any{
		"type": "authorization_revocation.ack",
		"protocol_version": 2,
		"id": ackID,
		"revocation_event_id": receipt.EventID,
		"revocation_agent_id": receipt.AgentID,
		"revoke_epoch": receipt.RevokeEpoch,
		"authorization_revision": receipt.AuthorizationRevision,
		"lease_token": receipt.LeaseToken,
		"isolated": receipt.Isolated,
		"isolation_sha256": receipt.IsolationSHA256,
		"isolation_evidence": receipt.Evidence,
	}); err != nil {
		return fmt.Errorf("send authorization revocation isolation ACK: %w", err)
	}
	var ack struct {
		ProtocolVersion int `json:"protocol_version"`
		Type string `json:"type"`
		ID string `json:"id"`
		EventID string `json:"event_id"`
		RevokeEpoch uint64 `json:"revoke_epoch"`
		OK bool `json:"ok"`
		Message string `json:"message"`
	}
	if err := readAgentWSJSONStrict(conn, &ack, 30*time.Second); err != nil {
		return fmt.Errorf("read authorization revocation ACK response: %w", err)
	}
	if ack.ProtocolVersion != 2 || ack.Type != "authorization_revocation.acknowledged" || ack.ID != ackID ||
		ack.EventID != receipt.EventID || ack.RevokeEpoch != receipt.RevokeEpoch || !ack.OK {
		return fmt.Errorf("Master authorization revocation ACK confirmation invalid: %s", ack.Message)
	}
	return nil
}
