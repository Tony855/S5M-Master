package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"s5m-server/internal/agent"
)

var errAgentCredentialLookupUnavailable = errors.New("Agent credential lookup unavailable")

func validateAgentRegistrationInput(machineCode, secret string) (string, string, string) {
	return agent.ValidateRegistrationInput(machineCode, secret)
}

func constantTimeSecretEqual(left, right string) bool {
	return agent.ConstantTimeSecretEqual(left, right)
}

func (a *App) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	clientKey := "agent-register:" + loginClientKey(r)
	if allowed, retryAfter := agentRegistrationLimiter.allowWithLimit(clientKey, time.Now(), agentRegistrationAttemptLimit); !allowed {
		seconds := int(math.Ceil(retryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeErr(w, http.StatusTooManyRequests, "Agent 注册请求过于频繁，请稍后重试")
		return
	}
	var in struct {
		MachineCode string `json:"machine_code"`
		Secret      string `json:"secret"`
	}
	if err := decodeLimited(r, 8<<10, "8 KiB", &in); err != nil {
		writeErr(w, decodeErrorStatus(err), "参数错误")
		return
	}
	var validationError string
	in.MachineCode, in.Secret, validationError = validateAgentRegistrationInput(in.MachineCode, in.Secret)
	if validationError != "" {
		writeErr(w, http.StatusBadRequest, validationError)
		return
	}
	// Serialize registration with dedicated-token allocation and revocation.
	// Otherwise a registration racing with deletion could receive a freshly
	// minted JWT for a credential that was revoked while the request was in flight.
	unlockToken, ok := lockRequestContext(w, r, &agentTokenGenerateMu, "等待 Agent Token 锁超时")
	if !ok { return }
	defer unlockToken()

	settings, err := a.store.GetSettingsContext(r.Context())
	if err != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusInternalServerError, "读取 Agent 注册配置失败")
		return
	}
	expectedSecret := settings["agent_token"]
	if expectedSecret == "" {
		writeErr(w, 500, "主控台未初始化全局 Token")
		return
	}

	// 只允许预先分配的专属 Token 注册对应机器码。
	machineToken := settings["agent_machine_"+in.MachineCode]
	if strings.TrimSpace(machineToken) == "" ||
		constantTimeSecretEqual(machineToken, expectedSecret) ||
		constantTimeSecretEqual(in.Secret, expectedSecret) ||
		!constantTimeSecretEqual(in.Secret, machineToken) {
		writeErr(w, 403, "机器码或专属 Token 不匹配")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := a.store.CompleteAgentRegistration(ctx, in.MachineCode, in.Secret); err != nil {
		if errors.Is(err, ErrAgentRegistrationCredentialInvalid) {
			writeErr(w, http.StatusForbidden, "机器码或专属 Token 不匹配")
		} else {
			writeErr(w, http.StatusInternalServerError, "持久化 Agent 注册状态失败")
		}
		return
	}

	token, err := agent.SignBearerToken(in.MachineCode, machineToken, a.jwtKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 Agent 注册凭证失败")
		return
	}
	writeJSON(w, 200, map[string]string{"message": "注册成功", "token": token})
	// Token allocation is not registration. Publish only after registered_at has
	// committed so the controller reloads the authoritative registration state.
	a.publishBrowserEvent(map[string]any{
		"type": "agent.binding.updated", "machine_code": in.MachineCode,
		"authorized": true, "registered": true, "token_configured": true, "at": time.Now().Unix(),
	})
}

