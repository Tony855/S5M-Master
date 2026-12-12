package app

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestPrepareAgentApplySnapshotRequiresCompletedRegistration(t *testing.T) {
	if strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL")) == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open isolated PostgreSQL test database: %v", err)
	}
	defer store.db.Close()

	ctx := context.Background()
	const machineCode = "apply-registration-gate"
	if err := store.UpdateSettings(map[string]string{
		"agent_machine_" + machineCode: "dedicated-preallocated-token",
	}); err != nil {
		t.Fatalf("seed dedicated Agent credential: %v", err)
	}
	if _, err := store.EnsureAgentIdentity(ctx, machineCode); err != nil {
		t.Fatalf("create stable Agent identity: %v", err)
	}

	// A preallocated credential and stable identity are not proof of completed
	// registration. The rejected request must not persist an Apply transaction.
	if _, err := store.PrepareAgentApplySnapshot(ctx, machineCode, "request-before-registration", "proxies: []\n", "", "{}"); err == nil ||
		!strings.Contains(err.Error(), "尚未完成注册") {
		t.Fatalf("unregistered Agent was not rejected: %v", err)
	}
	var pending int
	if err := store.db.QueryRow(
		"SELECT COUNT(*) FROM agent_apply_transactions WHERE agent_id=(SELECT agent_id FROM agent_identities WHERE machine_code=?)",
		machineCode,
	).Scan(&pending); err != nil {
		t.Fatalf("count Apply transactions after rejection: %v", err)
	}
	if pending != 0 {
		t.Fatalf("rejected unregistered Agent persisted %d Apply transactions", pending)
	}

	if _, err := store.db.Exec(
		"UPDATE agent_identities SET registered_at=CURRENT_TIMESTAMP WHERE machine_code=?",
		machineCode,
	); err != nil {
		t.Fatalf("mark completed registration: %v", err)
	}
	if _, err := store.PrepareAgentApplySnapshot(ctx, machineCode, "request-after-registration", "proxies: []\n", "", "{}"); err != nil {
		t.Fatalf("registered Agent could not prepare Apply snapshot: %v", err)
	}
}
