package app

import (
	"context"
	"database/sql"

	"github.com/jmoiron/sqlx"
)

func bindPostgres(query string) string { return sqlx.Rebind(sqlx.DOLLAR, query) }

// postgresDB centralizes sqlx placeholder rebinding. The existing store SQL
// uses database/sql-style '?' placeholders; PostgreSQL requires $1, $2, ....
// Every Store and App query must pass through this wrapper so transactions,
// handlers and background workers behave consistently.
type postgresDB struct{ *sqlx.DB }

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
func (db *postgresDB) Queryx(query string, args ...any) (*sqlx.Rows, error) {
	return db.DB.Queryx(bindPostgres(query), args...)
}
func (db *postgresDB) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	return db.DB.QueryxContext(ctx, bindPostgres(query), args...)
}
func (db *postgresDB) QueryRowx(query string, args ...any) *sqlx.Row {
	return db.DB.QueryRowx(bindPostgres(query), args...)
}
func (db *postgresDB) QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row {
	return db.DB.QueryRowxContext(ctx, bindPostgres(query), args...)
}
func (db *postgresDB) Get(dest any, query string, args ...any) error {
	return db.DB.Get(dest, bindPostgres(query), args...)
}
func (db *postgresDB) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	return db.DB.GetContext(ctx, dest, bindPostgres(query), args...)
}
func (db *postgresDB) Select(dest any, query string, args ...any) error {
	return db.DB.Select(dest, bindPostgres(query), args...)
}
func (db *postgresDB) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	return db.DB.SelectContext(ctx, dest, bindPostgres(query), args...)
}
func (db *postgresDB) Preparex(query string) (*sqlx.Stmt, error) {
	return db.DB.Preparex(bindPostgres(query))
}
func (db *postgresDB) Beginx() (*postgresTx, error) {
	tx, err := db.DB.Beginx()
	if err != nil {
		return nil, err
	}
	return &postgresTx{Tx: tx}, nil
}
func (db *postgresDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*postgresTx, error) {
	tx, err := db.DB.BeginTxx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &postgresTx{Tx: tx}, nil
}

// postgresTx applies the same placeholder conversion inside transactions.
type postgresTx struct{ *sqlx.Tx }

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
func (tx *postgresTx) Queryx(query string, args ...any) (*sqlx.Rows, error) {
	return tx.Tx.Queryx(bindPostgres(query), args...)
}
func (tx *postgresTx) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	return tx.Tx.QueryxContext(ctx, bindPostgres(query), args...)
}
func (tx *postgresTx) QueryRowx(query string, args ...any) *sqlx.Row {
	return tx.Tx.QueryRowx(bindPostgres(query), args...)
}
func (tx *postgresTx) QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row {
	return tx.Tx.QueryRowxContext(ctx, bindPostgres(query), args...)
}
func (tx *postgresTx) Get(dest any, query string, args ...any) error {
	return tx.Tx.Get(dest, bindPostgres(query), args...)
}
func (tx *postgresTx) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	return tx.Tx.GetContext(ctx, dest, bindPostgres(query), args...)
}
func (tx *postgresTx) Select(dest any, query string, args ...any) error {
	return tx.Tx.Select(dest, bindPostgres(query), args...)
}
func (tx *postgresTx) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	return tx.Tx.SelectContext(ctx, dest, bindPostgres(query), args...)
}
func (tx *postgresTx) Preparex(query string) (*sqlx.Stmt, error) {
	return tx.Tx.Preparex(bindPostgres(query))
}
