package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

// Controller route exclusions and S5M domain bootstrap policy.
func centralHostname(centralURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(centralURL))
	if err != nil || parsed.Host == "" {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSpace(parsed.Hostname()), ".")
}

func resolvedCentralRouteCIDRs(centralURL string) ([]string, error) {
	host := centralHostname(centralURL)
	if host == "" {
		return nil, fmt.Errorf("主控域名无效")
	}
	ips := []net.IP{}
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		ips, err = lookupAgentControlPlaneHostIPs(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("解析主控域名 %s 失败: %w", host, err)
		}
	}
	seen := map[string]bool{}
	result := make([]string, 0, len(ips))
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		cidr := ""
		if v4 := ip.To4(); v4 != nil {
			cidr = v4.String() + "/32"
		} else if v6 := ip.To16(); v6 != nil {
			cidr = ip.String() + "/128"
		}
		if cidr != "" && !seen[cidr] {
			seen[cidr] = true
			result = append(result, cidr)
			if len(result) > managedRouteCIDRsMaxEntries {
				return nil, fmt.Errorf("主控域名 %s 返回的 A/AAAA 地址超过 %d 条，拒绝写入路由记录", host, managedRouteCIDRsMaxEntries)
			}
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("主控域名 %s 没有可用的 A/AAAA 记录", host)
	}
	return result, nil
}

func managedRouteCIDRsPath() string {
	return filepath.Join(mihomoHome(), "controller-route-cidrs.json")
}

const managedRouteCIDRsMaxBytes = 8 << 10
const managedRouteCIDRsMaxEntries = 64

// readManagedRouteCIDRs treats the persistent route journal as untrusted
// volume data. It must never follow symlinks, read unbounded input, or accept
// arbitrary CIDRs that could cause operator-owned route exclusions to be
// removed during a DNS refresh. Invalid state is ignored conservatively:
// stale exclusions may remain, but unrelated routes are never deleted.
func isManagedRouteHostCIDR(value string) bool {
	ip, network, err := net.ParseCIDR(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	ones, bits := network.Mask.Size()
	if bits == 32 {
		return ones == 32 && ip.To4() != nil && value == ip.To4().String()+"/32"
	}
	if bits == 128 {
		return ones == 128 && ip.To4() == nil && value == ip.String()+"/128"
	}
	return false
}

func readManagedRouteCIDRs() map[string]bool {
	path := managedRouteCIDRsPath()
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return map[string]bool{}
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 ||
		info.Size() <= 0 || info.Size() > managedRouteCIDRsMaxBytes {
		return map[string]bool{}
	}
	data, err := io.ReadAll(io.LimitReader(file, managedRouteCIDRsMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > managedRouteCIDRsMaxBytes {
		return map[string]bool{}
	}
	var values []string
	if err := json.Unmarshal(data, &values); err != nil || len(values) > managedRouteCIDRsMaxEntries {
		return map[string]bool{}
	}
	result := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !isManagedRouteHostCIDR(value) {
			return map[string]bool{}
		}
		result[value] = true
	}
	return result
}

func writeManagedRouteCIDRs(values []string) error {
	if len(values) > managedRouteCIDRsMaxEntries {
		return fmt.Errorf("主控路由记录超过 %d 条，拒绝写入", managedRouteCIDRsMaxEntries)
	}
	for _, value := range values {
		if !isManagedRouteHostCIDR(value) {
			return fmt.Errorf("主控路由记录包含非主机路由 CIDR，拒绝写入")
		}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	return atomicWriteFile(managedRouteCIDRsPath(), data, 0600)
}

// ensureV2NetDirectRule keeps the S5M controller domain family out of proxy-node routing.
// TUN route-exclude-address is IP/CIDR-only; controller host IPs are separately excluded below.
func controllerHostFromMihomoRules(cfg map[string]interface{}) string {
	if cfg == nil { return "" }
	rules, _ := cfg["rules"].([]interface{})
	for _, raw := range rules {
		value, ok := raw.(string); if !ok { continue }
		parts := strings.Split(strings.TrimSpace(value), ",")
		if len(parts) != 3 || !strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN") ||
			!strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") { continue }
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parts[1])), ".")
		if host != "" && !strings.ContainsAny(host, " \t\r\n/*+") { return host }
	}
	return "bind.v2net.cc"
}

