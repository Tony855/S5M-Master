package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const authorizationRevocationFenceV2Filename = "authorization-revocation-v2.state"

var (
	authorizationRevocationV2UUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
	authorizationRevocationV2MachineCode = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

type authorizationRevocationV2Identity struct {
	AgentID     string `json:"agent_id"`
	MachineCode string `json:"machine_code"`
}

type authorizationRevocationV2Fence struct {
	EventID               string  `json:"event_id"`
	AuthorizationRevision uint64  `json:"authorization_revision"`
	RevokeEpoch           uint64  `json:"revoke_epoch"`
	RevokedProxyIDs       []int64 `json:"revoked_proxy_ids"`
}

type authorizationRevocationV2ClearWatermark struct {
	EventID               string `json:"event_id,omitempty"`
	AuthorizationRevision uint64 `json:"authorization_revision,omitempty"`
	RevokeEpoch           uint64 `json:"revoke_epoch,omitempty"`
	ClearAuthorizationID  string `json:"clear_authorization_id,omitempty"`
	AuthorizationSHA256   string `json:"authorization_sha256,omitempty"`
}

type authorizationRevocationFenceV2State struct {
	Version       int                                      `json:"version"`
	Identity      authorizationRevocationV2Identity       `json:"identity"`
	ActiveFence   *authorizationRevocationV2Fence          `json:"active_fence"`
	ClearWatermark authorizationRevocationV2ClearWatermark `json:"clear_watermark"`
}

// authorizationRevocationV2ClearAuthorization is accepted only from the
// authenticated Master control channel. Transport authentication is performed
// by the caller; this function enforces the exact durable tuple and one-use
// transition. It is deliberately not wired to generic Apply/Activated ACKs.
type authorizationRevocationV2ClearAuthorization struct {
	ProtocolVersion                  int    `json:"protocol_version"`
	ClearAuthorizationID             string `json:"clear_authorization_id"`
	AgentID                          string `json:"agent_id"`
	MachineCode                      string `json:"machine_code"`
	SupersedesEventID                string `json:"supersedes_event_id"`
	SupersedesRevokeEpoch            uint64 `json:"supersedes_revoke_epoch"`
	SupersedesAuthorizationRevision  uint64 `json:"supersedes_authorization_revision"`
	CurrentAuthorizationRevision     uint64 `json:"current_authorization_revision"`
	GrantSetSHA256                   string `json:"grant_set_sha256"`
	ApplyTransactionID               string `json:"apply_transaction_id"`
	ApplyRequestID                   string `json:"apply_request_id"`
	ApplyGeneration                  uint64 `json:"apply_generation"`
	IssuedAt                          string `json:"issued_at"`
	ExpiresAt                         string `json:"expires_at"`
}

var errAuthorizationRevocationFenceV2Active = errors.New("Agent authorization revocation v2 Fence is active")

var authorizationRevocationFenceV2WriteMu sync.Mutex

func authorizationRevocationFenceV2Path() string {
	return filepath.Join(mihomoHome(), authorizationRevocationFenceV2Filename)
}

func validateAuthorizationRevocationV2Identity(identity authorizationRevocationV2Identity) error {
	if !authorizationRevocationV2UUID.MatchString(identity.AgentID) {
		return errors.New("authorization revocation v2 Agent ID is invalid")
	}
	if !authorizationRevocationV2MachineCode.MatchString(identity.MachineCode) ||
		strings.TrimSpace(identity.MachineCode) != identity.MachineCode {
		return errors.New("authorization revocation v2 machine code is invalid")
	}
	return nil
}

func validateAuthorizationRevocationV2Fence(f authorizationRevocationV2Fence) error {
	if !authorizationRevocationV2UUID.MatchString(f.EventID) ||
		f.AuthorizationRevision == 0 || f.RevokeEpoch == 0 {
		return errors.New("authorization revocation v2 fence tuple is invalid")
	}
	if len(f.RevokedProxyIDs) > 4096 {
		return errors.New("authorization revocation v2 fence contains too many proxy IDs")
	}
	previous := int64(0)
	for _, id := range f.RevokedProxyIDs {
		if id <= previous {
			return errors.New("authorization revocation v2 proxy IDs must be positive, unique and sorted")
		}
		previous = id
	}
	return nil
}

func validateAuthorizationRevocationFenceV2State(state authorizationRevocationFenceV2State) error {
	if state.Version != 2 {
		return fmt.Errorf("unsupported authorization revocation state version %d", state.Version)
	}
	if err := validateAuthorizationRevocationV2Identity(state.Identity); err != nil {
		return err
	}
	if state.ActiveFence != nil {
		if err := validateAuthorizationRevocationV2Fence(*state.ActiveFence); err != nil {
			return err
		}
	}
	w := state.ClearWatermark
	if w.RevokeEpoch == 0 {
		if w.EventID != "" || w.AuthorizationRevision != 0 || w.ClearAuthorizationID != "" || w.AuthorizationSHA256 != "" {
			return errors.New("authorization revocation v2 clear watermark is incomplete")
		}
	} else if !authorizationRevocationV2UUID.MatchString(w.EventID) ||
		!authorizationRevocationV2UUID.MatchString(w.ClearAuthorizationID) ||
		w.AuthorizationRevision == 0 || len(w.AuthorizationSHA256) != 64 {
		return errors.New("authorization revocation v2 clear watermark is invalid")
	}
	if state.ActiveFence != nil && w.RevokeEpoch >= state.ActiveFence.RevokeEpoch {
		return errors.New("authorization revocation v2 active fence does not advance beyond clear watermark")
	}
	return nil
}


func rejectDuplicateAuthorizationRevocationV2JSONMembers(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := consumeAuthorizationRevocationV2JSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON value")
	}
	return nil
}

