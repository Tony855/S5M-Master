package main

import (
	"testing"
	"time"
)

func TestRouterOSManagedTUNAddressReadyRequiresExpectedIPv4Address(t *testing.T) {
	cases := []struct {
		name, output string
		want bool
	}{
		{"ready", "7: mihomo-tun inet 198.18.0.1/30 scope global mihomo-tun", true},
		{"missing interface", "", false},
		{"wrong address", "7: mihomo-tun inet 198.18.0.2/30 scope global mihomo-tun", false},
		{"link local only", "7: mihomo-tun inet 169.254.1.1/16 scope link mihomo-tun", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routerOSManagedTUNAddressReady(tc.output); got != tc.want {
				t.Fatalf("ready=%v want %v", got, tc.want)
			}
		})
	}
}

func TestRouterOSManagedTUNLinkUpRequiresUPFlag(t *testing.T) {
	cases := []struct { name, output string; want bool }{
		{"up", "7: mihomo-tun: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 9000", true},
		{"down", "7: mihomo-tun: <POINTOPOINT,NOARP> mtu 9000", false},
		{"missing flags", "7: mihomo-tun: mtu 9000", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routerOSManagedTUNLinkUp(tc.output); got != tc.want { t.Fatalf("up=%v want %v", got, tc.want) }
		})
	}
}

func TestRouterOSManagedIPv6VETHAddressReadyRequiresULA64(t *testing.T) {
	cases := []struct { name, output string; want bool }{
		{"ula", "7: veth-s5m-lan inet6 fdab:1234:5678::254/64 scope global", true},
		{"global only", "7: veth-s5m-lan inet6 2001:db8:1234::254/64 scope global", false},
		{"link local only", "7: veth-s5m-lan inet6 fe80::254/64 scope link", false},
		{"missing", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routerOSManagedIPv6VETHAddressReady(tc.output); got != tc.want { t.Fatalf("ready=%v want %v", got, tc.want) }
		})
	}
}

func TestRouterOSIPv6MainRouteReadyRequiresRouterOSVETHGateway(t *testing.T) {
	cases := []struct { name, output string; want bool }{
		{"via veth", "default via fdab:1234:5678::1 dev veth-s5m-lan proto static", true},
		{"wrong interface", "default via fdab:1234:5678::1 dev eth0", false},
		{"no gateway", "default dev mihomo-tun", false},
		{"missing", "", false},
		{"ambiguous", "default via fdab:1234:5678::1 dev veth-s5m-lan\ndefault via fe80::1 dev eth0", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routerOSIPv6MainRouteReady(tc.output); got != tc.want { t.Fatalf("ready=%v want %v", got, tc.want) }
		})
	}
}

func TestRouterOSIPv6PolicyRouteReadyRequiresOneTUNDefault(t *testing.T) {
	cases := []struct { name, output string; want bool }{
		{"active", "default dev mihomo-tun table 2022", true},
		{"unreachable", "unreachable default table 2022", false},
		{"missing", "fd16:16:16::/64 dev veth-s5m-lan", false},
		{"ambiguous", "default dev mihomo-tun table 2022\ndefault via fd16:16:16::1 dev veth-s5m-lan table 2022", false},
		{"mixed fail-closed", "default dev mihomo-tun table 2022\nunreachable default table 2022", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := routerOSIPv6PolicyRouteReady(tc.output); got != tc.want { t.Fatalf("ready=%v want %v", got, tc.want) }
		})
	}
}

func TestRouterOSTUNCapabilityProbeUsesLiveManagedTUN(t *testing.T) {
	original := routerOSManagedTUNRuntimeProbe
	routerOSManagedTUNRuntimeProbe = func() bool { return true }
	t.Cleanup(func() { routerOSManagedTUNRuntimeProbe = original })
	if !routerOSTUNCapabilityProbe() {
		t.Fatal("active managed gVisor TUN must be reported ready")
	}
	routerOSManagedTUNRuntimeProbe = func() bool { return false }
	if routerOSTUNCapabilityProbe() {
		t.Fatal("missing managed TUN must fail closed")
	}
}

func TestRouterOSStartupAuthorizationDoesNotRequireLiveTUN(t *testing.T) {
	t.Setenv("S5M_ROUTEROS", "1")
	t.Setenv("MIHOMO_HOME", t.TempDir())
	original := routerOSTUNCapabilityProbe
	routerOSTUNCapabilityProbe = func() bool { return false }
	t.Cleanup(func() { routerOSTUNCapabilityProbe = original })
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	if err := validateAgentDataPlaneStart(); err != nil {
		t.Fatalf("startup authorization must not require Mihomo to have created its TUN yet: %v", err)
	}
	if err := validateAgentDataPlaneLive(); err == nil {
		t.Fatal("live RouterOS data-plane readiness must reject a missing managed TUN")
	}
}

func TestRouterOSTUNStartupGraceAllowsInitialCreationButNotRuntimeLoss(t *testing.T) {
	now := time.Now()
	if routerOSTUNStartupGraceExpired(now, now.Add(44*time.Second), false) {
		t.Fatal("initial TUN creation was rejected before the startup grace elapsed")
	}
	if !routerOSTUNStartupGraceExpired(now, now.Add(45*time.Second), false) {
		t.Fatal("missing TUN must fail after the bounded startup grace")
	}
	if !routerOSTUNStartupGraceExpired(now, now.Add(time.Second), true) {
		t.Fatal("a previously-ready TUN disappearing must fail immediately")
	}
}
