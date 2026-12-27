package app

import (
 "crypto/rand"
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "net/url"
 "os"
 "testing"
 "time"

 "github.com/gorilla/websocket"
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
	store, err := openTestStore(t, appURL.String())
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
 receipt:=testAgentAuthorizationRevocationReceipt(events[0].LeaseToken,eventID,agentID,machine,1,2)
 wrongLease:=receipt;wrongLease.LeaseToken="123e4567-e89b-42d3-a456-426614174099"
 app:=&App{store:store}
 ackMessage:=func(r AgentAuthorizationRevocationReceipt) agentWSMessage {
  evidenceJSON,err:=json.Marshal(r.IsolationEvidence);if err!=nil{t.Fatal(err)}
  return agentWSMessage{ProtocolVersion:r.ProtocolVersion,ID:"revoke-ack-"+r.EventID,LeaseToken:r.LeaseToken,
   RevocationEventID:r.EventID,RevocationAgentID:r.AgentID,RevocationEpoch:r.RevokeEpoch,
   AuthorizationRevision:r.AuthorizationRevision,Isolated:r.Isolated,IsolationSHA256:r.IsolationSHA256,
   IsolationEvidence:evidenceJSON}
 }
 if err:=app.ackAgentWSAuthorizationRevocation(machine,ackMessage(wrongLease));err==nil{t.Fatal("receipt with a different lease token was accepted")}
 if err:=app.ackAgentWSAuthorizationRevocation(machine,ackMessage(receipt));err!=nil{t.Fatal(err)}
 if err:=app.ackAgentWSAuthorizationRevocation(machine,ackMessage(receipt));err!=nil{t.Fatalf("exact ACK replay must be idempotent: %v",err)}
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
 receipt:=testAgentAuthorizationRevocationReceipt(second[0].LeaseToken,eventA,agentA,machineA,1,2)
 app:=&App{store:store}
 ackMessage:=func(r AgentAuthorizationRevocationReceipt) agentWSMessage {
  evidenceJSON,err:=json.Marshal(r.IsolationEvidence);if err!=nil{t.Fatal(err)}
  return agentWSMessage{ProtocolVersion:r.ProtocolVersion,ID:"revoke-ack-"+r.EventID,LeaseToken:r.LeaseToken,
   RevocationEventID:r.EventID,RevocationAgentID:r.AgentID,RevocationEpoch:r.RevokeEpoch,
   AuthorizationRevision:r.AuthorizationRevision,Isolated:r.Isolated,IsolationSHA256:r.IsolationSHA256,
   IsolationEvidence:evidenceJSON}
 }
 stale:=receipt;stale.LeaseToken=first[0].LeaseToken
 if err:=app.ackAgentWSAuthorizationRevocation(machineA,ackMessage(stale));err==nil{
  t.Fatal("expired and replaced lease token was accepted for ACK")
 }
 if err:=app.ackAgentWSAuthorizationRevocation(machineA,ackMessage(receipt));err!=nil{
  t.Fatalf("current lease token should accept exact receipt: %v",err)
 }
}


func TestPostgresAgentWebSocketRevocationPollDeliversOneLeasedEvent(t *testing.T) {
 store:=openIsolatedRevocationTestStore(t)
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second)
 defer cancel()
 const machine="websocket-revocation-agent"
 if err:=store.UpdateSettings(map[string]string{"agent_machine_"+machine:"runtime-test-token"});err!=nil{t.Fatal(err)}
 agentID,err:=store.EnsureAgentIdentity(ctx,machine);if err!=nil{t.Fatal(err)}
 var eventID string
 if err:=store.db.QueryRowContext(ctx,`
  INSERT INTO agent_authorization_revocation_outbox
   (agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
  VALUES(?::uuid,?,'authorization_revoked',4,9,'[17,23]'::jsonb)
  RETURNING event_id::text
 `,agentID,machine).Scan(&eventID);err!=nil{t.Fatal(err)}

 app:=&App{store:store}
 upgrader:=websocket.Upgrader{CheckOrigin:func(*http.Request)bool{return true}}
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  conn,err:=upgrader.Upgrade(w,r,nil);if err!=nil{t.Errorf("upgrade WebSocket: %v",err);return}
  defer conn.Close()
  if err:=app.sendAgentWSAuthorizationRevocation(conn,machine,"poll-123");err!=nil{t.Errorf("send revocation event: %v",err)}
 }))
 defer server.Close()
 wsURL:="ws"+strings.TrimPrefix(server.URL,"http")
 conn,_,err:=websocket.DefaultDialer.Dial(wsURL,nil);if err!=nil{t.Fatal(err)}
 var response struct{
  ProtocolVersion int `json:"protocol_version"`
  Type string `json:"type"`
  ID string `json:"id"`
  EventID string `json:"event_id"`
  AgentID string `json:"agent_id"`
  MachineCode string `json:"machine_code"`
  EventType string `json:"event_type"`
  RevokeEpoch int64 `json:"revoke_epoch"`
  AuthorizationRevision int64 `json:"authorization_revision"`
  ProxyIDs []int64 `json:"revoked_proxy_ids"`
  LeaseToken string `json:"lease_token"`
 }
 if err:=conn.ReadJSON(&response);err!=nil{t.Fatal(err)}
 _=conn.Close()
 if response.ProtocolVersion!=2||response.Type!="authorization_revoked"||response.ID!="poll-123"||response.EventID!=eventID||
  response.AgentID!=agentID||response.MachineCode!=machine||response.EventType!="authorization_revoked"||
  response.RevokeEpoch!=4||response.AuthorizationRevision!=9||len(response.ProxyIDs)!=2||response.LeaseToken==""{
  t.Fatalf("unexpected authenticated revocation payload: %+v",response)
 }
 // A second poll cannot lease the same still-live event to another session.
 events,err:=store.ClaimAgentAuthorizationRevocations(ctx,machine,1,30*time.Second)
 if err!=nil{t.Fatal(err)}
 if len(events)!=0{t.Fatalf("live leased event was issued twice: %+v",events)}
}



