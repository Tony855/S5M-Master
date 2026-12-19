package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var testAuthorizationRevocationV2Identity = authorizationRevocationV2Identity{
	AgentID: "123e4567-e89b-42d3-a456-426614174000",
	MachineCode: "machine-001",
}

func testAuthorizationRevocationV2Fence(epoch, revision uint64, eventID string) authorizationRevocationV2Fence {
	return authorizationRevocationV2Fence{EventID:eventID, AuthorizationRevision:revision, RevokeEpoch:epoch, RevokedProxyIDs:[]int64{10,20}}
}

func TestAuthorizationRevocationFenceV2PersistsIdentityAndFailsClosed(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	f := testAuthorizationRevocationV2Fence(2, 7, "123e4567-e89b-42d3-a456-426614174001")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, f); err != nil { t.Fatal(err) }
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); !errors.Is(err, errAuthorizationRevocationFenceV2Active) { t.Fatalf("guard = %v, want active Fence", err) }
	wrong := testAuthorizationRevocationV2Identity
	wrong.AgentID = "123e4567-e89b-42d3-a456-426614174099"
	if err := checkAuthorizationRevocationFenceV2(wrong); err == nil { t.Fatal("wrong local Agent identity was accepted") }
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil { t.Fatal(err) }
	if state.Identity != testAuthorizationRevocationV2Identity || state.ActiveFence == nil || state.ActiveFence.AuthorizationRevision != 7 { t.Fatalf("unexpected durable state: %+v", state) }
	info, err := os.Stat(authorizationRevocationFenceV2Path())
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0600 { t.Fatalf("state mode=%o, want 0600", info.Mode().Perm()) }
}

func TestAuthorizationRevocationFenceV2MonotonicAndIdempotent(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	first := testAuthorizationRevocationV2Fence(4, 8, "123e4567-e89b-42d3-a456-426614174001")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, first); err != nil { t.Fatal(err) }
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, first); err != nil { t.Fatalf("idempotent retry: %v", err) }
	stale := testAuthorizationRevocationV2Fence(3, 9, "123e4567-e89b-42d3-a456-426614174002")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, stale); err == nil { t.Fatal("stale epoch accepted") }
	conflict := testAuthorizationRevocationV2Fence(4, 8, "123e4567-e89b-42d3-a456-426614174003")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, conflict); err == nil { t.Fatal("same-epoch conflict accepted") }
	newer := testAuthorizationRevocationV2Fence(5, 9, "123e4567-e89b-42d3-a456-426614174004")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, newer); err != nil { t.Fatal(err) }
}

func validAuthorizationRevocationV2Clear() authorizationRevocationV2ClearAuthorization {
	return authorizationRevocationV2ClearAuthorization{
		ProtocolVersion: 2,
		ClearAuthorizationID:"123e4567-e89b-42d3-a456-426614174010",
		AgentID:testAuthorizationRevocationV2Identity.AgentID,
		MachineCode:testAuthorizationRevocationV2Identity.MachineCode,
		SupersedesEventID:"123e4567-e89b-42d3-a456-426614174001",
		SupersedesRevokeEpoch:2,
		SupersedesAuthorizationRevision:7,
		CurrentAuthorizationRevision:8,
		GrantSetSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ApplyTransactionID:"123e4567-e89b-42d3-a456-426614174011",
		ApplyRequestID:"apply-request-3",
		ApplyGeneration:3,
		IssuedAt:"2026-12-10T00:00:00Z",
		ExpiresAt:"2026-12-10T00:05:00Z",
	}
}

func TestAuthorizationRevocationFenceV2ClearIsTupleBoundAndOneTime(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	f := testAuthorizationRevocationV2Fence(2, 7, "123e4567-e89b-42d3-a456-426614174001")
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, f); err != nil { t.Fatal(err) }
	auth := validAuthorizationRevocationV2Clear()
	now := time.Date(2026,12,10,0,1,0,0,time.UTC)
	if err := applyAuthorizationRevocationFenceV2Clear(auth, now); err != nil { t.Fatal(err) }
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err != nil { t.Fatalf("cleared Fence should allow startup: %v", err) }
	state, err := readAuthorizationRevocationFenceV2State()
	if err != nil { t.Fatal(err) }
	if state.ActiveFence != nil || state.ClearWatermark.RevokeEpoch != 2 || state.ClearWatermark.ClearAuthorizationID != auth.ClearAuthorizationID { t.Fatalf("clear watermark not persisted atomically: %+v", state) }
	if err := applyAuthorizationRevocationFenceV2Clear(auth, now); err != nil { t.Fatalf("exact clear replay after a lost ACK must be idempotent: %v",err) }
	altered := auth
	altered.ApplyGeneration++
	if err := applyAuthorizationRevocationFenceV2Clear(altered, now); err == nil { t.Fatal("altered clear authorization replay accepted") }
}