func consumeAuthorizationRevocationV2JSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate JSON member %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeAuthorizationRevocationV2JSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := consumeAuthorizationRevocationV2JSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	default:
		return errors.New("unexpected JSON delimiter")
	}
}

func readAuthorizationRevocationFenceV2State() (authorizationRevocationFenceV2State, error) {
	var state authorizationRevocationFenceV2State
	path := authorizationRevocationFenceV2Path()
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return state, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return state, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return state, errors.New("authorization revocation v2 state file type or permissions are unsafe")
	}
	data, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return state, err
	}
	if len(data) == 0 || len(data) > 1<<20 {
		return state, errors.New("authorization revocation v2 state file size is invalid")
	}
	if err := rejectDuplicateAuthorizationRevocationV2JSONMembers(data); err != nil {
		return state, fmt.Errorf("authorization revocation v2 state has ambiguous JSON members: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return state, fmt.Errorf("decode authorization revocation v2 state: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return state, errors.New("authorization revocation v2 state contains trailing JSON")
	}
	if err := validateAuthorizationRevocationFenceV2State(state); err != nil {
		return state, err
	}
	return state, nil
}

func writeAuthorizationRevocationFenceV2State(state authorizationRevocationFenceV2State) error {
	if err := validateAuthorizationRevocationFenceV2State(state); err != nil {
		return err
	}
	if err := os.MkdirAll(mihomoHome(), 0700); err != nil {
		return fmt.Errorf("create authorization revocation v2 state directory: %w", err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > 1<<20 {
		return errors.New("authorization revocation v2 state exceeds size limit")
	}
	return atomicWriteFile(authorizationRevocationFenceV2Path(), data, 0600)
}

// persistAuthorizationRevocationFenceV2 binds every new Fence to the
// locally provisioned identity and monotonically advances the revoke tuple.
func persistAuthorizationRevocationFenceV2(identity authorizationRevocationV2Identity, next authorizationRevocationV2Fence) error {
	authorizationRevocationFenceV2WriteMu.Lock()
	defer authorizationRevocationFenceV2WriteMu.Unlock()
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return err
	}
	if err := validateAuthorizationRevocationV2Fence(next); err != nil {
		return err
	}
	current, err := readAuthorizationRevocationFenceV2State()
	if errors.Is(err, os.ErrNotExist) {
		if _, legacyErr := os.Lstat(filepath.Join(mihomoHome(), "authorization-revocation.fence")); legacyErr == nil {
			return errors.New("legacy v1 authorization Fence exists; explicit migration is required before v2 writes")
		} else if !errors.Is(legacyErr, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy authorization Fence: %w", legacyErr)
		}
		state := authorizationRevocationFenceV2State{Version: 2, Identity: identity, ActiveFence: &next}
		return writeAuthorizationRevocationFenceV2State(state)
	}
	if err != nil {
		return fmt.Errorf("existing authorization revocation v2 state is invalid; refusing overwrite: %w", err)
	}
	if current.Identity != identity {
		return errors.New("authorization revocation v2 event identity does not match locally persisted Agent identity")
	}
	if current.ActiveFence != nil {
		active := current.ActiveFence
		if next.RevokeEpoch < active.RevokeEpoch {
			return errors.New("stale authorization revocation v2 epoch")
		}
		if next.RevokeEpoch == active.RevokeEpoch {
			if next.EventID != active.EventID || next.AuthorizationRevision != active.AuthorizationRevision {
				return errors.New("conflicting authorization revocation v2 event at the same epoch")
			}
			return nil
		}
		if next.AuthorizationRevision < active.AuthorizationRevision {
			return errors.New("authorization revocation v2 revision moved backwards")
		}
	} else if next.RevokeEpoch <= current.ClearWatermark.RevokeEpoch {
		return errors.New("authorization revocation v2 event does not advance beyond clear watermark")
	}
	current.ActiveFence = &next
	return writeAuthorizationRevocationFenceV2State(current)
}

func checkAuthorizationRevocationFenceV2(identity authorizationRevocationV2Identity) error {
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil {
		return err
	}
	state, err := readAuthorizationRevocationFenceV2State()
	if errors.Is(err, os.ErrNotExist) {
		if _, legacyErr := os.Lstat(filepath.Join(mihomoHome(), "authorization-revocation.fence")); legacyErr == nil {
			return errors.New("legacy v1 authorization Fence exists without v2 state; refusing data-plane startup")
		} else if !errors.Is(legacyErr, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy authorization Fence: %w", legacyErr)
		}
		return errors.New("authorization revocation v2 state is missing for a registered Agent; refusing data-plane startup")
	}
	if err != nil {
		return fmt.Errorf("authorization revocation v2 state is invalid; refusing data-plane startup: %w", err)
	}
	if state.Identity != identity {
		return errors.New("authorization revocation v2 state identity mismatch; refusing data-plane startup")
	}
	if state.ActiveFence != nil {
		return errAuthorizationRevocationFenceV2Active
	}
	return nil
}

func authorizationRevocationV2ClearAuthorizationDigest(auth authorizationRevocationV2ClearAuthorization) (string,error) {
	// Delivery timestamps may be refreshed after reconnect; the authorization
	// identity, grant snapshot and exact Apply tuple remain immutable.
	auth.IssuedAt = ""
	auth.ExpiresAt = ""
	payload,err:=json.Marshal(auth)
	if err!=nil{return "",err}
	digest:=sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]),nil
}