// A newer revoke may be ACKed before an older event when concurrent sessions
// lease separate rows. Apply must not clear the durable Fence until all events
// for the Agent have exact ACKs.
func TestPostgresApplyDoesNotClearFenceWhileOlderRevocationRemainsPending(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "out-of-order-revocation-ack-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "out-of-order-token"}); err != nil { t.Fatal(err) }
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, "UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP,authorization_revision=4 WHERE agent_id=?::uuid", agentID); err != nil { t.Fatal(err) }
	var proxyID int64
	if err := store.db.QueryRowContext(ctx, "INSERT INTO proxies(name,type,server,port) VALUES('out-of-order-clear-proxy','socks5','127.0.0.1',1080) RETURNING id").Scan(&proxyID); err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, "INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state) VALUES(?,?::uuid,'active')", proxyID, agentID); err != nil { t.Fatal(err) }

	insertEvent := func(epoch, revision int64) string {
		t.Helper()
		var eventID string
		proxyJSON, err := json.Marshal([]int64{proxyID})
		if err != nil { t.Fatal(err) }
		if err := store.db.QueryRowContext(ctx, `
			INSERT INTO agent_authorization_revocation_outbox(agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids)
			VALUES(?::uuid,?,'authorization_revoked',?,?,?::jsonb)
			RETURNING event_id::text
		`, agentID, machine, epoch, revision, string(proxyJSON)).Scan(&eventID); err != nil { t.Fatal(err) }
		return eventID
	}
	olderEventID := insertEvent(1, 2)
	time.Sleep(10 * time.Millisecond)
	newerEventID := insertEvent(2, 3)
	events, err := store.ClaimAgentAuthorizationRevocations(ctx, machine, 2, 30*time.Second)
	if err != nil { t.Fatal(err) }
	if len(events) != 2 || events[0].EventID != olderEventID || events[1].EventID != newerEventID {
		t.Fatalf("unexpected concurrent revoke leases: %+v", events)
	}
	newerReceipt := testAgentAuthorizationRevocationReceipt(events[1].LeaseToken, newerEventID, agentID, machine, 2, 3)
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, events[1].LeaseToken, newerReceipt); err != nil { t.Fatalf("ACK newer revoke first: %v", err) }

	applyAndActivate := func(requestID, config string) *AgentApplySnapshot {
		t.Helper()
		snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, requestID, config)
		if err != nil { t.Fatalf("prepare Apply %s: %v", requestID, err) }
		if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil { t.Fatalf("ACK Apply %s: %v", requestID, err) }
		if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil { t.Fatalf("activate Apply %s: %v", requestID, err) }
		return snapshot
	}
	applyAndActivate("out-of-order-first-apply", "mixed-port: 7890\n")
	clearAuth, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine)
	if err != nil { t.Fatal(err) }
	if clearAuth != nil { t.Fatalf("issued clear authorization while older revoke was pending: %+v", clearAuth) }

	olderReceipt := testAgentAuthorizationRevocationReceipt(events[0].LeaseToken, olderEventID, agentID, machine, 1, 2)
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, events[0].LeaseToken, olderReceipt); err != nil { t.Fatalf("ACK older revoke: %v", err) }
	applyAndActivate("out-of-order-second-apply", "mixed-port: 7891\n")
	clearAuth, err = store.PendingAgentAuthorizationRevocationClear(ctx, machine)
	if err != nil { t.Fatal(err) }
	if clearAuth == nil || clearAuth.SupersedesEventID != newerEventID {
		t.Fatalf("expected clear authorization only after all revoke ACKs, got %+v", clearAuth)
	}
}


