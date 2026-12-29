package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// Control-plane networking stays independent from the Mihomo data-plane route.
var agentControlPlaneInterfaceOverrideForTest string

var setAgentControlPlaneSocketDevice = func(fd int, device string) error {
	return syscall.SetsockoptString(fd, syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, device)
}

func safeAgentRegistrationFailure(status int, body []byte) string {
	message := strings.TrimSpace(string(body))
	switch status {
	case http.StatusForbidden:
		if strings.Contains(message, "机器码或专属 Token 不匹配") {
			return "设备尚未授权，请联系管理员完成设备授权后重试。"
		}
		return "服务器拒绝了绑定请求，具体原因暂时无法确认，请联系管理员查看诊断信息。"
	case http.StatusBadRequest:
		if strings.Contains(message, "机器码格式错误") { return "服务器认为机器码格式无效，请升级 Agent 并核对机器码。" }
		if strings.Contains(message, "专属 Token 长度无效") { return "服务器认为专属注册密钥长度无效，请重新复制密钥。" }
		return "服务器拒绝注册请求（HTTP 400）：请检查机器码和注册密钥格式。"
	case http.StatusInternalServerError:
		if strings.Contains(message, "未初始化全局 Token") { return "服务器尚未初始化 Agent 全局授权配置，请管理员先完成初始化。" }
		return "服务器注册服务内部错误（HTTP 500），请管理员检查服务器日志。"
	case http.StatusNotFound:
		return "服务器没有找到 Agent 注册接口（HTTP 404），请检查服务器地址和部署版本。"
	case http.StatusTooManyRequests:
		return "服务器注册请求过于频繁，请等待 Retry-After 指定时间后重试。"
	default:
		return fmt.Sprintf("服务器注册失败（HTTP %d），请管理员检查服务器日志。", status)
	}
}

func routerOSControlPlaneDNSAddress() string {
	return strings.TrimSpace(os.Getenv("S5M_ROUTEROS_CONTROL_DNS"))
}

func newRouterOSControlPlaneResolver(dnsAddress string) *net.Resolver {
	dnsAddress = strings.TrimSpace(dnsAddress)
	if dnsAddress == "" {
		return net.DefaultResolver
	}
	return &net.Resolver{
		PreferGo:     true,
		StrictErrors: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			dialer := net.Dialer{Timeout: 3 * time.Second}
			return dialer.DialContext(ctx, network, dnsAddress)
		},
	}
}

func agentControlPlaneInterface() string {
	if agentControlPlaneInterfaceOverrideForTest != "" {
		return agentControlPlaneInterfaceOverrideForTest
	}
	if runtime.GOOS == "linux" && !isRouterOSRuntime() {
		// Standard Agent images use Docker bridge networking; the verified
		// container uplink is eth0. RouterOS keeps its own network model.
		return "eth0"
	}
	return ""
}

func agentControlPlaneSocketControl(network, address string, raw syscall.RawConn) error {
	device := agentControlPlaneInterface()
	if device == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err == nil {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		socketErr = setAgentControlPlaneSocketDevice(int(fd), device)
	}); err != nil {
		return err
	}
	return socketErr
}

func newAgentControlPlaneSocketDialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   agentControlPlaneSocketControl,
	}
}

func agentControlPlaneResolver() *net.Resolver {
	if isRouterOSRuntime() {
		if address := routerOSControlPlaneDNSAddress(); address != "" {
			return newRouterOSControlPlaneResolver(address)
		}
		return net.DefaultResolver
	}
	if runtime.GOOS != "linux" {
		return net.DefaultResolver
	}
	socketDialer := newAgentControlPlaneSocketDialer()
	return &net.Resolver{
		PreferGo:     true,
		StrictErrors: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			return socketDialer.DialContext(ctx, network, address)
		},
	}
}

func newAgentControlPlaneDialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Resolver:  agentControlPlaneResolver(),
		Control:   agentControlPlaneSocketControl,
	}
}

func newAgentHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       newAgentControlPlaneDialer().DialContext,
			ForceAttemptHTTP2: true,
		},
	}
}

func newAgentWebSocketDialer() *websocket.Dialer {
	dialer := newAgentControlPlaneDialer()
	return &websocket.Dialer{
		Proxy:            nil,
		HandshakeTimeout: 8 * time.Second,
		NetDialContext:   dialer.DialContext,
	}
}

func lookupAgentControlPlaneHostIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" {
		return nil, fmt.Errorf("主控域名无效")
	}
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return agentControlPlaneResolver().LookupIP(ctx, "ip", host)
}

func checkAgentControlPlaneDNS(host string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ips, err := lookupAgentControlPlaneHostIPs(ctx, host)
	if err != nil {
		return fmt.Errorf("Agent 控制面 DNS 解析失败（%s）: %w", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("Agent 控制面 DNS 未返回 A/AAAA 地址（%s）", host)
	}
	for _, ip := range ips {
		fmt.Println(ip.String())
	}
	return nil
}

func newAgentRegistrationHTTPClient() *http.Client {
	client := newAgentHTTPClient(10 * time.Second)
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}

func normalizeCentralURLInput(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n") {
		return "", fmt.Errorf("主控地址格式无效")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return validateCentralURL(raw)
}

func validateCentralURL(raw string) (string, error) {
	centralURL := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsedURL, err := url.Parse(centralURL)
	if err != nil || parsedURL.Host == "" || parsedURL.User != nil || parsedURL.RawQuery != "" || parsedURL.Fragment != "" ||
		strings.ContainsAny(centralURL, "\r\n") {
		return "", fmt.Errorf("主控地址格式无效")
	}
	switch strings.ToLower(parsedURL.Scheme) {
	case "https":
	case "http":
		if strings.TrimSpace(os.Getenv("S5M_ALLOW_INSECURE_HTTP")) != "1" {
			return "", fmt.Errorf("为保护 Agent 专属 Token，默认必须使用 HTTPS；仅可信内网可显式设置 S5M_ALLOW_INSECURE_HTTP=1")
		}
	default:
		return "", fmt.Errorf("主控地址必须使用 HTTPS")
	}
	return centralURL, nil
}
