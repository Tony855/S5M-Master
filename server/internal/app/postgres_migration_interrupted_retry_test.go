package app

import (
	"path/filepath"
	"strings"
	"testing"
)

// Migration 00012 drops retired Apply V1 columns. Force the migration-history
// insert to fail after its DDL has run, then verify PostgreSQL rolled the DDL
// back with the version row. Removing the injected failure must allow a clean retry.
func TestPostgresMigrationFailureRollsBackDDLAndCanRetry(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "migration-interrupted-retry"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.db.Close()

	const triggerName = "test_reject_migration_12"
	const functionName = "test_reject_migration_12_insert"
	columnCount := func() int {
		t.Helper()
		var count int
		query := "SELECT COUNT(*) FROM information_schema.columns " +
			"WHERE table_schema=current_schema() AND table_name='agent_apply_transactions' " +
			"AND column_name IN ('protocol_version','smartdns_yaml','smartdns_sha256'," +
			"'ingress_contract','applied_smartdns_sha256','activation_smartdns_sha256')"
		if err := store.db.QueryRow(query).Scan(&count); err != nil {
			t.Fatalf("count legacy Apply columns: %v", err)
		}
		return count
	}

	if _, err := store.db.Exec("ALTER TABLE agent_apply_transactions " +
		"ADD COLUMN protocol_version INTEGER NOT NULL DEFAULT 2, " +
		"ADD COLUMN smartdns_yaml TEXT NOT NULL DEFAULT '', " +
		"ADD COLUMN smartdns_sha256 TEXT NOT NULL DEFAULT '', " +
		"ADD COLUMN ingress_contract TEXT NOT NULL DEFAULT '', " +
		"ADD COLUMN applied_smartdns_sha256 TEXT NOT NULL DEFAULT '', " +
		"ADD COLUMN activation_smartdns_sha256 TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatalf("recreate retired columns for migration fixture: %v", err)
	}
	if got := columnCount(); got != 6 {
		t.Fatalf("fixture legacy column count=%d, want 6", got)
	}
	if _, err := store.db.Exec("DELETE FROM schema_migrations WHERE version=12"); err != nil {
		t.Fatalf("remove migration 12 history row: %v", err)
	}
	createFunction := "CREATE FUNCTION " + functionName + "() RETURNS trigger " +
		"LANGUAGE plpgsql AS $$ BEGIN " +
		"IF NEW.version = 12 THEN RAISE EXCEPTION 'injected migration history failure'; " +
		"END IF; RETURN NEW; END; $$"
	if _, err := store.db.Exec(createFunction); err != nil {
		t.Fatalf("create migration failure injector: %v", err)
	}
	if _, err := store.db.Exec("CREATE TRIGGER " + triggerName +
		" BEFORE INSERT ON schema_migrations FOR EACH ROW EXECUTE FUNCTION " + functionName + "()"); err != nil {
		_, _ = store.db.Exec("DROP FUNCTION IF EXISTS " + functionName + "()")
		t.Fatalf("create migration failure trigger: %v", err)
	}
	cleanup := func() {
		_, _ = store.db.Exec("DROP TRIGGER IF EXISTS " + triggerName + " ON schema_migrations")
		_, _ = store.db.Exec("DROP FUNCTION IF EXISTS " + functionName + "()")
	}
	defer cleanup()

	if err := store.migrate(); err == nil || !strings.Contains(err.Error(), "injected migration history failure") {
		t.Fatalf("migrate() error=%v, want injected history failure", err)
	}
	if got := columnCount(); got != 6 {
		t.Fatalf("failed migration left %d legacy columns, want all 6 restored by transaction rollback", got)
	}
	var applied int
	if err := store.db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version=12").Scan(&applied); err != nil {
		t.Fatalf("check failed migration history row: %v", err)
	}
	if applied != 0 {
		t.Fatalf("failed migration recorded version 12 %d times", applied)
	}

	cleanup()
	if err := store.migrate(); err != nil {
		t.Fatalf("retry migration after removing injected failure: %v", err)
	}
	if got := columnCount(); got != 0 {
		t.Fatalf("successful retry left %d retired Apply columns", got)
	}
	if err := store.db.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version=12").Scan(&applied); err != nil {
		t.Fatalf("check retried migration history row: %v", err)
	}
	if applied != 1 {
		t.Fatalf("successful retry recorded migration 12 %d times, want 1", applied)
	}
}