func isV2NetDomainPattern(raw string) bool {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	host = strings.TrimPrefix(host, "+.")
	host = strings.TrimPrefix(host, "*.")
	return host == "v2net.cc" || strings.HasSuffix(host, ".v2net.cc")
}

func ensureV2NetDirectRule(cfg map[string]interface{}, _ ...string) bool {
	if cfg == nil {
		return false
	}
	const suffixRule = "DOMAIN-SUFFIX,v2net.cc,DIRECT"
	raw, ok := cfg["rules"].([]interface{})
	if !ok {
		raw = []interface{}{}
	}
	next := make([]interface{}, 0, len(raw)+1)
	for _, item := range raw {
		value, isString := item.(string)
		if isString {
			parts := strings.Split(strings.TrimSpace(value), ",")
			if len(parts) >= 3 &&
				(strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN") ||
					strings.EqualFold(strings.TrimSpace(parts[0]), "DOMAIN-SUFFIX")) &&
				strings.EqualFold(strings.TrimSpace(parts[2]), "DIRECT") &&
				isV2NetDomainPattern(parts[1]) {
				continue
			}
		}
		next = append(next, item)
	}
	next = append([]interface{}{suffixRule}, next...)
	changed := fmt.Sprint(next) != fmt.Sprint(raw)
	cfg["rules"] = next
	return changed
}

func validatePlainDNSUpstream(raw string, bootstrap bool) error {
	value := strings.TrimSpace(raw)
	if value == "" { return fmt.Errorf("DNS 上游不能为空") }
	if bootstrap {
		ip := net.ParseIP(strings.Trim(value, "[]"))
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
			return fmt.Errorf("Bootstrap DNS 必须是可路由的明文字面 IP")
		}
		return nil
	}
	if value == "rcode://refused" { return nil }
	if hash := strings.LastIndex(value, "#"); hash >= 0 {
		selector := strings.ToUpper(strings.TrimSpace(value[hash+1:]))
		if selector != "DIRECT" && selector != "PROXY" { return fmt.Errorf("DNS 出口 selector 无效") }
		value = strings.TrimSpace(value[:hash])
	}
	host := value
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || u == nil || (u.Scheme != "udp" && u.Scheme != "tcp") ||
			u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("仅支持明文 IP、udp:// 或 tcp:// DNS 上游")
		}
		host = u.Host
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil { host = parsed }
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("DNS 上游必须使用明文字面 IP，不允许 DoH/DoT/DoQ 或域名")
	}
	if bootstrap && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()) {
		return fmt.Errorf("Bootstrap DNS 必须是可路由的明文 IP")
	}
	return nil
}

func validatePlainDNSValues(raw interface{}, field string, bootstrap bool) error {
	switch value := raw.(type) {
	case string:
		if err := validatePlainDNSUpstream(value, bootstrap); err != nil { return fmt.Errorf("%s: %w", field, err) }
	case []interface{}:
		for i, item := range value {
			text, ok := item.(string)
			if !ok { return fmt.Errorf("%s[%d] 必须是字符串", field, i) }
			if err := validatePlainDNSUpstream(text, bootstrap); err != nil { return fmt.Errorf("%s[%d]: %w", field, i, err) }
		}
	default:
		return fmt.Errorf("%s 必须是字符串或字符串数组", field)
	}
	return nil
}

