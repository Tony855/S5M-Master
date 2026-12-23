package proxy

import (
 "net"
 "regexp"
 "strings"
 "s5m-server/internal/domain"
)

func Validate(p *domain.Proxy) string {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" { return "名称不能为空" }
	if len(p.Name) > 100 { return "代理名称不能超过 100 个字符" }
	if strings.Contains(p.Name, ",") || strings.IndexFunc(p.Name, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return "代理名称不能包含逗号或控制字符"
	}
	switch strings.ToUpper(p.Name) {
	case "PROXY", "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL":
		return "代理名称与 Mihomo 内置策略或托管分组名称冲突"
	}
	p.MachineCode = strings.TrimSpace(p.MachineCode)
	if p.MachineCode == "__GLOBAL__" || (p.MachineCode != "" && (len(p.MachineCode) > 64 || !regexp.MustCompile("^[A-Za-z0-9_-]+$").MatchString(p.MachineCode))) {
		return "关联机器码格式错误；留空表示不使用旧式关联，Agent 授权请使用明确授权列表"
	}
	// Per-proxy routing mode is deprecated; routing is configured once per machine.
	p.Mode = "rule"
	p.Type = NormalizeType(p.Type)
	p.Server = strings.TrimSpace(p.Server)
	switch p.Type { case "socks5", "http", "ss", "vmess", "vless", "trojan": default: return "代理类型无效，必须是 socks5、http、ss、vmess、vless 或 trojan" }
	if p.Server == "" || strings.ContainsAny(p.Server, " \t\r\n") { return "代理必须填写有效的服务器地址和端口，服务器地址不能包含空白字符" }
	if p.Port < 1 || p.Port > 65535 { return "代理端口必须在 1-65535 之间" }
	p.SourceCIDR = strings.TrimSpace(p.SourceCIDR)
	if p.SourceCIDR == "" { p.SourceCIDR = "0.0.0.0/0" }
	if _, _, err := net.ParseCIDR(p.SourceCIDR); err != nil { return "源 IP 必须是合法 CIDR" }
	return ""
}

