package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"s5m-server/migrations"
)

const DatabaseProductIdentity = "s5m_master"

const databaseProductIdentity = DatabaseProductIdentity

func Open(databaseURL string) (*sql.DB, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, fmt.Errorf("S5M_DATABASE_URL 未配置；PostgreSQL 是唯一支持的数据库")
	}
	if !strings.HasPrefix(databaseURL, "postgres://") && !strings.HasPrefix(databaseURL, "postgresql://") {
		testURL := strings.TrimSpace(os.Getenv("S5M_TEST_DATABASE_URL"))
		if testURL == "" {
			return nil, fmt.Errorf("S5M_DATABASE_URL 必须是 PostgreSQL URL")
		}
		hash := sha256.Sum256([]byte(databaseURL))
		testDatabase := "s5m_test_" + hex.EncodeToString(hash[:8])
		admin, err := sql.Open("pgx", testURL)
		if err != nil {
			return nil, fmt.Errorf("打开 PostgreSQL 测试数据库失败: %w", err)
		}
		defer admin.Close()
		if err := admin.Ping(); err != nil {
			return nil, fmt.Errorf("连接 PostgreSQL 测试数据库失败: %w", err)
		}
		var exists bool
		if err := admin.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", testDatabase).Scan(&exists); err != nil {
			return nil, fmt.Errorf("检查隔离 PostgreSQL 测试数据库失败: %w", err)
		}
		appTestURL := strings.TrimSpace(os.Getenv("S5M_TEST_APP_DATABASE_URL"))
		if appTestURL == "" {
			appTestURL = testURL
		}
		adminURL, err := url.Parse(testURL)
		if err != nil {
			return nil, fmt.Errorf("S5M_TEST_DATABASE_URL 无效: %w", err)
		}
		appURL, err := url.Parse(appTestURL)
		if err != nil || appURL.User == nil || appURL.User.Username() == "" || appURL.Host != adminURL.Host {
			return nil, fmt.Errorf("S5M_TEST_APP_DATABASE_URL 必须使用同一 PostgreSQL 实例上的有效应用账号 URL")
		}
		appUser := appURL.User.Username()
		if !exists {
			quoteIdentifier := func(value string) string {
				return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
			}
			statement := "CREATE DATABASE " + quoteIdentifier(testDatabase) + " OWNER " + quoteIdentifier(appUser)
			if _, err := admin.Exec(statement); err != nil {
				return nil, fmt.Errorf("创建应用账号所有的隔离 PostgreSQL 测试数据库失败: %w", err)
			}
		}
		appURL.Path = "/" + testDatabase
		query := appURL.Query()
		query.Del("search_path")
		appURL.RawQuery = query.Encode()
		databaseURL = appURL.String()
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("打开 PostgreSQL 数据库失败: %w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = db.PingContext(pingCtx)
	pingCancel()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接 PostgreSQL 数据库失败: %w", err)
	}
	if err := migrate(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("执行 PostgreSQL 数据库迁移失败: %w", err)
	}
	identityCtx, identityCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = validateProductIdentity(identityCtx, db)
	identityCancel()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("PostgreSQL 数据库产品身份验证失败: %w", err)
	}
	return db, nil
}

func Migrate(db *sql.DB) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return migrate(ctx, db)
}

func validateProductIdentity(ctx context.Context, db *sql.DB) error {
	var identity string
	if err := db.QueryRowContext(ctx, "SELECT product_id FROM s5m_product_identity WHERE singleton=TRUE").Scan(&identity); err != nil {
		return fmt.Errorf("读取数据库产品身份失败: %w", err)
	}
	if identity != databaseProductIdentity {
		return fmt.Errorf("数据库产品身份不匹配：期望 %s，实际 %s", databaseProductIdentity, identity)
	}
	return nil
}

func ValidateProductIdentity(ctx context.Context, db *sql.DB) error {
	return validateProductIdentity(ctx, db)
}

func migrate(parent context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("获取 PostgreSQL 迁移连接失败: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(741236987)"); err != nil {
		return fmt.Errorf("获取 PostgreSQL Schema 迁移锁失败: %w", err)
	}
	defer func() {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer unlockCancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock(741236987)")
	}()

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version BIGINT PRIMARY KEY,
			checksum TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`); err != nil {
		return fmt.Errorf("创建 PostgreSQL 迁移版本表失败: %w", err)
	}

	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return fmt.Errorf("读取 PostgreSQL 迁移列表失败: %w", err)
	}
	sort.Strings(files)
	seenVersions := make(map[int64]string, len(files))
	for _, file := range files {
		prefix := strings.SplitN(file, "_", 2)[0]
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || version < 1 {
			return fmt.Errorf("无效的 PostgreSQL 迁移文件名: %s", file)
		}
		if previous, exists := seenVersions[version]; exists {
			return fmt.Errorf("重复的 PostgreSQL 迁移版本 %d: %s 与 %s", version, previous, file)
		}
		seenVersions[version] = file
	}
	appliedRows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return fmt.Errorf("读取 PostgreSQL 已应用迁移历史失败: %w", err)
	}
	var appliedVersions []int64
	for appliedRows.Next() {
		var version int64
		if err := appliedRows.Scan(&version); err != nil {
			_ = appliedRows.Close()
			return fmt.Errorf("读取 PostgreSQL 已应用迁移版本失败: %w", err)
		}
		appliedVersions = append(appliedVersions, version)
	}
	if err := appliedRows.Err(); err != nil {
		_ = appliedRows.Close()
		return fmt.Errorf("遍历 PostgreSQL 已应用迁移历史失败: %w", err)
	}
	if err := appliedRows.Close(); err != nil {
		return fmt.Errorf("关闭 PostgreSQL 迁移历史结果失败: %w", err)
	}
	for _, version := range appliedVersions {
		if _, exists := seenVersions[version]; !exists {
			return fmt.Errorf("PostgreSQL 迁移历史包含仓库中已不存在的版本 %d", version)
		}
	}

	for _, file := range files {
		prefix := strings.SplitN(file, "_", 2)[0]
		version, _ := strconv.ParseInt(prefix, 10, 64)
		migrationSQL, err := fs.ReadFile(migrations.FS, file)
		if err != nil {
			return fmt.Errorf("读取 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
		digest := sha256.Sum256(migrationSQL)
		checksum := hex.EncodeToString(digest[:])
		var appliedChecksum string
		err = conn.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=$1", version).Scan(&appliedChecksum)
		if err == nil {
			if appliedChecksum != checksum {
				return fmt.Errorf("PostgreSQL 迁移 %d 内容校验失败：已应用迁移文件不可修改", version)
			}
			continue
		}
		if err != sql.ErrNoRows {
			return fmt.Errorf("检查 PostgreSQL 迁移版本 %d 失败: %w", version, err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("启动 PostgreSQL 迁移 %s 事务失败: %w", file, err)
		}
		for _, statement := range SplitStatements(string(migrationSQL)) {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("执行 PostgreSQL 迁移 %s 失败: %w", file, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,checksum) VALUES($1,$2)", version, checksum); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("记录 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("提交 PostgreSQL 迁移 %s 失败: %w", file, err)
		}
	}
	return nil
}
