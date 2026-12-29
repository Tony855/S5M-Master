package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s *Store) ListMachineProxyModes() (map[string]string, error) {
	return s.ListMachineProxyModesContext(context.Background())
}

func (s *Store) ListMachineProxyModesContext(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT substr(credentials.key, 15),
		       COALESCE(machine_modes.routing_mode, 'rule')
		  FROM settings AS credentials
		  LEFT JOIN machine_proxy_settings AS machine_modes
		    ON machine_modes.machine_code = substr(credentials.key, 15)
		 WHERE substr(credentials.key, 1, 14) = 'agent_machine_'
		   AND trim(credentials.value) <> ''
		   AND substr(credentials.key, 15) <> '__GLOBAL__'
		 ORDER BY substr(credentials.key, 15)
	`)
	if err != nil { return nil, err }
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var code, mode string
		if err := rows.Scan(&code, &mode); err != nil { return nil, err }
		out[code] = mode
	}
	if err := rows.Err(); err != nil { return nil, err }
	return out, nil
}

func (s *Store) GetMachineProxyMode(machineCode string) (string, error) {
	return s.GetMachineProxyModeContext(context.Background(), machineCode)
}

func (s *Store) GetMachineProxyModeContext(ctx context.Context, machineCode string) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx, `SELECT routing_mode FROM machine_proxy_settings WHERE machine_code=?`, strings.TrimSpace(machineCode)).Scan(&mode)
	if err == sql.ErrNoRows { return "rule", nil }
	if err != nil { return "", err }
	return mode, nil
}

func (s *Store) SetMachineProxyMode(machineCode, mode string) error {
	return s.SetMachineProxyModeContext(context.Background(), machineCode, mode)
}

func (s *Store) SetMachineProxyModeContext(ctx context.Context, machineCode, mode string) error {
	machineCode = strings.TrimSpace(machineCode)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if machineCode == "" || machineCode == "__GLOBAL__" { return fmt.Errorf("机器码无效") }
	switch mode {
	case "global", "split", "rule", "return", "game":
	default:
		return fmt.Errorf("代理模式无效")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO machine_proxy_settings(machine_code,routing_mode,updated_at) VALUES(?,?,?)
		ON CONFLICT(machine_code) DO UPDATE SET routing_mode=excluded.routing_mode,updated_at=excluded.updated_at`, machineCode, mode, time.Now().Format(time.RFC3339))
	return err
}
