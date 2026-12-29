package app

import (
	"context"
	"database/sql"
)

func (s *Store) CountUsers() (int, error) {
	return s.CountUsersContext(context.Background())
}

func (s *Store) CountUsersContext(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CountEnabledAdmins() (int, error) {
	return s.CountEnabledAdminsContext(context.Background())
}

func (s *Store) CountEnabledAdminsContext(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users
		WHERE role='admin' AND enabled=TRUE
			AND trim(username) <> '' AND trim(password_hash) <> ''`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, hash, role string) error {
	return s.CreateUserContext(context.Background(), username, hash, role)
}

func (s *Store) CreateUserContext(ctx context.Context, username, hash, role string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES(?,?,?)`, username, hash, role)
	return err
}

func (s *Store) CreateInitialAdmin(username, hash string) error {
	return s.CreateInitialAdminContext(context.Background(), username, hash)
}

func (s *Store) CreateInitialAdminContext(ctx context.Context, username, hash string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO users(username,password_hash,role,must_change_password) VALUES(?,?,'admin',TRUE)`, username, hash)
	return err
}

func (s *Store) UserByUsername(name string) (*User, error) {
	return s.UserByUsernameContext(context.Background(), name)
}

func (s *Store) UserByUsernameContext(ctx context.Context, name string) (*User, error) {
	u := &User{}
	err := s.db.QueryRowContext(ctx, `SELECT id,username,password_hash,role,enabled,auth_version,must_change_password FROM users WHERE username=?`, name).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.AuthVersion, &u.MustChangePassword)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Store) UpdatePassword(id int64, expectedHash, hash string) error {
	return s.UpdatePasswordContext(context.Background(), id, expectedHash, hash)
}

func (s *Store) UpdatePasswordContext(ctx context.Context, id int64, expectedHash, hash string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash=?, must_change_password=FALSE, auth_version=auth_version+1 WHERE id=? AND password_hash=?`, hash, id, expectedHash)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
