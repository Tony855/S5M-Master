package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const authorizationRevocationV2ReceiptFilename = "authorization-revocation-v2.receipt"

type authorizationRevocationV2Event struct {
	ProtocolVersion       int     `json:"protocol_version"`
	EventID               string  `json:"event_id"`
	AgentID               string  `json:"agent_id"`
	MachineCode           string  `json:"machine_code"`
	EventType             string  `json:"event_type"`
	RevokeEpoch           uint64  `json:"revoke_epoch"`
	AuthorizationRevision uint64  `json:"authorization_revision"`
	RevokedProxyIDs       []int64 `json:"revoked_proxy_ids"`
	LeaseToken            string  `json:"lease_token"`
	LeaseExpiresAt        string  `json:"lease_expires_at"`
}

type authorizationRevocationV2IsolationEvidence struct {
	Version               int      `json:"protocol_version"`
	EventID               string   `json:"event_id"`
	AgentID               string   `json:"agent_id"`
	MachineCode           string   `json:"machine_code"`
	RevokeEpoch           uint64   `json:"revoke_epoch"`
	AuthorizationRevision uint64   `json:"authorization_revision"`
	FenceSHA256           string   `json:"fence_sha256"`
	StoppedServices       []string `json:"stopped_services"`
	Network               authorizationRevocationV2NetworkEvidence `json:"network"`
}

type authorizationRevocationV2Receipt struct {
	Version               int      `json:"version"`
	EventID               string   `json:"event_id"`
	AgentID               string   `json:"agent_id"`
	MachineCode           string   `json:"machine_code"`
	RevokeEpoch           uint64   `json:"revoke_epoch"`
	AuthorizationRevision uint64   `json:"authorization_revision"`
	LeaseToken            string   `json:"lease_token"`
	Isolated              bool     `json:"isolated"`
	StoppedServices       []string `json:"stopped_services"`
	Network               authorizationRevocationV2NetworkEvidence `json:"network"`
	Evidence              authorizationRevocationV2IsolationEvidence `json:"isolation_evidence"`
	IsolationSHA256       string   `json:"isolation_sha256"`
}

func validateAuthorizationRevocationV2Event(event authorizationRevocationV2Event, identity authorizationRevocationV2Identity, now time.Time) error {
	if err := validateAuthorizationRevocationV2Identity(identity); err != nil { return err }
	if event.ProtocolVersion != 2 || event.EventType != "authorization_revoked" ||
		!authorizationRevocationV2UUID.MatchString(event.EventID) ||
		!authorizationRevocationV2UUID.MatchString(event.LeaseToken) ||
		event.AgentID != identity.AgentID || event.MachineCode != identity.MachineCode ||
		event.RevokeEpoch == 0 || event.AuthorizationRevision == 0 {
		return errors.New("authorization revocation v2 event identity or tuple is invalid")
	}
	if len(event.RevokedProxyIDs) > 4096 { return errors.New("authorization revocation v2 event contains too many proxy IDs") }
	previous := int64(0)
	for _, id := range event.RevokedProxyIDs {
		if id <= previous { return errors.New("authorization revocation v2 proxy IDs must be positive, unique and sorted") }
		previous = id
	}
	expires, err := time.Parse(time.RFC3339Nano, event.LeaseExpiresAt)
	if err != nil || !now.Before(expires) { return errors.New("authorization revocation v2 lease is expired or invalid") }
	return nil
}

var stopAuthorizationRevocationV2Service = func(service string) error {
	path := filepath.Join("/run/service", service)
	output, err := exec.Command("s6-svc", "-d", path).CombinedOutput()
	if err != nil { return fmt.Errorf("stop %s through s6: %w: %s", service, err, strings.TrimSpace(string(output))) }
	return nil
}

