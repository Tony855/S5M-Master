package app

import (
	"net"
	"testing"
)

func TestAllocateSourceCIDRHostSkipsReservedLastOctets(t *testing.T) {
	_, pool, err := net.ParseCIDR("192.168.0.0/23")
	if err != nil {
		t.Fatal(err)
	}
	pool.IP = pool.IP.To4()
	got, err := allocateSourceCIDRHost(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "192.168.0.2/32" {
		t.Fatalf("first allocation = %q, want 192.168.0.2/32", got)
	}

	occupied := make([]*net.IPNet, 0, 253)
	for last := 2; last <= 254; last++ {
		ip := net.IPv4(192, 168, 0, byte(last)).To4()
		occupied = append(occupied, &net.IPNet{IP: ip, Mask: net.CIDRMask(32, 32)})
	}
	got, err = allocateSourceCIDRHost(pool, occupied)
	if err != nil {
		t.Fatal(err)
	}
	if got != "192.168.1.0/32" {
		t.Fatalf("allocation after reserved .255 = %q, want 192.168.1.0/32", got)
	}
}

func TestPlanSourceCIDRAllocationsSupportsMultiplePools(t *testing.T) {
	pools := []SourceCIDRPool{
		{ID: 10, Name: "LAN-A", CIDR: "192.168.10.0/24", Enabled: true},
		{ID: 20, Name: "LAN-B", CIDR: "192.168.20.0/24", Enabled: true},
	}
	requests := []SourceCIDRAssignmentRequest{
		{ProxyID: 100, PoolID: 10, Mode: "single"},
		{ProxyID: 200, PoolID: 20, Mode: "single"},
	}
	got, err := planSourceCIDRAllocations(pools, requests, nil, map[int64]bool{100: true, 200: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d allocations, want 2", len(got))
	}
	if got[0].CIDR != "192.168.10.2/32" || got[1].CIDR != "192.168.20.2/32" {
		t.Fatalf("unexpected allocations: %#v", got)
	}
}

func TestPlanSourceCIDRAllocationsPoolModeLocksOnlySelectedPool(t *testing.T) {
	pools := []SourceCIDRPool{
		{ID: 10, Name: "LAN-A", CIDR: "192.168.10.0/24", Enabled: true},
		{ID: 20, Name: "LAN-B", CIDR: "192.168.20.0/24", Enabled: true},
	}
	requests := []SourceCIDRAssignmentRequest{
		{ProxyID: 100, PoolID: 10, Mode: "pool"},
		{ProxyID: 200, PoolID: 20, Mode: "single"},
	}
	got, err := planSourceCIDRAllocations(pools, requests, nil, map[int64]bool{100: true, 200: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].CIDR != "192.168.10.0/24" || got[1].CIDR != "192.168.20.2/32" {
		t.Fatalf("unexpected allocations: %#v", got)
	}
}

func TestValidateSourceCIDRPoolsRejectsOverlap(t *testing.T) {
	_, err := validateSourceCIDRPools([]SourceCIDRPool{
		{ID: 1, Name: "parent", CIDR: "10.0.0.0/16", Enabled: true},
		{ID: 2, Name: "child", CIDR: "10.0.1.0/24", Enabled: true},
	})
	if err == nil {
		t.Fatal("expected overlapping pools to be rejected")
	}
}

func TestPlanSourceCIDRAllocationsRejectsPoolModeSharing(t *testing.T) {
	pools := []SourceCIDRPool{{ID: 1, Name: "LAN", CIDR: "172.16.0.0/24", Enabled: true}}
	_, err := planSourceCIDRAllocations(
		pools,
		[]SourceCIDRAssignmentRequest{
			{ProxyID: 1, PoolID: 1, Mode: "pool"},
			{ProxyID: 2, PoolID: 1, Mode: "single"},
		},
		nil,
		map[int64]bool{1: true, 2: true},
	)
	if err == nil {
		t.Fatal("expected pool-mode allocation to be exclusive within selected pool")
	}
}

func TestPlanSourceCIDRAllocationsRetainsStableAddress(t *testing.T) {
	pools := []SourceCIDRPool{{ID: 1, Name: "LAN", CIDR: "192.168.8.0/24", Enabled: true}}
	existing := []SourceCIDRAllocation{{ProxyID: 5, PoolID: 1, CIDR: "192.168.8.42/32", Mode: "single"}}
	got, err := planSourceCIDRAllocations(
		pools,
		[]SourceCIDRAssignmentRequest{{ProxyID: 5, PoolID: 1, Mode: "single"}},
		existing,
		map[int64]bool{5: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].CIDR != "192.168.8.42/32" {
		t.Fatalf("stable allocation not retained: %#v", got)
	}
}
