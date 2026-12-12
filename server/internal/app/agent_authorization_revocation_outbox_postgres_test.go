package app

import (
 "crypto/rand"
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/hex"
 "net/url"
 "os"
 "testing"
 "time"

 "github.com/jackc/pgx/v5"
)

func openIsolatedRevocationTestStore(t *testing.T) *Store {
	t.Helper()
	adminURL := os.Getenv("S5M_TEST_DATABASE_URL")
	appURLRaw := os.Getenv("S5M_TEST_APP_DATABASE_URL")
	if adminURL == "" || appURLRaw == "" {
		t.Skip("authorization revocation outbox test requires PostgreSQL 17 test database URLs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin, err := sql.Open("pgx", adminURL)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.PingContext(ctx); err != nil { t.Fatal(err) }
	appURL, err := url.Parse(appURLRaw)
	if err != nil || appURL.User == nil { t.Fatalf("invalid S5M_TEST_APP_DATABASE_URL: %v", err) }
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil { t.Fatal(err) }
	databaseName := "s5m_revocation_outbox_" + hex.EncodeToString(suffix[:])
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	quotedOwner := pgx.Identifier{appURL.User.Username()}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+quotedDatabase+" OWNER "+quotedOwner); err != nil { t.Fatal(err) }
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS "+quotedDatabase+" WITH (FORCE)")
	})
	appURL.Path = "/" + databaseName
	store, err := OpenStore(appURL.String())
	if err != nil { t.Fatalf("OpenStore on isolated PostgreSQL database: %v", err) }
	t.Cleanup(func() { _ = store.db.Close() })
	return store
}


func TestPostgresAuthorizationRevocationOutboxLeaseAndAck(t *testing.T) {
 store := openIsolatedRevocationTestStore(t)
 ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
 defer cancel()
 const machine = "outbox-runtime-agent"
 if err := store.UpdateSettings(map[string]string{"agent_machine_"+machine:"runtime-test-token"}); err != nil { t.Fatal(err) }
 agentID, err := store.EnsureAgentIdentity(ctx,machine)
 if err != nil { t.Fatal(err) }
 if _, err := store.db.Exec("INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch) VALUES(?::uuid,1)",agentID); err != nil { t.Fatal(err) }
 var eventID string
 if err := store.db.QueryRow(`
  INSERT INTO agent_authorization_revocation_outbox
   (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
  VALUES(?::uuid,?,'authorization_revoked',1,2,'[11,22]'::jsonb)
  RETURNING event_id::text
 `,agentID,machine).Scan(&eventID); err != nil { t.Fatal(err) }
 events, err := store.ClaimAgentAuthorizationRevocations(ctx,machine,1,30*time.Second)
 if err != nil { t.Fatal(err) }
 if len(events)!=1 || events[0].EventID!=eventID || len(events[0].RevokedProxyIDs)!=2 || events[0].DeliveryAttempts!=1 { t.Fatalf("unexpected claimed event: %+v",events) }
 proof:=sha256.Sum256([]byte("persisted identity-bound Fence and confirmed data-plane isolation"))
 receipt:=AgentAuthorizationRevocationReceipt{EventID:eventID,AgentID:agentID,MachineCode:machine,RevokeEpoch:1,AuthorizationRevision:2,Isolated:true,IsolationSHA256:hex.EncodeToString(proof[:])}
 if err:=store.AcknowledgeAgentAuthorizationRevocation(ctx,events[0].LeaseToken,receipt);err!=nil{t.Fatal(err)}
 if err:=store.AcknowledgeAgentAuthorizationRevocation(ctx,events[0].LeaseToken,receipt);err!=nil{t.Fatalf("exact ACK replay must be idempotent: %v",err)}
 changed:=receipt; different:=sha256.Sum256([]byte("different proof"));changed.IsolationSHA256=hex.EncodeToString(different[:])
 if err:=store.AcknowledgeAgentAuthorizationRevocation(ctx,events[0].LeaseToken,changed);err==nil{t.Fatal("conflicting ACK proof replaced committed receipt")}
 remaining,err:=store.ClaimAgentAuthorizationRevocations(ctx,machine,1,30*time.Second)
 if err!=nil{t.Fatal(err)}
 if len(remaining)!=0{t.Fatalf("acknowledged event was redelivered: %+v",remaining)}
}


