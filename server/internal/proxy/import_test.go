package proxy

import (
 "testing"
 "s5m-server/internal/domain"
)

func TestParseProxyLineAndNormalizeType(t *testing.T) {
 p,err:=ParseProxyLine("socks5h://user:pass@example.com:1080#node")
 if err!=nil { t.Fatal(err) }
 if p.Type!="socks5" || p.Server!="example.com" || p.Port!=1080 { t.Fatalf("unexpected parsed proxy: %#v",p) }
 if NormalizeType(" HTTPS ")!="https" { t.Fatal("normalization changed protocol unexpectedly") }
}

func TestFilterDuplicateImports(t *testing.T) {
 existing:=[]domain.Proxy{{Type:"socks5",Server:"example.com",Port:1080,Extra:map[string]any{"username":"u"}}}
 incoming:=[]*domain.Proxy{
  {Type:"socks5",Server:"EXAMPLE.COM",Port:1080,Extra:map[string]any{"username":"u"}},
  {Type:"http",Server:"other.example",Port:8080},
 }
 unique,skipped:=FilterDuplicateImports(existing,incoming)
 if skipped!=1 || len(unique)!=1 { t.Fatalf("unique=%d skipped=%d",len(unique),skipped) }
}

func TestValidateProxyPolicy(t *testing.T) {
 p:=&domain.Proxy{Name:"edge-node",Type:"socks5",Server:"proxy.example",Port:1080}
 if message:=Validate(p);message!="" { t.Fatalf("valid proxy rejected: %s",message) }
 if p.Mode!="rule" || p.SourceCIDR!="0.0.0.0/0" { t.Fatalf("proxy defaults not normalized: %#v",p) }
 invalid:=&domain.Proxy{Name:"DIRECT",Type:"socks5",Server:"proxy.example",Port:1080}
 if message:=Validate(invalid);message=="" { t.Fatal("reserved Mihomo policy name accepted") }
}
