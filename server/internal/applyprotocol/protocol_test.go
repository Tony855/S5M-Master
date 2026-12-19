package applyprotocol

import "testing"

func TestVersionKeepsLegacyTransactionsV1(t *testing.T) {
	cases := []struct{name,dns,ingress string; want int}{
		{name:"mihomo only",ingress:"{}",want:MihomoV2},
		{name:"empty legacy fields",want:MihomoV2},
		{name:"whitespace empty ingress",ingress:" { } ",want:MihomoV2},
		{name:"legacy dns payload",dns:"server 1.1.1.1",ingress:"{}",want:LegacyV1},
		{name:"legacy ingress contract",ingress:`{"ipv4_address":"192.0.2.1"}`,want:LegacyV1},
	}
	for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){if got:=Version(tc.dns,tc.ingress);got!=tc.want{t.Fatalf("Version()=%d want %d",got,tc.want)}})}
}

func TestDigestIsStableSHA256(t *testing.T) {
	const want="2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got:=Digest("hello");got!=want{t.Fatalf("Digest(hello)=%s want %s",got,want)}
}

func TestCompactJSON(t *testing.T) {
	if got:=CompactJSON(` { "a" : 1 } `);got!=`{"a":1}`{t.Fatalf("CompactJSON()=%q",got)}
	if got:=CompactJSON("not-json");got!="not-json"{t.Fatalf("invalid JSON should remain unchanged: %q",got)}
}
