package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"sync"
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

func TestPostgresAgentAuthorizationRevocationOutboxLeaseAndAckReplay(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const revokedMachine = "pg-revocation-agent-a"
	const otherMachine = "pg-revocation-agent-b"
	for _, machine := range []string{revokedMachine, otherMachine} {
		if err := store.UpdateSettings(map[string]string{"agent_machine_" + machine: "test-token-" + machine}); err != nil {
			t.Fatalf("seed credential for %s: %v", machine, err)
		}
		if _, err := store.EnsureAgentIdentity(ctx, machine); err != nil {
			t.Fatalf("ensure identity for %s: %v", machine, err)
		}
	}
	proxy := &Proxy{Name: "pg-revocation-outbox-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 19080, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxy(proxy); err != nil { t.Fatalf("create proxy: %v", err) }
	if err := store.ReplaceProxyAgentBindingsBatch([]int64{proxy.ID}, []string{revokedMachine}); err != nil {
		t.Fatalf("grant proxy to Agent: %v", err)
	}
	if err := store.DeleteAgentBinding(revokedMachine); err != nil { t.Fatalf("revoke Agent credential: %v", err) }

	otherEvents, err := store.ClaimAgentAuthorizationRevocations(ctx, otherMachine, 10, 30*time.Second)
	if err != nil { t.Fatalf("claim events for unrelated Agent: %v", err) }
	if len(otherEvents) != 0 { t.Fatalf("Agent %s claimed another Agent's event: %+v", otherMachine, otherEvents) }

	first, err := store.ClaimAgentAuthorizationRevocations(ctx, revokedMachine, 1, 30*time.Second)
	if err != nil { t.Fatalf("claim revocation event: %v", err) }
	if len(first) != 1 { t.Fatalf("claimed %d events, want exactly one", len(first)) }
	if first[0].MachineCode != revokedMachine || first[0].EventType != "authorization_revoked" ||
		first[0].RevokeEpoch < 1 || first[0].AuthorizationRevision < 1 ||
		len(first[0].RevokedProxyIDs) != 1 || first[0].RevokedProxyIDs[0] != proxy.ID {
		t.Fatalf("claimed event identity or revoked grants mismatch: %+v", first[0])
	}
	oldLease := first[0].LeaseToken

	if _, err := store.db.Exec("UPDATE agent_authorization_revocation_outbox SET lease_expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second', next_attempt_at=CURRENT_TIMESTAMP-INTERVAL '1 second' WHERE event_id=?::uuid", first[0].EventID); err != nil {
		t.Fatalf("expire first lease: %v", err)
	}
	second, err := store.ClaimAgentAuthorizationRevocations(ctx, revokedMachine, 1, 30*time.Second)
	if err != nil { t.Fatalf("reclaim expired event: %v", err) }
	if len(second) != 1 || second[0].LeaseToken == oldLease || second[0].DeliveryAttempts != 2 {
		t.Fatalf("expired lease was not safely reclaimed: %+v", second)
	}
	if err := store.ReleaseAgentAuthorizationRevocationLease(ctx, first[0].EventID, oldLease); err == nil {
		t.Fatal("stale dispatcher released a newer lease")
	}

	proof := sha256.Sum256([]byte("persisted fence; mihomo and smartdns processes absent"))
	receipt := AgentAuthorizationRevocationReceipt{
		EventID: second[0].EventID, AgentID: second[0].AgentID, MachineCode: second[0].MachineCode,
		RevokeEpoch: second[0].RevokeEpoch, AuthorizationRevision: second[0].AuthorizationRevision,
		Isolated: true, IsolationSHA256: hex.EncodeToString(proof[:]),
	}
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, second[0].LeaseToken, receipt); err != nil {
		t.Fatalf("persist valid isolation ACK: %v", err)
	}
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, second[0].LeaseToken, receipt); err != nil {
		t.Fatalf("replay exact ACK: %v", err)
	}
	changed := receipt
	differentProof := sha256.Sum256([]byte("different proof"))
	changed.IsolationSHA256 = hex.EncodeToString(differentProof[:])
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, second[0].LeaseToken, changed); err == nil {
		t.Fatal("different ACK proof replaced an already committed receipt")
	}

	var state string
	var attempts int
	var ackDigest []byte
	if err := store.db.QueryRow("SELECT delivery_state, delivery_attempts, ack_sha256 FROM agent_authorization_revocation_outbox WHERE event_id=?::uuid", second[0].EventID).Scan(&state, &attempts, &ackDigest); err != nil {
		t.Fatalf("read final outbox state: %v", err)
	}
	if state != "acknowledged" || attempts != 2 || len(ackDigest) != sha256.Size {
		t.Fatalf("final outbox state=%s attempts=%d ack_digest_bytes=%d", state, attempts, len(ackDigest))
	}
	remaining, err := store.ClaimAgentAuthorizationRevocations(ctx, revokedMachine, 1, 30*time.Second)
	if err != nil { t.Fatalf("poll after ACK: %v", err) }
	if len(remaining) != 0 { t.Fatalf("acknowledged event was redelivered: %+v", remaining) }
}