func TestPostgresApplyActivationCreatesTupleBoundRevocationClearOutbox(t *testing.T) {
 store:=openIsolatedRevocationTestStore(t)
 ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second)
 defer cancel()
 const machine="clear-outbox-agent"
 if err:=store.UpdateSettings(map[string]string{"agent_machine_"+machine:"clear-outbox-token"});err!=nil{t.Fatal(err)}
 agentID,err:=store.EnsureAgentIdentity(ctx,machine);if err!=nil{t.Fatal(err)}
 if _,err:=store.db.ExecContext(ctx,"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP,authorization_revision=3 WHERE agent_id=?::uuid",agentID);err!=nil{t.Fatal(err)}
 var proxyID int64
 if err:=store.db.QueryRowContext(ctx,"INSERT INTO proxies(name,type,server,port) VALUES('clear-outbox-proxy','socks5','127.0.0.1',1080) RETURNING id").Scan(&proxyID);err!=nil{t.Fatal(err)}
 if _,err:=store.db.ExecContext(ctx,"INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state) VALUES(?,?::uuid,'active')",proxyID,agentID);err!=nil{t.Fatal(err)}
 var revokeEventID string
 if err:=store.db.QueryRowContext(ctx,`
  INSERT INTO agent_authorization_revocation_outbox(
   agent_id,machine_code,event_type,revoke_epoch,authorization_revision,revoked_proxy_ids,delivery_state,acknowledged_at
  ) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
  RETURNING event_id::text
 `,agentID,machine).Scan(&revokeEventID);err!=nil{t.Fatal(err)}

 snapshot,err:=store.PrepareAgentApplySnapshot(ctx,machine,"clear-apply-request","mixed-port: 7890\n")
 if err!=nil{t.Fatal(err)}
 if err:=store.AckAgentApply(ctx,machine,snapshot.RequestID,snapshot.Generation,"applied",snapshot.SHA256,"none","applied");err!=nil{t.Fatal(err)}
 if err:=store.ActivateAgentApply(ctx,machine,snapshot.RequestID,snapshot.Generation,snapshot.SHA256);err!=nil{t.Fatal(err)}

 clearAuth,err:=store.PendingAgentAuthorizationRevocationClear(ctx,machine)
 if err!=nil{t.Fatal(err)}
 if clearAuth==nil{t.Fatal("successful newer Apply did not create a durable clear authorization")}
 if clearAuth.AgentID!=agentID||clearAuth.MachineCode!=machine||clearAuth.SupersedesEventID!=revokeEventID||
  clearAuth.SupersedesRevokeEpoch!=1||clearAuth.SupersedesAuthorizationRevision!=2||
  clearAuth.CurrentAuthorizationRevision!=3||clearAuth.ApplyRequestID!=snapshot.RequestID||
  clearAuth.ApplyGeneration!=snapshot.Generation||clearAuth.ApplyTransactionID==""||len(clearAuth.GrantSetSHA256)!=64||
  !clearAuth.ExpiresAt.After(clearAuth.IssuedAt) {
  t.Fatalf("unexpected Apply-bound clear authorization: %+v",clearAuth)
 }
 // A subsequent generation must not invalidate the lifecycle tuple of this
 // pending clear ticket. It becomes eligible only after the exact ACK commits.
 if _,err:=store.PrepareAgentApplySnapshot(ctx,machine,"clear-apply-request-2","mixed-port: 7891\n");err==nil{
  t.Fatal("next Apply generation was created while the prior revocation clear ticket was pending")
 }
 ack:=AgentAuthorizationRevocationClearAck{
  ProtocolVersion:2,ClearAuthorizationID:clearAuth.ClearAuthorizationID,AgentID:agentID,MachineCode:machine,
  SupersedesEventID:revokeEventID,SupersedesRevokeEpoch:clearAuth.SupersedesRevokeEpoch,
  SupersedesAuthorizationRevision:clearAuth.SupersedesAuthorizationRevision,
  CurrentAuthorizationRevision:clearAuth.CurrentAuthorizationRevision,
  ApplyTransactionID:clearAuth.ApplyTransactionID,ApplyRequestID:snapshot.RequestID,ApplyGeneration:snapshot.Generation,
 }
 if err:=store.AcknowledgeAgentAuthorizationRevocationClear(ctx,ack);err!=nil{t.Fatal(err)}
 next,err:=store.PrepareAgentApplySnapshot(ctx,machine,"clear-apply-request-2","mixed-port: 7891\n")
 if err!=nil{t.Fatalf("next Apply should be allowed after exact clear ACK: %v",err)}
 if next.Generation!=snapshot.Generation+1{t.Fatalf("next generation did not advance monotonically: previous=%d next=%d",snapshot.Generation,next.Generation)}
 if err:=store.AcknowledgeAgentAuthorizationRevocationClear(ctx,ack);err!=nil{t.Fatalf("exact clear ACK replay must be idempotent: %v",err)}
 changed:=ack;changed.ApplyGeneration++
 if err:=store.AcknowledgeAgentAuthorizationRevocationClear(ctx,changed);err==nil{t.Fatal("conflicting clear ACK replaced committed receipt")}
 pending,err:=store.PendingAgentAuthorizationRevocationClear(ctx,machine)
 if err!=nil{t.Fatal(err)}
 if pending!=nil{t.Fatalf("acknowledged clear authorization was redelivered: %+v",pending)}
}


