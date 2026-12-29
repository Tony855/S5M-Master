package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Single persistent authenticated WebSocket reconnect loop. HTTP remains
// diagnostic-only and never carries config, command or heartbeat fallback.
func runAgentControlPlaneLoop() {
	backoff := 2 * time.Second
	for {
		bindingGeneration := agentBindingGeneration.Load()
		data, readErr := os.ReadFile(filepath.Join(mihomoHome(), "agent.json"))
		if readErr != nil || len(data) == 0 {
			time.Sleep(5 * time.Second)
			continue
		}
		var cfg Config
		if err := json.Unmarshal(data, &cfg); err != nil || strings.TrimSpace(cfg.Token) == "" {
			time.Sleep(5 * time.Second)
			continue
		}
		if routeErr := refreshAndApplyCentralRouteExclusions(cfg.CentralURL); routeErr != nil {
			fmt.Printf("刷新主控直连排除地址失败（将继续重试）: %s\n", safeMihomoValidationDiagnostic([]byte(routeErr.Error())))
		}
		sessionStarted := time.Now()
		attempted, sessionErr := runAgentConnectionAttempt(cfg, bindingGeneration, probeControllerHTTP, runAgentWebSocketSession)
		if !attempted {
			continue
		}
		if err := sessionErr; err != nil {
			if isAgentAuthorizationRevoked(err) {
				if clearErr := clearRevokedAgentBinding(); clearErr != nil {
					fmt.Printf("撤销授权后清除本地凭证失败: %s\n", safeMihomoValidationDiagnostic([]byte(clearErr.Error())))
				} else {
					fmt.Println("服务器已撤销 Agent 授权，本地绑定凭证已清除")
				}
				backoff = 2 * time.Second
				continue
			}
			if isAgentCredentialRejected(err) {
				if lockErr := lockAgentAfterCredentialRejection(stopMihomoDataPlane); lockErr != nil {
					fmt.Printf("Master 拒绝 Agent 凭证，锁定数据面时发生错误: %s\n", safeMihomoValidationDiagnostic([]byte(lockErr.Error())))
				} else {
					fmt.Println("Master 拒绝 Agent 凭证；本地绑定保留，Mihomo 数据面已锁定并停止")
				}
			}
			markAgentConnectionFailed(bindingGeneration)
			fmt.Printf("Agent WebSocket 会话断开: %s\n", safeMihomoValidationDiagnostic([]byte(err.Error())))
		}
		// A session that stayed healthy for at least two minutes resets the
		// exponential backoff; short-lived sessions continue backing off.
		if time.Since(sessionStarted) >= 2*time.Minute {
			backoff = 2 * time.Second
		}
		time.Sleep(reconnectDelayWithJitter(backoff))
		backoff = nextReconnectDelay(backoff)
	}
}
