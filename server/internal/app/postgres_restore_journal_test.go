package app

import (
	"context"
	"errors"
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

func TestValidatePostgresRestoreTargetName(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		wantErr bool
	}{
		{name: "31 byte target fits retained name", target: strings.Repeat("a", 31)},
		{name: "32 byte target exceeds retained name", target: strings.Repeat("a", 32), wantErr: true},
		{name: "unsafe punctuation", target: "s5m-master", wantErr: true},
		{name: "empty target", target: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePostgresRestoreTargetName(tt.target)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validatePostgresRestoreTargetName(%q) error = %v, wantErr %v", tt.target, err, tt.wantErr)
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

func TestRollbackPostgresRestoreAttemptsEveryCompensationAndNeverReopensOnFailure(t *testing.T) {
	steps := []postgresRestoreRecoveryStep{
		{stage: "restore original database name", statement: "rename retained to target"},
		{stage: "re-enable original database", statement: "enable target"},
		{stage: "restore candidate name", statement: "rename target to candidate"},
	}
	for _, failedStage := range []string{
		"restore original database name",
		"re-enable original database",
		"restore candidate name",
	} {
		t.Run(failedStage, func(t *testing.T) {
			var attempted []string
			reopened := false
			err := rollbackPostgresRestore(
				func(stage, statement string) error {
					attempted = append(attempted, stage)
					if stage == failedStage {
						return errors.New("injected compensation failure")
					}
					return nil
				},
				func() error {
					reopened = true
					return nil
				},
				steps...,
			)
			if err == nil || !strings.Contains(err.Error(), failedStage) {
				t.Fatalf("rollback error=%v, want aggregated failure for %q", err, failedStage)
			}
			if len(attempted) != len(steps) {
				t.Fatalf("attempted %v compensations, want all %d", attempted, len(steps))
			}
			for i := range steps {
				if attempted[i] != steps[i].stage {
					t.Fatalf("compensation order=%v, want %q at index %d", attempted, steps[i].stage, i)
				}
			}
			if reopened {
				t.Fatal("runtime Store reopened after an incomplete compensation sequence")
			}
		})
	}
}

func TestRollbackPostgresRestorePropagatesStoreReopenFailure(t *testing.T) {
	attempted := 0
	reopened := false
	err := rollbackPostgresRestore(
		func(string, string) error {
			attempted++
			return nil
		},
		func() error {
			reopened = true
			return errors.New("injected Store reopen failure")
		},
		postgresRestoreRecoveryStep{stage: "restore original database", statement: "restore"},
	)
	if err == nil || !strings.Contains(err.Error(), "reopen PostgreSQL Store after rollback") {
		t.Fatalf("rollback error=%v, want Store reopen failure", err)
	}
	if attempted != 1 || !reopened {
		t.Fatalf("compensation attempts=%d reopened=%t, want 1 and true", attempted, reopened)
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


func TestReenablePostgresRestoreDatabasesAttemptsAllAndAggregatesFailures(t *testing.T) {
	var attempted []string
	wantFailures := map[string]bool{"target": true, "retained": true}
	err := reenablePostgresRestoreDatabases(func(database string) error {
		attempted = append(attempted, database)
		if wantFailures[database] {
			return errors.New("injected re-enable failure for " + database)
		}
		return nil
	}, "target", "retained", "candidate")
	if len(attempted) != 3 || attempted[0] != "target" || attempted[1] != "retained" || attempted[2] != "candidate" {
		t.Fatalf("attempted databases=%v, want target, retained, candidate in order", attempted)
	}
	if err == nil || !strings.Contains(err.Error(), "target") || !strings.Contains(err.Error(), "retained") {
		t.Fatalf("compensation error=%v, want both target and retained failures", err)
	}
	if strings.Contains(err.Error(), "candidate") {
		t.Fatalf("compensation error unexpectedly reports successful candidate re-enable: %v", err)
	}
}

// fakePostgresRestoreCatalogRows injects database/sql driver iteration failures
// without changing permissions on PostgreSQL system catalogs.
type fakePostgresRestoreCatalogRow struct {
	name string
	owner string
	allow bool
}

type fakePostgresRestoreCatalogRows struct {
	values []fakePostgresRestoreCatalogRow
	index int
	current fakePostgresRestoreCatalogRow
	scanErr error
	iterationErr error
	closeErr error
	closed bool
}

func (r *fakePostgresRestoreCatalogRows) Next() bool {
	if r.index >= len(r.values) {
		return false
	}
	r.current = r.values[r.index]
	r.index++
	return true
}

func (r *fakePostgresRestoreCatalogRows) Scan(dest ...any) error {
	if r.scanErr != nil {
		return r.scanErr
	}
	if len(dest) != 3 {
		return errors.New("unexpected catalog scan destination count")
	}
	name, nameOK := dest[0].(*string)
	owner, ownerOK := dest[1].(*string)
	allow, allowOK := dest[2].(*bool)
	if !nameOK || !ownerOK || !allowOK {
		return errors.New("unexpected catalog scan destination types")
	}
	*name = r.current.name
	*owner = r.current.owner
	*allow = r.current.allow
	return nil
}

func (r *fakePostgresRestoreCatalogRows) Err() error { return r.iterationErr }

func (r *fakePostgresRestoreCatalogRows) Close() error {
	r.closed = true
	return r.closeErr
}

type fakePostgresRestoreCatalogQueryer struct {
	rows postgresRestoreCatalogRows
	err error
	called bool
	names []string
}

func (q *fakePostgresRestoreCatalogQueryer) QueryRestoreCatalog(ctx context.Context, names []string) (postgresRestoreCatalogRows, error) {
	q.called = true
	q.names = append([]string(nil), names...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return q.rows, q.err
}

func TestReadPostgresRestoreDatabaseStatesAggregatesCatalogFailures(t *testing.T) {
	queryFailure := errors.New("injected catalog query failure")
	scanFailure := errors.New("injected catalog scan failure")
	iterationFailure := errors.New("injected catalog iteration failure")
	closeFailure := errors.New("injected catalog close failure")
	names := []string{"target", "candidate", "retained"}

	t.Run("query failure", func(t *testing.T) {
		queryer := &fakePostgresRestoreCatalogQueryer{err: queryFailure}
		states, err := readPostgresRestoreDatabaseStates(context.Background(), queryer, names)
		if !errors.Is(err, queryFailure) || states != nil || !queryer.called {
			t.Fatalf("states=%v err=%v called=%t; want nil states and query error", states, err, queryer.called)
		}
	})

	t.Run("scan and close failures", func(t *testing.T) {
		rows := &fakePostgresRestoreCatalogRows{values: []fakePostgresRestoreCatalogRow{{name: "target", owner: "app", allow: true}}, scanErr: scanFailure, closeErr: closeFailure}
		queryer := &fakePostgresRestoreCatalogQueryer{rows: rows}
		states, err := readPostgresRestoreDatabaseStates(context.Background(), queryer, names)
		if !errors.Is(err, scanFailure) || !errors.Is(err, closeFailure) || states != nil || !rows.closed {
			t.Fatalf("states=%v err=%v closed=%t; want both errors, nil states and closed rows", states, err, rows.closed)
		}
	})

	t.Run("iteration and close failures", func(t *testing.T) {
		rows := &fakePostgresRestoreCatalogRows{
			values: []fakePostgresRestoreCatalogRow{{name: "target", owner: "app", allow: true}},
			iterationErr: iterationFailure, closeErr: closeFailure,
		}
		queryer := &fakePostgresRestoreCatalogQueryer{rows: rows}
		states, err := readPostgresRestoreDatabaseStates(context.Background(), queryer, names)
		if !errors.Is(err, iterationFailure) || !errors.Is(err, closeFailure) || states != nil || !rows.closed {
			t.Fatalf("states=%v err=%v closed=%t; want both errors, nil states and closed rows", states, err, rows.closed)
		}
	})

	t.Run("close failure after successful iteration", func(t *testing.T) {
		rows := &fakePostgresRestoreCatalogRows{closeErr: closeFailure}
		queryer := &fakePostgresRestoreCatalogQueryer{rows: rows}
		states, err := readPostgresRestoreDatabaseStates(context.Background(), queryer, names)
		if !errors.Is(err, closeFailure) || states != nil || !rows.closed {
			t.Fatalf("states=%v err=%v closed=%t; want close error and nil states", states, err, rows.closed)
		}
	})

	t.Run("context cancellation before query", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		queryer := &fakePostgresRestoreCatalogQueryer{rows: &fakePostgresRestoreCatalogRows{}}
		states, err := readPostgresRestoreDatabaseStates(ctx, queryer, names)
		if !errors.Is(err, context.Canceled) || states != nil {
			t.Fatalf("states=%v err=%v; want context cancellation and nil states", states, err)
		}
	})

	t.Run("successful full scan", func(t *testing.T) {
		rows := &fakePostgresRestoreCatalogRows{values: []fakePostgresRestoreCatalogRow{
			{name: "target", owner: "app", allow: true},
			{name: "candidate", owner: "app", allow: false},
		}}
		queryer := &fakePostgresRestoreCatalogQueryer{rows: rows}
		states, err := readPostgresRestoreDatabaseStates(context.Background(), queryer, names)
		if err != nil || !rows.closed || len(states) != 2 {
			t.Fatalf("states=%v err=%v closed=%t; want two states and clean close", states, err, rows.closed)
		}
		if states["target"].owner != "app" || !states["target"].allowConnections ||
			states["candidate"].owner != "app" || states["candidate"].allowConnections {
			t.Fatalf("unexpected catalog states: %#v", states)
		}
		if len(queryer.names) != 3 || queryer.names[0] != "target" || queryer.names[2] != "retained" {
			t.Fatalf("catalog names=%v, want requested database order", queryer.names)
		}
	})
}