// A lost clear-ACK response must not cause Master to mint a different ticket.
// Reconnects replay the same immutable Apply binding until the exact ACK is
// durably committed; duplicate ACK delivery remains idempotent.
func TestPostgresAgentWebSocketRevocationClearReconnectAndAckReplay(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "clear-reconnect-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machine: "clear-reconnect-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_identities
		   SET registered_at=CURRENT_TIMESTAMP, authorization_revision=3
		 WHERE agent_id=?::uuid
	`, agentID); err != nil {
		t.Fatal(err)
	}
	var proxyID int64
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO proxies(name,type,server,port)
		VALUES('clear-reconnect-proxy','socks5','127.0.0.1',1080) RETURNING id
	`).Scan(&proxyID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		VALUES(?,?::uuid,'active')
	`, proxyID, agentID); err != nil {
		t.Fatal(err)
	}
	var revokeEventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
			revoked_proxy_ids,delivery_state,acknowledged_at
		) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
		RETURNING event_id::text
	`, agentID, machine).Scan(&revokeEventID); err != nil {
		t.Fatal(err)
	}

	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-reconnect-apply", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
		t.Fatal(err)
	}

	type clearPayload struct {
		ProtocolVersion int    `json:"protocol_version"`
		Type            string `json:"type"`
		ID              string `json:"id"`
		AgentID         string `json:"agent_id"`
		MachineCode     string `json:"machine_code"`
		ClearID         string `json:"clear_authorization_id"`
		SupersedesID    string `json:"supersedes_event_id"`
		RevokeEpoch     int64  `json:"supersedes_revoke_epoch"`
		OldRevision     int64  `json:"supersedes_authorization_revision"`
		NewRevision     int64  `json:"current_authorization_revision"`
		GrantDigest     string `json:"grant_set_sha256"`
		ApplyTxID       string `json:"apply_transaction_id"`
		ApplyRequestID  string `json:"apply_request_id"`
		ApplyGeneration uint64 `json:"apply_generation"`
		ExpiresAt       string `json:"expires_at"`
	}
	app := &App{store: store}
	poll := func(requestID string) clearPayload {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				t.Errorf("upgrade WebSocket: %v", err)
				return
			}
			defer conn.Close()
			if err := app.sendAgentWSAuthorizationRevocation(conn, machine, requestID); err != nil {
				t.Errorf("send revocation clear poll: %v", err)
			}
		}))
		defer server.Close()
		wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
		conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var payload clearPayload
		if err := conn.ReadJSON(&payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}

	first := poll("clear-poll-1")
	if first.ProtocolVersion != 2 || first.Type != "authorization_revocation.clear" ||
		first.ID != "clear-poll-1" || first.AgentID != agentID || first.MachineCode != machine ||
		first.ClearID == "" || first.SupersedesID != revokeEventID || first.RevokeEpoch != 1 ||
		first.OldRevision != 2 || first.NewRevision != 3 || first.GrantDigest == "" ||
		first.ApplyTxID == "" || first.ApplyRequestID != snapshot.RequestID ||
		first.ApplyGeneration != snapshot.Generation || first.ExpiresAt == "" {
		t.Fatalf("unexpected first clear ticket: %+v", first)
	}

	// Simulate disconnect after receiving the ticket but before the ACK is
	// committed. The next connection must receive the same authorization tuple.
	second := poll("clear-poll-2")
	if second.Type != first.Type || second.ClearID != first.ClearID ||
		second.AgentID != first.AgentID || second.MachineCode != first.MachineCode ||
		second.SupersedesID != first.SupersedesID || second.RevokeEpoch != first.RevokeEpoch ||
		second.OldRevision != first.OldRevision || second.NewRevision != first.NewRevision ||
		second.GrantDigest != first.GrantDigest || second.ApplyTxID != first.ApplyTxID ||
		second.ApplyRequestID != first.ApplyRequestID || second.ApplyGeneration != first.ApplyGeneration {
		t.Fatalf("reconnect changed the pending clear authorization: first=%+v second=%+v", first, second)
	}

	ack := agentWSMessage{
		ProtocolVersion: 2,
		ID: "clear-ack-" + first.ClearID,
		ClearAuthorizationID: first.ClearID,
		ClearAgentID: first.AgentID,
		SupersedesEventID: first.SupersedesID,
		SupersedesRevokeEpoch: first.RevokeEpoch,
		SupersedesAuthorizationRevision: first.OldRevision,
		CurrentAuthorizationRevision: first.NewRevision,
		ApplyTransactionID: first.ApplyTxID,
		ApplyRequestID: first.ApplyRequestID,
		ApplyGeneration: first.ApplyGeneration,
	}
	if err := app.ackAgentWSAuthorizationRevocationClear(machine, ack); err != nil {
		t.Fatalf("commit exact clear ACK: %v", err)
	}
	// The ACK may have committed while its response was lost. Agent retry must
	// be accepted without changing the durable receipt.
	if err := app.ackAgentWSAuthorizationRevocationClear(machine, ack); err != nil {
		t.Fatalf("replayed exact clear ACK was not idempotent: %v", err)
	}
	third := poll("clear-poll-3")
	if third.Type != "authorization_revocation.none" || third.ID != "clear-poll-3" {
		t.Fatalf("acknowledged clear ticket was redelivered: %+v", third)
	}
	if _, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-reconnect-next-apply", "mixed-port: 7891\n"); err != nil {
		t.Fatalf("next Apply remained blocked after exact clear ACK: %v", err)
	}
}