var listAuthorizationRevocationV2Processes = func() ([]string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil { return nil, fmt.Errorf("read /proc for authorization isolation: %w", err) }
	running := make([]string, 0, 2)
	for _, entry := range entries {
		if !entry.IsDir() { continue }
		if _, err := strconv.Atoi(entry.Name()); err != nil { continue }
		dir := filepath.Join("/proc", entry.Name())
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if errors.Is(err, os.ErrNotExist) { continue }
		if err != nil { return nil, fmt.Errorf("read process identity %s: %w", entry.Name(), err) }
		name := strings.TrimSpace(string(comm))
		if name != "mihomo" && name != "smartdns" {
			cmdline, cmdErr := os.ReadFile(filepath.Join(dir, "cmdline"))
			if errors.Is(cmdErr, os.ErrNotExist) { continue }
			if cmdErr != nil { return nil, fmt.Errorf("read process command line %s: %w", entry.Name(), cmdErr) }
			argv0 := strings.TrimSpace(strings.SplitN(string(cmdline), "\x00", 2)[0])
			name = filepath.Base(argv0)
		}
		if name == "mihomo" || name == "smartdns" { running = append(running, name) }
	}
	sort.Strings(running)
	return running, nil
}

func waitAuthorizationRevocationV2ProcessesStopped(timeout time.Duration, list func() ([]string,error)) ([]string,error) {
	if timeout < time.Second || timeout > 2*time.Minute { return nil, errors.New("authorization isolation timeout is outside the allowed range") }
	deadline := time.Now().Add(timeout)
	for {
		running, err := list()
		if err != nil { return nil, err }
		if len(running) == 0 {
			services := []string{"mihomo"}
			if smartDNSFeatureSupported() { services = append(services,"smartdns") }
			return services,nil
		}
		if !time.Now().Before(deadline) { return nil, fmt.Errorf("data-plane processes remain after revocation: %v",running) }
		time.Sleep(250*time.Millisecond)
	}
}

func authorizationRevocationV2ReceiptPath() string {
	return filepath.Join(mihomoHome(),authorizationRevocationV2ReceiptFilename)
}

func validateAuthorizationRevocationV2ReceiptEvidence(receipt authorizationRevocationV2Receipt) error {
	evidence := receipt.Evidence
	if evidence.Version != 2 || evidence.EventID != receipt.EventID || evidence.AgentID != receipt.AgentID ||
		evidence.MachineCode != receipt.MachineCode || evidence.RevokeEpoch != receipt.RevokeEpoch ||
		evidence.AuthorizationRevision != receipt.AuthorizationRevision ||
		evidence.Network.Scope != receipt.Network.Scope || evidence.Network.TunEnabled != receipt.Network.TunEnabled || evidence.Network.TunDevice != receipt.Network.TunDevice || evidence.Network.TunInterfaceAbsent != receipt.Network.TunInterfaceAbsent || evidence.Network.TunIPv4RoutesAbsent != receipt.Network.TunIPv4RoutesAbsent || evidence.Network.TunIPv6RoutesAbsent != receipt.Network.TunIPv6RoutesAbsent || evidence.Network.ListenersAbsent != receipt.Network.ListenersAbsent || !slices.Equal(evidence.Network.ListenerPorts, receipt.Network.ListenerPorts) || len(evidence.StoppedServices) != len(receipt.StoppedServices) {
		return errors.New("authorization revocation v2 receipt evidence identity or shape mismatch")
	}
	for i := range evidence.StoppedServices {
		if evidence.StoppedServices[i] != receipt.StoppedServices[i] {
			return errors.New("authorization revocation v2 receipt service evidence mismatch")
		}
	}
	fenceDigest, err := hex.DecodeString(evidence.FenceSHA256)
	if err != nil || len(fenceDigest) != sha256.Size {
		return errors.New("authorization revocation v2 evidence Fence digest is invalid")
	}
	if evidence.Network.Scope != "agent-container-network-namespace" ||
		!evidence.Network.TunInterfaceAbsent || !evidence.Network.TunIPv4RoutesAbsent || !evidence.Network.TunIPv6RoutesAbsent ||
		!evidence.Network.ListenersAbsent || evidence.Network.ListenerPorts == nil ||
		(evidence.Network.TunEnabled && evidence.Network.TunDevice == "") ||
		(!evidence.Network.TunEnabled && evidence.Network.TunDevice != "") {
		return errors.New("authorization revocation v2 network evidence is incomplete")
	}
	for i, port := range evidence.Network.ListenerPorts {
		if port == 0 || (i > 0 && evidence.Network.ListenerPorts[i-1] >= port) {
			return errors.New("authorization revocation v2 listener port evidence is invalid")
		}
	}
	if len(receipt.StoppedServices) == 0 || receipt.StoppedServices[0] != "mihomo" || len(receipt.StoppedServices) > 2 ||
		(len(receipt.StoppedServices) == 2 && receipt.StoppedServices[1] != "smartdns") {
		return errors.New("authorization revocation v2 stopped-service evidence is invalid")
	}
	canonical, err := json.Marshal(evidence)
	if err != nil { return err }
	digest := sha256.Sum256(canonical)
	if hex.EncodeToString(digest[:]) != receipt.IsolationSHA256 {
		return errors.New("authorization revocation v2 isolation evidence digest mismatch")
	}
	return nil
}