func ensureV2NetDNSBootstrap(cfg map[string]interface{}, controllerHosts ...string) (bool, error) {
	if cfg == nil { return false, fmt.Errorf("Mihomo 配置为空") }
	changed := false
	dns, ok := cfg["dns"].(map[string]interface{})
	if !ok {
		if _, exists := cfg["dns"]; exists { return false, fmt.Errorf("Mihomo dns 配置必须是对象") }
		dns = map[string]interface{}{}; cfg["dns"] = dns; changed = true
	}
	policy, ok := dns["nameserver-policy"].(map[string]interface{})
	if !ok {
		if _, exists := dns["nameserver-policy"]; exists { return false, fmt.Errorf("Mihomo dns.nameserver-policy 必须是对象") }
		// No policy map is needed when the config has no domain-specific DNS rules.
		policy = map[string]interface{}{}
	}
	for key := range policy {
		if isV2NetDomainPattern(key) {
			delete(policy, key)
			changed = true
		}
	}
	// Legacy persistent volumes may still contain Mihomo's independent
	// fallback pool. Remove it before either Agent image starts the data plane
	// so all ordinary DNS continues to use the single Master-managed pool.
	for _, key := range []string{"fallback", "fallback-filter"} {
		if _, exists := dns[key]; exists {
			delete(dns, key)
			changed = true
		}
	}
	// Mihomo's DNS upstream requests must obey the same proxy routing
	// policy as application traffic. Never allow a controller payload to
	// disable this and bypass the DNS/proxy egress rules.
	// Normalize legacy encrypted resolver values without blocking Agent startup.
	// A legacy ordinary pool becomes fail-closed until the Master delivers its
	// approved plaintext pool; Bootstrap pools fall back to literal-IP defaults.
	if raw, exists := dns["nameserver"]; exists {
		if err := validatePlainDNSValues(raw, "Mihomo dns.nameserver", false); err != nil {
			dns["nameserver"] = []interface{}{"rcode://refused"}
			changed = true
		}
	}
	if raw, exists := dns["nameserver-policy"]; exists {
		policies, ok := raw.(map[string]interface{})
		if !ok { return false, fmt.Errorf("Mihomo dns.nameserver-policy 必须是对象") }
		for key, value := range policies {
			if err := validatePlainDNSValues(value, "Mihomo dns.nameserver-policy."+key, false); err != nil {
				delete(dns, "nameserver-policy")
				changed = true
				break
			}
		}
	}
	defaultBootstrap, hasDefaultBootstrap := dns["default-nameserver"]
	if !hasDefaultBootstrap || defaultBootstrap == nil {
		dns["default-nameserver"] = []interface{}{"223.5.5.5", "223.6.6.6"}
		changed = true
	} else if err := validatePlainDNSValues(defaultBootstrap, "Mihomo dns.default-nameserver", true); err != nil {
		dns["default-nameserver"] = []interface{}{"223.5.5.5", "223.6.6.6"}
		changed = true
	}
	if value, ok := dns["respect-rules"].(bool); !ok || !value {
		dns["respect-rules"] = true
		changed = true
	}
	// Mihomo requires proxy-server-nameserver when respect-rules is enabled.
	// Keep proxy-hostname bootstrap independent from the proxy being built by
	// using the same literal-IP plaintext DNS endpoints as the controller bootstrap.
	proxyBootstrap, ok := dns["proxy-server-nameserver"].([]interface{})
	if !ok {
		if raw, exists := dns["proxy-server-nameserver"]; exists && raw != nil {
			return false, fmt.Errorf("Mihomo dns.proxy-server-nameserver 必须是字符串数组")
		}
		proxyBootstrap = []interface{}{}
	}
	if len(proxyBootstrap) == 0 || validatePlainDNSValues(proxyBootstrap, "Mihomo dns.proxy-server-nameserver", true) != nil {
		proxyBootstrap = []interface{}{"223.5.5.5", "223.6.6.6"}
		dns["proxy-server-nameserver"] = proxyBootstrap
		changed = true
	}
	if !strings.EqualFold(strings.TrimSpace(fmt.Sprint(dns["fake-ip-filter-mode"])), "blacklist") {
		dns["fake-ip-filter-mode"] = "blacklist"; changed = true
	}
	fakeIPFilter, ok := dns["fake-ip-filter"].([]interface{})
	if !ok {
		switch existing := dns["fake-ip-filter"].(type) {
		case nil: fakeIPFilter = []interface{}{}
		case string: fakeIPFilter = []interface{}{existing}
		default: return false, fmt.Errorf("Mihomo dns.fake-ip-filter 必须是字符串数组")
		}
	}
	normalizedFilter := make([]interface{}, 0, len(fakeIPFilter)+1)
	hasV2NetException := false
	for _, raw := range fakeIPFilter {
		value, ok := raw.(string)
		if ok && isV2NetDomainPattern(value) {
			if strings.EqualFold(strings.TrimSpace(value), "+.v2net.cc") && !hasV2NetException {
				normalizedFilter = append(normalizedFilter, "+.v2net.cc")
				hasV2NetException = true
			}
			continue
		}
		normalizedFilter = append(normalizedFilter, raw)
	}
	if !hasV2NetException {
		normalizedFilter = append(normalizedFilter, "+.v2net.cc")
	}
	if fmt.Sprint(normalizedFilter) != fmt.Sprint(fakeIPFilter) {
		changed = true
	}
	fakeIPFilter = normalizedFilter
	dns["fake-ip-filter"] = fakeIPFilter
	rawRules, ok := cfg["rules"].([]interface{})
	if !ok {
		if _, exists := cfg["rules"]; exists { return false, fmt.Errorf("Mihomo rules 必须是数组") }
		rawRules = []interface{}{}
	}
	requiredRules := []string{"IP-CIDR,223.5.5.5/32,DIRECT,no-resolve","IP-CIDR,223.6.6.6/32,DIRECT,no-resolve"}
	next := make([]interface{}, 0, len(rawRules)+len(requiredRules))
	for _, raw := range rawRules {
		value, isString := raw.(string)
		if isString {
			parts := strings.Split(strings.TrimSpace(value), ",")
			if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[0]), "IP-CIDR") {
				cidr := strings.TrimSpace(parts[1])
				if cidr == "223.5.5.5/32" || cidr == "223.6.6.6/32" {
					continue
				}
			}
		}
		next = append(next, raw)
	}
	insertAt := len(next)
	for i, raw := range next {
		if value, ok := raw.(string); ok {
			parts := strings.Split(strings.TrimSpace(value), ",")
			if len(parts) > 0 && strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") {
				insertAt = i
				break
			}
		}
	}
	next = append(next, make([]interface{}, len(requiredRules))...)
	copy(next[insertAt+len(requiredRules):], next[insertAt:len(next)-len(requiredRules)])
	for i, rule := range requiredRules { next[insertAt+i] = rule }
	if len(next) != len(rawRules) || fmt.Sprint(next) != fmt.Sprint(rawRules) { changed = true }
	cfg["rules"] = next
	return changed, nil
}

