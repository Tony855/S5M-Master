package agent

import (
 "bytes"
 "encoding/json"
 "fmt"
 "io"
 "math"
 "strings"
 "time"
 "unicode/utf8"
 "gopkg.in/yaml.v3"
)

func ValidateRuntimeYAMLKeys(node *yaml.Node) error {
	visited := make(map[*yaml.Node]bool)
	var walk func(*yaml.Node) error
	walk = func(current *yaml.Node) error {
		if current == nil || visited[current] {
			return nil
		}
		visited[current] = true
		if current.Kind == yaml.AliasNode {
			return walk(current.Alias)
		}
		if current.Kind == yaml.MappingNode {
			seen := make(map[string]struct{}, len(current.Content)/2)
			for i := 0; i+1 < len(current.Content); i += 2 {
				key := current.Content[i]
				if key.Kind != yaml.ScalarNode {
					return fmt.Errorf("YAML mapping key must be a scalar")
				}
				if key.Tag == "!!merge" || key.Value == "<<" {
					return fmt.Errorf("YAML merge keys are not allowed in runtime capability YAML")
				}
				identity := key.Tag + "\x00" + key.Value
				if _, ok := seen[identity]; ok {
					return fmt.Errorf("YAML contains duplicate mapping key %q", key.Value)
				}
				seen[identity] = struct{}{}
				if err := walk(current.Content[i+1]); err != nil {
					return err
				}
			}
			return nil
		}
		for _, child := range current.Content {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(node)
}

// decodeAgentRuntimeCapabilitySnapshot accepts only a fresh, unambiguous
// authenticated heartbeat snapshot before it controls per-node runtime policy.

func DecodeRuntimeCapabilitySnapshot(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	payload := []byte(raw)
	if err := RejectDuplicateJSONMembers(payload); err != nil {
		return nil, fmt.Errorf("Agent runtime capability snapshot is ambiguous: %w", err)
	}
	var status map[string]any
	if err := json.Unmarshal(payload, &status); err != nil || status == nil {
		if err == nil {
			err = fmt.Errorf("snapshot must be a JSON object")
		}
		return nil, fmt.Errorf("decode Agent runtime capability snapshot: %w", err)
	}
	platformValue, platformPresent := status["runtime_platform"]
	tunValue, tunPresent := status["tun_supported"]
	if !platformPresent && !tunPresent {
		// Older Linux Agents predate the explicit capability fields. Preserve
		// their config sync; RouterOS always reports its explicit managed-TUN capability.
		return status, nil
	}
	platform, platformOK := platformValue.(string)
	tunSupported, tunOK := tunValue.(bool)
	if !platformOK || !tunOK {
		return nil, fmt.Errorf("Agent runtime capability fields are missing or have invalid types")
	}
	if platform != strings.TrimSpace(platform) {
		return nil, fmt.Errorf("Agent runtime platform value is not canonical")
	}
	if schemaValue, exists := status["capability_schema_version"]; exists {
		schema, ok := schemaValue.(float64)
		backend, backendOK := status["tun_backend"].(string)
		runtimeState, stateOK := status["tun_runtime_state"].(string)
		ipv6Supported, ipv6OK := status["ipv6_supported"].(bool)
		ipv6AddressPresent, ipv6AddressOK := status["ipv6_tun_address_present"].(bool)
		if !ok || schema != 2 || !backendOK || !stateOK || !ipv6OK || !ipv6AddressOK {
			return nil, fmt.Errorf("Agent runtime capability schema v2 is incomplete or has invalid field types")
		}
		if platform != "routeros_container" || backend != "gvisor" {
			return nil, fmt.Errorf("Agent runtime capability schema does not match its platform or TUN backend")
		}
		if runtimeState != "active" && runtimeState != "inactive" {
			return nil, fmt.Errorf("RouterOS managed TUN runtime state is unknown")
		}
		if tunSupported != (runtimeState == "active") {
			return nil, fmt.Errorf("RouterOS Agent reported TUN support inconsistently with its live runtime state")
		}
		if ipv6Supported && !ipv6AddressPresent {
			return nil, fmt.Errorf("RouterOS Agent reported IPv6 support without a live IPv6 TUN address")
		}
	}
	switch platform {
	case "routeros_container":
		if !tunSupported {
			return nil, fmt.Errorf("RouterOS Agent reported managed TUN capability as unavailable")
		}
	case "linux_container":
		if !tunSupported {
			return nil, fmt.Errorf("Linux Agent reported an unsupported TUN capability")
		}
	default:
		return nil, fmt.Errorf("Agent runtime platform is unknown")
	}
	receivedAt, ok := status["received_at"].(float64)
	if !ok || math.IsNaN(receivedAt) || math.IsInf(receivedAt, 0) || receivedAt <= 0 || receivedAt > 9.0e15 || math.Trunc(receivedAt) != receivedAt {
		return nil, fmt.Errorf("Agent runtime capability snapshot has no valid receive timestamp")
	}
	age := time.Since(time.Unix(int64(receivedAt), 0))
	if age > 90*time.Second || age < -30*time.Second {
		return nil, fmt.Errorf("Agent runtime capability snapshot is stale")
	}
	return status, nil
}

// applyAgentRuntimeCapabilities changes only the per-delivery YAML. The
// operator's saved node YAML remains untouched, so capability policy does not
// silently rewrite an independently managed node configuration.

func ApplyRuntimeCapabilities(yml string, status map[string]any) (string, error) {
	if status == nil || status["runtime_platform"] != "routeros_container" {
		return yml, nil
	}
	if supported, ok := status["tun_supported"].(bool); !ok || !supported {
		return "", fmt.Errorf("RouterOS Agent capability report is missing or inconsistent; refusing to send a TUN-enabled configuration")
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yml), &doc); err != nil {
		return "", fmt.Errorf("parse RouterOS runtime YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("RouterOS runtime YAML root must be a mapping")
	}
	if err := ValidateRuntimeYAMLKeys(&doc); err != nil {
		return "", fmt.Errorf("RouterOS runtime YAML is ambiguous: %w", err)
	}
	root := doc.Content[0]
	ipv6Requested := routerOSRuntimeYAMLRequestsIPv6(root)
	ipv6Supported := routerOSIPv6RuntimeCapabilitySupported(status)
	ipv6Enabled := ipv6Requested && ipv6Supported
	if ipv6Requested && !ipv6Supported {
		return "", fmt.Errorf("RouterOS IPv6 dual-stack dataplane is not ready; refusing to create an IPv4-only Apply snapshot for an IPv6-enabled policy")
	}
	var tun *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "tun" {
			tun = root.Content[i+1]
			break
		}
	}
	if tun == nil {
		tun = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "tun"}, tun)
	}
	if tun.Kind != yaml.MappingNode {
		return "", fmt.Errorf("RouterOS TUN configuration must be a mapping")
	}
	dnsHijack := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "any:53"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "tcp://any:53"},
	}}
	managed := map[string]*yaml.Node{
		"enable": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"},
		"device": {Kind: yaml.ScalarNode, Tag: "!!str", Value: "mihomo-tun"},
		"stack": {Kind: yaml.ScalarNode, Tag: "!!str", Value: "gvisor"},
		"auto-route": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"},
		"auto-redirect": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"},
		"auto-detect-interface": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"},
		"strict-route": {Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"},
		"dns-hijack": dnsHijack,
	}
	if ipv6Enabled {
		managed["inet6-address"] = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fdfe:dcba:9876:1::1/126"},
		}}
	}
	blocked := map[string]bool{"route-exclude-address": true}
	if !ipv6Enabled {
		blocked["inet6-address"] = true
		blocked["route-exclude-address6"] = true
	}
	filtered := make([]*yaml.Node, 0, len(tun.Content)+2*len(managed))
	for i := 0; i+1 < len(tun.Content); i += 2 {
		key := tun.Content[i]
		if key.Kind != yaml.ScalarNode { return "", fmt.Errorf("RouterOS TUN mapping contains a non-scalar key") }
		if blocked[key.Value] { continue }
		if _, reserved := managed[key.Value]; reserved { continue }
		filtered = append(filtered, key, tun.Content[i+1])
	}
	for _, name := range []string{"enable", "device", "stack", "auto-route", "auto-redirect", "auto-detect-interface", "strict-route", "dns-hijack"} {
		filtered = append(filtered, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, managed[name])
	}
	if ipv6Enabled {
		filtered = append(filtered, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "inet6-address"}, managed["inet6-address"])
	}
	tun.Content = filtered

	// RouterOS LAN clients use the Agent's dedicated DNS listener. Force this
	// only in the per-delivery runtime projection; the operator's saved YAML is
	// not rewritten. The Agent independently enforces the same values locally.
	ipv6Value := "false"
	if ipv6Enabled { ipv6Value = "true" }
	setRuntimeYAMLMappingValue(root, "ipv6", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: ipv6Value})
	var dns *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "dns" {
			dns = root.Content[i+1]
			break
		}
	}
	if dns == nil {
		dns = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setRuntimeYAMLMappingValue(root, "dns", dns)
	}
	if dns.Kind != yaml.MappingNode {
		return "", fmt.Errorf("RouterOS DNS configuration must be a mapping")
	}
	dnsIPv6Value := "false"
	dnsListen := "192.168.16.254:53"
	if ipv6Enabled {
		dnsIPv6Value = "true"
		dnsListen = "[::]:53"
		if value, exists := findRuntimeYAMLMappingValue(dns, "fake-ip-range6"); !exists || strings.TrimSpace(value.Value) == "" {
			setRuntimeYAMLMappingValue(dns, "fake-ip-range6", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "fdfe:dcba:9876::1/64"})
		}
	} else {
		removeRuntimeYAMLMappingKey(dns, "fake-ip-range6")
	}
	setRuntimeYAMLMappingValue(dns, "enable", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
	setRuntimeYAMLMappingValue(dns, "ipv6", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: dnsIPv6Value})
	setRuntimeYAMLMappingValue(dns, "listen", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: dnsListen})

	encoded, err := yaml.Marshal(&doc)
	if err != nil {
		return "", fmt.Errorf("marshal RouterOS runtime YAML: %w", err)
	}
	return string(encoded), nil
}



