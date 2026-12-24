package app

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestHostIsolationDesiredStateAndAuditCommitAtomically(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	const machine = "host-isolation-audit-agent"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machine: "dedicated-machine-token",
		"agent_token": "global-token",
	}); err != nil { t.Fatal(err) }

	after := map[string]any{"version": 1, "enabled": true, "generation": 1, "sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "policy": map[string]any{"version": 1}}
	afterJSON, _ := json.Marshal(after)
	command := `{"id":"host-isolation-audit-command","type":"host_isolation.apply","generation":1,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","enabled":true}`

	if err := store.SaveAgentHostIsolationDesiredState(machine, hostIsolationSettingKey(machine), string(afterJSON), command, "admin-test", 1, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatalf("save desired state, command and audit: %v", err)
	}
	var state, queued string
	if err := store.db.QueryRow("SELECT value FROM settings WHERE key=?", hostIsolationSettingKey(machine)).Scan(&state); err != nil { t.Fatal(err) }
	if err := store.db.QueryRow("SELECT value FROM settings WHERE key=?", "agent_command_"+machine).Scan(&queued); err != nil { t.Fatal(err) }
	if state != string(afterJSON) || queued != command { t.Fatalf("desired state/command mismatch: %s / %s", state, queued) }

	items, err := store.ListAgentHostIsolationAudit(machine, 50)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].ActorUsername != "admin-test" || items[0].Generation != 1 || items[0].PolicySHA256 != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected audit history: %#v", items)
	}
	var auditedAfter, expectedAfter any
	if err := json.Unmarshal(items[0].AfterState, &auditedAfter); err != nil { t.Fatal(err) }
	if err := json.Unmarshal(afterJSON, &expectedAfter); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(auditedAfter, expectedAfter) { t.Fatalf("audit after snapshot mismatch: %#v", auditedAfter) }

	// A second update cannot overwrite an outstanding command; the transaction
	// must roll back the desired state and must not append a misleading audit row.
	next := `{"version":1,"enabled":true,"generation":2,"sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`
	if err := store.SaveAgentHostIsolationDesiredState(machine, hostIsolationSettingKey(machine), next,
		`{"id":"host-isolation-audit-command-2","type":"host_isolation.apply","generation":2,"sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","enabled":true}`,
		"admin-test", 2, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"); err == nil {
		t.Fatal("expected outstanding command to prevent a second update")
	}
	if err := store.db.QueryRow("SELECT value FROM settings WHERE key=?", hostIsolationSettingKey(machine)).Scan(&state); err != nil { t.Fatal(err) }
	if state != string(afterJSON) { t.Fatalf("failed transaction changed desired state: %s", state) }
	items, err = store.ListAgentHostIsolationAudit(machine, 50)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 { t.Fatalf("failed transaction added audit row: %d", len(items)) }
}

func TestHostIsolationRetryIsExplicitAndAudited(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	const machine = "host-isolation-retry-agent"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machine: "dedicated-machine-token",
		"agent_token": "global-token",
	}); err != nil { t.Fatal(err) }
	state := `{"version":1,"enabled":true,"generation":7,"sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`
	if err := store.UpdateSettings(map[string]string{hostIsolationSettingKey(machine): state}); err != nil { t.Fatal(err) }
	command := `{"id":"host-isolation-retry-first","type":"host_isolation.apply","generation":7,"sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}`
	if err := store.QueueAuthorizedAgentCommand(machine, command); err != nil { t.Fatal(err) }
	if _, matched, err := store.AckAgentCommandWithConfig(machine, "host-isolation-retry-first", "failed", "executor unavailable", "", 100); err != nil || !matched {
		t.Fatalf("persist failed apply result: matched=%v err=%v", matched, err)
	}
	retry := `{"id":"host-isolation-retry-second","type":"host_isolation.apply","generation":7,"sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","enabled":true}`
	if err := store.QueueAgentHostIsolationRetry(machine, retry, "operator", 7,
		"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", state); err != nil {
		t.Fatalf("queue audited retry: %v", err)
	}
	items, err := store.ListAgentHostIsolationAudit(machine, 50)
	if err != nil { t.Fatal(err) }
	if len(items) != 2 || items[0].Action != "policy_retry" || items[0].ActorUsername != "operator" || items[0].Generation != 7 || items[1].Action != "apply_failed" {
		t.Fatalf("unexpected retry audit: %#v", items)
	}
}

func TestHostIsolationSuccessACKRequiresMatchingHostEvidence(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	const machine = "host-isolation-ack-evidence-agent"
	const digest = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	desired := `{"version":1,"enabled":true,"generation":3,"sha256":"`+digest+`","policy":{"version":1,"trusted_sources":{"ipv4":[],"ipv6":[]}}}`
	if err := store.UpdateSettings(map[string]string{hostIsolationSettingKey(machine): desired}); err != nil { t.Fatal(err) }
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machine: "dedicated-machine-token",
		"agent_token": "global-token",
	}); err != nil { t.Fatal(err) }
	command := `{"id":"host-isolation-evidence-command","type":"host_isolation.apply","generation":3,"sha256":"`+digest+`","enabled":true}`
	if err := store.QueueAuthorizedAgentCommand(machine, command); err != nil { t.Fatal(err) }
	if _, matched, err := store.AckAgentCommandWithConfig(machine, "host-isolation-evidence-command", "success", "ok",
		`{"generation":3,"sha256":"`+digest+`","verified":true,"scope":"other"}`, 101); err == nil || matched {
		t.Fatalf("accepted success ACK without the required host scope: matched=%v err=%v", matched, err)
	}
	var pending string
	if err := store.db.QueryRow("SELECT value FROM settings WHERE key=?", "agent_command_"+machine).Scan(&pending); err != nil {
		t.Fatalf("invalid ACK removed pending command: %v", err)
	}
	valid := `{"generation":3,"sha256":"`+digest+`","verified":true,"scope":"linux-docker-host"}`
	if _, matched, err := store.AckAgentCommandWithConfig(machine, "host-isolation-evidence-command", "success", "ok", valid, 102); err != nil || !matched {
		t.Fatalf("matching Host Evidence ACK rejected: matched=%v err=%v", matched, err)
	}
	items, err := store.ListAgentHostIsolationAudit(machine, 10)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 || items[0].Action != "apply_succeeded" || items[0].ResultStatus != "success" {
		t.Fatalf("verified ACK outcome missing from durable audit: %#v", items)
	}
}
