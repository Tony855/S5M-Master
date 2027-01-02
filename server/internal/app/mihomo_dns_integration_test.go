package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"s5m-server/internal/mihomodns"

	"gopkg.in/yaml.v3"
)

// TestMihomoDNSCoreIntegration runs only in the pinned-Core CI job. It exercises
// the real v1.19.35 DNS engine against a deterministic local DoH endpoint and
// an observable SOCKS5 egress. Unit tests remain responsible for fast policy
// transformation coverage.
func TestMihomoDNSCoreIntegration(t *testing.T) {
	binary := strings.TrimSpace(os.Getenv("S5M_MIHOMO_BIN"))
	if binary == "" {
		t.Skip("S5M_MIHOMO_BIN is not set; run scripts/tests/mihomo-dns-core-integration.sh")
	}
	version, err := exec.Command(binary, "-v").CombinedOutput()
	if err != nil || !bytes.Contains(version, []byte("v1.19.35")) {
		t.Fatalf("Mihomo Core must be v1.19.35; output=%q err=%v", version, err)
	}

	t.Run("fake-ip-exclusion-uses-proxy-routed-default-doh", func(t *testing.T) {
		doh := newDeterministicDoH(t, "203.0.113.42")
		defer doh.Close()

		caFile := filepath.Join(t.TempDir(), "mihomo-test-ca.pem")
		if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: doh.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		oldCertFile, hadCertFile := os.LookupEnv("SSL_CERT_FILE")
		if err := os.Setenv("SSL_CERT_FILE", caFile); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if hadCertFile {
				_ = os.Setenv("SSL_CERT_FILE", oldCertFile)
			} else {
				_ = os.Unsetenv("SSL_CERT_FILE")
			}
		}()

		socks, requests := startObservedSOCKS5(t)
		defer socks.Close()

		dnsPort := freePort(t, "udp")
		proxyPort := socks.Addr().(*net.TCPAddr).Port
		raw, err := buildConfigFromProxiesWithMode([]Proxy{{
			Name: "test-egress", Type: "socks5", Server: "127.0.0.1",
			Port: proxyPort, Enabled: true,
		}}, "", "integration-secret", "rule", "")
		if err != nil {
			t.Fatalf("build generated config: %v", err)
		}
		// Point the generated default nameserver at the controlled DoH endpoint.
		// ApplyWithDNSSettings must attach #PROXY to this ordinary resolver.
		var config map[string]any
		if err := yaml.Unmarshal([]byte(raw), &config); err != nil {
			t.Fatalf("decode generated config: %v", err)
		}
		dns := config["dns"].(map[string]any)
		dns["listen"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(dnsPort))
		dns["nameserver"] = []any{doh.URL + "/dns-query"}
		delete(dns, "nameserver-policy") // bind.v2net.cc must use the default pool.
		tun := config["tun"].(map[string]any)
		tun["enable"] = false // isolate DNS engine behavior from host TUN privileges.
		delete(tun, "dns-hijack")
		config["mixed-port"] = freePort(t, "tcp")
		delete(config, "external-controller")
		candidate, err := yaml.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		candidateText, err := mihomodns.ApplyWithDNSSettings(string(candidate), true, true, []string{"tls://223.5.5.5"}, []string{doh.URL + "/dns-query"})
		if err != nil {
			t.Fatalf("apply managed DNS policy: %v", err)
		}
		if !strings.Contains(candidateText, doh.URL+"/dns-query#PROXY") {
			t.Fatalf("generated default DoH upstream was not routed through PROXY:\n%s", candidateText)
		}
		runMihomoDNSAndAssert(t, binary, candidateText, dnsPort, func(response []byte) {
			got := parseDNSAAnswer(t, response)
			if got != "203.0.113.42" {
				t.Fatalf("bind.v2net.cc answer = %s, want real DoH answer 203.0.113.42 (not Fake-IP)", got)
			}
		})

		select {
		case target := <-requests:
			if !strings.Contains(target, "127.0.0.1:") {
				t.Fatalf("DoH connection did not traverse the observed SOCKS5 proxy: %q", target)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no DoH CONNECT request was observed through the configured PROXY egress")
		}
	})

	t.Run("no-proxy-remains-refused", func(t *testing.T) {
		dnsPort := freePort(t, "udp")
		raw, err := buildConfigFromProxiesWithMode(nil, "", "integration-secret", "rule", "")
		if err != nil {
			t.Fatalf("build no-proxy config: %v", err)
		}
		doh := newDeterministicDoH(t, "203.0.113.43")
		defer doh.Close()
		candidate, err := mihomodns.ApplyWithDNSSettings(raw, false, true, []string{"tls://223.5.5.5"}, []string{doh.URL + "/dns-query"})
		if err != nil {
			t.Fatalf("apply no-proxy DNS policy: %v", err)
		}
		if !strings.Contains(candidate, "rcode://refused") || strings.Contains(candidate, doh.URL) {
			t.Fatalf("no-proxy config must remain REFUSED and must not retain the DoH upstream:\n%s", candidate)
		}
		var config map[string]any
		if err := yaml.Unmarshal([]byte(candidate), &config); err != nil {
			t.Fatal(err)
		}
		dns := config["dns"].(map[string]any)
		dns["listen"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(dnsPort))
		tun := config["tun"].(map[string]any)
		tun["enable"] = false
		delete(tun, "dns-hijack")
		config["mixed-port"] = freePort(t, "tcp")
		delete(config, "external-controller")
		candidateBytes, err := yaml.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		runMihomoDNSAndAssert(t, binary, string(candidateBytes), dnsPort, func(response []byte) {
			if response[3]&0x0f != 5 {
				t.Fatalf("no-proxy DNS RCODE = %d, want REFUSED (5)", response[3]&0x0f)
			}
		})
		if got := doh.requests.Load(); got != 0 {
			t.Fatalf("no-proxy REFUSED query unexpectedly reached DoH upstream %d times", got)
		}
	})

	t.Run("saved-refused-is-overridden-and-geosite-policy-wins", func(t *testing.T) {
		policyDoH := newDeterministicDoH(t, "203.0.113.44")
		defer policyDoH.Close()
		defaultDoH := newDeterministicDoH(t, "203.0.113.45")
		defer defaultDoH.Close()

		caFile := filepath.Join(t.TempDir(), "mihomo-test-ca.pem")
		bundle := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: policyDoH.Certificate().Raw}),
			pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: defaultDoH.Certificate().Raw})...)
		if err := os.WriteFile(caFile, bundle, 0600); err != nil { t.Fatal(err) }
		oldCertFile, hadCertFile := os.LookupEnv("SSL_CERT_FILE")
		if err := os.Setenv("SSL_CERT_FILE", caFile); err != nil { t.Fatal(err) }
		defer func() {
			if hadCertFile { _ = os.Setenv("SSL_CERT_FILE", oldCertFile) } else { _ = os.Unsetenv("SSL_CERT_FILE") }
		}()

		socks, requests := startObservedSOCKS5(t)
		defer socks.Close()
		proxyPort := socks.Addr().(*net.TCPAddr).Port
		raw, err := buildConfigFromProxiesWithMode([]Proxy{{
			Name: "test-egress", Type: "socks5", Server: "127.0.0.1", Port: proxyPort, Enabled: true,
		}}, "", "integration-secret", "rule", "")
		if err != nil { t.Fatalf("build generated config: %v", err) }

		var config map[string]any
		if err := yaml.Unmarshal([]byte(raw), &config); err != nil { t.Fatal(err) }
		dns := config["dns"].(map[string]any)
		// Model a previously saved node YAML sentinel. The current Master
		// pipeline makes its managed ordinary resolver authoritative.
		dns["nameserver"] = []any{"rcode://refused"}
		dns["nameserver-policy"] = map[string]any{"geosite:cn": []any{policyDoH.URL + "/dns-query"}}
		// Use redir-host in this subtest so the DNS packet returns the real
		// resolver answer instead of a synthetic Fake-IP mapping.
		dns["enhanced-mode"] = "redir-host"
		seed, err := yaml.Marshal(config)
		if err != nil { t.Fatal(err) }
		candidate, err := mihomodns.ApplyWithDNSSettings(string(seed), true, true,
			[]string{"tls://223.5.5.5"}, []string{defaultDoH.URL + "/dns-query"})
		if err != nil { t.Fatalf("apply Master DNS settings: %v", err) }
		if strings.Contains(candidate, "rcode://refused") ||
			!strings.Contains(candidate, defaultDoH.URL+"/dns-query#PROXY") ||
			!strings.Contains(candidate, policyDoH.URL+"/dns-query#PROXY") {
			t.Fatalf("Master default resolver and geosite policy were not correctly routed:\n%s", candidate)
		}

		makeLiveConfig := func() (string, int) {
			var live map[string]any
			if err := yaml.Unmarshal([]byte(candidate), &live); err != nil { t.Fatal(err) }
			dns := live["dns"].(map[string]any)
			port := freePort(t, "udp")
			dns["listen"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			tun := live["tun"].(map[string]any)
			tun["enable"] = false
			delete(tun, "dns-hijack")
			live["mixed-port"] = freePort(t, "tcp")
			delete(live, "external-controller")
			data, err := yaml.Marshal(live)
			if err != nil { t.Fatal(err) }
			return string(data), port
		}
		policyConfig, policyPort := makeLiveConfig()
		runMihomoDNSQueryAndAssert(t, binary, policyConfig, policyPort, "www.baidu.com", func(response []byte) {
			if got := parseDNSAAnswer(t, response); got != "203.0.113.44" {
				t.Fatalf("geosite:cn resolver answer = %s, want policy DoH answer 203.0.113.44", got)
			}
		})
		wantPolicyTarget := strings.TrimPrefix(policyDoH.URL, "https://")
		select {
		case target := <-requests:
			if target != wantPolicyTarget { t.Fatalf("geosite:cn DoH target = %q, want %q", target, wantPolicyTarget) }
		case <-time.After(3 * time.Second): t.Fatal("geosite:cn query did not traverse the configured PROXY egress")
		}

		defaultConfig, defaultPort := makeLiveConfig()
		runMihomoDNSQueryAndAssert(t, binary, defaultConfig, defaultPort, "bind.v2net.cc", func(response []byte) {
			if got := parseDNSAAnswer(t, response); got != "203.0.113.45" {
				t.Fatalf("non-geosite default resolver answer = %s, want Master DoH answer 203.0.113.45", got)
			}
		})
		wantDefaultTarget := strings.TrimPrefix(defaultDoH.URL, "https://")
		select {
		case target := <-requests:
			if target != wantDefaultTarget { t.Fatalf("default DoH target = %q, want %q", target, wantDefaultTarget) }
		case <-time.After(3 * time.Second): t.Fatal("default DoH query did not traverse the configured PROXY egress")
		}
	})


	t.Run("plaintext-udp-and-tcp-upstreams-use-direct-egress", func(t *testing.T) {
		for _, network := range []string{"udp", "tcp"} {
			t.Run(network, func(t *testing.T) {
				endpoint, requests := startObservedPlainDNSResolver(t, network)
				socks, _ := startObservedSOCKS5(t)
				defer socks.Close()
				proxyPort := socks.Addr().(*net.TCPAddr).Port
				raw, err := buildConfigFromProxiesWithMode([]Proxy{{
					Name: "test-egress", Type: "socks5", Server: "127.0.0.1",
					Port: proxyPort, Enabled: true,
				}}, "", "integration-secret", "rule", "")
				if err != nil { t.Fatalf("build generated config: %v", err) }
				resolver := network + "://" + endpoint
				candidate, err := mihomodns.ApplyWithDNSSettings(raw, true, true,
					[]string{"tls://223.5.5.5"}, []string{resolver})
				if err != nil { t.Fatalf("apply plaintext DNS settings: %v", err) }
				if !strings.Contains(candidate, resolver+"#DIRECT") {
					t.Fatalf("plaintext %s resolver was not explicitly routed DIRECT:\n%s", network, candidate)
				}
				var config map[string]any
				if err := yaml.Unmarshal([]byte(candidate), &config); err != nil { t.Fatal(err) }
				dns := config["dns"].(map[string]any)
				dns["enhanced-mode"] = "redir-host"
				port := freePort(t, "udp")
				dns["listen"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
				tun := config["tun"].(map[string]any)
				tun["enable"] = false
				delete(tun, "dns-hijack")
				config["mixed-port"] = freePort(t, "tcp")
				delete(config, "external-controller")
				live, err := yaml.Marshal(config)
				if err != nil { t.Fatal(err) }
				runMihomoDNSQueryAndAssert(t, binary, string(live), port, "bind.v2net.cc", func(response []byte) {
					if got := parseDNSAAnswer(t, response); got != "203.0.113.77" {
						t.Fatalf("%s DNS answer = %s, want 203.0.113.77", network, got)
					}
				})
				if got := requests.Load(); got == 0 {
					t.Fatalf("Mihomo did not send the DNS query over %s to the configured DIRECT resolver", network)
				}
			})
		}
	})

	// Platform entry defaults are intentionally different. The live DNS
	// listener test above disables TUN to avoid changing the CI host network.
	t.Run("linux-and-routeros-tun-defaults", func(t *testing.T) {
		linux, err := os.ReadFile(filepath.Join(repositoryRoot(t), "agent", "default-config.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		routeros, err := os.ReadFile(filepath.Join(repositoryRoot(t), "agent", "default-config-routeros.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !yamlHasPathValue(t, linux, "tun", "enable", true) {
			t.Fatal("Linux first-boot template must keep TUN enabled")
		}
		if !yamlHasPathValue(t, routeros, "tun", "enable", true) ||
			!yamlHasPathValue(t, routeros, "tun", "auto-route", false) ||
			!yamlHasPathValue(t, routeros, "tun", "auto-redirect", false) {
			t.Fatal("RouterOS first-boot template must use managed TUN without automatic host routing")
		}
		// Run the real pinned Core parser against both platform templates. RouterOS
		// TUN is enabled but auto-route/auto-redirect remain disabled, so validation
		// does not change the CI host's routes or interfaces.
		validateMihomoConfigWithCore(t, binary, linux)
		validateMihomoConfigWithCore(t, binary, routeros)
	})

	t.Run("linux-tun-dns-hijack-real-udp-and-tcp-traffic", func(t *testing.T) {
		if strings.TrimSpace(os.Getenv("S5M_TEST_TUN")) != "1" {
			t.Skip("set S5M_TEST_TUN=1 in the privileged Linux CI runner to exercise the real TUN path")
		}
		runLinuxTUNDNSHijack(t, binary)
	})
}


func startObservedPlainDNSResolver(t *testing.T, network string) (string, *atomic.Int64) {
	t.Helper()
	requests := &atomic.Int64{}
	reply := func(query []byte) []byte {
		if len(query) < 12 { return nil }
		response := append([]byte(nil), query...)
		response[2] = 0x81
		response[3] = 0x80
		response[6], response[7] = 0, 1
		response = append(response, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 30, 0, 4, 203, 0, 113, 77)
		requests.Add(1)
		return response
	}
	if network == "udp" {
		conn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil { t.Fatal(err) }
		t.Cleanup(func(){ _ = conn.Close() })
		go func() {
			buf := make([]byte, 4096)
			for {
				n, addr, err := conn.ReadFrom(buf)
				if err != nil { return }
				response := reply(buf[:n])
				if len(response) > 0 { _, _ = conn.WriteTo(response, addr) }
			}
		}()
		return conn.LocalAddr().String(), requests
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	t.Cleanup(func(){ _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil { return }
			go func(c net.Conn) {
				defer c.Close()
				var header [2]byte
				if _, err := io.ReadFull(c, header[:]); err != nil { return }
				query := make([]byte, int(binary.BigEndian.Uint16(header[:])))
				if _, err := io.ReadFull(c, query); err != nil { return }
				response := reply(query)
				if len(response) == 0 { return }
				binary.BigEndian.PutUint16(header[:], uint16(len(response)))
				_, _ = c.Write(append(header[:], response...))
			}(conn)
		}
	}()
	return listener.Addr().String(), requests
}

func runLinuxTUNDNSHijack(t *testing.T, mihomoBinary string) {
	t.Helper()
	if os.Geteuid() != 0 { t.Fatal("real Linux TUN DNS-hijack test must run as root") }
	if _, err := os.Stat("/dev/net/tun"); err != nil { t.Fatalf("/dev/net/tun is unavailable: %v", err) }
	ipBinary, err := exec.LookPath("ip")
	if err != nil { t.Fatalf("iproute2 is required for isolated TUN route setup: %v", err) }

	doh := newDeterministicDoH(t, "203.0.113.46")
	defer doh.Close()
	caFile := filepath.Join(t.TempDir(), "mihomo-tun-test-ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: doh.Certificate().Raw}), 0600); err != nil { t.Fatal(err) }
	oldCertFile, hadCertFile := os.LookupEnv("SSL_CERT_FILE")
	if err := os.Setenv("SSL_CERT_FILE", caFile); err != nil { t.Fatal(err) }
	defer func() {
		if hadCertFile { _ = os.Setenv("SSL_CERT_FILE", oldCertFile) } else { _ = os.Unsetenv("SSL_CERT_FILE") }
	}()

	socks, requests := startObservedSOCKS5(t)
	defer socks.Close()
	proxyPort := socks.Addr().(*net.TCPAddr).Port
	raw, err := buildConfigFromProxiesWithMode([]Proxy{{
		Name: "test-egress", Type: "socks5", Server: "127.0.0.1", Port: proxyPort, Enabled: true,
	}}, "", "integration-secret", "rule", "")
	if err != nil { t.Fatalf("build generated config: %v", err) }
	candidate, err := mihomodns.ApplyWithDNSSettings(raw, true, true,
		[]string{"tls://223.5.5.5"}, []string{doh.URL + "/dns-query"})
	if err != nil { t.Fatalf("apply Master DNS settings: %v", err) }
	var config map[string]any
	if err := yaml.Unmarshal([]byte(candidate), &config); err != nil { t.Fatal(err) }
	dns := config["dns"].(map[string]any)
	dns["enhanced-mode"] = "redir-host"
	tun := config["tun"].(map[string]any)
	device := "s5mtest0"
	tun["enable"] = true
	tun["stack"] = "system"
	tun["device"] = device
	tun["auto-route"] = false
	tun["auto-detect-interface"] = false
	tun["dns-hijack"] = []any{"any:53", "tcp://any:53"}
	config["mixed-port"] = freePort(t, "tcp")
	delete(config, "external-controller")
	liveConfig, err := yaml.Marshal(config)
	if err != nil { t.Fatal(err) }

	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, liveConfig, 0600); err != nil { t.Fatal(err) }
	if geositePath := strings.TrimSpace(os.Getenv("S5M_GEOSITE_DAT")); geositePath != "" {
		geo, err := os.ReadFile(geositePath)
		if err != nil { t.Fatalf("read pinned geosite.dat: %v", err) }
		if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), geo, 0600); err != nil { t.Fatalf("stage geosite.dat: %v", err) }
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, mihomoBinary, "-d", dir, "-f", configPath)
	var logs lockedBuffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil { t.Fatalf("start Mihomo with Linux TUN: %v", err) }
	processDone := make(chan struct{})
	var processErr error
	go func() { processErr = cmd.Wait(); close(processDone) }()
	defer func() {
		cancel()
		select {
		case <-processDone:
		default:
			_ = cmd.Process.Kill()
			<-processDone
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if err := exec.Command(ipBinary, "link", "show", "dev", device).Run(); err == nil { break }
		select {
		case <-processDone: t.Fatalf("Mihomo exited before creating TUN %s: err=%v logs=%s", device, processErr, logs.String())
		default:
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := exec.Command(ipBinary, "link", "show", "dev", device).Run(); err != nil {
		t.Fatalf("Mihomo did not create Linux TUN device %s: %v; logs=%s", device, err, logs.String())
	}
	if output, err := exec.Command(ipBinary, "route", "add", "198.19.0.0/16", "dev", device).CombinedOutput(); err != nil {
		t.Fatalf("install isolated test route through %s: %v; output=%s", device, err, output)
	}
	defer func() { _ = exec.Command(ipBinary, "route", "del", "198.19.0.0/16", "dev", device).Run() }()

	runQuery := func(network, name string) []byte {
		t.Helper()
		target := net.JoinHostPort("198.19.0.1", "53")
		if network == "udp" {
			conn, err := net.DialTimeout("udp", target, 2*time.Second)
			if err != nil { t.Fatalf("dial routed UDP DNS: %v", err) }
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := conn.Write(buildDNSAQuery(name)); err != nil { t.Fatalf("write routed UDP DNS query: %v", err) }
			buf := make([]byte, 1500)
			n, err := conn.Read(buf)
			if err != nil { t.Fatalf("read routed UDP DNS response: %v; logs=%s", err, logs.String()) }
			return append([]byte(nil), buf[:n]...)
		}
		conn, err := net.DialTimeout("tcp", target, 3*time.Second)
		if err != nil { t.Fatalf("dial routed TCP DNS: %v", err) }
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		query := buildDNSAQuery(name)
		frame := append([]byte{byte(len(query) >> 8), byte(len(query))}, query...)
		if _, err := conn.Write(frame); err != nil { t.Fatalf("write routed TCP DNS query: %v", err) }
		header := make([]byte, 2)
		if _, err := io.ReadFull(conn, header); err != nil { t.Fatalf("read routed TCP DNS frame: %v; logs=%s", err, logs.String()) }
		response := make([]byte, int(binary.BigEndian.Uint16(header)))
		if _, err := io.ReadFull(conn, response); err != nil { t.Fatalf("read routed TCP DNS response: %v; logs=%s", err, logs.String()) }
		return response
	}
	for _, tc := range []struct{ network, name string }{{"udp", "bind.v2net.cc"}, {"tcp", "tun-dns.example"}} {
		response := runQuery(tc.network, tc.name)
		if got := parseDNSAAnswer(t, response); got != "203.0.113.46" {
			t.Fatalf("%s TUN DNS answer for %s = %s, want 203.0.113.46", tc.network, tc.name, got)
		}
	}

	if got := doh.requests.Load(); got < 2 {
		t.Fatalf("expected both UDP and TCP TUN DNS queries to reach DoH, observed %d requests", got)
	}
	wantTarget := strings.TrimPrefix(doh.URL, "https://")
	select {
	case target := <-requests:
		if target != wantTarget { t.Fatalf("TUN DoH egress target = %q, want proxy target %q", target, wantTarget) }
	case <-time.After(3 * time.Second):
		t.Fatal("TUN DNS queries did not traverse the configured SOCKS5 PROXY egress")
	}
}

func validateMihomoConfigWithCore(t *testing.T, binary string, data []byte) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(configPath, data, 0600); err != nil { t.Fatal(err) }
	if geositePath := strings.TrimSpace(os.Getenv("S5M_GEOSITE_DAT")); geositePath != "" {
		geo, err := os.ReadFile(geositePath)
		if err != nil { t.Fatalf("read pinned geosite.dat: %v", err) }
		if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), geo, 0600); err != nil { t.Fatalf("stage geosite.dat: %v", err) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "-t", "-d", dir, "-f", configPath).CombinedOutput()
	if err != nil { t.Fatalf("Mihomo Core rejected platform template: %v; output=%s", err, output) }
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

func yamlHasPathValue(t *testing.T, data []byte, parent, key string, want bool) bool {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	m, ok := doc[parent].(map[string]any)
	return ok && m[key] == want
}

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		conn, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.LocalAddr().(*net.UDPAddr).Port
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type deterministicDoH struct { *httptest.Server; requests atomic.Int64 }

func newDeterministicDoH(t *testing.T, answer string) *deterministicDoH {
	t.Helper()
	ip := net.ParseIP(answer).To4()
	if ip == nil {
		t.Fatalf("invalid test answer IP %q", answer)
	}
	result := &deterministicDoH{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result.requests.Add(1)
		var query []byte
		var err error
		if r.Method == http.MethodGet {
			query, err = base64.RawURLEncoding.DecodeString(r.URL.Query().Get("dns"))
		} else {
			query, err = io.ReadAll(r.Body)
		}
		if err != nil || len(query) < 17 {
			http.Error(w, "invalid DNS query", http.StatusBadRequest)
			return
		}
		response, err := makeDNSAResponse(query, ip)
		if err != nil {
			http.Error(w, "invalid DNS question", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(response)
	}))
	result.Server = server
	return result
}

func makeDNSAResponse(query []byte, answer net.IP) ([]byte, error) {
	offset := 12
	for {
		if offset >= len(query) {
			return nil, fmt.Errorf("truncated DNS name")
		}
		length := int(query[offset])
		offset++
		if length == 0 {
			break
		}
		if length&0xc0 != 0 || offset+length > len(query) {
			return nil, fmt.Errorf("unsupported or truncated DNS label")
		}
		offset += length
	}
	if offset+4 > len(query) {
		return nil, fmt.Errorf("truncated DNS question")
	}
	questionEnd := offset + 4
	if binary.BigEndian.Uint16(query[offset:offset+2]) != 1 {
		return nil, fmt.Errorf("test DNS endpoint only supports A queries")
	}
	response := append([]byte(nil), query[:questionEnd]...)
	flags := binary.BigEndian.Uint16(response[2:4])
	flags = (flags | 0x8000 | 0x0080) &^ 0x0200
	binary.BigEndian.PutUint16(response[2:4], flags)
	binary.BigEndian.PutUint16(response[6:8], 1)
	binary.BigEndian.PutUint16(response[8:10], 0)
	binary.BigEndian.PutUint16(response[10:12], 0)
	answerRR := []byte{0xc0, 0x0c, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00, 0x3c, 0x00, 0x04}
	response = append(response, answerRR...)
	response = append(response, answer...)
	return response, nil
}

func parseDNSAAnswer(t *testing.T, response []byte) string {
	t.Helper()
	if len(response) < 12 || response[3]&0x0f != 0 {
		t.Fatalf("DNS query failed: response=%x", response)
	}
	offset := 12
	for offset < len(response) && response[offset] != 0 {
		offset += int(response[offset]) + 1
	}
	offset += 5 // root label plus QTYPE/QCLASS
	if offset+12 > len(response) {
		t.Fatalf("DNS response has no answer: %x", response)
	}
	if response[offset] == 0xc0 {
		offset += 2
	} else {
		for offset < len(response) && response[offset] != 0 {
			offset += int(response[offset]) + 1
		}
		offset++
	}
	if offset+10 > len(response) || binary.BigEndian.Uint16(response[offset:offset+2]) != 1 {
		t.Fatalf("DNS response has no A record: %x", response)
	}
	length := int(binary.BigEndian.Uint16(response[offset+8 : offset+10]))
	start := offset + 10
	if length != 4 || start+length > len(response) {
		t.Fatalf("invalid A record length in DNS response: %x", response)
	}
	return net.IP(response[start : start+length]).String()
}

func buildDNSAQuery(name string) []byte {
	packet := make([]byte, 12)
	binary.BigEndian.PutUint16(packet[0:2], 0x5a31)
	binary.BigEndian.PutUint16(packet[2:4], 0x0100)
	binary.BigEndian.PutUint16(packet[4:6], 1)
	for _, label := range strings.Split(name, ".") {
		packet = append(packet, byte(len(label)))
		packet = append(packet, label...)
	}
	packet = append(packet, 0, 0, 1, 0, 1)
	return packet
}

func runMihomoDNSAndAssert(t *testing.T, binary, config string, port int, assert func([]byte)) {
	runMihomoDNSQueryAndAssert(t, binary, config, port, "bind.v2net.cc", assert)
}

func runMihomoDNSQueryAndAssert(t *testing.T, binary, config string, port int, queryName string, assert func([]byte)) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if geositePath := strings.TrimSpace(os.Getenv("S5M_GEOSITE_DAT")); geositePath != "" {
		data, err := os.ReadFile(geositePath)
		if err != nil { t.Fatalf("read pinned geosite.dat: %v", err) }
		if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), data, 0600); err != nil { t.Fatalf("stage geosite.dat: %v", err) }
	}
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "-d", dir, "-f", configPath)
	var logs lockedBuffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Mihomo: %v", err)
	}
	processDone := make(chan struct{})
	var processErr error
	go func() {
		processErr = cmd.Wait()
		close(processDone)
	}()
	defer func() {
		select {
		case <-processDone:
		default:
			_ = cmd.Process.Kill()
			<-processDone
		}
	}()
	query := buildDNSAQuery(queryName)
	deadline := time.Now().Add(12 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-processDone:
			t.Fatalf("Mihomo exited before DNS query: err=%v logs=%s", processErr, logs.String())
		default:
		}
		conn, err := net.DialTimeout("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 250*time.Millisecond)
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(700 * time.Millisecond))
			_, writeErr := conn.Write(query)
			if writeErr == nil {
				buf := make([]byte, 1500)
				n, readErr := conn.Read(buf)
				_ = conn.Close()
				if readErr == nil {
					assert(buf[:n])
					return
				}
				lastErr = readErr
			} else {
				lastErr = writeErr
				_ = conn.Close()
			}
		} else {
			lastErr = err
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("Mihomo DNS listener did not return a response: last error=%v logs=%s", lastErr, logs.String())
}

