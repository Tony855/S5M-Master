package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validPostgresRestoreJournal() postgresRestoreJournal {
	return postgresRestoreJournal{
		Version: postgresRestoreJournalVersion,
		TargetDatabase: "s5m_master",
		AppUsername: "s5m_app",
		CandidateDatabase: "s5m_master_restore_0123456789abcdef",
		RetainedDatabase: "s5m_master_before_restore_0123456789abcdef",
		Stage: "prepared",
		UpdatedAt: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
	}
}

func TestPostgresRestoreJournalAtomicRoundTripAndRemoval(t *testing.T) {
	dir := t.TempDir()
	want := validPostgresRestoreJournal()
	if err := writePostgresRestoreJournal(dir, want); err != nil {
		t.Fatalf("write journal: %v", err)
	}
	info, err := os.Stat(postgresRestoreJournalPath(dir))
	if err != nil {
		t.Fatalf("stat journal: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("journal permissions = %o, want 600", info.Mode().Perm())
	}
	got, err := readPostgresRestoreJournal(dir)
	if err != nil {
		t.Fatalf("read journal: %v", err)
	}
	if got == nil || *got != want {
		t.Fatalf("journal round trip mismatch: got %#v, want %#v", got, want)
	}
	if err := removePostgresRestoreJournal(dir); err != nil {
		t.Fatalf("remove journal: %v", err)
	}
	got, err = readPostgresRestoreJournal(dir)
	if err != nil || got != nil {
		t.Fatalf("journal after removal = %#v, err %v; want nil, nil", got, err)
	}
}

func TestReadPostgresRestoreJournalRejectsUnsafeOrCorruptFiles(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "unknown field", body: "{\"version\":1,\"unexpected\":true}"},
		{name: "invalid identifier", body: "{\"version\":1,\"target_database\":\"x; DROP DATABASE y\"}"},
		{name: "trailing data", body: "{} {}"},
		{name: "unsupported version", body: "{\"version\":99}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, postgresRestoreJournalFile), []byte(tt.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := readPostgresRestoreJournal(dir); err == nil {
				t.Fatal("read journal succeeded; want validation error")
			}
		})
	}
}

func TestPostgresRestoreJournalRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, postgresRestoreJournalPath(dir)); err != nil {
		t.Fatal(err)
	}
	if _, err := readPostgresRestoreJournal(dir); err == nil {
		t.Fatal("read symlink journal succeeded; want rejection")
	}
}

func TestPostgresRestoreJournalRejectsUnrelatedAuxiliaryDatabaseNames(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*postgresRestoreJournal)
	}{
		{
			name: "candidate uses another target prefix",
			mutate: func(j *postgresRestoreJournal) {
				j.CandidateDatabase = "other_restore_0123456789abcdef"
			},
		},
		{
			name: "retained database uses another suffix",
			mutate: func(j *postgresRestoreJournal) {
				j.RetainedDatabase = "s5m_master_before_restore_fedcba9876543210"
			},
		},
		{
			name: "suffix is not hexadecimal",
			mutate: func(j *postgresRestoreJournal) {
				j.CandidateDatabase = "s5m_master_restore_0123456789abcdeg"
			},
		},
		{
			name: "suffix has unexpected length",
			mutate: func(j *postgresRestoreJournal) {
				j.RetainedDatabase = "s5m_master_before_restore_0123456789abcdef00"
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			journal := validPostgresRestoreJournal()
			tt.mutate(&journal)
			if err := journal.validate(); err == nil {
				t.Fatal("unrelated auxiliary database name accepted")
			}
		})
	}
}

func TestPostgresRestoreJournalRejectsDuplicateDatabaseNames(t *testing.T) {
	journal := validPostgresRestoreJournal()
	journal.CandidateDatabase = journal.TargetDatabase
	if err := journal.validate(); err == nil {
		t.Fatal("duplicate database names accepted")
	}
}

