package app

import "testing"

func TestPostgresPlaceholderRebinding(t *testing.T) {
	query := "UPDATE users SET enabled=? WHERE id=? AND username='?' /* ? */ -- ?\n AND role=?"
	want := "UPDATE users SET enabled=$1 WHERE id=$2 AND username='?' /* ? */ -- ?\n AND role=$3"
	if got := bindPostgres(query); got != want {
		t.Fatalf("bindPostgres() = %q, want %q", got, want)
	}
}

func TestPostgresPlaceholderRebindingPreservesDollarQuotedBodies(t *testing.T) {
	query := "SELECT $$?$$, $tag$?; ?$tag$, ?"
	want := "SELECT $$?$$, $tag$?; ?$tag$, $1"
	if got := bindPostgres(query); got != want {
		t.Fatalf("bindPostgres() = %q, want %q", got, want)
	}
}

func TestSplitPostgresStatementsPreservesQuotedSemicolons(t *testing.T) {
	script := "CREATE TABLE t(v TEXT DEFAULT 'a;b'); SELECT \"x;y\"; SELECT $tag$begin; end$tag$; -- ; ignored" + "\n" + "SELECT 4;"
	got := splitPostgresStatements(script)
	want := []string{"CREATE TABLE t(v TEXT DEFAULT 'a;b')", "SELECT \"x;y\"", "SELECT $tag$begin; end$tag$", "-- ; ignored\nSELECT 4"}
	if len(got) != len(want) { t.Fatalf("splitPostgresStatements() returned %d statements, want %d: %#v", len(got), len(want), got) }
	for i := range want { if got[i] != want[i] { t.Errorf("statement %d = %q, want %q", i, got[i], want[i]) } }
}

func TestSplitPostgresStatementsPreservesNestedComments(t *testing.T) {
	script := "SELECT 1 /* outer ; /* nested ; */ still outer ; */; SELECT 2;"
	got := splitPostgresStatements(script)
	if len(got) != 2 { t.Fatalf("got %d statements, want 2: %#v", len(got), got) }
}