func (a *App) handleAgentConfig(w http.ResponseWriter, r *http.Request) {
	machineCode, authErr := a.agentMachineFromRequest(r)
	if authErr != nil {
		status := http.StatusUnauthorized
		if strings.HasPrefix(authErr.Error(), "读取 Agent 授权失败:") {
			status = http.StatusInternalServerError
		}
		writeErr(w, status, authErr.Error())
		return
	}

	// Serialize this node's config fetch with revocation, without blocking
	// unrelated Agents on the process-wide session mutex during database work.
	unlockNode, lockErr := a.lockAgentWSCommandContext(r.Context(), machineCode)
	if lockErr != nil {
		if r.Context().Err() != nil { return }
		writeErr(w, http.StatusRequestTimeout, "等待 Agent 命令锁超时")
		return
	}
	defer unlockNode()
	currentCode, currentAuthErr := a.agentMachineFromRequest(r)
	if currentAuthErr != nil || currentCode != machineCode {
		writeErr(w, http.StatusUnauthorized, "Agent 授权已失效")
		return
	}

	now := fmt.Sprintf("%d", time.Now().Unix())
	if err := a.store.UpdateSettingsContext(r.Context(), map[string]string{
		"agent_lastseen_" + machineCode: now,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新设备心跳失败")
		return
	}

	nodeConfig, err := a.store.GetNodeConfigContext(r.Context(), machineCode)
	if err != nil {
		slog.Error("读取节点配置失败", "machine_code", machineCode, "error", err)
		writeErr(w, http.StatusInternalServerError, "读取节点配置失败")
		return
	}
	yml := ""
	if nodeConfig != nil {
		// Preserve exact stored bytes so the optimistic compare matches the DB snapshot.
		yml = nodeConfig.YAML
	}
	if strings.TrimSpace(yml) == "" {
		yml, err = a.BuildConfigForMachineContext(r.Context(), machineCode)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "生成节点配置失败: "+err.Error())
			return
		}
	}
	// Normalize legacy node YAML before delivery so no explicit proxy listener is exposed.
	normalized, normalizeErr := normalizeAgentProxyConfig(yml)
	if normalizeErr != nil {
		writeErr(w, http.StatusInternalServerError, "透明代理配置校正失败")
		return
	}
	if normalized != yml {
		updated, saveErr := a.store.SaveNodeConfigIfUnchangedContext(r.Context(), machineCode, yml, normalized)
		if saveErr != nil {
			writeErr(w, http.StatusInternalServerError, "保存校正后的节点配置失败")
			return
		}
		if updated {
			yml = normalized
		} else {
			// Do not send a stale config after a concurrent manual save.
			latest, readErr := a.store.GetNodeConfigContext(r.Context(), machineCode)
			if readErr != nil || latest == nil {
				writeErr(w, http.StatusInternalServerError, "重新读取并发更新后的节点配置失败")
				return
			}
			yml = latest.YAML
		}
	}
	sum := sha256.Sum256([]byte(yml))
	etag := fmt.Sprintf("\"%x\"", sum[:])
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if agentIfNoneMatch(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(yml))
}

func (a *App) agentMachineFromRequest(r *http.Request) (string, error) {
	return a.agentMachineFromRequestContext(r.Context(), r)
}

func (a *App) agentMachineFromRequestContext(parent context.Context, r *http.Request) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	identity, err := agent.ParseBearerToken(r.Header.Get("Authorization"), a.jwtKey)
	if err != nil {
		return "", err
	}
	machineToken, legacyToken, err := a.store.AgentMachineCredentialContext(ctx, identity.MachineCode)
	if err != nil {
		return "", fmt.Errorf("%w: %v", errAgentCredentialLookupUnavailable, err)
	}
	if !agent.ValidateCredential(machineToken, legacyToken, identity.CredentialVersion) {
		return "", fmt.Errorf("Agent 未授权或授权已失效")
	}
	return identity.MachineCode, nil
}

func agentIfNoneMatch(values []string, currentETag string) bool {
	for _, value := range values {
		for i := 0; i < len(value); {
			for i < len(value) && (value[i] == ' ' || value[i] == '\t' || value[i] == ',') {
				i++
			}
			if i >= len(value) {
				break
			}
			if value[i] == '*' {
				i++
				for i < len(value) && (value[i] == ' ' || value[i] == '\t') {
					i++
				}
				if i == len(value) || value[i] == ',' {
					return true
				}
				continue
			}

			weak := false
			if strings.HasPrefix(value[i:], "W/") {
				weak = true
				i += 2
			}
			if i >= len(value) || value[i] != '"' {
				for i < len(value) && value[i] != ',' {
					i++
				}
				continue
			}
			start := i
			i++
			for i < len(value) && value[i] != '"' {
				// entity-tag opaque characters exclude controls and DEL.
				if value[i] < 0x21 || value[i] == 0x7f {
					break
				}
				i++
			}
			if i >= len(value) || value[i] != '"' {
				for i < len(value) && value[i] != ',' {
					i++
				}
				continue
			}
			i++
			candidate := value[start:i]
			for i < len(value) && (value[i] == ' ' || value[i] == '\t') {
				i++
			}
			if (i == len(value) || value[i] == ',') && candidate == currentETag {
				_ = weak // GET If-None-Match uses weak comparison for both forms.
				return true
			}
		}
	}
	return false
}
