package app

import "testing"

func TestPostgresPlaceholderRebinding(t *testing.T) {
	query := "UPDATE users SET enabled=? WHERE id=? AND username=?"
	want := "UPDATE users SET enabled=$1 WHERE id=$2 AND username=$3"
	if got := bindPostgres(query); got != want {
		t.Fatalf("bindPostgres() = %q, want %q", got, want)
	}
}
