package app

import (
	"context"
	"database/sql"
	"fmt"
)

func (s *Store) ListInstances() ([]Instance, error) {
	return s.ListInstancesContext(context.Background())
}

func (s *Store) ListInstancesContext(ctx context.Context) ([]Instance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,machine_code,api_url FROM instances ORDER BY id`)
	if err != nil { return nil, err }
	defer rows.Close()
	var out []Instance
	for rows.Next() {
		var i Instance
		if err := rows.Scan(&i.ID, &i.Name, &i.MachineCode, &i.APIURL); err != nil { return nil, err }
		out = append(out, i)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("遍历实例记录失败: %w", err) }
	return out, nil
}

func (s *Store) CreateInstance(i *Instance) error {
	return s.CreateInstanceContext(context.Background(), i)
}

func (s *Store) CreateInstanceContext(ctx context.Context, i *Instance) error {
	return s.db.QueryRowContext(ctx, `INSERT INTO instances(name,machine_code,api_url) VALUES(?,?,?) RETURNING id`, i.Name, i.MachineCode, i.APIURL).Scan(&i.ID)
}

func (s *Store) DeleteInstance(id int64) error {
	return s.DeleteInstanceContext(context.Background(), id)
}

func (s *Store) DeleteInstanceContext(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM instances WHERE id=?`, id)
	if err != nil { return err }
	affected, err := result.RowsAffected()
	if err != nil { return err }
	if affected == 0 { return sql.ErrNoRows }
	return nil
}
