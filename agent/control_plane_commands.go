package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// Agent control-plane command wire types and command execution handlers.
type agentCommand struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Version    string          `json:"version"`
	SHA256     string          `json:"sha256"`
	Generation uint64          `json:"generation,omitempty"`
	Enabled    bool            `json:"enabled,omitempty"`
	Policy     json.RawMessage `json:"policy,omitempty"`
}

type hostIsolationExecutorResponse struct {
	Status string `json:"status"`
	Generation uint64 `json:"generation"`
	SHA256 string `json:"sha256"`
	Verified bool `json:"verified"`
	Scope string `json:"scope"`
	Disabled bool `json:"disabled,omitempty"`
	Message string `json:"message,omitempty"`
}

func applyAgentHostIsolationCommand(cmd agentCommand) (string, string, error) {
	if cmd.Generation == 0 || len(cmd.Policy) == 0 || len(cmd.Policy) > 48<<10 || len(cmd.SHA256) != 64 {
		return "", "", fmt.Errorf("主机访问白名单命令字段无效或请求关闭隔离")
	}
	var policy map[string]any
	if err := json.Unmarshal(cmd.Policy, &policy); err != nil || policy["version"] != float64(1) {
		return "", "", fmt.Errorf("主机访问白名单策略格式无效")
	}
	payload, err := json.Marshal(map[string]any{
		"version": 1, "operation": "apply_policy", "generation": cmd.Generation,
		"sha256": cmd.SHA256, "enabled": cmd.Enabled, "policy": policy,
	})
	if err != nil || len(payload) > 64<<10 { return "", "", fmt.Errorf("主机访问白名单请求无效或超过限制") }
	conn, err := net.DialTimeout("unix", "/run/s5m-agent-host-isolation/control/control.sock", 5*time.Second)
	if err != nil { return "", "", fmt.Errorf("连接宿主机白名单执行器失败: %w", err) }
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(100*time.Second))
	if _, err := conn.Write(append(payload, '\n')); err != nil { return "", "", fmt.Errorf("提交宿主机白名单失败: %w", err) }
	if unixConn, ok := conn.(*net.UnixConn); ok {
		if err := unixConn.CloseWrite(); err != nil { return "", "", fmt.Errorf("结束宿主机白名单请求失败: %w", err) }
	}
	responseBytes, err := io.ReadAll(io.LimitReader(conn, 4097))
	if err != nil || len(responseBytes) > 4096 { return "", "", fmt.Errorf("读取宿主机白名单执行结果失败或超限") }
	var response hostIsolationExecutorResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil { return "", "", fmt.Errorf("宿主机白名单执行结果格式无效") }
	if response.Status != "success" || !response.Verified || response.Scope != "linux-docker-host" ||
		response.Generation != cmd.Generation || response.SHA256 != cmd.SHA256 ||
		response.Disabled == cmd.Enabled {
		message := strings.TrimSpace(response.Message)
		if message == "" { message = "宿主机未确认指定版本已应用" }
		return "", "", fmt.Errorf("%s", message)
	}
	evidence, _ := json.Marshal(map[string]any{"generation": response.Generation, "sha256": response.SHA256, "verified": true, "scope": "linux-docker-host"})
	return "宿主机防护策略已验证应用", string(evidence), nil
}