func persistAuthorizationRevocationV2Receipt(receipt authorizationRevocationV2Receipt) error {
	if receipt.Version != 2 || !receipt.Isolated ||
		!authorizationRevocationV2UUID.MatchString(receipt.EventID) ||
		!authorizationRevocationV2UUID.MatchString(receipt.AgentID) ||
		!authorizationRevocationV2UUID.MatchString(receipt.LeaseToken) ||
		receipt.MachineCode == "" || receipt.RevokeEpoch == 0 || receipt.AuthorizationRevision == 0 ||
		len(receipt.StoppedServices) == 0 ||
		receipt.Network.Scope != "agent-container-network-namespace" ||
		!receipt.Network.TunInterfaceAbsent || !receipt.Network.TunIPv4RoutesAbsent || !receipt.Network.TunIPv6RoutesAbsent {
		return errors.New("authorization revocation v2 isolation receipt is invalid")
	}
	digest, err := hex.DecodeString(receipt.IsolationSHA256)
	if err != nil || len(digest) != sha256.Size { return errors.New("authorization revocation v2 isolation proof digest is invalid") }
	if err := validateAuthorizationRevocationV2ReceiptEvidence(receipt); err != nil { return err }
	data, err := json.Marshal(receipt)
	if err != nil { return err }
	return atomicWriteFile(authorizationRevocationV2ReceiptPath(),data,0600)
}

func readAuthorizationRevocationV2Receipt() (authorizationRevocationV2Receipt,error) {
	var receipt authorizationRevocationV2Receipt
	path:=authorizationRevocationV2ReceiptPath()
	fd,err:=syscall.Open(path,syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW,0)
	if err!=nil{return receipt,err}
	file:=os.NewFile(uintptr(fd),path)
	defer file.Close()
	info,err:=file.Stat()
	if err!=nil{return receipt,err}
	if !info.Mode().IsRegular()||info.Mode().Perm()!=0600{return receipt,errors.New("authorization revocation v2 receipt file type or permissions are unsafe")}
	data,err:=io.ReadAll(io.LimitReader(file,(1<<20)+1))
	if err!=nil{return receipt,err}
	if len(data)==0||len(data)>1<<20{return receipt,errors.New("authorization revocation v2 receipt size is invalid")}
	if err:=rejectDuplicateAuthorizationRevocationV2JSONMembers(data);err!=nil{return receipt,fmt.Errorf("authorization revocation v2 receipt has ambiguous JSON: %w",err)}
	decoder:=json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&receipt);err!=nil{return receipt,err}
	if err:=decoder.Decode(new(any));err!=io.EOF{return receipt,errors.New("authorization revocation v2 receipt contains trailing JSON")}
	if receipt.Version!=2||!receipt.Isolated||!authorizationRevocationV2UUID.MatchString(receipt.EventID)||
		!authorizationRevocationV2UUID.MatchString(receipt.AgentID)||!authorizationRevocationV2UUID.MatchString(receipt.LeaseToken)||
		receipt.MachineCode==""||receipt.RevokeEpoch==0||receipt.AuthorizationRevision==0||len(receipt.StoppedServices)==0||
		receipt.Network.Scope!="agent-container-network-namespace"||!receipt.Network.TunInterfaceAbsent||!receipt.Network.TunIPv4RoutesAbsent||!receipt.Network.TunIPv6RoutesAbsent{
		return receipt,errors.New("authorization revocation v2 receipt identity or isolation state is invalid")
	}
	digest,err:=hex.DecodeString(receipt.IsolationSHA256)
	if err!=nil||len(digest)!=sha256.Size{return receipt,errors.New("authorization revocation v2 receipt digest is invalid")}
	if err:=validateAuthorizationRevocationV2ReceiptEvidence(receipt);err!=nil{return receipt,err}
	return receipt,nil
}

