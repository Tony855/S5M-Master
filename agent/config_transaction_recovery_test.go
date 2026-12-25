package main

import (
 "errors"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func writeRecoveryFixtureFile(t *testing.T,path string,data []byte){
 t.Helper();if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
}

func prepareInterruptedApplyLifecycle(t *testing.T) {
 t.Helper()
 if err:=initializeAgentRuntimeLifecycleState();err!=nil{t.Fatal(err)}
 if err:=beginAgentManagedPolicyApply(1,"interrupted-apply-1",testRuntimeDigest('a'));err!=nil{t.Fatal(err)}
}

func TestRecoverCommittedMihomoTransactionKeepsCandidateAndCleansOnlyOwnedBackups(t *testing.T){
 dir:=setupConfigTransactionFixture(t)
 transactionReloadMihomo=func()error{t.Fatal("committed recovery must not reload");return nil}
 record:=configTransactionRecoveryRecord{Version:1,Phase:"committed",
  Mihomo:transactionRecoveryFile{Data:[]byte("old"),Existed:true},
  ManagedRoutes:transactionRecoveryFile{Data:[]byte("old-routes"),Existed:true},
  Controller:transactionRecoveryFile{Data:[]byte("old-hash"),Existed:true}}
 if err:=writeConfigTransactionRecoveryRecord(record);err!=nil{t.Fatal(err)}
 for _,name:=range []string{"config.yaml","controller-route-cidrs.json","controller-config.yaml"}{writeRecoveryFixtureFile(t,filepath.Join(dir,name)+".previous",[]byte("old"))}
 writeRecoveryFixtureFile(t,filepath.Join(dir,"unowned-service.previous"),[]byte("unowned backup"))
 if err:=recoverInterruptedConfigTransaction();err!=nil{t.Fatal(err)}
 if got,_:=os.ReadFile(filepath.Join(dir,"config.yaml"));string(got)!="old-mihomo"{t.Fatalf("candidate changed: %q",got)}
 if _,err:=os.Stat(filepath.Join(dir,"unowned-service.previous"));err!=nil{t.Fatalf("unowned backup should remain untouched: %v",err)}
}

func TestRecoveryJournalRejectsMalformedOrUnknownFields(t *testing.T){
 dir:=t.TempDir();t.Setenv("MIHOMO_HOME",dir)
 cases:=[]string{
  `{"version":2,"phase":"prepared","mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
  `{"version":1,"phase":"prepared","mihomo":{"data":null,"existed":true},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
  `{"version":1,"phase":"prepared","mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false},"unexpected":true}`,
  `{"version":1,"phase":"prepared","mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false},"retired_service":{"data":"","existed":false}}`,
  `{"version":1,"version":1,"phase":"prepared","mihomo":{"data":"","existed":false},"managed_routes":{"data":"","existed":false},"controller":{"data":"","existed":false}}`,
 }
 for i,data:=range cases{
  writeRecoveryFixtureFile(t,configTransactionRecoveryPath(),[]byte(data))
  if _,err:=readConfigTransactionRecoveryRecord();err==nil{t.Fatalf("case %d should be rejected",i)}
 }
}

func TestRecoveryPreparedJournalNeverRestoresPreviousSnapshot(t *testing.T){
 dir:=setupConfigTransactionFixture(t)
 prepareInterruptedApplyLifecycle(t)
 record:=configTransactionRecoveryRecord{Version:1,Phase:"prepared",
  Mihomo:transactionRecoveryFile{Data:[]byte("old"),Existed:true},
  ManagedRoutes:transactionRecoveryFile{Data:[]byte("old-routes"),Existed:true},
  Controller:transactionRecoveryFile{Data:[]byte("old-hash"),Existed:true}}
 if err:=writeConfigTransactionRecoveryRecord(record);err!=nil{t.Fatal(err)}
 for name,want:=range map[string]string{"config.yaml":"candidate-mihomo","controller-route-cidrs.json":"candidate-routes","controller-config.yaml":"candidate-hash"}{
  if err:=os.WriteFile(filepath.Join(dir,name),[]byte(want),0600);err!=nil{t.Fatal(err)}
 }
 if err:=recoverInterruptedConfigTransaction();err!=nil{t.Fatal(err)}
 for name,want:=range map[string]string{"config.yaml":"candidate-mihomo","controller-route-cidrs.json":"candidate-routes","controller-config.yaml":"candidate-hash"}{
  if got,err:=os.ReadFile(filepath.Join(dir,name));err!=nil||string(got)!=want{t.Fatalf("recovery modified %s=%q err=%v",name,got,err)}
 }
 state,stateErr:=readAgentRuntimeLifecycleState();if stateErr!=nil||state.Mode!=agentRuntimeLocked||!state.FailedApplyReceiptPending{t.Fatalf("failure receipt not retained: %+v err=%v",state,stateErr)}
 if _,err:=os.Stat(configTransactionRecoveryPath());err!=nil{t.Fatalf("journal should remain until Master ACK: %v",err)}
}

func TestRecoverPreparedJournalRejectsManagedWithoutActivationReceipt(t *testing.T) {
 setupConfigTransactionFixture(t)
 if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
 digest := testRuntimeDigest('f')
 if err := beginAgentManagedPolicyApply(5, "prepared-managed-5", digest); err != nil { t.Fatal(err) }
 if err := markAgentManagedPolicyApplied(5, "prepared-managed-5", digest); err != nil { t.Fatal(err) }
 if err := acknowledgeAgentManagedPolicy(5, "prepared-managed-5", digest); err != nil { t.Fatal(err) }
 if err := activateAgentManagedPolicy(5, "prepared-managed-5", digest); err != nil { t.Fatal(err) }
 if err := acknowledgeAgentManagedActivationReceipt(5, "prepared-managed-5", digest); err != nil { t.Fatal(err) }
 if err := writeConfigTransactionRecoveryRecord(configTransactionRecoveryRecord{Version: 1, Phase: "prepared"}); err != nil { t.Fatal(err) }
 if err := recoverInterruptedConfigTransaction(); err == nil { t.Fatal("prepared journal with Managed/no activation receipt must fail closed") }
 if _, err := os.Stat(configTransactionRecoveryPath()); err != nil { t.Fatalf("unsafe prepared journal must be retained: %v", err) }
 state, err := readAgentRuntimeLifecycleState(); if err != nil { t.Fatal(err) }
 if state.Mode != agentRuntimeManaged { t.Fatalf("recovery unexpectedly changed lifecycle state: %+v", state) }
}

func TestRecoverStagedJournalPreservesPendingActivationReceipt(t *testing.T) {
 setupConfigTransactionFixture(t)
 if err := initializeAgentRuntimeLifecycleState(); err != nil { t.Fatal(err) }
 digest := testRuntimeDigest('e')
 if err := beginAgentManagedPolicyApply(3, "staged-activation-3", digest); err != nil { t.Fatal(err) }
 if err := markAgentManagedPolicyApplied(3, "staged-activation-3", digest); err != nil { t.Fatal(err) }
 if err := acknowledgeAgentManagedPolicy(3, "staged-activation-3", digest); err != nil { t.Fatal(err) }
 if err := activateAgentManagedPolicy(3, "staged-activation-3", digest); err != nil { t.Fatal(err) }
 record := configTransactionRecoveryRecord{Version: 1, Phase: "staged"}
 if err := writeConfigTransactionRecoveryRecord(record); err != nil { t.Fatal(err) }
 if err := recoverInterruptedConfigTransaction(); err != nil { t.Fatal(err) }
 state, err := readAgentRuntimeLifecycleState(); if err != nil { t.Fatal(err) }
 if state.Mode != agentRuntimeManaged || !state.ActivationReceiptPending { t.Fatalf("activation receipt was not preserved: %+v", state) }
 if _, err := os.Stat(configTransactionRecoveryPath()); err != nil { t.Fatalf("staged journal must remain until receipt ACK: %v", err) }
 if err := acknowledgeAgentManagedActivationReceipt(3, "staged-activation-3", digest); err != nil { t.Fatal(err) }
 if err := recoverInterruptedConfigTransaction(); err != nil { t.Fatal(err) }
 if _, err := os.Stat(configTransactionRecoveryPath()); !os.IsNotExist(err) { t.Fatalf("journal should be cleaned after durable activation ACK: %v", err) }
}

func TestRecoveryJournalRemovalFailureIsReported(t *testing.T){
 dir:=t.TempDir();t.Setenv("MIHOMO_HOME",dir)
 writeRecoveryFixtureFile(t,configTransactionRecoveryPath(),[]byte("journal"))
 oldRemove:=transactionRemoveRecoveryJournal
 t.Cleanup(func(){transactionRemoveRecoveryJournal=oldRemove})
 transactionRemoveRecoveryJournal=func(string)error{return errors.New("unlink denied")}
 if err:=removeConfigTransactionRecoveryRecord();err==nil||!strings.Contains(err.Error(),"删除"){t.Fatalf("expected unlink failure, got %v",err)}
}
