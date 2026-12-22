package postgres

import (
	"strings"
	"testing"
)

func TestOpenRequiresDatabaseURL(t *testing.T) {
	t.Setenv("S5M_TEST_DATABASE_URL", "")
	_, err := Open("")
	if err == nil || !strings.Contains(err.Error(), "S5M_DATABASE_URL 未配置") {
		t.Fatalf("expected missing database URL error, got %v", err)
	}
}

func TestOpenRejectsNonPostgresURLOutsideTestMode(t *testing.T) {
	t.Setenv("S5M_TEST_DATABASE_URL", "")
	_, err := Open("file:test.db")
	if err == nil || !strings.Contains(err.Error(), "必须是 PostgreSQL URL") {
		t.Fatalf("expected PostgreSQL-only error, got %v", err)
	}
}
