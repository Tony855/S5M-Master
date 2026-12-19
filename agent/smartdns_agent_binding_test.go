package main

import "testing"

func TestValidateSmartDNSAgentBindingConfig(t *testing.T) {
	tests := []struct {
		name string
		data string
		wantErr bool
	}{
		{name: "bound agent", data: `{"central_url":"https://master.example","token":"device-token"}`},
		{name: "missing token", data: `{"central_url":"https://master.example"}`, wantErr: true},
		{name: "missing central URL", data: `{"token":"device-token"}`, wantErr: true},
		{name: "empty config", data: `{}`, wantErr: true},
		{name: "invalid JSON", data: `{"token":`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSmartDNSAgentBindingConfig([]byte(tt.data))
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateSmartDNSAgentBindingConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestValidateSmartDNSAgentBindingConfigRejectsEmptyAndOversizedInput(t *testing.T) {
	if err := validateSmartDNSAgentBindingConfig(nil); err == nil {
		t.Fatal("empty binding config accepted")
	}
	oversized := make([]byte, (64<<10)+1)
	if err := validateSmartDNSAgentBindingConfig(oversized); err == nil {
		t.Fatal("oversized binding config accepted")
	}
}