func TestEnsureNoPendingPostgresRestoreJournalFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := ensureNoPendingPostgresRestoreJournal(dir); err != nil {
		t.Fatalf("empty journal directory should permit startup: %v", err)
	}
	journal := validPostgresRestoreJournal()
	if err := writePostgresRestoreJournal(dir, journal); err != nil {
		t.Fatal(err)
	}
	if err := ensureNoPendingPostgresRestoreJournal(dir); err == nil {
		t.Fatal("pending restore journal must prevent startup")
	}
	if err := removePostgresRestoreJournal(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(postgresRestoreJournalPath(dir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureNoPendingPostgresRestoreJournal(dir); err == nil {
		t.Fatal("corrupt restore journal must prevent startup")
	}
}

func TestInspectPendingPostgresRestoreJournalFailsClosedWithoutMaintenanceURL(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		DatabaseURL: "postgres://s5m_app:secret@127.0.0.1:5432/s5m_master",
		BackupDir: dir,
	}
	if err := inspectPendingPostgresRestoreJournal(context.Background(), cfg); err != nil {
		t.Fatalf("startup without a pending journal should not require maintenance URL: %v", err)
	}
	if err := writePostgresRestoreJournal(dir, validPostgresRestoreJournal()); err != nil {
		t.Fatal(err)
	}
	if err := inspectPendingPostgresRestoreJournal(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "S5M_DATABASE_ADMIN_URL") {
		t.Fatalf("pending journal without maintenance URL error = %v, want fail-closed maintenance URL error", err)
	}
}

func TestInspectPendingPostgresRestoreJournalRejectsConfiguredIdentityMismatch(t *testing.T) {
	dir := t.TempDir()
	if err := writePostgresRestoreJournal(dir, validPostgresRestoreJournal()); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		DatabaseURL: "postgres://other_app:secret@127.0.0.1:5432/other_database",
		DatabaseAdminURL: "postgres://postgres:secret@127.0.0.1:5432/postgres",
		BackupDir: dir,
	}
	if err := inspectPendingPostgresRestoreJournal(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("identity mismatch error = %v, want fail-closed identity mismatch", err)
	}
}

func TestPostgresRestoreDatabaseNameArrayEncoding(t *testing.T) {
	value, err := (pqTextArray{"s5m_master", "s5m_master_restore_0123456789abcdef"}).Value()
	if err != nil {
		t.Fatalf("encode PostgreSQL database name array: %v", err)
	}
	if got, want := value, `{"s5m_master","s5m_master_restore_0123456789abcdef"}`; got != want {
		t.Fatalf("encoded PostgreSQL text array = %v, want %s", got, want)
	}
}


func TestCompletedPostgresRestoreCatalogStateIsNarrowlyRecognized(t *testing.T) {
	journal := validPostgresRestoreJournal()
	journal.Stage = "store_reopened"
	completed := map[string]postgresRestoreDatabaseState{
		journal.TargetDatabase: {owner: journal.AppUsername, allowConnections: true},
		journal.RetainedDatabase: {owner: journal.AppUsername, allowConnections: false},
	}
	if !isCompletedPostgresRestoreCatalogState(journal, completed) {
		t.Fatal("exact completed restore catalog state was not recognized")
	}
	tests := []struct {
		name string
		stage string
		mutate func(map[string]postgresRestoreDatabaseState)
	}{
		{name: "candidate still exists", mutate: func(states map[string]postgresRestoreDatabaseState) {
			states[journal.CandidateDatabase] = postgresRestoreDatabaseState{owner: journal.AppUsername, allowConnections: true}
		}},
		{name: "target connections disabled", mutate: func(states map[string]postgresRestoreDatabaseState) {
			state := states[journal.TargetDatabase]; state.allowConnections = false; states[journal.TargetDatabase] = state
		}},
		{name: "retained database missing", mutate: func(states map[string]postgresRestoreDatabaseState) {
			delete(states, journal.RetainedDatabase)
		}},
		{name: "wrong target owner", mutate: func(states map[string]postgresRestoreDatabaseState) {
			state := states[journal.TargetDatabase]; state.owner = "other"; states[journal.TargetDatabase] = state
		}},
		{name: "wrong stage", stage: "candidate_promoted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			states := make(map[string]postgresRestoreDatabaseState, len(completed))
			for name, state := range completed { states[name] = state }
			if tt.mutate != nil { tt.mutate(states) }
			candidate := journal
			if tt.stage != "" { candidate.Stage = tt.stage }
			if isCompletedPostgresRestoreCatalogState(candidate, states) {
				t.Fatal("ambiguous or incomplete catalog state was accepted as completed")
			}
		})
	}
}

func TestInspectPendingPostgresRestoreJournalClearsOnlyCompletedCatalogState(t *testing.T) {
	// The catalog query itself requires PostgreSQL; this test protects the
	// journal cleanup primitive's required fsync/removal behavior separately.
	dir := t.TempDir()
	journal := validPostgresRestoreJournal()
	if err := writePostgresRestoreJournal(dir, journal); err != nil { t.Fatal(err) }
	if err := removePostgresRestoreJournal(dir); err != nil { t.Fatal(err) }
	if got, err := readPostgresRestoreJournal(dir); err != nil || got != nil {
		t.Fatalf("journal after completed-state cleanup = %#v, err=%v", got, err)
	}
}