func TestAuthorizationRevocationFenceV2ClearRejectsWrongTupleAndExpiredTicket(t *testing.T) {
	cases := []struct{name string; mutate func(*authorizationRevocationV2ClearAuthorization)}{
		{"wrong event",func(a *authorizationRevocationV2ClearAuthorization){a.SupersedesEventID="123e4567-e89b-42d3-a456-426614174099"}},
		{"wrong epoch",func(a *authorizationRevocationV2ClearAuthorization){a.SupersedesRevokeEpoch=3}},
		{"wrong revision",func(a *authorizationRevocationV2ClearAuthorization){a.SupersedesAuthorizationRevision=6}},
		{"wrong Agent",func(a *authorizationRevocationV2ClearAuthorization){a.AgentID="123e4567-e89b-42d3-a456-426614174099"}},
		{"wrong machine",func(a *authorizationRevocationV2ClearAuthorization){a.MachineCode="other"}},
		{"invalid digest",func(a *authorizationRevocationV2ClearAuthorization){a.GrantSetSHA256="bad"}},
		{"missing Apply",func(a *authorizationRevocationV2ClearAuthorization){a.ApplyTransactionID=""}},
	}
	for _, tc := range cases { t.Run(tc.name,func(t *testing.T){
		t.Setenv("MIHOMO_HOME",t.TempDir())
		f:=testAuthorizationRevocationV2Fence(2,7,"123e4567-e89b-42d3-a456-426614174001")
		if err:=persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity,f);err!=nil{t.Fatal(err)}
		a:=validAuthorizationRevocationV2Clear();tc.mutate(&a)
		now:=time.Date(2026,12,10,0,1,0,0,time.UTC)
		if err:=applyAuthorizationRevocationFenceV2Clear(a,now);err==nil{t.Fatal("invalid clear authorization accepted")}
		if err:=checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity);!errors.Is(err,errAuthorizationRevocationFenceV2Active){t.Fatalf("failed clear changed active Fence: %v",err)}
	})}
	t.Run("expired",func(t *testing.T){
		t.Setenv("MIHOMO_HOME",t.TempDir())
		f:=testAuthorizationRevocationV2Fence(2,7,"123e4567-e89b-42d3-a456-426614174001")
		if err:=persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity,f);err!=nil{t.Fatal(err)}
		a:=validAuthorizationRevocationV2Clear()
		now:=time.Date(2026,12,10,0,6,0,0,time.UTC)
		if err:=applyAuthorizationRevocationFenceV2Clear(a,now);err==nil{t.Fatal("expired authorization accepted")}
	})
}

func TestAuthorizationRevocationFenceV2CorruptOrSymlinkStateFailsClosed(t *testing.T) {
	home:=t.TempDir();t.Setenv("MIHOMO_HOME",home)
	path:=authorizationRevocationFenceV2Path()
	if err:=os.WriteFile(path,[]byte("{broken"),0600);err!=nil{t.Fatal(err)}
	if err:=checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity);err==nil{t.Fatal("corrupt state must fail closed")}
	if err:=os.Remove(path);err!=nil{t.Fatal(err)}
	target:=filepath.Join(home,"target")
	state:=authorizationRevocationFenceV2State{Version:2,Identity:testAuthorizationRevocationV2Identity,ClearWatermark:authorizationRevocationV2ClearWatermark{}}
	data,err:=jsonMarshalForTest(state);if err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(target,data,0600);err!=nil{t.Fatal(err)}
	if err:=os.Symlink(target,path);err!=nil{t.Fatal(err)}
	if err:=checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity);err==nil{t.Fatal("symlink state must fail closed")}
}

func TestCanonicalizeAuthorizationRevocationV2ProxyIDs(t *testing.T) {
	got,err:=canonicalizeAuthorizationRevocationV2ProxyIDs([]int64{20,10})
	if err!=nil{t.Fatal(err)}
	if len(got)!=2||got[0]!=10||got[1]!=20{t.Fatalf("canonical IDs=%v",got)}
	if _,err:=canonicalizeAuthorizationRevocationV2ProxyIDs([]int64{1,1});err==nil{t.Fatal("duplicate IDs accepted")}
	if _,err:=canonicalizeAuthorizationRevocationV2ProxyIDs([]int64{0});err==nil{t.Fatal("zero ID accepted")}
}

func jsonMarshalForTest(v any) ([]byte,error) { return json.Marshal(v) }

func TestAuthorizationRevocationFenceV2MissingOrLegacyStateFailsClosed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err == nil {
		t.Fatal("missing v2 state for a registered Agent must fail closed")
	}
	legacy := filepath.Join(home, "authorization-revocation.fence")
	if err := os.WriteFile(legacy, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err == nil {
		t.Fatal("legacy v1 Fence without v2 state must fail closed")
	}
	if err := persistAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity, testAuthorizationRevocationV2Fence(1, 1, "123e4567-e89b-42d3-a456-426614174001")); err == nil {
		t.Fatal("v2 writer must not silently overwrite a legacy Fence")
	}
}

func TestAuthorizationRevocationFenceV2RejectsDuplicateJSONMembers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MIHOMO_HOME", home)
	path := authorizationRevocationFenceV2Path()
	data := []byte(`{"version":2,"version":2,"identity":{"agent_id":"123e4567-e89b-42d3-a456-426614174000","machine_code":"machine-001"},"active_fence":null,"clear_watermark":{}}`)
	if err := os.WriteFile(path, data, 0600); err != nil { t.Fatal(err) }
	if err := checkAuthorizationRevocationFenceV2(testAuthorizationRevocationV2Identity); err == nil {
		t.Fatal("duplicate JSON members must fail closed")
	}
}