func setCentralRouteExclusions(cfg map[string]interface{}, centralURL string) ([]string, bool, error) {
	controllerHost := ""
	centralURLForParse := strings.TrimSpace(centralURL)
	if centralURLForParse != "" && !strings.Contains(centralURLForParse, "://") {
		centralURLForParse = "https://" + centralURLForParse
	}
	if parsed, err := url.Parse(centralURLForParse); err == nil {
		controllerHost = parsed.Hostname()
	}
	domainRuleChanged := ensureV2NetDirectRule(cfg, controllerHost)
	dnsBootstrapChanged, bootstrapErr := ensureV2NetDNSBootstrap(cfg, controllerHost)
	if bootstrapErr != nil {
		return nil, domainRuleChanged, bootstrapErr
	}
	// RouterOS uses a managed TUN with automatic route installation disabled.
	// The container default route remains on its VETH, so the control-plane
	// hostname does not need a Mihomo route-exclusion lookup.
	if isRouterOSRuntime() {
		tun, ok := cfg["tun"].(map[string]interface{})
		if !ok {
			return nil, domainRuleChanged || dnsBootstrapChanged, fmt.Errorf("Mihomo 配置缺少 tun 块")
		}
		changed := domainRuleChanged || dnsBootstrapChanged
		for _, key := range []string{"route-exclude-address", "route-exclude-address6"} {
			if _, exists := tun[key]; exists {
				delete(tun, key)
				changed = true
			}
		}
		if err := writeManagedRouteCIDRs(nil); err != nil {
			return nil, changed, fmt.Errorf("清理 RouterOS 不适用的动态主控地址记录失败: %w", err)
		}
		return nil, changed, nil
	}
	cidrs, err := resolvedCentralRouteCIDRs(centralURL)
	if err != nil {
		return nil, domainRuleChanged || dnsBootstrapChanged, err
	}
	tun, ok := cfg["tun"].(map[string]interface{})
	if !ok {
		return nil, domainRuleChanged || dnsBootstrapChanged, fmt.Errorf("Mihomo 配置缺少 tun 块")
	}
	managed := readManagedRouteCIDRs()
	values, _ := tun["route-exclude-address"].([]interface{})
	seen := map[string]bool{}
	next := make([]interface{}, 0, len(values)+len(cidrs))
	changed := domainRuleChanged || dnsBootstrapChanged
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" || seen[text] {
			continue
		}
		if managed[text] {
			isCurrent := false
			for _, cidr := range cidrs {
				if text == cidr {
					isCurrent = true
					break
				}
			}
			if !isCurrent {
				changed = true
				continue
			}
		}
		seen[text] = true
		next = append(next, text)
	}
	for _, cidr := range cidrs {
		if !seen[cidr] {
			seen[cidr] = true
			next = append(next, cidr)
			changed = true
		}
	}
	for oldCIDR := range managed {
		found := false
		for _, newCIDR := range cidrs {
			if oldCIDR == newCIDR {
				found = true
				break
			}
		}
		if !found {
			changed = true
		}
	}
	if changed {
		tun["route-exclude-address"] = next
	}
	return cidrs, changed, nil
}

