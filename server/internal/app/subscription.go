package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const agentSubscriptionTokenPrefix = "s5m-sub"

var agentSubscriptionMachineCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const agentSubscriptionTokenPrefix = "s5m-sub"

)
var errInvalidAgentSubscriptionToken = errors.New("订阅凭据无效")

// RotateAgentSubscriptionToken stores only a digest. The credential row is
// locked before the stable identity, matching Agent revocation/grant lock order.
func (s *Store) RotateAgentSubscriptionToken(ctx context.Context, machineCode, tokenHash string) error {
	machineCode = strings.TrimSpace(machineCode)
	if !agentSubscriptionMachineCodePattern.MatchString(machineCode) || len(tokenHash) != 64 {
		return fmt.Errorf("订阅凭据参数无效")
	}
	if _, err := hex.DecodeString(tokenHash); err != nil {
		return fmt.Errorf("订阅凭据摘要无效")
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("启动订阅凭据事务失败: %w", err)
	}
	defer tx.Rollback()

	var credential, globalToken string
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key = ? FOR UPDATE`, "agent_machine_"+machineCode).Scan(&credential); err != nil {
		return fmt.Errorf("Agent 未授权或已撤销")
	}
	if strings.TrimSpace(credential) == "" {
		return fmt.Errorf("Agent 未授权或已撤销")
	}
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key = 'agent_token' FOR SHARE`).Scan(&globalToken); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("读取 Agent 全局凭据失败: %w", err)
	}
	if credential == globalToken {
		return fmt.Errorf("Agent 未授权或已撤销")
	}
	var agentID string
	if err := tx.QueryRow(`SELECT agent_id::text FROM agent_identities WHERE machine_code = ? AND registered_at IS NOT NULL FOR UPDATE`, machineCode).Scan(&agentID); err != nil {
		return fmt.Errorf("Agent 尚未完成注册")
	}
	if _, err := tx.Exec(`
		INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = EXCLUDED.value
	`, "agent_subscription_token_hash_"+machineCode, tokenHash); err != nil {
		return fmt.Errorf("保存设备订阅凭据失败: %w", err)
	}
	return tx.Commit()
}

// ListAgentSubscriptionProxies validates the bearer token and snapshots active
// grants while holding the stable identity against concurrent grant changes.
func (s *Store) ListAgentSubscriptionProxies(ctx context.Context, machineCode, tokenHash string) ([]Proxy, error) {
	machineCode = strings.TrimSpace(machineCode)
	if !agentSubscriptionMachineCodePattern.MatchString(machineCode) || len(tokenHash) != 64 {
		return nil, errInvalidAgentSubscriptionToken
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var credential, globalToken string
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key = ? FOR SHARE`, "agent_machine_"+machineCode).Scan(&credential); err != nil {
		return nil, errInvalidAgentSubscriptionToken
	}
	if strings.TrimSpace(credential) == "" {
		return nil, fmt.Errorf("订阅凭据无效")
	}
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key = 'agent_token' FOR SHARE`).Scan(&globalToken); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("读取 Agent 全局凭据失败: %w", err)
	}
	if credential == globalToken {
		return nil, fmt.Errorf("订阅凭据无效")
	}
	var agentID string
	if err := tx.QueryRow(`
		SELECT agent_id::text FROM agent_identities
		 WHERE machine_code = ? AND registered_at IS NOT NULL
		 FOR SHARE
	`, machineCode).Scan(&agentID); err != nil {
		return nil, fmt.Errorf("订阅凭据无效")
	}
	var savedHash string
	if err := tx.QueryRow(`SELECT value FROM settings WHERE key = ? FOR SHARE`, "agent_subscription_token_hash_"+machineCode).Scan(&savedHash); err != nil {
		return nil, fmt.Errorf("订阅凭据无效")
	}
	if len(savedHash) != len(tokenHash) || subtle.ConstantTimeCompare([]byte(savedHash), []byte(tokenHash)) != 1 {
		return nil, fmt.Errorf("订阅凭据无效")
	}

	// Keep the binding/identity locks until the authorized proxy rows have been
	// read. A concurrent Agent revoke or grant replacement must serialize after
	// this response snapshot rather than slipping between token validation and
	// proxy enumeration.
	rows, err := tx.Query(`
		SELECT p.id,p.name,p.mode,p.type,p.server,p.port,p.source_cidr,p.machine_code,p.config_json,p.enabled
		  FROM proxy_agent_bindings b
		  JOIN proxies p ON p.id = b.proxy_id
		 WHERE b.agent_id = ?::uuid AND b.state = 'active' AND p.enabled = TRUE
		 ORDER BY p.id
	`, agentID)
	if err != nil {
		return nil, fmt.Errorf("读取设备代理授权失败: %w", err)
	}
	proxies := make([]Proxy, 0)
	for rows.Next() {
		var p Proxy
		var extra string
		var enabled bool
		if err := rows.Scan(&p.ID, &p.Name, &p.Mode, &p.Type, &p.Server, &p.Port, &p.SourceCIDR, &p.MachineCode, &extra, &enabled); err != nil {
			_ = rows.Close()
			return nil, err
		}
		p.Enabled = enabled
		p.Extra = make(map[string]any)
		if err := json.Unmarshal([]byte(extra), &p.Extra); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("解析代理 %d 的扩展配置失败: %w", p.ID, err)
		}
		if p.Extra == nil {
			p.Extra = make(map[string]any)
		}
		proxies = append(proxies, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return proxies, nil
}