// Migration 00022 replaces legacy encrypted/hostname DNS settings while
// preserving valid plaintext custom pools and defaulting the egress switch.
func TestPostgresMigrationNormalizesLegacyMihomoDNSSettings(t *testing.T) {
	store, err := openTestStore(t, filepath.Join(t.TempDir(), "migration-legacy-mihomo-dns"))
	if err != nil { t.Fatalf("OpenStore: %v", err) }
	defer store.db.Close()

	fixtures := map[string]string{
		"bootstrap_dns": "tls://1.1.1.1",
		"mihomo_dns_nameservers": "https://dns.alidns.com/dns-query",
	}
	for key, value := range fixtures {
		if _, err := store.db.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
			t.Fatalf("seed legacy %s: %v", key, err)
		}
	}
	if _, err := store.db.Exec("DELETE FROM settings WHERE key='mihomo_dns_proxy_enabled'"); err != nil {
		t.Fatalf("remove DNS egress setting: %v", err)
	}
	if _, err := store.db.Exec("DELETE FROM schema_migrations WHERE version=22"); err != nil {
		t.Fatalf("remove migration 22 history: %v", err)
	}
	if err := store.migrate(); err != nil { t.Fatalf("rerun migration 22: %v", err) }

	settings, err := store.GetSettingsContext(t.Context())
	if err != nil { t.Fatalf("read migrated settings: %v", err) }
	wantPool := "223.5.5.5\n223.6.6.6"
	for _, key := range []string{"bootstrap_dns", "mihomo_dns_nameservers"} {
		if settings[key] != wantPool { t.Errorf("%s=%q, want default plaintext pool %q", key, settings[key], wantPool) }
	}
	if settings["mihomo_dns_proxy_enabled"] != "false" {
		t.Errorf("mihomo_dns_proxy_enabled=%q, want false", settings["mihomo_dns_proxy_enabled"])
	}

	// Valid plaintext custom pools survive migration unchanged.
	valid := map[string]string{
		"bootstrap_dns": "1.1.1.1\\n2606:4700:4700::1111",
		"mihomo_dns_nameservers": "udp://1.1.1.1:53\\ntcp://[2606:4700:4700::1111]:53",
	}
	for key, value := range valid {
		if _, err := store.db.Exec("UPDATE settings SET value=? WHERE key=?", value, key); err != nil { t.Fatalf("set valid %s: %v", key, err) }
	}
	if _, err := store.db.Exec("DELETE FROM schema_migrations WHERE version=22"); err != nil { t.Fatalf("reset migration 22 for valid-pool check: %v", err) }
	if err := store.migrate(); err != nil { t.Fatalf("rerun migration with valid pools: %v", err) }
	preserved, err := store.GetSettingsContext(t.Context())
	if err != nil { t.Fatalf("read preserved pools: %v", err) }
	for key, value := range valid { if preserved[key] != value { t.Errorf("valid %s changed: got %q want %q", key, preserved[key], value) } }

	// A subsequent migration pass is idempotent and does not change the defaults.
	if err := store.migrate(); err != nil { t.Fatalf("repeat migration: %v", err) }
	again, err := store.GetSettingsContext(t.Context())
	if err != nil { t.Fatalf("read settings after repeat migration: %v", err) }
	for key, value := range settings {
		if again[key] != value { t.Errorf("repeat migration changed %s: %q -> %q", key, value, again[key]) }
	}
}