// A serializable Apply snapshot that began before a clear ACK commits must not
// cross the pending-ticket gate after waiting on the Agent identity lock.
// The caller can retry after observing the committed ACK.
func TestPostgresApplySnapshotDoesNotRacePastRevocationClearAck(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "clear-ack-race-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_"+machine: "clear-ack-race-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_identities
		   SET registered_at=CURRENT_TIMESTAMP, authorization_revision=3
		 WHERE agent_id=?::uuid
	`, agentID); err != nil {
		t.Fatal(err)
	}
	var proxyID int64
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO proxies(name,type,server,port)
		VALUES('clear-ack-race-proxy','socks5','127.0.0.1',1080) RETURNING id
	`).Scan(&proxyID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		VALUES(?,?::uuid,'active')
	`, proxyID, agentID); err != nil {
		t.Fatal(err)
	}
	var revokeEventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
			revoked_proxy_ids,delivery_state,acknowledged_at
		) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
		RETURNING event_id::text
	`, agentID, machine).Scan(&revokeEventID); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-ack-race-initial", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
		t.Fatal(err)
	}
	clearAuth, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine)
	if err != nil || clearAuth == nil {
		t.Fatalf("expected a pending clear authorization, auth=%+v err=%v", clearAuth, err)
	}
	ack := AgentAuthorizationRevocationClearAck{
		ProtocolVersion: 2, ClearAuthorizationID: clearAuth.ClearAuthorizationID,
		AgentID: agentID, MachineCode: machine, SupersedesEventID: revokeEventID,
		SupersedesRevokeEpoch: clearAuth.SupersedesRevokeEpoch,
		SupersedesAuthorizationRevision: clearAuth.SupersedesAuthorizationRevision,
		CurrentAuthorizationRevision: clearAuth.CurrentAuthorizationRevision,
		ApplyTransactionID: clearAuth.ApplyTransactionID,
		ApplyRequestID: clearAuth.ApplyRequestID, ApplyGeneration: clearAuth.ApplyGeneration,
	}

	// Hold the identity row, then queue the clear ACK before the next Apply.
	// Both operations must serialize on this row: the ACK commits first and the
	// Apply transaction, whose SERIALIZABLE snapshot predates that commit, must
	// fail rather than crossing the pending-clear gate with stale state.
	lockTx, err := store.db.BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lockTx.Rollback()
	var lockedID string
	if err := lockTx.QueryRowContext(ctx, `
		SELECT agent_id::text FROM agent_identities WHERE agent_id=?::uuid FOR UPDATE
	`, agentID).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}

	type operationResult struct { err error }
	ackDone := make(chan operationResult, 1)
	go func() {
		ackDone <- operationResult{err: store.AcknowledgeAgentAuthorizationRevocationClear(ctx, ack)}
	}()

	waitForIdentityLock := func(minimum int) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var waiting int
			if err := store.db.QueryRowContext(ctx, `
				SELECT COUNT(*)
				FROM pg_stat_activity
				WHERE datname=current_database()
				  AND wait_event_type='Lock'
				  AND query ILIKE '%FROM agent_identities%'
				  AND query ILIKE '%FOR UPDATE%'
			`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting >= minimum { return }
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected at least %d transaction(s) waiting for the Agent identity lock", minimum)
	}
	waitForIdentityLock(1)

	prepareDone := make(chan operationResult, 1)
	go func() {
		_, prepareErr := store.PrepareAgentApplySnapshot(ctx, machine, "clear-ack-race-next", "mixed-port: 7891\n")
		prepareDone <- operationResult{err: prepareErr}
	}()
	waitForIdentityLock(2)

	if err := lockTx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-ackDone:
		if result.err != nil { t.Fatalf("exact clear ACK should commit first: %v", result.err) }
	case <-ctx.Done():
		t.Fatalf("clear ACK did not finish after releasing identity lock: %v", ctx.Err())
	}
	select {
	case result := <-prepareDone:
		if result.err == nil {
			t.Fatal("Apply snapshot crossed a stale SERIALIZABLE snapshot after clear ACK")
		}
	case <-ctx.Done():
		t.Fatalf("blocked Apply snapshot did not finish after releasing identity lock: %v", ctx.Err())
	}

	// A fresh transaction after the ACK is visible must succeed.
	next, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-ack-race-retry", "mixed-port: 7892\n")
	if err != nil {
		t.Fatalf("fresh Apply retry should succeed after exact clear ACK: %v", err)
	}
	if next.Generation != snapshot.Generation+1 {
		t.Fatalf("unexpected Apply generation after ACK: previous=%d next=%d", snapshot.Generation, next.Generation)
	}
}


