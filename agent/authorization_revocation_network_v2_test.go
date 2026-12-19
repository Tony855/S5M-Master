package main

import (
	"errors"
	"strings"
	"testing"
)

func TestInspectAuthorizationRevocationV2NetworkConfigTUNDisabled(t *testing.T) {
	evidence, err := inspectAuthorizationRevocationV2NetworkConfig([]byte("tun:\n  enable: false\n"), func(...string) ([]byte, error) {
		t.Fatal("disabled TUN must not invoke host network inspection")
		return nil, nil
	})
	if err != nil { t.Fatal(err) }
	if evidence.Scope != "agent-container-network-namespace" || evidence.TunEnabled || !evidence.TunInterfaceAbsent || !evidence.TunIPv4RoutesAbsent || !evidence.TunIPv6RoutesAbsent {
		t.Fatalf("unexpected disabled TUN evidence: %+v", evidence)
	}
}

func TestInspectAuthorizationRevocationV2NetworkConfigTUNAbsent(t *testing.T) {
	calls := 0
	evidence, err := inspectAuthorizationRevocationV2NetworkConfig([]byte("tun:\n  enable: true\n  auto-route: true\n"), func(args ...string) ([]byte, error) {
		calls++
		switch strings.Join(args, " ") {
		case "-j link show":
			return []byte(`[{"ifname":"lo"},{"ifname":"eth0"}]`), nil
		case "-j route show table all dev Meta", "-6 -j route show table all dev Meta":
			return []byte("[]"), nil
		default:
			t.Fatalf("unexpected ip command: %v", args)
			return nil, nil
		}
	})
	if err != nil { t.Fatal(err) }
	if calls != 3 || !evidence.TunEnabled || evidence.TunDevice != "Meta" || !evidence.TunInterfaceAbsent || !evidence.TunIPv4RoutesAbsent || !evidence.TunIPv6RoutesAbsent {
		t.Fatalf("unexpected TUN absence evidence (%d calls): %+v", calls, evidence)
	}
}

func TestInspectAuthorizationRevocationV2NetworkConfigRejectsResidualTUNResources(t *testing.T) {
	for _, tc := range []struct{name, links, ipv4, ipv6 string}{
		{"interface", `[{"ifname":"lo"},{"ifname":"Meta"}]`, "[]", "[]"},
		{"ipv4-route", `[{"ifname":"lo"}]`, `[{"dst":"default","dev":"Meta"}]`, "[]"},
		{"ipv6-route", `[{"ifname":"lo"}]`, "[]", `[{"dst":"default","dev":"Meta"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := inspectAuthorizationRevocationV2NetworkConfig([]byte("tun:\n  enable: true\n"), func(args ...string) ([]byte, error) {
				switch strings.Join(args, " ") {
				case "-j link show": return []byte(tc.links), nil
				case "-j route show table all dev Meta": return []byte(tc.ipv4), nil
				case "-6 -j route show table all dev Meta": return []byte(tc.ipv6), nil
				default: return nil, errors.New("unexpected command")
				}
			})
			if err == nil { t.Fatal("residual TUN resource was acknowledged as isolated") }
		})
	}
}

func TestInspectAuthorizationRevocationV2NetworkConfigFailsClosed(t *testing.T) {
	tests := []struct{name string; config string; runner func(...string)([]byte,error)}{
		{"auto-redirect", "tun:\n  enable: true\n  auto-redirect: true\n", func(...string)([]byte,error){ return nil,nil }},
		{"inspection-unavailable", "tun:\n  enable: true\n", func(...string)([]byte,error){ return nil,errors.New("ip command unavailable") }},
		{"malformed-link-json", "tun:\n  enable: true\n", func(...string)([]byte,error){ return []byte("{"),nil }},
	}
	for _, tc := range tests {
		t.Run(tc.name,func(t *testing.T){
			if _,err:=inspectAuthorizationRevocationV2NetworkConfig([]byte(tc.config),tc.runner);err==nil{t.Fatal("unverifiable network state was accepted")}
		})
	}
}


func TestInspectAuthorizationRevocationV2ConfiguredListenersAbsent(t *testing.T) {
	config := []byte("external-controller: 127.0.0.1:8088\ndns:\n  enable: true\n  listen: 127.0.0.1:5353\ntun:\n  enable: false\n")
	ssCalls := 0
	evidence, err := inspectAuthorizationRevocationV2NetworkConfigWithSockets(config, []byte("# local SmartDNS\nbind 127.0.0.1:6053\nbind-tcp 127.0.0.1:6054\n"), func(...string) ([]byte,error) {
		t.Fatal("disabled TUN must not invoke ip")
		return nil,nil
	}, func(args ...string) ([]byte,error) {
		ssCalls++
		if strings.Join(args," ") != "-H -lntu" { t.Fatalf("unexpected ss args: %v",args) }
		return []byte(""),nil
	})
	if err != nil { t.Fatal(err) }
	want := []uint16{5353,6053,6054,8088}
	if ssCalls != 1 || !evidence.ListenersAbsent || len(evidence.ListenerPorts)!=len(want) {
		t.Fatalf("unexpected listener evidence: %+v calls=%d",evidence,ssCalls)
	}
	for i,p := range want { if evidence.ListenerPorts[i]!=p { t.Fatalf("listener ports=%v want %v",evidence.ListenerPorts,want) } }
}

func TestInspectAuthorizationRevocationV2RejectsResidualConfiguredListener(t *testing.T) {
	config := []byte("external-controller: 127.0.0.1:8088\ntun:\n  enable: false\n")
	_,err := inspectAuthorizationRevocationV2NetworkConfigWithSockets(config,nil,func(...string)([]byte,error){return nil,nil},
		func(...string)([]byte,error){return []byte("tcp LISTEN 0 128 127.0.0.1:8088 0.0.0.0:*\n"),nil})
	if err == nil || !strings.Contains(err.Error(),"8088") { t.Fatalf("residual configured listener was not rejected: %v",err) }
}

func TestInspectAuthorizationRevocationV2ListenerProbeFailsClosed(t *testing.T) {
	config := []byte("port: 7890\ntun:\n  enable: false\n")
	_,err := inspectAuthorizationRevocationV2NetworkConfigWithSockets(config,nil,func(...string)([]byte,error){return nil,nil},
		func(...string)([]byte,error){return nil,errors.New("ss unavailable")})
	if err == nil { t.Fatal("missing socket inspection must fail closed") }
}

func TestParseAuthorizationRevocationV2ListeningPorts(t *testing.T) {
	got,err:=parseAuthorizationRevocationV2ListeningPorts([]byte("tcp LISTEN 0 128 127.0.0.1:8088 0.0.0.0:*\nudp UNCONN 0 0 [::1]:5353 *:*\n"))
	if err!=nil { t.Fatal(err) }
	if !got[8088] || !got[5353] { t.Fatalf("unexpected parsed listener ports: %v",got) }
}
