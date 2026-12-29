package app

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
)

// PostgreSQL catalog access and typed database-state inspection helpers.
// Catalog reads stay side-effect-free; database mutations belong to the recovery coordinator.
type postgresRestoreDatabaseState struct {
	owner            string
	allowConnections bool
}

type postgresRestoreCatalogRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

type postgresRestoreCatalogQueryer interface {
	QueryRestoreCatalog(ctx context.Context, databaseNames []string) (postgresRestoreCatalogRows, error)
}

type postgresRestoreSQLCatalogQueryer struct {
	conn *sql.Conn
}

func (q postgresRestoreSQLCatalogQueryer) QueryRestoreCatalog(ctx context.Context, databaseNames []string) (postgresRestoreCatalogRows, error) {
	rows, err := q.conn.QueryContext(ctx, `
		SELECT d.datname, r.rolname, d.datallowconn
		FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba
		WHERE d.datname = ANY($1::text[])
	`, pqTextArray(databaseNames))
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// readPostgresRestoreDatabaseStates keeps the catalog query/iteration boundary
// injectable so driver failures can be tested without changing PostgreSQL
// system-catalog permissions in the CI database.
func readPostgresRestoreDatabaseStates(
	ctx context.Context,
	queryer postgresRestoreCatalogQueryer,
	databaseNames []string,
) (map[string]postgresRestoreDatabaseState, error) {
	rows, err := queryer.QueryRestoreCatalog(ctx, databaseNames)
	if err != nil {
		return nil, fmt.Errorf("核验 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
	}
	if rows == nil {
		return nil, errors.New("核验 PostgreSQL 恢复数据库目录失败，拒绝启动: query returned nil rows")
	}
	states := make(map[string]postgresRestoreDatabaseState, len(databaseNames))
	for rows.Next() {
		var name, owner string
		var allow bool
		if err := rows.Scan(&name, &owner, &allow); err != nil {
			scanErr := fmt.Errorf("读取 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
			if closeErr := rows.Close(); closeErr != nil {
				scanErr = errors.Join(scanErr, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败: %w", closeErr))
			}
			return nil, scanErr
		}
		states[name] = postgresRestoreDatabaseState{owner: owner, allowConnections: allow}
	}
	if err := rows.Err(); err != nil {
		iterationErr := fmt.Errorf("遍历 PostgreSQL 恢复数据库目录失败，拒绝启动: %w", err)
		if closeErr := rows.Close(); closeErr != nil {
			iterationErr = errors.Join(iterationErr, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败: %w", closeErr))
		}
		return nil, iterationErr
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("关闭 PostgreSQL 恢复数据库目录结果失败，拒绝启动: %w", err)
	}
	return states, nil
}


// inspectPendingPostgresRestoreJournal checks a pending operation against the
// PostgreSQL catalog under the same advisory lock used by online restore.
// It only renames databases for narrowly recognized states, never drops any
// database, and leaves every ambiguous state fail-closed.
func isCompletedPostgresRestoreCatalogState(journal postgresRestoreJournal, states map[string]postgresRestoreDatabaseState) bool {
	if journal.Stage != "store_reopened" {
		return false
	}
	target, targetExists := states[journal.TargetDatabase]
	retained, retainedExists := states[journal.RetainedDatabase]
	_, candidateExists := states[journal.CandidateDatabase]
	return targetExists && target.owner == journal.AppUsername && target.allowConnections &&
		retainedExists && retained.owner == journal.AppUsername && !candidateExists
}

type pqTextArray []string

func (a pqTextArray) Value() (driver.Value, error) {
	values := make([]string, len(a))
	for i, value := range a {
		values[i] = "\"" + strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), "\"", "\\\"") + "\""
	}
	return "{" + strings.Join(values, ",") + "}", nil
}

func describeRestoreDatabaseState(states map[string]postgresRestoreDatabaseState, name string) string {
	state, ok := states[name]
	if !ok { return name + ":不存在" }
	return fmt.Sprintf("%s:存在(owner=%s,allow_connections=%t)", name, state.owner, state.allowConnections)
}


