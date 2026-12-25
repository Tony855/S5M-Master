package main

import (
 "os"
 "reflect"
 "strings"
 "testing"

 "gopkg.in/yaml.v3"
)

func readAgentContractFile(t *testing.T,path string) string {
 t.Helper()
 data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 return string(data)
}

func TestAgentHealthchecksAreMihomoOnly(t *testing.T){
 for _,path:=range []string{"healthcheck.sh","healthcheck-routeros.sh"}{
  body:=strings.ToLower(readAgentContractFile(t,path))
  if !strings.Contains(body,"pidof mihomo"){t.Fatalf("%s does not require Mihomo",path)}
  if strings.Contains(body,"smartdns"){t.Fatalf("%s still contains SmartDNS runtime dependency",path)}
 }
}

func TestAgentImageEntrypointsContainNoSmartDNSBuildOrServiceVariant(t *testing.T){
 for _,path:=range []string{"Dockerfile","Dockerfile.routeros"}{
  body:=strings.ToLower(readAgentContractFile(t,path))
  for _,retired:=range []string{"smartdns","agentSupportsSmartDNS","healthcheck-no-smartdns","default-config-no-smartdns"}{
   if strings.Contains(body,strings.ToLower(retired)){t.Fatalf("%s still references retired image feature %q",path,retired)}
  }
  if !strings.Contains(body,"/app/s5m-agent"){t.Fatalf("%s does not include Agent runtime",path)}
 }
 docker:=readAgentContractFile(t,"Dockerfile")
 if !strings.Contains(docker,"COPY agent/healthcheck.sh /healthcheck.sh")||!strings.Contains(docker,"COPY agent/default-config.yaml /app/default-config.yaml"){
  t.Fatal("standard Agent image does not use the unified healthcheck/default config")
 }
}

func TestAgentFirstBootDNSDefaultsMatchMasterFailClosedBaseline(t *testing.T) {
 standardText := readAgentContractFile(t, "default-config.yaml")
 routerOStext := readAgentContractFile(t, "default-config-routeros.yaml")
 masterFixture := readAgentContractFile(t, "../server/internal/app/testdata/agent-default-config.yaml")
 if standardText != masterFixture {
  t.Fatal("Master Agent default-config fixture drifted from the standard Agent image default")
 }

 decode := func(name, raw string) map[string]any {
  t.Helper()
  var cfg map[string]any
  if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
   t.Fatalf("%s is invalid YAML: %v", name, err)
  }
  return cfg
 }
 standard := decode("standard Agent", standardText)
 routerOS := decode("RouterOS Agent", routerOStext)
 standardDNS, ok := standard["dns"].(map[string]any)
 if !ok { t.Fatalf("standard Agent dns is not a mapping: %#v", standard["dns"]) }
 routerOSDNS, ok := routerOS["dns"].(map[string]any)
 if !ok { t.Fatalf("RouterOS Agent dns is not a mapping: %#v", routerOS["dns"]) }
 if !reflect.DeepEqual(standardDNS, routerOSDNS) {
  t.Fatalf("standard and RouterOS DNS defaults diverged: standard=%#v RouterOS=%#v", standardDNS, routerOSDNS)
 }

 nameservers, ok := standardDNS["nameserver"].([]any)
 if !ok || !reflect.DeepEqual(nameservers, []any{"rcode://refused"}) {
  t.Fatalf("ordinary DNS must fail closed by default, got %#v", standardDNS["nameserver"])
 }
 policy, ok := standardDNS["nameserver-policy"].(map[string]any)
 if !ok { t.Fatalf("nameserver-policy is not a mapping: %#v", standardDNS["nameserver-policy"]) }
 if len(policy) != 2 {
  t.Fatalf("only exact controller and geosite:cn DNS policies are allowed, got %#v", policy)
 }
 if _, exists := policy["+.v2net.cc"]; exists {
  t.Fatalf("wildcard v2net.cc must not have a dedicated DNS resolver: %#v", policy)
 }
 if got := policy["bind.v2net.cc"]; !reflect.DeepEqual(got, []any{"tls://223.5.5.5", "tls://223.6.6.6"}) {
  t.Fatalf("controller bootstrap must remain exact-host DoT only, got %#v", got)
 }
 if got := policy["geosite:cn"]; !reflect.DeepEqual(got, []any{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"}) {
  t.Fatalf("China DNS policy differs from the Master baseline: %#v", got)
 }

 fakeIPFilter, ok := standardDNS["fake-ip-filter"].([]any)
 if !ok { t.Fatalf("fake-ip-filter is not a sequence: %#v", standardDNS["fake-ip-filter"]) }
 hasWildcardFilter := false
 for _, item := range fakeIPFilter {
  if item == "+.v2net.cc" { hasWildcardFilter = true }
 }
 if !hasWildcardFilter {
  t.Fatal("+.v2net.cc must remain in fake-ip-filter; this does not assign a DNS resolver")
 }

 standardTUN, ok := standard["tun"].(map[string]any)
 if !ok || standardTUN["enable"] != true {
  t.Fatalf("standard Agent first boot must retain TUN enabled: %#v", standard["tun"])
 }
 routerOSTUN, ok := routerOS["tun"].(map[string]any)
 if !ok || routerOSTUN["enable"] != false {
  t.Fatalf("RouterOS first boot must keep TUN disabled: %#v", routerOS["tun"])
 }
}

func TestLegacyMihomoVolumeMigrationRemainsAnUpgradeOnlyEntrypoint(t *testing.T){
 script:=readAgentContractFile(t,"cont-init.d/15-legacy-mihomo-migrate")
 source:=readAgentContractFile(t,"legacy_mihomo_migration.go")
 if !strings.Contains(script,"--migrate-legacy-mihomo-config"){t.Fatal("legacy volume migration entrypoint is not wired")}
 if !strings.Contains(source,"127.0.0.1:6053")||!strings.Contains(source,"127.0.0.1:6054"){
  t.Fatal("legacy volume migration no longer recognizes retired DNS listener addresses")
 }
}
