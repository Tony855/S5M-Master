package proxy

import (
	"reflect"
	"testing"

	"s5m-server/internal/domain"
)

func TestFilterProxiesForAgentUsesOnlyExplicitProxyIDs(t *testing.T) {
	input:=[]domain.Proxy{
		{ID:1,Name:"one",MachineCode:"legacy-other"},
		{ID:2,Name:"two",MachineCode:"legacy-target"},
		{ID:3,Name:"three"},
	}
	got:=FilterProxiesForAgent(input,[]int64{2,3,3},"node-target")
	if len(got)!=2 || got[0].ID!=2 || got[1].ID!=3 {
		t.Fatalf("filtered proxies=%+v",got)
	}
	for _,item:=range got {
		if item.MachineCode!="node-target" {t.Fatalf("machine code not projected: %+v",item)}
	}
	if input[1].MachineCode!="legacy-target" {t.Fatal("input slice was mutated")}
}

func TestFilterProxiesForAgentEmptyAuthorizationReturnsEmpty(t *testing.T) {
	got:=FilterProxiesForAgent([]domain.Proxy{{ID:1}},nil,"node")
	if !reflect.DeepEqual(got,[]domain.Proxy{}) {t.Fatalf("got=%#v",got)}
}