func processAgentCommandWebSocket(cfg Config) error {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return fmt.Errorf("主控地址无效")
	}
	switch strings.ToLower(base.Scheme) {
	case "http":
		base.Scheme = "ws"
	case "https":
		base.Scheme = "wss"
	default:
		return fmt.Errorf("主控地址协议不支持")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/agent/ws"
	base.RawPath = ""
	header := http.Header{}
	header.Set("Authorization", "Bearer "+cfg.Token)
	conn, response, err := newAgentWebSocketDialer().Dial(base.String(), header)
	if err != nil {
		if response != nil {
			if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
				return &agentCredentialRejectedError{statusCode: response.StatusCode}
			}
			return fmt.Errorf("WebSocket 握手失败：HTTP %d：%w", response.StatusCode, err)
		}
		return fmt.Errorf("WebSocket 连接失败：%w", err)
	}
	defer conn.Close()
	conn.SetReadLimit(3 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(12 * time.Second))
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	var welcome struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&welcome); err != nil {
		return fmt.Errorf("读取 WebSocket 欢迎消息失败：%w", err)
	}
	if welcome.Type != "welcome" {
		return fmt.Errorf("WebSocket 欢迎消息类型无效")
	}
	requestID := fmt.Sprintf("cmd-poll-%d", time.Now().UnixNano())
	if err := conn.WriteJSON(map[string]string{"type": "command.request", "id": requestID}); err != nil {
		return err
	}
	var envelope struct {
		Type    string        `json:"type"`
		ID      string        `json:"id"`
		Command *agentCommand `json:"command"`
		Message string        `json:"message"`
	}
	if err := readAgentWSJSONStrict(conn, &envelope, 90*time.Second); err != nil {
		return fmt.Errorf("读取 WebSocket 命令失败：%w", err)
	}
	if envelope.ID != requestID {
		return fmt.Errorf("WebSocket 命令响应 ID 不匹配")
	}
	if envelope.Type == "command.none" {
		return nil
	}
	if envelope.Type == "error" {
		return fmt.Errorf("主控命令查询失败：%s", envelope.Message)
	}
	if envelope.Type != "command.deliver" || envelope.Command == nil {
		return fmt.Errorf("服务器命令响应格式无效")
	}
	cmd := *envelope.Command
	var runErr error
	message := ""
	hostIsolationEvidence := ""
	switch cmd.Type {
	case "update_mihomo":
		message, runErr = updateMihomoKernel(cmd)
	case "host_isolation.apply":
		message, hostIsolationEvidence, runErr = applyAgentHostIsolationCommand(cmd)
	default:
		runErr = fmt.Errorf("不支持的 Agent 命令类型: %s", cmd.Type)
	}
	status := "success"
	if runErr != nil {
		status = "failed"
		message = runErr.Error()
	}
	if len(message) > 2048 {
		message = message[:2048]
	}
	// The command may take longer than the initial connection deadlines (for
	// example, downloading and restarting Mihomo). Refresh the deadline for the
	// ACK write instead of reusing the deadline set before command execution.
	ackPayload := map[string]any{"type": "command.ack", "id": cmd.ID, "command_status": status, "message": message}
	if hostIsolationEvidence != "" { ackPayload["config"] = hostIsolationEvidence }
	if err := writeAgentWSJSON(conn, ackPayload); err != nil {
		return fmt.Errorf("命令已执行但 WebSocket ACK 发送失败，服务器可能重新投递: %w", err)
	}
	var ack struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	// Command execution may also outlive the original read deadline.
	if err := readAgentWSJSON(conn, &ack, 12*time.Second); err != nil {
		return fmt.Errorf("读取命令 ACK 确认失败：%w", err)
	}
	if ack.Type != "command.acknowledged" || ack.ID != cmd.ID || !ack.OK {
		return fmt.Errorf("服务器命令 ACK 确认无效: %s", ack.Message)
	}
	if runErr != nil {
		return runErr
	}
	fmt.Printf("Agent 命令 %s 执行成功: %s\n", cmd.ID, message)
	return nil
}

func processAgentCommand(cfg Config) error {
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(cfg.CentralURL, "/")+"/api/v1/agent/command", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+cfg.Token)
	client := newAgentHTTPClient(10 * time.Second)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
		return fmt.Errorf("读取主控命令返回 HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	var envelope struct {
		Command *agentCommand `json:"command"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&envelope); err != nil {
		return err
	}
	if envelope.Command == nil {
		return nil
	}
	cmd := envelope.Command
	var runErr error
	message := ""
	switch cmd.Type {
	case "update_mihomo":
		message, runErr = updateMihomoKernel(*cmd)
	default:
		runErr = fmt.Errorf("不支持的 Agent 命令类型: %s", cmd.Type)
	}
	status := "success"
	if runErr != nil {
		status = "failed"
		message = runErr.Error()
	}
	ackBody, _ := json.Marshal(map[string]string{"id": cmd.ID, "status": status, "message": message})
	ackReq, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.CentralURL, "/")+"/api/v1/agent/command/ack", bytes.NewReader(ackBody))
	if err != nil {
		return err
	}
	ackReq.Header.Set("Authorization", "Bearer "+cfg.Token)
	ackReq.Header.Set("Content-Type", "application/json")
	ackResp, err := newAgentHTTPClient(10 * time.Second).Do(ackReq)
	if err != nil {
		return fmt.Errorf("执行命令后上报结果失败: %w", err)
	}
	defer ackResp.Body.Close()
	if ackResp.StatusCode < 200 || ackResp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(ackResp.Body, 2048))
		return fmt.Errorf("上报命令结果返回 HTTP %d: %s", ackResp.StatusCode, strings.TrimSpace(string(body)))
	}
	if runErr != nil {
		return runErr
	}
	fmt.Printf("Agent 命令 %s 执行成功: %s\n", cmd.ID, message)
	return nil
}

