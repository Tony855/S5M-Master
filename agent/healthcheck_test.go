package main

import (
 "os"
 "strings"
 "testing"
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

func TestLegacyMihomoVolumeMigrationRemainsAnUpgradeOnlyEntrypoint(t *testing.T){
 script:=readAgentContractFile(t,"cont-init.d/15-legacy-mihomo-migrate")
 source:=readAgentContractFile(t,"legacy_mihomo_migration.go")
 if !strings.Contains(script,"--migrate-legacy-mihomo-config"){t.Fatal("legacy volume migration entrypoint is not wired")}
 if !strings.Contains(source,"127.0.0.1:6053")||!strings.Contains(source,"127.0.0.1:6054"){
  t.Fatal("legacy volume migration no longer recognizes retired DNS listener addresses")
 }
}
