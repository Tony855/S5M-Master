package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	postgresstore "s5m-server/internal/persistence/postgres"
)

const databaseProductIdentity = postgresstore.DatabaseProductIdentity

// TemplateProfiles exposes the PostgreSQL repository for template lifecycle and binding operations.
func (s *Store) TemplateProfiles() *postgresstore.TemplateProfileRepository {
	return postgresstore.NewTemplateProfileRepository(s.db.DB)
}

func OpenStore(databaseURL string) (*Store, error) {
	rawDB, err := postgresstore.Open(databaseURL)
	if err != nil {
		return nil, err
	}
	s := &Store{db: &postgresDB{DB: rawDB}}
	if err := s.initializeSettings(); err != nil {
		_ = rawDB.Close()
		return nil, fmt.Errorf("初始化数据库设置失败: %w", err)
	}
	return s, nil
}

func (s *Store) validateProductIdentity() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return postgresstore.ValidateProductIdentity(ctx, s.db.DB)
}

func (s *Store) migrate() error {
	return postgresstore.Migrate(s.db.DB)
}

func (s *Store) initializeSettings() error {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Errorf("生成 Agent 注册密钥失败: %w", err)
	}
	token := fmt.Sprintf("s5m-%x", buf)
	if _, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES('agent_token',?)
		ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value
		WHERE BTRIM(settings.value) = ''`, token); err != nil {
		return fmt.Errorf("保存 Agent 注册密钥失败: %w", err)
	}
	var savedToken string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key='agent_token'`).Scan(&savedToken); err != nil {
		return fmt.Errorf("验证 Agent 注册密钥失败: %w", err)
	}
	if strings.TrimSpace(savedToken) == "" {
		return fmt.Errorf("Agent 注册密钥初始化后仍为空")
	}
	return nil
}