func TestPostgresRecoveryTicketSurvivesOperationalCredentialDeletion(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	const machineCode = "pg-recovery-ticket-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "recovery-operational-secret"}); err != nil {
		t.Fatalf("seed operational credential: %v", err)
	}
	agentID, err := store.EnsureAgentIdentity(ctx, machineCode)
	if err != nil { t.Fatalf("ensure Agent identity: %v", err) }
	firstTicket, err := store.IssueAgentAuthorizationRecoveryTicket(ctx, machineCode)
	if err != nil { t.Fatalf("issue recovery ticket: %v", err) }
	if len(firstTicket) < 40 { t.Fatalf("recovery ticket unexpectedly short: %d", len(firstTicket)) }
	if gotID, gotCode, err := store.lookupAgentRecoveryTicket(ctx, firstTicket); err != nil || gotID != agentID || gotCode != machineCode {
		t.Fatalf("lookup issued ticket = (%q,%q,%v), want (%q,%q,nil)", gotID, gotCode, err, agentID, machineCode)
	}

	// The recovery credential is intentionally independent of the operational
	// token: deleting the latter must not destroy the only path to deliver revoke.
	if err := store.DeleteAgentBinding(machineCode); err != nil { t.Fatalf("delete operational Agent binding: %v", err) }
	if gotID, gotCode, err := store.lookupAgentRecoveryTicket(ctx, firstTicket); err != nil || gotID != agentID || gotCode != machineCode {
		t.Fatalf("recovery ticket stopped working after operational credential deletion: (%q,%q,%v)", gotID, gotCode, err)
	}
	events, err := store.ClaimAgentAuthorizationRevocations(ctx, machineCode, 1, 30*time.Second)
	if err != nil { t.Fatalf("claim revocation using recovery identity: %v", err) }
	if len(events) != 1 || events[0].AgentID != agentID || events[0].MachineCode != machineCode {
		t.Fatalf("recovery identity claimed wrong event: %+v", events)
	}
	proof := sha256.Sum256([]byte("fence persisted; mihomo and smartdns isolated"))
	receipt := AgentAuthorizationRevocationReceipt{
		EventID: events[0].EventID, AgentID: agentID, MachineCode: machineCode,
		RevokeEpoch: events[0].RevokeEpoch, AuthorizationRevision: events[0].AuthorizationRevision,
		Isolated: true, IsolationSHA256: hex.EncodeToString(proof[:]),
	}
	if err := store.AcknowledgeAgentAuthorizationRevocation(ctx, events[0].LeaseToken, receipt); err != nil {
		t.Fatalf("recovery ticket event ACK: %v", err)
	}

	// A subsequent authorized enrollment rotates the recovery bearer; old
	// credentials are retained as revoked hashes and cannot be replayed.
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("re-register Agent identity: %v", err) }
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "re-enrolled-operational-secret"}); err != nil {
		t.Fatalf("seed re-enrolled operational credential: %v", err)
	}
	secondTicket, err := store.IssueAgentAuthorizationRecoveryTicket(ctx, machineCode)
	if err != nil { t.Fatalf("rotate recovery ticket: %v", err) }
	if _, _, err := store.lookupAgentRecoveryTicket(ctx, firstTicket); err == nil {
		t.Fatal("superseded recovery ticket remained active")
	}
	if gotID, gotCode, err := store.lookupAgentRecoveryTicket(ctx, secondTicket); err != nil || gotID != agentID || gotCode != machineCode {
		t.Fatalf("new recovery ticket lookup = (%q,%q,%v)", gotID, gotCode, err)
	}
}


func TestPostgresConcurrentGrantReductionAndCredentialDeletionSerialize(t *testing.T) {
	store := openIsolatedRevocationTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	const machineCode = "pg-concurrent-grant-delete-agent"
	if err := store.UpdateSettings(map[string]string{"agent_machine_" + machineCode: "concurrent-grant-delete-secret"}); err != nil {
		t.Fatalf("seed Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil { t.Fatalf("ensure Agent identity: %v", err) }
	proxy := &Proxy{Name: "pg-concurrent-grant-delete-proxy", Type: "socks5", Server: "127.0.0.1",
		Port: 19084, SourceCIDR: "0.0.0.0/0", Extra: map[string]any{}, Enabled: true}
	if err := store.CreateProxyWithAgentBindings(proxy, []string{machineCode}); err != nil {
		t.Fatalf("create proxy with initial Agent grant: %v", err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		empty := []string{}
		results <- store.UpdateProxyWithOptionalAgentBindings(proxy, &empty)
	}()
	go func() {
		defer wg.Done()
		<-start
		results <- store.DeleteAgentBinding(machineCode)
	}()
	close(start)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("concurrent grant reduction and credential deletion deadlocked")
	}
	close(results)
	for err := range results {
		if err != nil { t.Fatalf("concurrent authorization mutation failed: %v", err) }
	}

	var credentialCount, activeBindings, outboxCount int
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM settings WHERE key=?", "agent_machine_"+machineCode).Scan(&credentialCount); err != nil {
		t.Fatalf("read operational credential: %v", err)
	}
	if err := store.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM proxy_agent_bindings b
		JOIN agent_identities i ON i.agent_id=b.agent_id
		WHERE i.machine_code=? AND b.state='active'
	`, machineCode).Scan(&activeBindings); err != nil {
		t.Fatalf("read active Agent grants: %v", err)
	}
	if err := store.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_authorization_revocation_outbox WHERE machine_code=?", machineCode).Scan(&outboxCount); err != nil {
		t.Fatalf("read durable revoke outbox: %v", err)
	}
	if credentialCount != 0 || activeBindings != 0 || outboxCount < 1 {
		t.Fatalf("post-race state credential=%d active_grants=%d outbox_events=%d; want 0,0,>=1", credentialCount, activeBindings, outboxCount)
	}
}