// applyAuthorizationRevocationFenceV2Clear must be called only after the
// caller has authenticated the Master control-channel message. The atomic
// state-file replacement makes Fence removal and watermark advancement one
// crash-safe transition.
func applyAuthorizationRevocationFenceV2Clear(auth authorizationRevocationV2ClearAuthorization, now time.Time) error {
	authorizationRevocationFenceV2WriteMu.Lock()
	defer authorizationRevocationFenceV2WriteMu.Unlock()
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil {
		return fmt.Errorf("read active authorization revocation v2 state: %w", err)
	}
	if state.ActiveFence == nil {
		digest, digestErr := authorizationRevocationV2ClearAuthorizationDigest(auth)
		if digestErr == nil && state.ClearWatermark.EventID == auth.SupersedesEventID &&
			state.ClearWatermark.RevokeEpoch == auth.SupersedesRevokeEpoch &&
			state.ClearWatermark.AuthorizationRevision == auth.SupersedesAuthorizationRevision &&
			state.ClearWatermark.ClearAuthorizationID == auth.ClearAuthorizationID &&
			state.ClearWatermark.AuthorizationSHA256 == digest {
			return nil // Exact clear replay after a lost WebSocket ACK.
		}
		return errors.New("authorization revocation v2 clear rejected: no matching active Fence or consumed authorization")
	}
	active := state.ActiveFence
	if auth.ProtocolVersion != 2 || auth.ClearAuthorizationID == "" || !authorizationRevocationV2UUID.MatchString(auth.ClearAuthorizationID) ||
		auth.AgentID != state.Identity.AgentID || auth.MachineCode != state.Identity.MachineCode ||
		auth.SupersedesEventID != active.EventID ||
		auth.SupersedesRevokeEpoch != active.RevokeEpoch ||
		auth.SupersedesAuthorizationRevision != active.AuthorizationRevision {
		return errors.New("authorization revocation v2 clear authorization does not match the active Fence tuple")
	}
	if auth.CurrentAuthorizationRevision <= active.AuthorizationRevision ||
		auth.ApplyTransactionID == "" || !authorizationRevocationV2UUID.MatchString(auth.ApplyTransactionID) ||
		auth.ApplyGeneration == 0 {
		return errors.New("authorization revocation v2 clear authorization is not bound to a newer Apply")
	}
	digest, err := hex.DecodeString(auth.GrantSetSHA256)
	if err != nil || len(digest) != 32 {
		return errors.New("authorization revocation v2 clear authorization grant digest is invalid")
	}
	issued, err := time.Parse(time.RFC3339Nano, auth.IssuedAt)
	if err != nil {
		return errors.New("authorization revocation v2 clear authorization issue time is invalid")
	}
	expires, err := time.Parse(time.RFC3339Nano, auth.ExpiresAt)
	if err != nil || !expires.After(issued) || !now.Before(expires) || issued.After(now.Add(30*time.Second)) {
		return errors.New("authorization revocation v2 clear authorization is expired or has invalid time bounds")
	}
	if state.ClearWatermark.RevokeEpoch >= active.RevokeEpoch {
		return errors.New("authorization revocation v2 clear authorization has already been consumed")
	}
	clearDigest, err := authorizationRevocationV2ClearAuthorizationDigest(auth)
	if err != nil { return fmt.Errorf("digest authorization revocation v2 clear: %w",err) }
	state.ClearWatermark = authorizationRevocationV2ClearWatermark{
		EventID: active.EventID, RevokeEpoch: active.RevokeEpoch,
		AuthorizationRevision: active.AuthorizationRevision,
		ClearAuthorizationID: auth.ClearAuthorizationID,
		AuthorizationSHA256: clearDigest,
	}
	state.ActiveFence = nil
	return writeAuthorizationRevocationFenceV2State(state)
}

