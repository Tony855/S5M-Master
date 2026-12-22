package proxy

import (
	"reflect"
	"testing"
)

func TestNormalizeAgentMachineCodes(t *testing.T) {
	got, err := NormalizeAgentMachineCodes([]string{" node-b ", "node-a"})
	if err != nil { t.Fatal(err) }
	if want := []string{"node-a", "node-b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("codes=%v want=%v", got, want)
	}
}

func TestNormalizeAgentMachineCodesRejectsInvalidAndDuplicateValues(t *testing.T) {
	for _, input := range [][]string{
		{""}, {"__GLOBAL__"}, {"bad/code"}, {"node-a", " node-a "},
		{string(make([]byte, 65))},
	} {
		if _, err := NormalizeAgentMachineCodes(input); err == nil {
			t.Fatalf("invalid codes accepted: %#v", input)
		}
	}
}