func routerOSIPv6RuntimeCapabilitySupported(status map[string]any) bool {
	if status == nil { return false }
	schema, ok := status["capability_schema_version"].(float64)
	backend, backendOK := status["tun_backend"].(string)
	runtimeState, stateOK := status["tun_runtime_state"].(string)
	tunSupported, tunOK := status["tun_supported"].(bool)
	ipv6Supported, ipv6OK := status["ipv6_supported"].(bool)
	ipv6AddressPresent, addressOK := status["ipv6_tun_address_present"].(bool)
	return ok && schema == 2 && backendOK && backend == "gvisor" && stateOK && runtimeState == "active" && tunOK && tunSupported && ipv6OK && ipv6Supported && addressOK && ipv6AddressPresent
}

func routerOSRuntimeYAMLRequestsIPv6(root *yaml.Node) bool {
	if root == nil || root.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			continue
		}
		if key.Value == "ipv6" && value.Kind == yaml.ScalarNode && value.Tag == "!!bool" && value.Value == "true" {
			return true
		}
		if key.Value == "tun" && value.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(value.Content); j += 2 {
				tunKey := value.Content[j]
				if tunKey.Kind == yaml.ScalarNode && (tunKey.Value == "inet6-address" || tunKey.Value == "route-exclude-address6") {
					return true
				}
			}
		}
		if key.Value == "dns" && value.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(value.Content); j += 2 {
				dnsKey, dnsValue := value.Content[j], value.Content[j+1]
				if dnsKey.Kind != yaml.ScalarNode {
					continue
				}
				if dnsKey.Value == "ipv6" && dnsValue.Kind == yaml.ScalarNode && dnsValue.Tag == "!!bool" && dnsValue.Value == "true" {
					return true
				}
				if dnsKey.Value == "fake-ip-range6" && strings.TrimSpace(dnsValue.Value) != "" {
					return true
				}
			}
		}
	}
	return false
}