func TestPostgresAuthorizationRevocationLeaseExpiryAndAgentIsolation(t *testing.T) {
 store := openIsolatedRevocationTestStore(t)
 ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
 defer cancel()
 const machineA = "lease-expiry-agent-a"
 const machineB = "lease-expiry-agent-b"
 for _, machine := range []string{machineA,machineB} {
  if err := store.UpdateSettings(map[string]string{"agent_machine_"+machine:"runtime-test-token"}); err != nil { t.Fatal(err) }
 }
 agentA,err:=store.EnsureAgentIdentity(ctx,machineA);if err!=nil{t.Fatal(err)}
 agentB,err:=store.EnsureAgentIdentity(ctx,machineB);if err!=nil{t.Fatal(err)}
 insert:=func(agentID,machine string) string {
  t.Helper()
  var eventID string
  if err:=store.db.QueryRowContext(ctx,`
   INSERT INTO agent_authorization_revocation_outbox
    (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
   VALUES(?::uuid,?,'authorization_revoked',1,2,'[11]'::jsonb)
   RETURNING event_id::text
  `,agentID,machine).Scan(&eventID);err!=nil{t.Fatal(err)}
  return eventID
 }
 eventA:=insert(agentA,machineA)
 _=insert(agentB,machineB)

 first,err:=store.ClaimAgentAuthorizationRevocations(ctx,machineA,1,30*time.Second)
 if err!=nil{t.Fatal(err)}
 if len(first)!=1||first[0].EventID!=eventA{t.Fatalf("Agent A received another Agent's event: %+v",first)}
 if other,err:=store.ClaimAgentAuthorizationRevocations(ctx,machineB,1,30*time.Second);err!=nil||len(other)!=1||other[0].MachineCode!=machineB{
  t.Fatalf("Agent B could not claim only its own event: events=%+v err=%v",other,err)
 }

 if _,err:=store.db.ExecContext(ctx,`
  UPDATE agent_authorization_revocation_outbox
     SET lease_expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second',
         next_attempt_at=CURRENT_TIMESTAMP-INTERVAL '1 second'
   WHERE event_id=?::uuid AND lease_token=?::uuid
 `,eventA,first[0].LeaseToken);err!=nil{t.Fatal(err)}
 second,err:=store.ClaimAgentAuthorizationRevocations(ctx,machineA,1,30*time.Second)
 if err!=nil{t.Fatal(err)}
 if len(second)!=1||second[0].EventID!=eventA||second[0].LeaseToken==first[0].LeaseToken||second[0].DeliveryAttempts!=2{
  t.Fatalf("expired lease was not safely reclaimed: first=%+v second=%+v",first,second)
 }
 proof:=sha256.Sum256([]byte("lease-bound durable isolation receipt"))
 receipt:=AgentAuthorizationRevocationReceipt{EventID:eventA,AgentID:agentA,MachineCode:machineA,RevokeEpoch:1,AuthorizationRevision:2,Isolated:true,IsolationSHA256:hex.EncodeToString(proof[:])}
 if err:=store.AcknowledgeAgentAuthorizationRevocation(ctx,first[0].LeaseToken,receipt);err==nil{
  t.Fatal("expired and replaced lease token was accepted for ACK")
 }
 if err:=store.AcknowledgeAgentAuthorizationRevocation(ctx,second[0].LeaseToken,receipt);err!=nil{
  t.Fatalf("current lease token should accept exact receipt: %v",err)
 }
}
