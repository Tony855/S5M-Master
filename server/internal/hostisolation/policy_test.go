package hostisolation

import (
	"strings"
	"testing"
)

func TestNormalizePolicyCanonicalizesAndSorts(t *testing.T) {
	got, err := NormalizePolicy(Policy{Version:1, TrustedSources:TrustedSources{
		IPv4: []string{"198.51.100.20", "203.0.113.0/24"},
		IPv6: []string{"2001:db8:1::/64"},
	}})
	if err != nil { t.Fatal(err) }
	if got.TrustedSources.IPv4[0] != "198.51.100.20/32" || got.TrustedSources.IPv4[1] != "203.0.113.0/24" {
		t.Fatalf("unexpected IPv4 canonical order: %#v", got.TrustedSources.IPv4)
	}
}

func TestNormalizePolicyRejectsUnsafeOrAmbiguousEntries(t *testing.T) {
	cases := []struct{name string; policy Policy}{
		{"default route", Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"0.0.0.0/0"}}}},
		{"wrong family", Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"2001:db8::1"}}}},
		{"host bits", Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"192.0.2.7/24"}}}},
		{"duplicate", Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"192.0.2.1","192.0.2.1/32"}}}},
		{"mapped", Policy{Version:1, TrustedSources:TrustedSources{IPv6:[]string{"::ffff:192.0.2.1"}}}},
		{"malformed", Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"not-an-ip"}}}},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) { if _,err:=NormalizePolicy(tc.policy); err==nil { t.Fatal("expected rejection") } }) }
}

func TestParseMultilineMixedFamilies(t *testing.T) {
	got, err := ParseMultiline("192.0.2.10\n2001:db8::10/128\r\n198.51.100.0/24\n")
	if err != nil { t.Fatal(err) }
	if len(got.IPv4)!=2 || len(got.IPv6)!=1 { t.Fatalf("unexpected split: %#v", got) }
}

func TestEnabledManagementStateRejectsEmptyAllowlist(t *testing.T) {
	state := ManagementState{Version:1, Enabled:true, Generation:1, Policy:Policy{Version:1}}
	if _, err := ValidateManagementState(state); err == nil {
		t.Fatal("enabled Host Isolation must require at least one trusted CIDR")
	}
	state.Enabled = false
	if _, err := ValidateManagementState(state); err != nil {
		t.Fatalf("disabled state with an empty allowlist should be valid: %v", err)
	}
}

func TestManagementStateRequiresGenerationAndDigest(t *testing.T) {
	state := ManagementState{Version:1, Enabled:true, Generation:7, Policy:Policy{Version:1, TrustedSources:TrustedSources{IPv4:[]string{"192.0.2.10"}}}}
	valid, err := ValidateManagementState(state)
	if err != nil { t.Fatal(err) }
	if len(valid.SHA256)!=64 { t.Fatalf("invalid digest %q", valid.SHA256) }
	state.SHA256 = strings.Repeat("0",64)
	if _,err := ValidateManagementState(state); err==nil { t.Fatal("expected digest mismatch") }
}
