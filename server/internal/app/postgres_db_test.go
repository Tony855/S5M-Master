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
