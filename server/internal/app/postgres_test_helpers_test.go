package app

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// openTestStore registers per-test cleanup for the isolated PostgreSQL database
// created by OpenStore when it receives a filesystem-style test identifier.
// The runner only points S5M_TEST_DATABASE_URL at a disposable PostgreSQL
// cluster/database; production PostgreSQL URLs are never dropped here.
func openTestStore(tb testing.TB, databaseURL string) (*Store, error) {
	tb.Helper()
	store, err := OpenStore(databaseURL)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(databaseURL, "postgres://") || strings.HasPrefix(databaseURL, "postgresql://") {
		return store, nil
	}

	var databaseName string
	if err := store.db.QueryRow("SELECT current_database()").Scan(&databaseName); err != nil {
		_ = store.db.Close()
		return nil, fmt.Errorf("读取隔离测试数据库名称失败: %w", err)
	}
	if !strings.HasPrefix(databaseName, "s5m_test_") {
		_ = store.db.Close()
		return nil, fmt.Errorf("拒绝注册非隔离测试数据库清理: %q", databaseName)
	}

	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	if adminURL == "" {
		_ = store.db.Close()
		return nil, fmt.Errorf("S5M_TEST_DATABASE_URL 未配置，无法安全清理隔离测试数据库")
	}

	tb.Cleanup(func() {
		closeErr := store.db.Close()
		admin, openErr := sql.Open("pgx", adminURL)
		if openErr != nil {
			tb.Errorf("打开 PostgreSQL 测试管理连接以清理 %s 失败: %v", databaseName, openErr)
			return
		}
		defer admin.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		quotedName := "\"" + strings.ReplaceAll(databaseName, "\"", "\"\"") + "\""
		if _, dropErr := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+quotedName+" WITH (FORCE)"); dropErr != nil {
			tb.Errorf("删除隔离 PostgreSQL 测试数据库 %s 失败: %v", databaseName, dropErr)
		}
		if closeErr != nil {
			tb.Errorf("关闭隔离 PostgreSQL 测试数据库 %s 连接池失败: %v", databaseName, closeErr)
		}
	})
	return store, nil
}

func TestOpenTestStoreRemovesDatabaseAtTestCleanup(t *testing.T) {
	adminURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
	if adminURL == "" {
		t.Skip("requires disposable PostgreSQL test database")
	}
	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatalf("open PostgreSQL test admin connection: %v", err)
	}
	defer admin.Close()

	var databaseName string
	if !t.Run("isolated_database_lifecycle", func(t *testing.T) {
		store, err := openTestStore(t, t.TempDir())
		if err != nil {
			t.Fatalf("open isolated test store: %v", err)
		}
		if err := store.db.QueryRow("SELECT current_database()").Scan(&databaseName); err != nil {
			t.Fatalf("read isolated database name: %v", err)
		}
	}) {
		t.Fatal("isolated database lifecycle subtest failed")
	}
	if !strings.HasPrefix(databaseName, "s5m_test_") {
		t.Fatalf("unexpected isolated database name %q", databaseName)
	}
	var exists bool
	if err := admin.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", databaseName).Scan(&exists); err != nil {
		t.Fatalf("verify isolated database cleanup: %v", err)
	}
	if exists {
		t.Fatalf("isolated PostgreSQL test database %s still exists after test cleanup", databaseName)
	}
}
