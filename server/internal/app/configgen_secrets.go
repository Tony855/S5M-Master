package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
)

func (a *App) getOrCreateMihomoSecret(key string) (string, error) {
	return a.getOrCreateMihomoSecretContext(context.Background(), key)
}

// getOrCreateMihomoSecretContext keeps setting reads and creation cancellable.
func (a *App) getOrCreateMihomoSecretContext(ctx context.Context, key string) (string, error) {
	settings, err := a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("读取 Mihomo 密钥失败: %w", err)
	}
	if secret := strings.TrimSpace(settings[key]); secret != "" {
		return secret, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成 Mihomo 随机密钥失败: %w", err)
	}
	secret := hex.EncodeToString(buf)
	created, err := a.store.CreateSettingIfAbsentContext(ctx, key, secret)
	if err != nil {
		return "", fmt.Errorf("保存 Mihomo 密钥失败: %w", err)
	}
	if created {
		return secret, nil
	}
	settings, err = a.store.GetSettingsContext(ctx)
	if err != nil {
		return "", fmt.Errorf("回读 Mihomo 密钥失败: %w", err)
	}
	if secret = strings.TrimSpace(settings[key]); secret == "" {
		return "", fmt.Errorf("Mihomo 密钥保存后仍不存在")
	}
	return secret, nil
}
