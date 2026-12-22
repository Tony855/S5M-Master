package app

import (
	"context"
	"database/sql"

	pgdialect "s5m-server/internal/persistence/postgres"
		)

// bindPostgres converts database/sql-style '?' parameters to PostgreSQL
// numbered parameters. It ignores question marks inside quoted strings,
// quoted identifiers, dollar-quoted bodies, and SQL comments.


func (db *postgresDB) Exec(query string, args ...any) (sql.Result, error) {
	return db.DB.Exec(bindPostgres(query), args...)
}
func (db *postgresDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.DB.ExecContext(ctx, bindPostgres(query), args...)
}
func (db *postgresDB) Query(query string, args ...any) (*sql.Rows, error) {
	return db.DB.Query(bindPostgres(query), args...)
}
func (db *postgresDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.DB.QueryContext(ctx, bindPostgres(query), args...)
}
func (db *postgresDB) QueryRow(query string, args ...any) *sql.Row {
	return db.DB.QueryRow(bindPostgres(query), args...)
}
func (db *postgresDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.DB.QueryRowContext(ctx, bindPostgres(query), args...)
}
func (db *postgresDB) Prepare(query string) (*sql.Stmt, error) {
	return db.DB.Prepare(bindPostgres(query))
}
func (db *postgresDB) Beginx() (*postgresTx, error) {
	tx, err := db.DB.Begin()
	if err != nil { return nil, err }
	return &postgresTx{Tx: tx}, nil
}
func (db *postgresDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*postgresTx, error) {
	tx, err := db.DB.BeginTx(ctx, opts)
	if err != nil { return nil, err }
	return &postgresTx{Tx: tx}, nil
}

// postgresTx applies identical parameter rebinding inside transactions.
type postgresTx struct{ *sql.Tx }

func (tx *postgresTx) Exec(query string, args ...any) (sql.Result, error) {
	return tx.Tx.Exec(bindPostgres(query), args...)
}
func (tx *postgresTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return tx.Tx.ExecContext(ctx, bindPostgres(query), args...)
}
func (tx *postgresTx) Query(query string, args ...any) (*sql.Rows, error) {
	return tx.Tx.Query(bindPostgres(query), args...)
}
func (tx *postgresTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return tx.Tx.QueryContext(ctx, bindPostgres(query), args...)
}
func (tx *postgresTx) QueryRow(query string, args ...any) *sql.Row {
	return tx.Tx.QueryRow(bindPostgres(query), args...)
}
func (tx *postgresTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.Tx.QueryRowContext(ctx, bindPostgres(query), args...)
}
func (tx *postgresTx) Prepare(query string) (*sql.Stmt, error) {
	return tx.Tx.Prepare(bindPostgres(query))
}
func bindPostgres(query string) string { return pgdialect.BindQuery(query) }
func splitPostgresStatements(script string) []string { return pgdialect.SplitStatements(script) }