func TestPostgresAuthorizationRevocationLeaseReleaseBackoffAndStaleToken(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machine = "lease-release-backoff-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "runtime-test-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatal(err)
	}
	var eventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox
			(agent_id, machine_code, event_type, revoke_epoch, authorization_revision, revoked_proxy_ids)
		VALUES(?::uuid, ?, 'authorization_revoked', 1, 2, '[11]'::jsonb)
		RETURNING event_id::text
	`, agentID, machine).Scan(&eventID); err != nil {
		t.Fatal(err)
	}

	first, err := store.ClaimAgentAuthorizationRevocations(ctx, machine, 1, 30*time.Second)
	if err != nil || len(first) != 1 || first[0].EventID != eventID {
		t.Fatalf("claim first lease: events=%+v err=%v", first, err)
	}
	if err := store.ReleaseAgentAuthorizationRevocationLease(ctx, eventID, first[0].LeaseToken); err != nil {
		t.Fatalf("release current lease: %v", err)
	}

	var tokenCleared, expiryCleared bool
	var backoffSeconds float64
	if err := store.db.QueryRowContext(ctx, `
		SELECT lease_token IS NULL,
		       lease_expires_at IS NULL,
		       EXTRACT(EPOCH FROM (next_attempt_at - CURRENT_TIMESTAMP))
		  FROM agent_authorization_revocation_outbox
		 WHERE event_id = ?::uuid
	`, eventID).Scan(&tokenCleared, &expiryCleared, &backoffSeconds); err != nil {
		t.Fatal(err)
	}
	if !tokenCleared || !expiryCleared || backoffSeconds < 1.5 || backoffSeconds > 2.5 {
		t.Fatalf("release did not clear lease and schedule first exponential backoff: tokenCleared=%v expiryCleared=%v backoff=%.3fs",
			tokenCleared, expiryCleared, backoffSeconds)
	}
	if err := store.ReleaseAgentAuthorizationRevocationLease(ctx, eventID, first[0].LeaseToken); err == nil {
		t.Fatal("released lease token was accepted a second time")
	}
	if due, err := store.ClaimAgentAuthorizationRevocations(ctx, machine, 1, 30*time.Second); err != nil || len(due) != 0 {
		t.Fatalf("released event bypassed retry backoff: events=%+v err=%v", due, err)
	}

	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_outbox
		   SET next_attempt_at = CURRENT_TIMESTAMP - INTERVAL '1 second'
		 WHERE event_id = ?::uuid
	`, eventID); err != nil {
		t.Fatal(err)
	}
	second, err := store.ClaimAgentAuthorizationRevocations(ctx, machine, 1, 30*time.Second)
	if err != nil || len(second) != 1 || second[0].LeaseToken == first[0].LeaseToken || second[0].DeliveryAttempts != 2 {
		t.Fatalf("reclaim after backoff: events=%+v err=%v", second, err)
	}
	if err := store.ReleaseAgentAuthorizationRevocationLease(ctx, eventID, first[0].LeaseToken); err == nil {
		t.Fatal("stale lease token released a newer lease")
	}
	if err := store.ReleaseAgentAuthorizationRevocationLease(ctx, eventID, second[0].LeaseToken); err != nil {
		t.Fatalf("current replacement lease could not be released: %v", err)
	}
}


