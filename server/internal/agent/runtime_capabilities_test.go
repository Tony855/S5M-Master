package agent
import ("fmt"; "strings"; "testing"; "time"; "gopkg.in/yaml.v3")
func TestRuntimeCapabilityPolicyAndSnapshot(t *testing.T) {
 input := "tun:\n  enable: true\n  auto-route: true\nrules:\n  - MATCH,DIRECT\n"
 got, err := ApplyRuntimeCapabilities(input, map[string]any{"runtime_platform":"routeros_container","tun_supported":true}); if err != nil { t.Fatal(err) }
 var cfg map[string]any; if err := yaml.Unmarshal([]byte(got), &cfg); err != nil { t.Fatal(err) }
 tun := cfg["tun"].(map[string]any); if tun["enable"] != true || tun["stack"] != "gvisor" || tun["auto-route"] != false || tun["auto-redirect"] != false || tun["auto-detect-interface"] != false || tun["strict-route"] != false { t.Fatalf("managed TUN policy mismatch: %#v",tun) }
 if gotDNS := fmt.Sprint(tun["dns-hijack"]); gotDNS != "[any:53 tcp://any:53]" { t.Fatalf("RouterOS DNS hijack mismatch: %s", gotDNS) }
 dns := cfg["dns"].(map[string]any)
 if cfg["ipv6"] != false || dns["enable"] != true || dns["ipv6"] != false || dns["listen"] != "192.168.16.254:53" { t.Fatalf("RouterOS IPv4 LAN DNS policy mismatch: %#v %#v", cfg["ipv6"], dns) }
 if !strings.Contains(got,"MATCH,DIRECT") { t.Fatal("unrelated rules were lost") }
 raw := fmt.Sprintf("{\"runtime_platform\":\"routeros_container\",\"tun_supported\":true,\"received_at\":%d}",time.Now().Unix()); if _,err:=DecodeRuntimeCapabilitySnapshot(raw);err!=nil {t.Fatal(err)}
}
func TestRejectDuplicateJSONMembers(t *testing.T) {
 for _,raw:=range []string{`{"type":"heartbeat","type":"config.sync"}`,`{"outer":{"x":1,"x":2}}`,`{"bad-key":1}`,`{} {}`} { if err:=RejectDuplicateJSONMembers([]byte(raw));err==nil {t.Errorf("expected rejection: %s",raw)} }
 if err:=RejectDuplicateJSONMembers([]byte(`{"type":"heartbeat","status":{"healthy":true}}`));err!=nil {t.Fatal(err)}
}