// validateAuthorizationRevocationV2ClearApplyBinding requires a durably activated,
// acknowledged higher-generation policy before a Master clear can remove the Fence.
func validateAuthorizationRevocationV2ClearApplyBinding(auth authorizationRevocationV2ClearAuthorization, state agentRuntimeLifecycleState) error {
	if state.Mode != agentRuntimeManaged || !state.PolicyActivated || state.ActivationReceiptPending ||
		state.Generation != auth.ApplyGeneration || state.AppliedGeneration != auth.ApplyGeneration ||
		state.AcknowledgedGeneration != auth.ApplyGeneration || state.ActivatedGeneration != auth.ApplyGeneration ||
		state.LastActivatedRequestID != auth.ApplyRequestID || state.PolicySHA256 == "" ||
		state.PolicySHA256 != state.AppliedSHA256 || state.PolicySHA256 != state.LastKnownGoodSHA256 ||
		state.LastKnownGoodGeneration != auth.ApplyGeneration {
		return errors.New("authorization revocation v2 clear is not bound to the exact acknowledged and activated Apply generation")
	}
	return nil
}

// canonicalizeAuthorizationRevocationV2ProxyIDs returns a sorted copy and
// rejects duplicates/non-positive IDs before a caller constructs the Fence.
func canonicalizeAuthorizationRevocationV2ProxyIDs(ids []int64) ([]int64, error) {
	if len(ids) > 4096 {
		return nil, errors.New("too many revoked proxy IDs")
	}
	out := append([]int64(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	for i, id := range out {
		if id <= 0 || (i > 0 && out[i-1] == id) {
			return nil, errors.New("revoked proxy IDs must be positive and unique")
		}
	}
	return out, nil
}
