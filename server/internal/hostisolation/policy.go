package hostisolation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

const PolicyVersion = 1
const MaxEntriesPerFamily = 256
const MaxEntryBytes = 128

// Policy mirrors the on-host controller's version-1 trusted_sources document.
// The management envelope (enabled/generation/status) is deliberately separate.
// Enabled policies must contain at least one trusted CIDR; disabled state is
// represented by the management envelope, not by an enabled empty allowlist.
type Policy struct {
	Version        int            `json:"version"`
	TrustedSources TrustedSources `json:"trusted_sources"`
}

type TrustedSources struct {
	IPv4 []string `json:"ipv4"`
	IPv6 []string `json:"ipv6"`
}

type ManagementState struct {
	Version    int    `json:"version"`
	Enabled    bool   `json:"enabled"`
	Generation uint64 `json:"generation"`
	SHA256     string `json:"sha256"`
	Policy     Policy `json:"policy"`
}

func NormalizePolicy(in Policy) (Policy, error) {
	if in.Version != PolicyVersion {
		return Policy{}, fmt.Errorf("policy version must be %d", PolicyVersion)
	}
	v4, err := normalizeFamily(in.TrustedSources.IPv4, false)
	if err != nil { return Policy{}, fmt.Errorf("IPv4: %w", err) }
	v6, err := normalizeFamily(in.TrustedSources.IPv6, true)
	if err != nil { return Policy{}, fmt.Errorf("IPv6: %w", err) }
	return Policy{Version: PolicyVersion, TrustedSources: TrustedSources{IPv4: v4, IPv6: v6}}, nil
}

func normalizeFamily(values []string, wantV6 bool) ([]string, error) {
	if len(values) > MaxEntriesPerFamily { return nil, fmt.Errorf("最多允许 %d 条", MaxEntriesPerFamily) }
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || len(value) > MaxEntryBytes { return nil, fmt.Errorf("存在空白或过长条目") }
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			addr, addrErr := netip.ParseAddr(value)
			if addrErr != nil { return nil, fmt.Errorf("无效 IP/CIDR: %q", value) }
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if !prefix.IsValid() || prefix.Addr().Is4In6() { return nil, fmt.Errorf("不支持 IPv4-mapped IPv6 或无效地址: %q", value) }
		if prefix.Addr().Is6() != wantV6 { return nil, fmt.Errorf("地址族不匹配: %q", value) }
		if prefix.Bits() == 0 { return nil, fmt.Errorf("禁止使用 /0 默认路由") }
		if prefix != prefix.Masked() { return nil, fmt.Errorf("CIDR 必须使用规范网络地址: %q", value) }
		canonical := prefix.String()
		if _, exists := seen[canonical]; exists { return nil, fmt.Errorf("重复条目: %q", canonical) }
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	sort.Strings(out)
	return out, nil
}

func ParseMultiline(values string) (TrustedSources, error) {
	var result TrustedSources
	seen := map[string]struct{}{}
	for lineNo, raw := range strings.Split(strings.ReplaceAll(values, "\r\n", "\n"), "\n") {
		value := strings.TrimSpace(raw)
		if value == "" { continue }
		addrPart := value
		if i := strings.LastIndexByte(value, '/'); i >= 0 { addrPart = value[:i] }
		addr, err := netip.ParseAddr(addrPart)
		if err != nil || addr.Is4In6() { return TrustedSources{}, fmt.Errorf("第 %d 行不是有效 IP/CIDR: %q", lineNo+1, value) }
		if addr.Is4() { result.IPv4 = append(result.IPv4, value) } else { result.IPv6 = append(result.IPv6, value) }
	}
	_ = seen
	v4, err := normalizeFamily(result.IPv4, false); if err != nil { return TrustedSources{}, fmt.Errorf("IPv4: %w", err) }
	v6, err := normalizeFamily(result.IPv6, true); if err != nil { return TrustedSources{}, fmt.Errorf("IPv6: %w", err) }
	return TrustedSources{IPv4:v4, IPv6:v6}, nil
}

func CanonicalJSON(policy Policy) ([]byte, error) {
	normalized, err := NormalizePolicy(policy)
	if err != nil { return nil, err }
	return json.Marshal(normalized)
}

func Digest(policy Policy) (string, error) {
	raw, err := CanonicalJSON(policy)
	if err != nil { return "", err }
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func ValidateManagementState(state ManagementState) (ManagementState, error) {
	if state.Version != PolicyVersion { return ManagementState{}, fmt.Errorf("management version must be %d", PolicyVersion) }
	if state.Generation == 0 { return ManagementState{}, fmt.Errorf("generation must be positive") }
	policy, err := NormalizePolicy(state.Policy)
	if err != nil { return ManagementState{}, err }
	if state.Enabled && len(policy.TrustedSources.IPv4) == 0 && len(policy.TrustedSources.IPv6) == 0 {
		return ManagementState{}, fmt.Errorf("启用 Host Isolation 至少需要一个 IPv4 或 IPv6 白名单条目")
	}
	digest, err := Digest(policy)
	if err != nil { return ManagementState{}, err }
	if state.SHA256 != "" && !strings.EqualFold(state.SHA256, digest) { return ManagementState{}, fmt.Errorf("policy digest mismatch") }
	state.Policy, state.SHA256 = policy, digest
	return state, nil
}
