package agent

import (
	"math"
	"strings"
	"testing"
)

func validHeartbeat() map[string]any {
	return map[string]any{
		"mihomo_version": "1.19.0", "mihomo_healthy": true,
		"upload_total": float64(10), "download_total": float64(20),
		"upload_speed": float64(1.5), "download_speed": float64(2.5),
		"connections": float64(3), "config_sha256": strings.Repeat("a", 64),
		"last_error": "",
	}
}

func TestValidateHeartbeatStatusAcceptsMihomoOnlyPayload(t *testing.T) {
	if err := ValidateHeartbeatStatus(validHeartbeat()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateHeartbeatStatusRejectsInvalidNumbersAndHash(t *testing.T) {
	cases := []struct{name string; mutate func(map[string]any)}{
		{"negative traffic", func(m map[string]any){m["upload_total"]=float64(-1)}},
		{"fractional counter", func(m map[string]any){m["download_total"]=float64(1.5)}},
		{"nan connections", func(m map[string]any){m["connections"]=math.NaN()}},
		{"bad hash", func(m map[string]any){m["config_sha256"]="not-a-hash"}},
		{"healthy without version", func(m map[string]any){m["mihomo_version"]=" "}},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			payload:=validHeartbeat()
			tc.mutate(payload)
			if err:=ValidateHeartbeatStatus(payload); err==nil { t.Fatal("invalid heartbeat accepted") }
		})
	}
}

func TestValidateHeartbeatStatusChecksLifecycleFenceTypes(t *testing.T) {
	payload:=validHeartbeat()
	payload["agent_lifecycle_generation"]=float64(2)
	payload["agent_revocation_fence_active"]=true
	if err:=ValidateHeartbeatStatus(payload); err!=nil {t.Fatal(err)}
	payload["agent_lifecycle_generation"]=float64(2.5)
	if err:=ValidateHeartbeatStatus(payload); err==nil {t.Fatal("fractional generation accepted")}
}

func TestValidateTelemetry(t *testing.T) {
	valid:=map[string]any{
		"upload_speed":float64(1),"download_speed":float64(2),
		"upload_total":float64(3),"download_total":float64(4),
		"connections":float64(5),"traffic_error":"","connections_error":"",
		"telemetry_stale":false,"telemetry_sampled_at_ms":float64(100),
	}
	if err:=ValidateTelemetry(valid);err!=nil{t.Fatal(err)}
	valid["connections"]=float64(1.2)
	if err:=ValidateTelemetry(valid);err==nil{t.Fatal("fractional connections accepted")}
}

func TestValidateHeartbeatStatusDoesNotRequireSmartDNSFields(t *testing.T) {
	payload:=validHeartbeat()
	payload["smartdns_dns_healthy"]=false
	payload["smartdns_available"]=true
	if err:=ValidateHeartbeatStatus(payload);err!=nil{t.Fatal(err)}
}