func startObservedSOCKS5(t *testing.T) (net.Listener, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan string, 8)
		go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				header := make([]byte, 2)
				if _, err := io.ReadFull(client, header); err != nil {
					return
				}
				methods := make([]byte, int(header[1]))
				if _, err := io.ReadFull(client, methods); err != nil {
					return
				}
				_, _ = client.Write([]byte{5, 0})
				request := make([]byte, 4)
				if _, err := io.ReadFull(client, request); err != nil || request[1] != 1 {
					return
				}
				var host string
				switch request[3] {
				case 1:
					address := make([]byte, 4)
					if _, err := io.ReadFull(client, address); err != nil { return }
					host = net.IP(address).String()
				case 3:
					length := []byte{0}
					if _, err := io.ReadFull(client, length); err != nil { return }
					address := make([]byte, int(length[0]))
					if _, err := io.ReadFull(client, address); err != nil { return }
					host = string(address)
				case 4:
					address := make([]byte, 16)
					if _, err := io.ReadFull(client, address); err != nil { return }
					host = net.IP(address).String()
				default:
					return
				}
				portBytes := make([]byte, 2)
				if _, err := io.ReadFull(client, portBytes); err != nil { return }
				port := binary.BigEndian.Uint16(portBytes)
				target := net.JoinHostPort(host, strconv.Itoa(int(port)))
				select { case requests <- target: default: }
				upstream, err := net.DialTimeout("tcp", target, 5*time.Second)
				if err != nil {
					_, _ = client.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer upstream.Close()
				_, _ = client.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(upstream, client); done <- struct{}{} }()
				go func() { _, _ = io.Copy(client, upstream); done <- struct{}{} }()
				<-done
			}(conn)
		}
	}()
	return listener, requests
}


type lockedBuffer struct {
	mu sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}