func applyAuthorizationRevocationV2(event authorizationRevocationV2Event, identity authorizationRevocationV2Identity, now time.Time, stop func(string) error, list func() ([]string,error), timeout time.Duration) (authorizationRevocationV2Receipt,error) {
	var receipt authorizationRevocationV2Receipt
	if err := validateAuthorizationRevocationV2Event(event,identity,now); err != nil { return receipt,err }
	fence := authorizationRevocationV2Fence{EventID:event.EventID,AuthorizationRevision:event.AuthorizationRevision,RevokeEpoch:event.RevokeEpoch,RevokedProxyIDs:append([]int64(nil),event.RevokedProxyIDs...)}
	if err := persistAuthorizationRevocationFenceV2(identity,fence); err != nil { return receipt,fmt.Errorf("persist durable revocation Fence before service stop: %w",err) }
	lifecycleErr := lockAgentRuntimeLifecycle("Proxy authorization revoked; data plane remains Locked until a higher-generation repair is activated")
	services := []string{"mihomo"}
	if smartDNSFeatureSupported() { services = append(services,"smartdns") }
	for _, service := range services {
		if err := stop(service); err != nil { return receipt,fmt.Errorf("durable Fence is active but %s stop failed: %w",service,err) }
	}
	stopped, err := waitAuthorizationRevocationV2ProcessesStopped(timeout,list)
	if err != nil { return receipt,err }
	if lifecycleErr != nil { return receipt,fmt.Errorf("data plane was stopped but durable Agent lifecycle lock failed: %w",lifecycleErr) }
	networkEvidence, err := collectAuthorizationRevocationV2NetworkEvidence()
	if err != nil { return receipt,fmt.Errorf("Agent network namespace is not proven isolated: %w",err) }
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil { return receipt,fmt.Errorf("re-read durable revocation Fence after isolation: %w",err) }
	if state.Identity != identity || state.ActiveFence == nil ||
		state.ActiveFence.EventID != event.EventID || state.ActiveFence.RevokeEpoch != event.RevokeEpoch ||
		state.ActiveFence.AuthorizationRevision != event.AuthorizationRevision {
		return receipt,errors.New("durable revocation Fence changed during data-plane isolation")
	}
	fenceBytes, err := os.ReadFile(authorizationRevocationFenceV2Path())
	if err != nil { return receipt,fmt.Errorf("read durable Fence for isolation evidence: %w",err) }
	fenceHash := sha256.Sum256(fenceBytes)
	evidence := authorizationRevocationV2IsolationEvidence{Version:2,EventID:event.EventID,AgentID:event.AgentID,MachineCode:event.MachineCode,RevokeEpoch:event.RevokeEpoch,AuthorizationRevision:event.AuthorizationRevision,FenceSHA256:hex.EncodeToString(fenceHash[:]),StoppedServices:stopped,Network:networkEvidence}
	evidenceBytes, err := json.Marshal(evidence)
	if err != nil { return receipt,err }
	proof := sha256.Sum256(evidenceBytes)
	receipt = authorizationRevocationV2Receipt{Version:2,EventID:event.EventID,AgentID:event.AgentID,MachineCode:event.MachineCode,RevokeEpoch:event.RevokeEpoch,AuthorizationRevision:event.AuthorizationRevision,LeaseToken:event.LeaseToken,Isolated:true,StoppedServices:stopped,Network:networkEvidence,IsolationSHA256:hex.EncodeToString(proof[:])}
	receipt.Evidence = evidence
	if err := persistAuthorizationRevocationV2Receipt(receipt); err != nil { return authorizationRevocationV2Receipt{},fmt.Errorf("persist durable isolation receipt: %w",err) }
	return receipt,nil
}
