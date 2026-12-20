package main

import (
 "os"
 "path/filepath"
 "strings"
 "testing"

 "gopkg.in/yaml.v3"
)

func TestLegacyMihomoVolumeMigrationPreservesUserPolicyAndRemovesRetiredListeners(t *testing.T){
 dir:=t.TempDir();path:=filepath.Join(dir,"config.yaml")
 original:=[]byte(`secret: keep-this-secret
external-controller: 127.0.0.1:8088
proxies:
  - name: node-one
    type: socks5
    server: 192.0.2.10
    port: 1080
dns:
  enable: true
  ipv6: true
  listen: 127.0.0.1:5353
  nameserver:
    - 127.0.0.1:6053
  nameserver-policy:
    "geosite:cn": 127.0.0.1:6054
    "+.internal.example": 192.0.2.53
  fallback:
    - https://dns.cloudflare.com/dns-query
rules:
  - DOMAIN-SUFFIX,v2net.cc,DIRECT
  - PROCESS-NAME,smartdns,SMARTDNS-PROXY
  - MATCH,DIRECT
proxy-groups:
  - name: SMARTDNS-PROXY
    type: select
    proxies: [DIRECT]
`)
 if err:=os.WriteFile(path,original,0600);err!=nil{t.Fatal(err)}
 if err:=migrateLegacyMihomoConfigForImage(path);err!=nil{t.Fatal(err)}
 got,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 text:=string(got)
 for _,want:=range []string{"keep-this-secret","node-one","192.0.2.10","v2net.cc,DIRECT","MATCH,DIRECT","+.internal.example","192.0.2.53","proxy-server-nameserver","respect-rules: true","tls://223.5.5.5"}{
  if !strings.Contains(text,want){t.Fatalf("migration lost %q:\n%s",want,text)}
 }
 for _,stale:=range []string{"127.0.0.1:6053","127.0.0.1:6054","PROCESS-NAME,smartdns","SMARTDNS-PROXY"}{
  if strings.Contains(text,stale){t.Fatalf("retired runtime reference remains %q:\n%s",stale,text)}
 }
 backup,err:=os.ReadFile(path+".pre-no-smartdns");if err!=nil{t.Fatal(err)}
 if string(backup)!=string(original){t.Fatal("one-time backup differs from original config")}
 if err:=migrateLegacyMihomoConfigForImage(path);err!=nil{t.Fatalf("idempotent second migration failed: %v",err)}
}

func TestLegacyMihomoMigrationRejectsMalformedAndSymlinkConfigWithoutMutation(t *testing.T){
 dir:=t.TempDir();path:=filepath.Join(dir,"config.yaml")
 malformed:=[]byte("dns: [unterminated")
 if err:=os.WriteFile(path,malformed,0600);err!=nil{t.Fatal(err)}
 if err:=migrateLegacyMihomoConfig(path);err==nil{t.Fatal("malformed YAML must be rejected")}
 got,_:=os.ReadFile(path);if string(got)!=string(malformed){t.Fatal("malformed config was mutated")}
 target:=filepath.Join(dir,"target.yaml");if err:=os.WriteFile(target,[]byte("dns: {}"),0600);err!=nil{t.Fatal(err)}
 link:=filepath.Join(dir,"link.yaml");if err:=os.Symlink(target,link);err!=nil{t.Fatal(err)}
 if err:=migrateLegacyMihomoConfig(link);err==nil{t.Fatal("symlink config must be rejected")}
}

func TestLegacyMihomoMigrationKeepsEncryptedLiteralBootstrap(t *testing.T){
 dir:=t.TempDir();path:=filepath.Join(dir,"config.yaml")
 input:=[]byte("dns:\n  enable: true\n  nameserver: [127.0.0.1:6053]\n  default-nameserver: [8.8.8.8, tls://223.5.5.5]\n")
 if err:=os.WriteFile(path,input,0600);err!=nil{t.Fatal(err)}
 if err:=migrateLegacyMihomoConfig(path);err!=nil{t.Fatal(err)}
 data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
 var root map[string]any;if err:=yaml.Unmarshal(data,&root);err!=nil{t.Fatal(err)}
 dns,ok:=root["dns"].(map[string]any);if !ok{t.Fatalf("dns config missing: %#v",root)}
 if dns["respect-rules"]!=true{t.Fatalf("DNS upstreams must follow Mihomo rules: %#v",dns)}
 if !strings.Contains(string(data),"tls://223.5.5.5"){t.Fatalf("encrypted literal bootstrap missing: %s",data)}
}