func addCentralRouteExclusions(cfg map[string]interface{}, centralURL string) (bool, error) {
	_, changed, err := setCentralRouteExclusions(cfg, centralURL)
	return changed, err
}

// commitRouteConfig reports whether the candidate became visible even when
// the atomic writer returns an error after rename (for example, directory
// fsync failure). Callers must preserve the candidate and fail closed on error.
func commitRouteConfig(path string, candidate []byte, write func(string, []byte, os.FileMode) error) (bool, error) {
	if write == nil {
		write = atomicWriteFile
	}
	if err := write(path, candidate, 0600); err != nil {
		current, readErr := os.ReadFile(path)
		if readErr == nil && bytes.Equal(current, candidate) {
			return true, err
		}
		return false, err
	}
	return true, nil
}

func refreshCentralRouteExclusions(centralURL string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigApplyLockTimeout)
	defer cancel()
	return refreshCentralRouteExclusionsContext(ctx, centralURL)
}

func refreshCentralRouteExclusionsContext(ctx context.Context, centralURL string) (bool, error) {
	path := mihomoConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return false, err
	}
	cidrs, changed, err := setCentralRouteExclusions(cfg, centralURL)
	if err != nil || !changed {
		return false, err
	}
	normalized, err := yaml.Marshal(cfg)
	if err != nil {
		return false, err
	}
	validationFile, err := os.CreateTemp(mihomoHome(), ".mihomo-route-validate-*")
	if err != nil {
		return false, err
	}
	validationPath := validationFile.Name()
	defer os.Remove(validationPath)
	if err := validationFile.Chmod(0600); err != nil {
		_ = validationFile.Close()
		return false, err
	}
	if _, err := validationFile.Write(normalized); err != nil {
		_ = validationFile.Close()
		return false, err
	}
	if err := validationFile.Close(); err != nil {
		return false, err
	}
	validationOutput, validationErr := validateMihomoConfigWithContext(ctx, mihomoBinaryPath(), validationPath)
	if validationErr != nil {
		return false, fmt.Errorf("主控直连排除配置未通过 Mihomo 校验: %s: %w", safeMihomoValidationDiagnostic(validationOutput), safeMihomoValidationError(validationErr))
	}
	tmp, err := os.CreateTemp(mihomoHome(), ".mihomo-route-*")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if _, err := tmp.Write(normalized); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	// Do not snapshot or restore old config; callers lock the runtime on failure.
	committed, writeErr := commitRouteConfig(path, normalized, atomicWriteFile)
	if writeErr != nil {
		return committed, writeErr
	}
	_ = os.Remove(tmpPath)
	if err := writeManagedRouteCIDRs(cidrs); err != nil {
		return true, fmt.Errorf("已更新 TUN 排除地址，但保存动态地址记录失败: %w", err)
	}
	return true, nil
}

