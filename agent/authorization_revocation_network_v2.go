package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"os"
	"os/exec"
	"strings"

	"gopkg.in/yaml.v3"
)

// authorizationRevocationV2NetworkEvidence is deliberately scoped to the
// Agent container network namespace. Host ingress/firewall resources are
// provisioned by a separate host-owned service and are not claimed here.
type authorizationRevocationV2NetworkEvidence struct {
	Scope                 string `json:"scope"`
	TunEnabled            bool   `json:"tun_enabled"`
	TunDevice             string `json:"tun_device,omitempty"`
	TunInterfaceAbsent    bool   `json:"tun_interface_absent"`
	TunIPv4RoutesAbsent   bool   `json:"tun_ipv4_routes_absent"`
	TunIPv6RoutesAbsent   bool     `json:"tun_ipv6_routes_absent"`
	ListenerPorts         []uint16 `json:"listener_ports"`
	ListenersAbsent       bool     `json:"listeners_absent"`
}

type authorizationRevocationV2MihomoNetworkConfig struct {
	Tun struct {
		Enable        bool   `yaml:"enable"`
		Device        string `yaml:"device"`
		AutoRedirect  bool   `yaml:"auto-redirect"`
	} `yaml:"tun"`
	Port int `yaml:"port"`
	SocksPort int `yaml:"socks-port"`
	RedirPort int `yaml:"redir-port"`
	TProxyPort int `yaml:"tproxy-port"`
	MixedPort int `yaml:"mixed-port"`
	ExternalController string `yaml:"external-controller"`
	DNS struct { Enable bool `yaml:"enable"`; Listen string `yaml:"listen"` } `yaml:"dns"`
}

func collectAuthorizationRevocationV2NetworkEvidence() (authorizationRevocationV2NetworkEvidence, error) {
	config, err := readSmartDNSFileNoFollow(mihomoConfigPath(), 2<<20)
	if err != nil {
		return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("read Mihomo config for scoped network isolation evidence: %w", err)
	}
	var smartConfig []byte
	if smartDNSFeatureSupported() {
		smartConfig, err = readSmartDNSFileNoFollow(smartDNSConfigPath, 8<<10)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("read SmartDNS config for scoped listener evidence: %w", err)
		}
	}
	return inspectAuthorizationRevocationV2NetworkConfigWithSockets(config, smartConfig,
		func(args ...string) ([]byte, error) { return exec.Command("ip", args...).Output() },
		func(args ...string) ([]byte, error) { return exec.Command("ss", args...).Output() })
}

func inspectAuthorizationRevocationV2NetworkConfig(config []byte, runIP func(...string) ([]byte, error)) (authorizationRevocationV2NetworkEvidence, error) {
	return inspectAuthorizationRevocationV2NetworkConfigWithSockets(config, nil, runIP, nil)
}