func findRuntimeYAMLMappingValue(mapping *yaml.Node, name string) (*yaml.Node, bool) {
	if mapping == nil || mapping.Kind != yaml.MappingNode { return nil, false }
	for i := 0; i+1 < len(mapping.Content); i += 2 { if mapping.Content[i].Value == name { return mapping.Content[i+1], true } }
	return nil, false
}

func removeRuntimeYAMLMappingKey(mapping *yaml.Node, name string) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == name {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func setRuntimeYAMLMappingValue(mapping *yaml.Node, name string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == name {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, value)
}

func RejectDuplicateJSONMembers(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("Agent JSON message is not valid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	root, err := decoder.Token()
	if err != nil {
		return err
	}
	if root != json.Delim('{') {
		return fmt.Errorf("Agent JSON message must be an object")
	}
	var consume func(json.Token) error
	consume = func(token json.Token) error {
		delim, isDelimiter := token.(json.Delim)
		if !isDelimiter {
			return nil
		}
		switch delim {
		case '{':
			seen := make(map[string]struct{})
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok || !IsCanonicalJSONMemberName(key) {
					return fmt.Errorf("Agent JSON member name is not canonical ASCII snake_case")
				}
				if _, duplicate := seen[key]; duplicate {
					return fmt.Errorf("duplicate Agent JSON member %q", key)
				}
				seen[key] = struct{}{}
				value, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := consume(value); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil {
				return err
			}
			if end != json.Delim('}') {
				return fmt.Errorf("unterminated Agent JSON object")
			}
		case '[':
			for decoder.More() {
				value, err := decoder.Token()
				if err != nil {
					return err
				}
				if err := consume(value); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil {
				return err
			}
			if end != json.Delim(']') {
				return fmt.Errorf("unterminated Agent JSON array")
			}
		default:
			return fmt.Errorf("unexpected Agent JSON delimiter %q", delim)
		}
		return nil
	}
	if err := consume(root); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("multiple Agent JSON values")
		}
		return fmt.Errorf("invalid trailing Agent JSON data: %w", err)
	}
	return nil
}


func IsCanonicalJSONMemberName(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '_') {
			return false
		}
	}
	return true
}

