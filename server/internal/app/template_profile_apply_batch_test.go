package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestApplyMihomoTemplateProfileBatchKeepsDeviceResultsIndependent(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()

	// The rollback fixture seeds a minimal historical YAML for its own tests.
	// Batch Apply must use a complete policy-valid immutable Profile version.
	if _, err := a.store.db.Exec(
		"UPDATE mihomo_template_profile_versions SET yaml_text=$1, sha256=$2 WHERE template_id='default' AND version=7",
		defaultMihomoTemplate, hashConfig(defaultMihomoTemplate),
	); err != nil {
		t.Fatalf("replace default profile fixture with a policy-valid template: %v", err)
	}

	if _, err := a.store.db.Exec(
		"INSERT INTO node_configs(machine_code,yaml_text,updated_at) VALUES('node-a',?,CURRENT_TIMESTAMP)",
		"mixed-port: 7890\n",
	); err != nil {
		t.Fatalf("seed first device config: %v", err)
	}

	status := fmt.Sprintf(`{"agent_lifecycle_state_known":true,"agent_lifecycle_mode":"bootstrap_direct","agent_lifecycle_generation":0,"agent_lifecycle_applied_generation":0,"agent_lifecycle_acknowledged_generation":0,"agent_lifecycle_activated_generation":0,"agent_failed_apply_generation":0,"agent_failed_apply_receipt_pending":false,"runtime_platform":"linux_container","tun_supported":true,"received_at":%d}`, time.Now().Unix())
	if _, err := a.store.EnsureAgentIdentity(context.Background(), "node-b"); err != nil {
		t.Fatalf("create second Agent identity: %v", err)
	}
	if _, err := a.store.db.Exec("UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code='node-b'"); err != nil {
		t.Fatalf("register second Agent identity: %v", err)
	}
	if err := a.store.UpdateSettings(map[string]string{
		"agent_status_node-b": status,
		"agent_lastseen_node-b": fmt.Sprint(time.Now().Unix()),
		"agent_mihomo_secret_node-b": "batch-test-mihomo-secret",
	}); err != nil {
		t.Fatalf("seed second Agent runtime state: %v", err)
	}

	body := `{"machine_codes":["node-a","node-b"],"version":7,"confirm":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/templates/default/apply-batch", strings.NewReader(body))
	req.SetPathValue("templateID", "default")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleApplyMihomoTemplateProfileBatch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var response struct {
		Selected int `json:"selected_count"`
		Succeeded int `json:"succeeded_count"`
		Failed int `json:"failed_count"`
		Results []struct {
			MachineCode string `json:"machine_code"`
			Status string `json:"status"`
			Generation int64 `json:"generation"`
			Error string `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode batch response: %v", err)
	}
	if response.Selected != 2 || response.Succeeded != 1 || response.Failed != 1 || len(response.Results) != 2 {
		t.Fatalf("unexpected batch summary: %+v", response)
	}
	if response.Results[0].MachineCode != "node-a" || response.Results[0].Status != "accepted" || response.Results[0].Generation != 1 {
		t.Fatalf("first device result=%+v, want accepted Generation 1", response.Results[0])
	}
	if response.Results[1].MachineCode != "node-b" || response.Results[1].Status != "failed" || response.Results[1].Error == "" {
		t.Fatalf("second device result=%+v, want isolated failure", response.Results[1])
	}

	var firstGenerations, secondGenerations int
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-a')
	`).Scan(&firstGenerations); err != nil {
		t.Fatalf("count first device generations: %v", err)
	}
	if err := a.store.db.QueryRow(`
		SELECT COUNT(*) FROM agent_apply_transactions
		WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code='node-b')
	`).Scan(&secondGenerations); err != nil {
		t.Fatalf("count second device generations: %v", err)
	}
	if firstGenerations != 1 || secondGenerations != 0 {
		t.Fatalf("device generations=%d/%d, want 1/0", firstGenerations, secondGenerations)
	}
}

func TestApplyMihomoTemplateProfileBatchRejectsDuplicateSelection(t *testing.T) {
	a, cleanup := newTemplateRollbackTestApp(t)
	defer cleanup()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/mihomo/templates/default/apply-batch",
		strings.NewReader(`{"machine_codes":["node-a"," node-a "],"version":7,"confirm":true}`))
	req.SetPathValue("templateID", "default")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handleApplyMihomoTemplateProfileBatch(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	var generations int
	if err := a.store.db.QueryRow("SELECT COUNT(*) FROM agent_apply_transactions").Scan(&generations); err != nil {
		t.Fatalf("count generations: %v", err)
	}
	if generations != 0 {
		t.Fatalf("duplicate selection created %d generations, want 0", generations)
	}
}
