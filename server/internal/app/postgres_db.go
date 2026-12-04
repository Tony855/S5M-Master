package app

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// bindPostgres converts database/sql-style '?' parameters to PostgreSQL
// numbered parameters. It ignores question marks inside quoted strings,
// quoted identifiers, dollar-quoted bodies, and SQL comments.
func bindPostgres(query string) string {
	var out strings.Builder
	out.Grow(len(query) + 8)
	next := 1
	for i := 0; i < len(query); {
		switch {
		case query[i] == '\'':
			start := i
			i++
			for i < len(query) {
				if query[i] == '\'' {
					i++
					if i < len(query) && query[i] == '\'' {
						i++
						continue
					}
					break
				}
				if query[i] == '\\' && i+1 < len(query) {
					i += 2
					continue
				}
				i++
			}
			out.WriteString(query[start:i])
		case query[i] == '"':
			start := i
			i++
			for i < len(query) {
				if query[i] == '"' {
					i++
					if i < len(query) && query[i] == '"' {
						i++
						continue
					}
					break
				}
				i++
			}
			out.WriteString(query[start:i])
		case i+1 < len(query) && query[i:i+2] == "--":
			start := i
			for i < len(query) && query[i] != '\n' {
				i++
			}
			out.WriteString(query[start:i])
		case i+1 < len(query) && query[i:i+2] == "/*":
			start := i
			i += 2
			depth := 1
			for i < len(query) && depth > 0 {
				switch {
				case i+1 < len(query) && query[i:i+2] == "/*":
					depth++
					i += 2
				case i+1 < len(query) && query[i:i+2] == "*/":
					depth--
					i += 2
				default:
					i++
				}
			}
			out.WriteString(query[start:i])
		case query[i] == '$':
			// Preserve PostgreSQL dollar-quoted strings (e.g. $$...$$, $tag$...$tag$).
			j := i + 1
			for j < len(query) && (query[j] == '_' || query[j] >= 'a' && query[j] <= 'z' || query[j] >= 'A' && query[j] <= 'Z' || query[j] >= '0' && query[j] <= '9') {
				j++
			}
			if j < len(query) && query[j] == '$' {
				tag := query[i : j+1]
				rel := strings.Index(query[j+1:], tag)
				if rel >= 0 {
					end := j + 1 + rel + len(tag)
					out.WriteString(query[i:end])
					i = end
					continue
				}
			}
			out.WriteByte(query[i])
			i++
		case query[i] == '?':
			out.WriteByte('$')
			out.WriteString(strconv.Itoa(next))
			next++
			i++
		default:
			out.WriteByte(query[i])
			i++
		}
	}
	return out.String()
}

 
// splitPostgresStatements splits a migration script at SQL statement
// boundaries while preserving semicolons inside strings, quoted identifiers,
// dollar-quoted bodies, and SQL comments (including nested block comments).
func splitPostgresStatements(script string) []string {
	var statements []string
	start := 0
	for i := 0; i < len(script); {
		switch {
		case script[i] == '\\'':
			i++
			for i < len(script) {
				if script[i] == '\\\\' && i+1 < len(script) { i += 2; continue }
				if script[i] == '\\'' {
					i++
					if i < len(script) && script[i] == '\\'' { i++; continue }
					break
				}
				i++
			}
		case script[i] == '"':
			i++
			for i < len(script) {
				if script[i] == '"' {
					i++
					if i < len(script) && script[i] == '"' { i++; continue }
					break
				}
				i++
			}
		case i+1 < len(script) && script[i:i+2] == "--":
			for i < len(script) && script[i] != '\\n' { i++ }
		case i+1 < len(script) && script[i:i+2] == "/*":
			i += 2
			depth := 1
			for i < len(script) && depth > 0 {
				switch {
				case i+1 < len(script) && script[i:i+2] == "/*": depth++; i += 2
				case i+1 < len(script) && script[i:i+2] == "*/": depth--; i += 2
				default: i++
				}
			}
		case script[i] == ' for the store and
// management handlers. It uses only database/sql and the pgx stdlib driver.
type postgresDB struct{ *sql.DB }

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
	if err != nil {
		return nil, err
	}
	return &postgresTx{Tx: tx}, nil
}
func (db *postgresDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*postgresTx, error) {
	tx, err := db.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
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
:
			j := i + 1
			for j < len(script) && (script[j] == '_' || script[j] >= 'a' && script[j] <= 'z' || script[j] >= 'A' && script[j] <= 'Z' || script[j] >= '0' && script[j] <= '9') { j++ }
			if j < len(script) && script[j] == ' for the store and
// management handlers. It uses only database/sql and the pgx stdlib driver.
type postgresDB struct{ *sql.DB }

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
	if err != nil {
		return nil, err
	}
	return &postgresTx{Tx: tx}, nil
}
func (db *postgresDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*postgresTx, error) {
	tx, err := db.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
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
 {
				tag := script[i:j+1]
				if rel := strings.Index(script[j+1:], tag); rel >= 0 {
					i = j + 1 + rel + len(tag)
					continue
				}
			}
			i++
		case script[i] == ';':
			if statement := strings.TrimSpace(script[start:i]); statement != "" { statements = append(statements, statement) }
			i++
			start = i
		default:
			i++
		}
	}
	if statement := strings.TrimSpace(script[start:]); statement != "" { statements = append(statements, statement) }
	return statements
}

// postgresDB centralizes PostgreSQL parameter rebinding for the store and
// management handlers. It uses only database/sql and the pgx stdlib driver.
type postgresDB struct{ *sql.DB }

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
	if err != nil {
		return nil, err
	}
	return &postgresTx{Tx: tx}, nil
}
func (db *postgresDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*postgresTx, error) {
	tx, err := db.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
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