func (a *App) handleRotateAgentSubscriptionToken(w http.ResponseWriter, r *http.Request) {
	machineCode := strings.TrimSpace(r.PathValue("code"))
	if !agentSubscriptionMachineCodePattern.MatchString(machineCode) {
		writeErr(w, http.StatusBadRequest, "机器码格式无效")
		return
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		writeErr(w, http.StatusInternalServerError, "生成订阅凭据失败")
		return
	}
	token := agentSubscriptionTokenPrefix + "." + machineCode + "." + hex.EncodeToString(random)
	sum := sha256.Sum256([]byte(token))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := a.store.RotateAgentSubscriptionToken(ctx, machineCode, hex.EncodeToString(sum[:])); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"machine_code": machineCode, "token": token})
}

func (a *App) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != agentSubscriptionTokenPrefix ||
		!agentSubscriptionMachineCodePattern.MatchString(parts[1]) || len(parts[2]) != 64 {
		http.Error(w, "无效订阅凭据", http.StatusForbidden)
		return
	}
	if _, err := hex.DecodeString(parts[2]); err != nil {
		http.Error(w, "无效订阅凭据", http.StatusForbidden)
		return
	}
	sum := sha256.Sum256([]byte(token))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	proxies, err := a.store.ListAgentSubscriptionProxies(ctx, parts[1], hex.EncodeToString(sum[:]))
	if err != nil {
		if errors.Is(err, errInvalidAgentSubscriptionToken) {
			http.Error(w, "无效订阅凭据", http.StatusForbidden)
		} else {
			http.Error(w, "读取订阅信息失败", http.StatusInternalServerError)
		}
		return
	}
	outs := make([]proxyOut, 0, len(proxies))
	for _, p := range proxies {
		if !p.Enabled || p.Mode == "direct" || p.Mode == "reject" {
			continue
		}
		ex := make(map[string]any)
		for k, v := range p.Extra {
			switch k {
			case "name", "type", "server", "port":
				continue
			}
			ex[k] = v
		}
		outs = append(outs, proxyOut{Name: p.Name, Type: p.Type, Server: p.Server, Port: p.Port, Extra: ex})
	}
	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	if err := yaml.NewEncoder(w).Encode(map[string]any{"proxies": outs, "rules": []string{"MATCH,DIRECT"}}); err != nil {
		return
	}
}
