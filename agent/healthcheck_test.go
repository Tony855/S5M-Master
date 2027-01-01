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

func TestAgentHealthchecksHavePlatformSpecificLivenessContracts(t *testing.T){
 standard:=strings.ToLower(readAgentContractFile(t,"healthcheck.sh"))
 if !strings.Contains(standard,"pidof mihomo"){t.Fatal("standard Agent healthcheck must verify Mihomo")}
 if strings.Contains(standard,"smartdns"){t.Fatal("standard Agent healthcheck still contains SmartDNS runtime dependency")}

 routeros:=strings.ToLower(readAgentContractFile(t,"healthcheck-routeros.sh"))
 if !strings.Contains(routeros,"http://127.0.0.1:80/api/config"){t.Fatal("RouterOS healthcheck must verify the Agent API")}
 if strings.Contains(routeros,"pidof mihomo")||strings.Contains(routeros,"verify_mmdb"){t.Fatal("RouterOS liveness must not depend on data-plane readiness")}
 if strings.Contains(routeros,"smartdns"){t.Fatal("RouterOS healthcheck still contains SmartDNS runtime dependency")}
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
 standardComparableDNS := make(map[string]any, len(standardDNS))
 for key, value := range standardDNS {
  standardComparableDNS[key] = value
 }
 routerOSComparableDNS := make(map[string]any, len(routerOSDNS))
 for key, value := range routerOSDNS {
  routerOSComparableDNS[key] = value
 }
 // RouterOS exposes DNS on a dual-stack wildcard listener. IPv6 is enabled
 // in the image baseline but Master Apply remains gated on live runtime evidence.
 // Compare all remaining DNS policy fields with the standard fail-closed baseline.
 standardComparableDNS["listen"] = routerOSDNS["listen"]
 delete(standardComparableDNS, "ipv6")
 delete(standardComparableDNS, "fake-ip-range6")
 delete(routerOSComparableDNS, "ipv6")
 delete(routerOSComparableDNS, "fake-ip-range6")
 if !reflect.DeepEqual(standardComparableDNS, routerOSComparableDNS) {
  t.Fatalf("standard and RouterOS DNS policy diverged beyond the intended listener/IPv6 phase differences: standard=%#v RouterOS=%#v", standardDNS, routerOSDNS)
 }
 if routerOSDNS["ipv6"] != true {
  t.Fatalf("RouterOS DNS IPv6 must be enabled in the Dual baseline: %#v", routerOSDNS["ipv6"])
 }
 if routerOSDNS["fake-ip-range6"] != "fdfe:dcba:9876::1/64" {
  t.Fatalf("RouterOS DNS IPv6 Fake-IP range is incorrect: %#v", routerOSDNS["fake-ip-range6"])
 }
 if routerOS["ipv6"] != true {
  t.Fatalf("RouterOS root IPv6 must be enabled in the Dual baseline: %#v", routerOS["ipv6"])
 }
 if routerOSDNS["listen"] != "[::]:53" {
  t.Fatalf("RouterOS DNS must listen on the dual-stack wildcard: %#v", routerOSDNS["listen"])
 }

 nameservers, ok := standardDNS["nameserver"].([]any)
 if !ok || !reflect.DeepEqual(nameservers, []any{"rcode://refused"}) {
  t.Fatalf("ordinary DNS must fail closed by default, got %#v", standardDNS["nameserver"])
 }
 policy, ok := standardDNS["nameserver-policy"].(map[string]any)
 if !ok { t.Fatalf("nameserver-policy is not a mapping: %#v", standardDNS["nameserver-policy"]) }
 if len(policy) != 1 {
  t.Fatalf("only geosite:cn DNS policy is allowed; controller hostnames use ordinary DNS policy, got %#v", policy)
 }
 if _, exists := policy["+.v2net.cc"]; exists {
  t.Fatalf("wildcard v2net.cc must not have a dedicated DNS resolver: %#v", policy)
 }
 if _, exists := policy["bind.v2net.cc"]; exists {
  t.Fatalf("controller hostname must not have a dedicated DNS resolver: %#v", policy)
 }
 if got := policy["geosite:cn"]; !reflect.DeepEqual(got, []any{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"}) {
  t.Fatalf("China DNS policy differs from the Master baseline: %#v", got)
 }

 fakeIPFilter, ok := standardDNS["fake-ip-filter"].([]any)
 if !ok { t.Fatalf("fake-ip-filter is not a sequence: %#v", standardDNS["fake-ip-filter"]) }
 hasCanonicalFilter := false
 for _, item := range fakeIPFilter {
  if item == "+.v2net.cc" { hasCanonicalFilter = true }
  if item == "v2net.cc" || item == "*.v2net.cc" || item == "bind.v2net.cc" { t.Fatalf("obsolete v2net Fake-IP entry remains: %#v", fakeIPFilter) }
 }
 if !hasCanonicalFilter {
  t.Fatal("+.v2net.cc must be the only v2net Fake-IP exclusion")
 }

 standardTUN, ok := standard["tun"].(map[string]any)
 if !ok || standardTUN["enable"] != true {
  t.Fatalf("standard Agent first boot must retain TUN enabled: %#v", standard["tun"])
 }
 routerOSTUN, ok := routerOS["tun"].(map[string]any)
 if !ok || routerOSTUN["enable"] != true || routerOSTUN["stack"] != "gvisor" || routerOSTUN["auto-route"] != false {
  t.Fatalf("RouterOS first boot must use managed gVisor TUN without automatic host routing: %#v", routerOS["tun"])
 }
}


func TestRouterOSHealthcheckKeepsUnboundAgentHealthy(t *testing.T) {
 body := readAgentContractFile(t, "healthcheck-routeros.sh")
 if !strings.Contains(body, "This is a liveness probe, not a data-plane readiness probe") {
  t.Fatal("RouterOS healthcheck must distinguish liveness from data-plane readiness")
 }
 if !strings.Contains(body, "http://127.0.0.1:80/api/config") {
  t.Fatal("RouterOS healthcheck must verify the Agent control-plane API")
 }
 if strings.Contains(body, "pidof mihomo") || strings.Contains(body, "verify_mmdb") {
  t.Fatal("RouterOS liveness must not depend on Mihomo or GeoIP readiness")
 }
 pendingStart := strings.Index(body, "if printf '%s' \"$agent_state\"")
 if pendingStart < 0 { t.Fatal("registration-pending detection is missing") }
 pendingBlock := body[pendingStart:]
 if pendingEnd := strings.Index(pendingBlock, "\nfi"); pendingEnd >= 0 { pendingBlock = pendingBlock[:pendingEnd] }
 if strings.Contains(pendingBlock, "exit 1") {
  t.Fatal("unbound registration-pending state must not fail the RouterOS container healthcheck")
 }
}

func TestRouterOSMMDBBootstrapDoesNotBlockAgentControlPlane(t *testing.T) {
 dockerfile := readAgentContractFile(t, "Dockerfile.routeros")
 if !strings.Contains(dockerfile, "COPY agent/cont-init.d/18-mmdb-bootstrap /usr/local/bin/s5m-mmdb-bootstrap") {
  t.Fatal("RouterOS MMDB bootstrap must be packaged as a data-plane helper")
 }
 if strings.Contains(dockerfile, "COPY agent/cont-init.d/18-mmdb-bootstrap /etc/cont-init.d/") {
  t.Fatal("RouterOS MMDB bootstrap must not block global container initialization")
 }
 mihomoService := readAgentContractFile(t, "routeros/services/mihomo/run")
 if !strings.Contains(mihomoService, "while ! /usr/local/bin/s5m-mmdb-bootstrap") || !strings.Contains(mihomoService, "sleep 30") {
  t.Fatal("RouterOS Mihomo service must retry MMDB bootstrap independently of Agent startup")
 }
}