func inspectAuthorizationRevocationV2NetworkConfigWithSockets(config, smartConfig []byte, runIP, runSS func(...string) ([]byte, error)) (authorizationRevocationV2NetworkEvidence, error) {
	var evidence authorizationRevocationV2NetworkEvidence
	if runIP == nil { return evidence, errors.New("network isolation command runner is unavailable") }
	var parsed authorizationRevocationV2MihomoNetworkConfig
	if err := yaml.Unmarshal(config, &parsed); err != nil {
		return evidence, fmt.Errorf("parse Mihomo network config for isolation evidence: %w", err)
	}
	evidence.Scope = "agent-container-network-namespace"
	evidence.TunInterfaceAbsent = true
	evidence.TunIPv4RoutesAbsent = true
	evidence.TunIPv6RoutesAbsent = true
	evidence.ListenerPorts = make([]uint16, 0)
	evidence.TunEnabled = parsed.Tun.Enable
	for _, port := range []int{parsed.Port, parsed.SocksPort, parsed.RedirPort, parsed.TProxyPort, parsed.MixedPort} {
		if err := appendAuthorizationRevocationV2Port(&evidence.ListenerPorts, port); err != nil { return authorizationRevocationV2NetworkEvidence{}, err }
	}
	if parsed.ExternalController != "" {
		if err := appendAuthorizationRevocationV2AddressPort(&evidence.ListenerPorts, parsed.ExternalController); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("invalid Mihomo external-controller listener: %w", err) }
	}
	if parsed.DNS.Enable && parsed.DNS.Listen != "" {
		if err := appendAuthorizationRevocationV2AddressPort(&evidence.ListenerPorts, parsed.DNS.Listen); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("invalid Mihomo DNS listener: %w", err) }
	}
	if len(smartConfig) > 0 {
		scanner := bufio.NewScanner(strings.NewReader(string(smartConfig)))
		scanner.Buffer(make([]byte, 1024), 8<<10)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") { continue }
			fields := strings.Fields(line)
			if len(fields) < 2 || (fields[0] != "bind" && fields[0] != "bind-tcp") { continue }
			if err := appendAuthorizationRevocationV2AddressPort(&evidence.ListenerPorts, fields[1]); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("invalid SmartDNS listener: %w", err) }
		}
		if err := scanner.Err(); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("read SmartDNS listener directives: %w", err) }
	}
	sort.Slice(evidence.ListenerPorts, func(i,j int) bool { return evidence.ListenerPorts[i] < evidence.ListenerPorts[j] })
	evidence.ListenerPorts = compactAuthorizationRevocationV2Ports(evidence.ListenerPorts)
	if runSS == nil && len(evidence.ListenerPorts) > 0 { return authorizationRevocationV2NetworkEvidence{}, errors.New("socket inspection is required when configured data-plane listeners exist") }
	evidence.ListenersAbsent = true
	if len(evidence.ListenerPorts) > 0 {
		output, err := runSS("-H", "-lntu")
		if err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("inspect configured Agent listener sockets: %w", err) }
		listening, err := parseAuthorizationRevocationV2ListeningPorts(output)
		if err != nil { return authorizationRevocationV2NetworkEvidence{}, err }
		for _, port := range evidence.ListenerPorts {
			if listening[port] { evidence.ListenersAbsent = false; return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("configured data-plane listener port %d remains open", port) }
		}
	}
	if parsed.Tun.Enable {
		if parsed.Tun.AutoRedirect { return authorizationRevocationV2NetworkEvidence{}, errors.New("Mihomo auto-redirect is enabled but its firewall ownership cannot be proven by the scoped isolation collector") }
		device := strings.TrimSpace(parsed.Tun.Device)
		if device == "" { device = "Meta" }
		if len(device) > 15 || strings.ContainsAny(device, "/\\\x00\n\r\t ") { return authorizationRevocationV2NetworkEvidence{}, errors.New("Mihomo TUN device name is invalid for Linux interface inspection") }
		evidence.TunDevice = device
		linkOutput, err := runIP("-j", "link", "show")
		if err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("inspect Agent network namespace links: %w", err) }
		var links []struct { IfName string `json:"ifname"` }
		if err := json.Unmarshal(linkOutput, &links); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("decode Agent network namespace links: %w", err) }
		for _, link := range links { if link.IfName == device { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("Mihomo TUN interface %q remains after service stop", device) } }
		for _, family := range [][]string{{"-j","route","show","table","all","dev",device},{"-6","-j","route","show","table","all","dev",device}} {
			output, err := runIP(family...)
			if err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("inspect routes bound to Mihomo TUN interface %q: %w", device, err) }
			var routes []json.RawMessage
			if err := json.Unmarshal(output,&routes); err != nil { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("decode routes bound to Mihomo TUN interface %q: %w",device,err) }
			if len(routes) != 0 { return authorizationRevocationV2NetworkEvidence{}, fmt.Errorf("routes remain bound to Mihomo TUN interface %q",device) }
		}
	}
	return evidence,nil
}

func appendAuthorizationRevocationV2Port(ports *[]uint16, port int) error {
	if port == 0 { return nil }
	if port < 1 || port > 65535 { return fmt.Errorf("configured listener port %d is outside 1..65535",port) }
	*ports = append(*ports,uint16(port)); return nil
}

func appendAuthorizationRevocationV2AddressPort(ports *[]uint16, address string) error {
	_, raw, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil { return err }
	port, err := strconv.Atoi(raw)
	if err != nil { return err }
	return appendAuthorizationRevocationV2Port(ports,port)
}

func compactAuthorizationRevocationV2Ports(ports []uint16) []uint16 {
	if len(ports)==0 { return ports }
	out:=ports[:1]
	for _,port:=range ports[1:] { if port!=out[len(out)-1] { out=append(out,port) } }
	return out
}

func parseAuthorizationRevocationV2ListeningPorts(output []byte) (map[uint16]bool,error) {
	found:=make(map[uint16]bool)
	scanner:=bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		fields:=strings.Fields(scanner.Text())
		if len(fields)<5 { return nil,fmt.Errorf("unrecognized ss listener output row") }
		local:=fields[4]
		colon:=strings.LastIndex(local,":")
		if colon<0 { return nil,fmt.Errorf("unrecognized ss local socket address %q",local) }
		port,err:=strconv.Atoi(local[colon+1:])
		if err!=nil || port<1 || port>65535 { return nil,fmt.Errorf("unrecognized ss local socket port %q",local) }
		found[uint16(port)]=true
	}
	if err:=scanner.Err();err!=nil{return nil,err}
	return found,nil
}