// mihomoConfigApplyMu serializes controller YAML updates and dynamic route
// exclusion refreshes. The latter now runs asynchronously beside the WebSocket
// session and must never race a controller config apply or rollback.
var mihomoConfigApplyMu sync.Mutex

const mihomoConfigApplyLockTimeout = 90 * time.Second
const mihomoConfigValidationTimeout = 45 * time.Second

func lockMihomoConfigApply(ctx context.Context) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lockCtx, cancel := context.WithTimeout(ctx, mihomoConfigApplyLockTimeout)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if mihomoConfigApplyMu.TryLock() {
			if err := lockCtx.Err(); err != nil {
				mihomoConfigApplyMu.Unlock()
				return nil, err
			}
			return mihomoConfigApplyMu.Unlock, nil
		}
		select {
		case <-lockCtx.Done():
			return nil, lockCtx.Err()
		case <-ticker.C:
		}
	}
}

func refreshAndApplyCentralRouteExclusions(centralURL string) error {
	ctx, cancel := context.WithTimeout(context.Background(), mihomoConfigApplyLockTimeout)
	defer cancel()
	return refreshAndApplyCentralRouteExclusionsContext(ctx, centralURL)
}

func refreshAndApplyCentralRouteExclusionsContext(ctx context.Context, centralURL string) error {
	unlock, err := lockMihomoConfigApply(ctx)
	if err != nil {
		return err
	}
	defer unlock()

	// Route reconciliation must not invalidate a durable Apply request while
	// its Master ACK is pending. Apply reservation uses the same mutex.
	lifecycle, lifecycleErr := readAgentRuntimeLifecycleState()
	if lifecycleErr != nil {
		return fmt.Errorf("读取 Agent 生命周期状态以协调动态路由失败: %w", lifecycleErr)
	}
	if lifecycle.Mode == agentRuntimeManagedPending || lifecycle.Mode == agentRuntimeLocked {
		return nil
	}

	changed, err := refreshCentralRouteExclusionsContext(ctx, centralURL)
	if err != nil {
		if changed {
			return failStopRouteRefresh(fmt.Errorf("动态主控路由候选配置已写入，但状态记录提交失败: %w", err), lockAgentRuntimeLifecycle)
		}
		return err
	}
	if !changed {
		return nil
	}
	if err := reloadMihomo(); err != nil {
		return failStopRouteRefresh(fmt.Errorf("动态主控路由重载失败，候选配置保留: %w", err), lockAgentRuntimeLifecycle)
	}
	return nil
}