// A committed clear ACK may be retried after a newer revoke has committed.
// The retry must remain idempotent without acknowledging or consuming the new
// durable revocation event.
func TestPostgresExactClearAckReplayDoesNotConsumeNewerRevocation(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "clear-ack-replay-new-revoke-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "clear-ack-replay-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_identities
		   SET registered_at=CURRENT_TIMESTAMP, authorization_revision=3
		 WHERE agent_id=?::uuid
	`, agentID); err != nil {
		t.Fatal(err)
	}
	var proxyID int64
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO proxies(name,type,server,port)
		VALUES('clear-ack-replay-proxy','socks5','127.0.0.1',21083)
		RETURNING id
	`).Scan(&proxyID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state)
		VALUES(?,?::uuid,'active')
	`, proxyID, agentID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch)
		VALUES(?::uuid,1)
	`, agentID); err != nil {
		t.Fatal(err)
	}
	var oldEventID string
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
			revoked_proxy_ids,delivery_state,acknowledged_at
		) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
		RETURNING event_id::text
	`, agentID, machine).Scan(&oldEventID); err != nil {
		t.Fatal(err)
	}

	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-ack-replay-apply", "mixed-port: 7890\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil {
		t.Fatal(err)
	}
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil {
		t.Fatal(err)
	}
	clearAuth, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine)
	if err != nil || clearAuth == nil {
		t.Fatalf("expected clear authorization after successful Apply, auth=%+v err=%v", clearAuth, err)
	}
	if clearAuth.SupersedesEventID != oldEventID {
		t.Fatalf("clear authorization supersedes %q, want original event %q", clearAuth.SupersedesEventID, oldEventID)
	}
	ack := AgentAuthorizationRevocationClearAck{
		ProtocolVersion: 2,
		ClearAuthorizationID: clearAuth.ClearAuthorizationID,
		AgentID: agentID,
		MachineCode: machine,
		SupersedesEventID: oldEventID,
		SupersedesRevokeEpoch: clearAuth.SupersedesRevokeEpoch,
		SupersedesAuthorizationRevision: clearAuth.SupersedesAuthorizationRevision,
		CurrentAuthorizationRevision: clearAuth.CurrentAuthorizationRevision,
		ApplyTransactionID: clearAuth.ApplyTransactionID,
		ApplyRequestID: clearAuth.ApplyRequestID,
		ApplyGeneration: clearAuth.ApplyGeneration,
	}
	if err := store.AcknowledgeAgentAuthorizationRevocationClear(ctx, ack); err != nil {
		t.Fatalf("commit original exact clear ACK: %v", err)
	}

	// Revoke the active grant after the original clear ACK has committed.
	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxyID}, []string{}); err != nil {
		t.Fatalf("commit newer proxy revocation: %v", err)
	}
	var newerEventID string
	if err := store.db.QueryRowContext(ctx, `
		SELECT event_id::text
		  FROM agent_authorization_revocation_outbox
		 WHERE agent_id=?::uuid AND revoke_epoch=2
	`, agentID).Scan(&newerEventID); err != nil {
		t.Fatalf("read newer durable revocation: %v", err)
	}
	if newerEventID == oldEventID {
		t.Fatal("new revoke reused the original durable event ID")
	}

	// The old ACK is now a duplicate of an already committed receipt. It must
	// be accepted, but must not change the newer event's pending state.
	if err := store.AcknowledgeAgentAuthorizationRevocationClear(ctx, ack); err != nil {
		t.Fatalf("exact old clear ACK replay after newer revoke: %v", err)
	}
	var newerState string
	if err := store.db.QueryRowContext(ctx, `
		SELECT delivery_state FROM agent_authorization_revocation_outbox
		 WHERE event_id=?::uuid AND agent_id=?::uuid
	`, newerEventID, agentID).Scan(&newerState); err != nil {
		t.Fatal(err)
	}
	if newerState != "pending" {
		t.Fatalf("newer revocation state after old clear ACK replay = %q, want pending", newerState)
	}
	var pendingRevocations int
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM agent_authorization_revocation_outbox
		 WHERE agent_id=?::uuid AND delivery_state<>'acknowledged'
	`, agentID).Scan(&pendingRevocations); err != nil {
		t.Fatal(err)
	}
	if pendingRevocations != 1 {
		t.Fatalf("pending durable revocations after old ACK replay = %d, want 1", pendingRevocations)
	}
	var clearState string
	if err := store.db.QueryRowContext(ctx, `
		SELECT delivery_state FROM agent_authorization_revocation_clear_outbox
		 WHERE clear_authorization_id=?::uuid
	`, clearAuth.ClearAuthorizationID).Scan(&clearState); err != nil {
		t.Fatal(err)
	}
	if clearState != "acknowledged" {
		t.Fatalf("original clear ticket state after exact replay = %q, want acknowledged", clearState)
	}
}


