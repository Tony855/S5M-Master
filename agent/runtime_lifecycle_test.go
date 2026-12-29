package main

import (
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestLockedAgentRequiresFailureReceiptACKBeforeHigherGenerationRecovery(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	digest := testRuntimeDigest('f')
	state := agentRuntimeLifecycleState{
		SchemaVersion: agentRuntimeStateSchemaVersion,
		Capability: currentAgentRuntimeCapability(),
		Mode: agentRuntimeLocked,
		Generation: 7,
		FailedApplyGeneration: 7,
		FailedApplyRequestID: "failed-apply-7",
		FailedApplyPolicySHA256: digest,
		FailedApplyRollbackState: "not_attempted",
		FailedApplyMessage: "Agent restarted before activation",
		FailedApplyReceiptPending: true,
	}
	if err := writeAgentRuntimeLifecycleState(state); err != nil { t.Fatal(err) }
	if err := validateAgentConfigGenerationForLifecycle(8); err == nil {
		t.Fatal("higher generation must not bypass an unacknowledged failure receipt")
	}
	if err := acknowledgeAgentManagedPolicyFailure(7, "failed-apply-7", digest); err != nil { t.Fatal(err) }
	if err := validateAgentConfigGenerationForLifecycle(7); err == nil {
		t.Fatal("old failed generation must not be replayed after its failure receipt is acknowledged")
	}
	if err := validateAgentConfigGenerationForLifecycle(8); err != nil {
		t.Fatalf("higher generation should be accepted as explicit recovery after receipt ACK: %v", err)
	}
	if err := beginAgentManagedPolicyApply(8, "recovery-apply-8", digest); err != nil {
		t.Fatalf("explicit higher-generation recovery could not begin: %v", err)
	}
	recovered, err := readAgentRuntimeLifecycleState()
	if err != nil { t.Fatal(err) }
	if recovered.Mode != agentRuntimeManagedPending || recovered.PendingFrom != agentRuntimeLocked ||
		recovered.FailedApplyGeneration != 0 || recovered.FailedApplyReceiptPending {
		t.Fatalf("recovery did not consume the terminal failure state safely: %+v", recovered)
	}
}

func TestAgentRuntimeConfigRequestIDStopsReplayingFailureAfterMasterReceiptACK(t *testing.T) {
	state := agentRuntimeLifecycleState{
		Mode: agentRuntimeLocked,
		FailedApplyGeneration: 7,
		FailedApplyRequestID: "interrupted-apply-7",
		FailedApplyReceiptPending: true,
	}
	if got := agentRuntimeConfigRequestID(state, "fresh-request"); got != "interrupted-apply-7" {
		t.Fatalf("pending failure receipt must retain its exact request ID, got %q", got)
	}
	state.FailedApplyReceiptPending = false
	if got := agentRuntimeConfigRequestID(state, "fresh-request"); got != "fresh-request" {
		t.Fatalf("acknowledged failure receipt must permit a fresh request ID, got %q", got)
	}
}

func TestResolveAgentConfigResponseRequestIDAcceptsControllerAssignedFirstSnapshot(t *testing.T) {
	state := agentRuntimeLifecycleState{Mode: agentRuntimeBootstrapDirect}
	got, err := resolveAgentConfigResponseRequestID("cfg-bootstrap", "admin-apply-123", "config.sync", state)
	if err != nil || got != "admin-apply-123" {
		t.Fatalf("first explicit snapshot ID was not adopted: got=%q err=%v", got, err)
	}
}

func TestResolveAgentConfigResponseRequestIDRejectsPendingTransactionMismatch(t *testing.T) {
	state := agentRuntimeLifecycleState{Mode: agentRuntimeManagedPending, PendingRequestID: "pending-original"}
	if _, err := resolveAgentConfigResponseRequestID("pending-original", "pending-replaced", "config.sync", state); err == nil {
		t.Fatal("different server transaction ID replaced the local pending Apply")
	}
	if _, err := resolveAgentConfigResponseRequestID("cfg-request", "different-id", "config.unchanged", agentRuntimeLifecycleState{Mode: agentRuntimeManaged}); err == nil {
		t.Fatal("non-snapshot response accepted a different request ID")
	}
}

func testRuntimeDigest(ch byte) string {
 value:=make([]byte,64);for i:=range value{value[i]=ch};return string(value)
}

func TestAgentConfigGenerationRejectsZeroAndDowngrade(t *testing.T){
 t.Setenv("MIHOMO_HOME",t.TempDir())
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 if err:=validateAgentConfigGenerationForLifecycle(0);err==nil{t.Fatal("generation zero Apply must be rejected")}
 digest:=testRuntimeDigest('a')
 if err:=beginAgentManagedPolicyApply(2,"req-2",digest);err!=nil{t.Fatal(err)}
 if err:=markAgentManagedPolicyApplied(2,"req-2",digest);err!=nil{t.Fatal(err)}
 if err:=acknowledgeAgentManagedPolicy(2,"req-2",digest);err!=nil{t.Fatal(err)}
 if err:=activateAgentManagedPolicy(2,"req-2",digest);err!=nil{t.Fatal(err)}
 if err:=validateAgentConfigGenerationForLifecycle(1);err==nil{t.Fatal("lower generation must be rejected")}
}

func TestAgentRuntimeLifecycleSeparatesAppliedAckActivationAndReceipt(t *testing.T){
 t.Setenv("MIHOMO_HOME",t.TempDir())
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 digest:=testRuntimeDigest('b')
 if err:=beginAgentManagedPolicyApply(1,"req-1",digest);err!=nil{t.Fatal(err)}
 state,err:=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.Mode!=agentRuntimeManagedPending||state.AppliedGeneration!=0{t.Fatalf("begin state: %+v",state)}
 if err:=markAgentManagedPolicyApplied(1,"req-1",digest);err!=nil{t.Fatal(err)}
 if err:=activateAgentManagedPolicy(1,"req-1",digest);err==nil{t.Fatal("activation before Master ACK must fail")}
 if err:=acknowledgeAgentManagedPolicy(1,"req-1",digest);err!=nil{t.Fatal(err)}
 if err:=activateAgentManagedPolicy(1,"req-1",digest);err!=nil{t.Fatal(err)}
 state,err=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.Mode!=agentRuntimeManaged||!state.ActivationReceiptPending||state.ActivatedGeneration!=1||state.LastKnownGoodSHA256!=digest{t.Fatalf("activated state: %+v",state)}
 if err:=acknowledgeAgentManagedActivationReceipt(1,"req-1",digest);err!=nil{t.Fatal(err)}
 state,err=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.ActivationReceiptPending{t.Fatal("activation receipt retry latch not cleared")}
}

func TestAgentActivationReceiptRetrySurvivesRestartWithoutUnlockingLockedRuntime(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	digest := testRuntimeDigest('f')
	if err := beginAgentManagedPolicyApply(11, "activation-restart-11", digest); err != nil {
		t.Fatal(err)
	}
	if err := markAgentManagedPolicyApplied(11, "activation-restart-11", digest); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedPolicy(11, "activation-restart-11", digest); err != nil {
		t.Fatal(err)
	}
	if err := activateAgentManagedPolicy(11, "activation-restart-11", digest); err != nil {
		t.Fatal(err)
	}
	// Reinitialization reads the durable lifecycle file as a fresh process would.
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if !state.ActivationReceiptPending || state.LastActivatedRequestID != "activation-restart-11" ||
		state.ActivatedGeneration != 11 || state.PolicySHA256 != digest {
		t.Fatalf("activation retry receipt did not survive restart: %+v", state)
	}
	if err := lockAgentRuntimeLifecycle("test lock while activation receipt is pending"); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedActivationReceipt(11, "activation-restart-11", digest); err != nil {
		t.Fatal(err)
	}
	state, err = readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeLocked || state.ActivationReceiptPending {
		t.Fatalf("activation receipt ACK must clear retry latch without unlocking runtime: %+v", state)
	}
}

func TestRejectedActivationReceiptLocksAndClearsOnlyExactRetryLatch(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	digest := testRuntimeDigest('9')
	if err := beginAgentManagedPolicyApply(12, "activation-rejected-12", digest); err != nil {
		t.Fatal(err)
	}
	if err := markAgentManagedPolicyApplied(12, "activation-rejected-12", digest); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedPolicy(12, "activation-rejected-12", digest); err != nil {
		t.Fatal(err)
	}
	if err := activateAgentManagedPolicy(12, "activation-rejected-12", digest); err != nil {
		t.Fatal(err)
	}
	if err := rejectAgentManagedActivationReceipt(12, "wrong-request", digest, "invalidated"); err == nil {
		t.Fatal("mismatched terminal rejection cleared the activation retry latch")
	}
	if err := rejectAgentManagedActivationReceipt(12, "activation-rejected-12", digest, "policy review invalidated Apply"); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentRuntimeLifecycleState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != agentRuntimeLocked || state.ActivationReceiptPending ||
		!strings.Contains(state.LockReason, "policy review invalidated Apply") {
		t.Fatalf("invalidated activation did not become Locked with exact retry latch cleared: %+v", state)
	}
}

func TestAgentRuntimePendingResumesOnlyExactRequest(t *testing.T){
 t.Setenv("MIHOMO_HOME",t.TempDir())
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 digest:=testRuntimeDigest('c')
 if err:=beginAgentManagedPolicyApply(4,"req-4",digest);err!=nil{t.Fatal(err)}
 if err:=beginAgentManagedPolicyApply(4,"req-4",digest);err!=nil{t.Fatalf("exact pending retry rejected: %v",err)}
 if err:=beginAgentManagedPolicyApply(4,"other",digest);err==nil{t.Fatal("different request must not replace pending identity")}
 if err:=beginAgentManagedPolicyApply(5,"req-5",digest);err==nil{t.Fatal("higher generation must not overlap pending transaction")}
}

func TestAgentActivationFailureCreatesExactLockedFailureReceipt(t *testing.T) {
 t.Setenv("MIHOMO_HOME", t.TempDir())
 if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
 digest, applied := testRuntimeDigest('c'), testRuntimeDigest('d')
 if err := beginAgentManagedPolicyApply(14, "activation-failed-14", digest); err != nil { t.Fatal(err) }
 if err := markAgentManagedPolicyApplied(14, "activation-failed-14", digest); err != nil { t.Fatal(err) }
 if err := acknowledgeAgentManagedPolicy(14, "activation-failed-14", digest); err != nil { t.Fatal(err) }
 if err := activateAgentManagedPolicy(14, "activation-failed-14", digest); err != nil { t.Fatal(err) }
 if err := recordAgentManagedActivationFailure(14, "activation-failed-14", digest, applied, "Mihomo readiness timeout"); err != nil { t.Fatal(err) }
 state, err := readAgentRuntimeLifecycleState(); if err != nil { t.Fatal(err) }
 if state.Mode != agentRuntimeLocked || state.ActivationReceiptPending || !state.FailedApplyReceiptPending ||
  state.FailedApplyGeneration != 14 || state.FailedApplyRequestID != "activation-failed-14" ||
  state.FailedApplyPolicySHA256 != digest || state.FailedApplyAppliedSHA256 != applied ||
  state.FailedApplyRollbackState != "not_attempted" { t.Fatalf("activation failure receipt mismatch: %+v", state) }
 if err := acknowledgeAgentManagedPolicyFailure(14, "activation-failed-14", digest); err != nil { t.Fatal(err) }
 state, err = readAgentRuntimeLifecycleState(); if err != nil { t.Fatal(err) }
 if state.Mode != agentRuntimeLocked || state.FailedApplyReceiptPending { t.Fatalf("failure receipt ACK must not unlock: %+v", state) }
}

func TestAgentFailedApplyReceiptKeepsRuntimeLocked(t *testing.T){
 t.Setenv("MIHOMO_HOME",t.TempDir())
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 digest,applied:=testRuntimeDigest('d'),testRuntimeDigest('e')
 if err:=beginAgentManagedPolicyApply(8,"req-8",digest);err!=nil{t.Fatal(err)}
 if err:=recordAgentManagedPolicyFailure(8,"req-8",digest,applied,"succeeded","rollback complete");err!=nil{t.Fatal(err)}
 state,err:=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.Mode!=agentRuntimeLocked||!state.FailedApplyReceiptPending||state.FailedApplyPolicySHA256!=digest||state.FailedApplyAppliedSHA256!=applied{t.Fatalf("failure receipt state: %+v",state)}
 if err:=acknowledgeAgentManagedPolicyFailure(8,"req-8",digest);err!=nil{t.Fatal(err)}
 state,err=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.Mode!=agentRuntimeLocked||state.FailedApplyReceiptPending{t.Fatalf("ACK must clear retry only, not unlock: %+v",state)}
 if err:=beginAgentManagedPolicyApply(9,"req-9",digest);err!=nil{t.Fatalf("higher-generation repair should be allowed after receipt ACK: %v",err)}
}

func TestAgentRuntimeRejectsUnsupportedLifecycleSchema(t *testing.T) {
 dir:=t.TempDir()
 t.Setenv("MIHOMO_HOME",dir)
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 original,err:=os.ReadFile(agentRuntimeLifecycleStatePath())
 if err!=nil{t.Fatal(err)}
 var raw map[string]json.RawMessage
 if err:=json.Unmarshal(original,&raw);err!=nil{t.Fatal(err)}
 raw["schema_version"]=json.RawMessage("2")
 legacy,err:=json.Marshal(raw)
 if err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(agentRuntimeLifecycleStatePath(),legacy,0600);err!=nil{t.Fatal(err)}
 if _,err:=readAgentRuntimeLifecycleState();err==nil{t.Fatal("unsupported lifecycle schema must fail closed")}
 persisted,err:=os.ReadFile(agentRuntimeLifecycleStatePath())
 if err!=nil{t.Fatal(err)}
 if string(persisted)!=string(legacy){t.Fatal("unsupported lifecycle state must remain untouched for recovery")}
}

func TestAgentRuntimeLifecycleRejectsSymlinkAndKeepsBoundVolumeLocked(t *testing.T){
 dir:=t.TempDir();t.Setenv("MIHOMO_HOME",dir)
 if err:=os.WriteFile(filepath.Join(dir,"agent.json"),[]byte(`{"central_url":"https://master.example","token":"bound"}`),0600);err!=nil{t.Fatal(err)}
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 state,err:=readAgentRuntimeLifecycleState();if err!=nil{t.Fatal(err)}
 if state.Mode!=agentRuntimeLocked{t.Fatalf("bound legacy volume must remain locked: %+v",state)}
 other:=t.TempDir();outside:=filepath.Join(other,"state")
 if err:=os.WriteFile(outside,[]byte("{}"),0600);err!=nil{t.Fatal(err)}
 if err:=os.Remove(agentRuntimeLifecycleStatePath());err!=nil{t.Fatal(err)}
 if err:=os.Symlink(outside,agentRuntimeLifecycleStatePath());err!=nil{t.Fatal(err)}
 if _,err:=readAgentRuntimeLifecycleState();err==nil{t.Fatal("symlink lifecycle state must be rejected")}
}

func TestAgentLockedLifecycleRejectsStateChangingCommands(t *testing.T){
 state:=agentRuntimeLifecycleState{Mode:agentRuntimeLocked}
 for _,command:=range []string{"update_mihomo","restart_agent","apply_config"}{
  if err:=validateAgentCommandAllowedInLifecycle(state,command);err==nil{t.Fatalf("Locked runtime accepted %s",command)}
 }
}


func TestPendingAndLockedLifecycleRejectMihomoServiceStart(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
	digest := testRuntimeDigest('a')
	if err := beginAgentManagedPolicyApply(1, "pending-apply-1", digest); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneStart(); err == nil {
		t.Fatal("strict startup gate must reject a process restart during pending Apply")
	}
	if err := validateAgentDataPlaneLive(); err == nil {
		t.Fatal("Agent lifecycle watchdog must reject a live data plane during Pending Apply")
	}
	if err := recordAgentManagedPolicyFailure(1, "pending-apply-1", digest, "", "failed", "test failure"); err != nil { t.Fatal(err) }
	if err := validateAgentDataPlaneLive(); err == nil {
		t.Fatal("Agent lifecycle watchdog must reject a live data plane while Locked")
	}
}


func TestAgentConfigResponseLifecycleUsesExactUnchangedGenerationAndDigest(t *testing.T) {
	t.Setenv("MIHOMO_HOME", t.TempDir())
	if err := initializeAgentRuntimeLifecycleState(); err != nil {
		t.Fatal(err)
	}
	digest := testRuntimeDigest('b')
	if err := beginAgentManagedPolicyApply(2, "unchanged-generation-2", digest); err != nil {
		t.Fatal(err)
	}
	if err := markAgentManagedPolicyApplied(2, "unchanged-generation-2", digest); err != nil {
		t.Fatal(err)
	}
	if err := acknowledgeAgentManagedPolicy(2, "unchanged-generation-2", digest); err != nil {
		t.Fatal(err)
	}
	if err := activateAgentManagedPolicy(2, "unchanged-generation-2", digest); err != nil {
		t.Fatal(err)
	}

	if err := validateAgentConfigResponseForLifecycle("config.unchanged", 2, digest); err != nil {
		t.Fatalf("exact active unchanged response must be accepted: %v", err)
	}
	if err := validateAgentConfigResponseForLifecycle("config.unchanged", 2, testRuntimeDigest('c')); err == nil {
		t.Fatal("unchanged response with a different digest must be rejected")
	}
	if err := validateAgentConfigResponseForLifecycle("config.unchanged", 1, digest); err == nil {
		t.Fatal("unchanged response with an older generation must be rejected")
	}
	if err := validateAgentConfigResponseForLifecycle("config.sync", 2, digest); err == nil {
		t.Fatal("new config.sync must still reject a generation equal to the activated generation")
	}
	if err := validateAgentConfigResponseForLifecycle("config.sync", 3, testRuntimeDigest('d')); err != nil {
		t.Fatalf("strictly higher config.sync generation should remain accepted: %v", err)
	}
}
