package main

import (
	"strings"
	"testing"
)

func TestRewriteSmartDNSCandidateBindEndpointsKeepsDualStackListenersDistinct(t *testing.T) {
	input := []byte(strings.Join([]string{
		"bind 127.0.0.1:6053",
		"bind-tcp 127.0.0.1:6053",
		"bind 172.31.0.10:6055",
		"bind-tcp 172.31.0.10:6055",
		"bind [2001:db8::10]:6055",
		"bind-tcp [2001:db8::10]:6055",
		"bind 127.0.0.1:6054 -group china-dot",
		"bind-tcp 127.0.0.1:6054 -group china-dot",
		"",
	}, "\n"))

	got := rewriteSmartDNSCandidateBindEndpoints(input)
	for _, want := range []string{
		"bind 127.0.0.1:16053",
		"bind-tcp 127.0.0.1:16053",
		"bind 127.0.0.1:16054",
		"bind-tcp 127.0.0.1:16054",
		"bind 127.0.0.1:16055",
		"bind-tcp 127.0.0.1:16055",
		"bind 127.0.0.1:16056 -group china-dot",
		"bind-tcp 127.0.0.1:16056 -group china-dot",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("candidate config missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "172.31.0.10:6055") || strings.Contains(got, "[2001:db8::10]:6055") || strings.Contains(got, "127.0.0.1:6054") {
		t.Fatalf("candidate config retained a live ingress bind:\n%s", got)
	}
}

func TestRewriteSmartDNSCandidateBindEndpointsIsDeterministic(t *testing.T) {
	input := []byte("bind 172.31.0.10:6055\nbind [2001:db8::10]:6055\n")
	first := rewriteSmartDNSCandidateBindEndpoints(input)
	second := rewriteSmartDNSCandidateBindEndpoints(input)
	if first != second {
		t.Fatalf("candidate bind rewrite is not deterministic:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}