// A pending revocation remains blocking while another WebSocket session holds
// its lease. A second poll must not fall through to an older pending Clear.
func TestPostgresRevocationClearDeliveryWaitsForLeasedNewerEvent(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const machine = "clear-delivery-leased-newer-event-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "clear-delivery-leased-token"}); err != nil {
		t.Fatal(err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machine)
	if err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP, authorization_revision=3
		WHERE agent_id=?::uuid
	`, agentID); err != nil { t.Fatal(err) }
	var proxyID int64
	if err := store.db.QueryRowContext(ctx, `
		INSERT INTO proxies(name,type,server,port)
		VALUES('clear-delivery-leased-proxy','socks5','127.0.0.1',21084) RETURNING id
	`).Scan(&proxyID); err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO proxy_agent_bindings(proxy_id,agent_id,state) VALUES(?,?::uuid,'active')
	`, proxyID, agentID); err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_state(agent_id,revoke_epoch) VALUES(?::uuid,1)
	`, agentID); err != nil { t.Fatal(err) }
	if _, err := store.db.ExecContext(ctx, `
		INSERT INTO agent_authorization_revocation_outbox(
			agent_id,machine_code,event_type,revoke_epoch,authorization_revision,
			revoked_proxy_ids,delivery_state,acknowledged_at
		) VALUES(?::uuid,?,'authorization_revoked',1,2,'[]'::jsonb,'acknowledged',CURRENT_TIMESTAMP)
	`, agentID, machine); err != nil { t.Fatal(err) }
	snapshot, err := store.PrepareAgentApplySnapshot(ctx, machine, "clear-delivery-leased-apply", "mixed-port: 7890\n")
	if err != nil { t.Fatal(err) }
	if err := store.AckAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, "applied", snapshot.SHA256, "none", "applied"); err != nil { t.Fatal(err) }
	if err := store.ActivateAgentApply(ctx, machine, snapshot.RequestID, snapshot.Generation, snapshot.SHA256); err != nil { t.Fatal(err) }
	if clear, err := store.PendingAgentAuthorizationRevocationClear(ctx, machine); err != nil || clear == nil {
		t.Fatalf("expected existing pending clear authorization, clear=%+v err=%v", clear, err)
	}

	if err := store.ReplaceProxyAgentBindingsBatchContext(ctx, []int64{proxyID}, []string{}); err != nil {
		t.Fatalf("create newer revocation: %v", err)
	}
	leased, err := store.ClaimAgentAuthorizationRevocations(ctx, machine, 1, agentWSAuthorizationRevocationLeaseDuration)
	if err != nil || len(leased) != 1 || leased[0].RevokeEpoch != 2 {
		t.Fatalf("lease newer revocation in first session: events=%+v err=%v", leased, err)
	}

	app := &App{store: store}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil { t.Errorf("upgrade WebSocket: %v", err); return }
		defer conn.Close()
		if err := app.sendAgentWSAuthorizationRevocation(conn, machine, "leased-event-poll"); err != nil {
			t.Errorf("send revocation poll response: %v", err)
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	var response struct { Type string `json:"type"`; ID string `json:"id"` }
	if err := conn.ReadJSON(&response); err != nil { t.Fatal(err) }
	if response.Type != "authorization_revocation.none" || response.ID != "leased-event-poll" {
		t.Fatalf("poll bypassed leased newer revoke with stale Clear: %+v", response)
	}

	// Once the newer event is acknowledged, the old ticket must still not be
	// redelivered while the newer Apply has not yet produced its own Clear.
	if _, err := store.db.ExecContext(ctx, `
		UPDATE agent_authorization_revocation_outbox
		   SET delivery_state='acknowledged', acknowledged_at=CURRENT_TIMESTAMP
		 WHERE machine_code=? AND revoke_epoch=2
	`, machine); err != nil {
		t.Fatal(err)
	}
	sent, err := store.sendPendingAgentAuthorizationRevocationClear(ctx, machine, func(*AgentAuthorizationRevocationClear) error {
		t.Fatal("stale Clear for the older revoke was delivered")
		return nil
	})
	if err != nil || sent {
		t.Fatalf("stale Clear delivery after newer revoke ACK: sent=%v err=%v", sent, err)
	}
}
