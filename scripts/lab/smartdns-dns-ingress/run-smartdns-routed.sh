#!/usr/bin/env bash
set -Eeuxo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
[[ "$EUID" -eq 0 ]] || { echo "run with sudo/root" >&2; exit 1; }
for cmd in docker ip sysctl nft; do command -v "$cmd" >/dev/null || { echo "$cmd is required" >&2; exit 1; }; done
[[ -x "$ROOT/.runtime/smartdns" ]] || { echo "missing $ROOT/.runtime/smartdns; build the pinned SmartDNS builder first" >&2; exit 1; }
SERVER=s5m-smartdns-real-daemon-lab
NET_IN=s5m-smartdns-real-ingress
LAN_BR=br-s5m-lan
NS_A=s5m-smart-client-a
NS_B=s5m-smart-client-b
NS_C=s5m-smart-client-c
PROXY_A=s5m-smart-socks-a
PROXY_B=s5m-smart-socks-b
MIHOMO=s5m-mihomo-real-listener-lab
DOT_A=s5m-smartdns-dot-a
DOT_B=s5m-smartdns-dot-b
PROXY_C=s5m-smart-socks-v6
LOG_DIR=""
LIFECYCLE_DIR=""
CAPTURE_PID=""
cleanup() {
  if [[ -n "$CAPTURE_PID" ]]; then
    kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
    wait "$CAPTURE_PID" >/dev/null 2>&1 || true
  fi
  docker rm -f "$MIHOMO" "$PROXY_A" "$PROXY_B" "$PROXY_C" "$DOT_A" "$DOT_B" "$SERVER" >/dev/null 2>&1 || true
  docker network rm "$NET_IN" >/dev/null 2>&1 || true
  if [[ -n "$LIFECYCLE_DIR" && -f "$LIFECYCLE_DIR/firewall.json" ]]; then
    S5M_INGRESS_ATTESTATION="$LIFECYCLE_DIR/attestation.json" \
    S5M_INGRESS_LOCK="$LIFECYCLE_DIR/controller.lock" \
      python3 "$ROOT/../../host-ingress/controller.py" remove --attestation "$LIFECYCLE_DIR/attestation.json" >/dev/null 2>&1 || true
  fi
  [[ -z "$LOG_DIR" ]] || rm -rf "$LOG_DIR"
  [[ -z "$LIFECYCLE_DIR" ]] || rm -rf "$LIFECYCLE_DIR"
  ip netns del "$NS_A" >/dev/null 2>&1 || true
  ip netns del "$NS_B" >/dev/null 2>&1 || true
  ip netns del "$NS_C" >/dev/null 2>&1 || true
  ip link del "$LAN_BR" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
ip link add "$LAN_BR" type bridge
ip addr add 192.168.50.1/24 dev "$LAN_BR"
ip -6 addr add fd31:50::1/64 dev "$LAN_BR"
ip link set "$LAN_BR" up
if [[ "$(sysctl -n net.ipv4.ip_forward)" != "1" ]]; then
  sysctl -w net.ipv4.ip_forward=1 >/dev/null
fi
if [[ "$(sysctl -n net.ipv6.conf.all.forwarding)" != "1" ]]; then
  sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null
fi
for spec in "$NS_A 192.168.50.10 vsa" "$NS_B 192.168.50.20 vsb" "$NS_C 192.168.50.30 vsc"; do
  read -r ns address veth <<<"$spec"
  host_veth="${veth}-host"
  ip netns add "$ns"
  ip link add "$host_veth" type veth peer name eth0 netns "$ns"
  ip link set "$host_veth" master "$LAN_BR"
  ip link set "$host_veth" up
  ip -n "$ns" link set lo up
  ip -n "$ns" addr add "$address/24" dev eth0
  ip -n "$ns" link set eth0 up
  ip -n "$ns" route add 172.31.0.0/24 via 192.168.50.1
done
# Client A is explicitly mapped on IPv6; client C remains unmapped.
ip -n "$NS_A" -6 addr add fd31:50::10/64 dev eth0
ip -n "$NS_C" -6 addr add fd31:50::30/64 dev eth0
ip -n "$NS_A" -6 route add fd31:31:1::/64 via fd31:50::1
ip -n "$NS_C" -6 route add fd31:31:1::/64 via fd31:50::1
# Keep the ordinary Docker bridge as the default egress network. Start a
# harmless placeholder first, then use the production host helper to attach
# the routed endpoint before SmartDNS binds its exact ingress address.
docker create --name "$SERVER" --restart no --network bridge \
  -p 127.0.0.1::6055/udp -p 127.0.0.1::6055/tcp \
  -p '[::1]::6055/udp' -p '[::1]::6055/tcp' \
  --cap-drop ALL --security-opt no-new-privileges:true \
  --entrypoint /bin/sh s5m-smartdns-routed-lab -c 'sleep 3600' >/dev/null
docker start "$SERVER" >/dev/null
sleep 1
LIFECYCLE_DIR="$(mktemp -d /run/s5m-smartdns-lifecycle.XXXXXX)"
cat >"$LIFECYCLE_DIR/network.json" <<EOF
{
  "version": 1,
  "network": "$NET_IN",
  "container": "$SERVER",
  "interface": "$LAN_BR",
  "ipv4_subnet": "172.31.0.0/24",
  "ipv4_gateway": "172.31.0.1",
  "ipv4_address": "172.31.0.10",
  "ipv6_subnet": "fd31:31:1::/64",
  "ipv6_gateway": "fd31:31:1::1",
  "ipv6_address": "fd31:31:1::10",
  "client_cidrs": ["192.168.50.0/24", "fd31:50::/64"]
}
EOF
cat >"$LIFECYCLE_DIR/firewall.json" <<EOF
{
  "version": 1,
  "interface": "$LAN_BR",
  "ipv4_address": "172.31.0.10",
  "ipv6_address": "fd31:31:1::10",
  "client_cidrs": ["192.168.50.0/24", "fd31:50::/64"]
}
EOF
chmod 0600 "$LIFECYCLE_DIR/network.json" "$LIFECYCLE_DIR/firewall.json"
# This same-host lab uses the real nftables table and live NIC state. Only the
# systemd timer query is simulated because hosted runners do not run systemd;
# no physical source-IP evidence is created or claimed.
mkdir -m 0700 "$LIFECYCLE_DIR/mock-bin"
cat >"$LIFECYCLE_DIR/mock-bin/systemctl" <<'SH'
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "$1" == "is-enabled" ]]; then printf 'enabled\n'; exit 0; fi
if [[ "$1" == "is-active" ]]; then exit 0; fi
exit 1
SH
chmod 0755 "$LIFECYCLE_DIR/mock-bin/systemctl"
export PATH="$LIFECYCLE_DIR/mock-bin:$PATH"
export S5M_INGRESS_CONFIG="$LIFECYCLE_DIR/firewall.json"
export S5M_INGRESS_ATTESTATION="$LIFECYCLE_DIR/attestation.json"
export S5M_INGRESS_EVIDENCE="$LIFECYCLE_DIR/physical-evidence.json"
export S5M_INGRESS_EVIDENCE_KEY="$LIFECYCLE_DIR/evidence.key"
export S5M_INGRESS_LOCK="$LIFECYCLE_DIR/controller.lock"
python3 "$ROOT/../../host-ingress/controller.py" apply --config "$LIFECYCLE_DIR/firewall.json" --attestation "$LIFECYCLE_DIR/attestation.json"
python3 "$ROOT/../../host-ingress/network-lifecycle.py" provision \
  --config "$LIFECYCLE_DIR/network.json" --firewall-config "$LIFECYCLE_DIR/firewall.json"
docker exec -d "$SERVER" /bin/sh -c '/usr/sbin/smartdns -f -c /etc/smartdns/smartdns.conf >/tmp/smartdns.log 2>&1'
sleep 2
state="$(docker inspect -f '{{.State.Status}}' "$SERVER")"
if [[ "$state" != running ]]; then docker logs "$SERVER"; echo "SmartDNS container failed to start (state=$state)" >&2; exit 1; fi
docker exec "$SERVER" python3 -c 'import socket; [socket.create_connection((host,6055),timeout=2).close() for host in ("172.31.0.10","fd31:31:1::10")]' || { docker exec "$SERVER" cat /tmp/smartdns.log; echo "SmartDNS did not bind dual-stack routed TCP ingress" >&2; exit 1; }
networks="$(docker inspect -f '{{range $name, $net := .NetworkSettings.Networks}}{{$name}}={{$net.IPAddress}}/{{$net.GlobalIPv6Address}} {{end}}' "$SERVER")"
[[ "$networks" == *"bridge="* && "$networks" == *"$NET_IN=172.31.0.10/fd31:31:1::10"* ]] || { echo "container is not attached to both default and dual-stack routed networks: $networks" >&2; exit 1; }
default_gateway="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.Gateway}}' "$SERVER")"
default_gateway6="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.IPv6Gateway}}' "$SERVER")"
route="$(docker exec "$SERVER" ip route show default)"
route6="$(docker exec "$SERVER" ip -6 route show default)"
[[ "$route" == *"via $default_gateway"* && "$route6" == *"via $default_gateway6"* ]] || { echo "default egress routes changed after routed network attach: IPv4=$route IPv6=$route6 expected=$default_gateway/$default_gateway6" >&2; exit 1; }
echo "PASS: container keeps both default bridge egress routes via $default_gateway / $default_gateway6 while dual-stack routed ingress is attached."

LOG_DIR="$(mktemp -d)"
# The hosted Docker daemon may map container root to a non-root host UID.
# This directory contains only ephemeral test logs, so make it writable by
# the isolated sidecars while keeping the mounted certificate directory read-only.
chmod 0777 "$LOG_DIR"
# Each client proxy terminates at a distinct local DoT server. Both servers
# present a trusted certificate with the exact production TLS hostnames.
docker run -d --name "$DOT_A" --restart no --network "container:$SERVER" \
  -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
  /test-certs/test-ca.crt /etc/ssl/private/s5m-test-dot.key 8853 /logs/dot-a.log >/dev/null
docker run -d --name "$DOT_B" --restart no --network "container:$SERVER" \
  -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
  /test-certs/test-ca.crt /etc/ssl/private/s5m-test-dot.key 8854 /logs/dot-b.log >/dev/null
docker run -d --name "$PROXY_A" --restart no --network "container:$SERVER" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/socks-dot-relay.py 19091 A 8853 /logs/proxy-a.log >/dev/null
docker run -d --name "$PROXY_B" --restart no --network "container:$SERVER" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/socks-dot-relay.py 19092 B 8854 /logs/proxy-b.log >/dev/null
docker run -d --name "$PROXY_C" --restart no --network "container:$SERVER" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/socks-dot-relay.py 19093 C 8853 /logs/proxy-c.log >/dev/null
for _ in $(seq 1 40); do
  if grep -q '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null && \
     grep -q '^READY ' "$LOG_DIR/dot-b.log" 2>/dev/null && \
     grep -q '^A READY ' "$LOG_DIR/proxy-a.log" 2>/dev/null && \
     grep -q '^B READY ' "$LOG_DIR/proxy-b.log" 2>/dev/null && \
     grep -q '^C READY ' "$LOG_DIR/proxy-c.log" 2>/dev/null; then break; fi
  sleep 0.25
done
for container in "$DOT_A" "$DOT_B" "$PROXY_A" "$PROXY_B" "$PROXY_C"; do
  state="$(docker inspect -f '{{.State.Status}}' "$container")"
  if [[ "$state" != running ]]; then
    echo "test sidecar $container failed to start (state=$state)" >&2
    docker logs "$container" 2>&1 || true
    exit 1
  fi
done
for spec in "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log" "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/proxy-c.log"; do
  if [[ ! -s "$spec" ]]; then
    echo "test sidecar did not create expected startup log: $spec" >&2
    for failed in "$DOT_A" "$DOT_B" "$PROXY_A" "$PROXY_B" "$PROXY_C"; do docker logs "$failed" 2>&1 || true; done
    exit 1
  fi
done
grep -q '^READY ' "$LOG_DIR/dot-a.log" && grep -q '^READY ' "$LOG_DIR/dot-b.log" || {
  echo "local DoT server readiness assertion failed" >&2
  for failed in "$DOT_A" "$DOT_B"; do docker logs "$failed" 2>&1 || true; done
  exit 1
}
grep -q '^A READY ' "$LOG_DIR/proxy-a.log" && grep -q '^B READY ' "$LOG_DIR/proxy-b.log" && grep -q '^C READY ' "$LOG_DIR/proxy-c.log" || {
  echo "SOCKS-to-DoT relay readiness assertion failed" >&2
  for failed in "$PROXY_A" "$PROXY_B"; do docker logs "$failed" 2>&1 || true; done
  exit 1
}
# Prove the lab TLS client accepts the trusted DoT certificate and rejects
# both a hostname mismatch and a certificate chain outside the isolated test CA.
# This is a TLS-library negative control, not yet a SmartDNS-daemon SERVFAIL test.
docker exec "$SERVER" python3 /usr/local/bin/verify-dot-tls-negative.py \
  127.0.0.1 8853 /usr/local/share/ca-certificates/s5m-test-dot-ca.crt
mkdir -p "$LOG_DIR/mihomo"
docker run -d --name "$MIHOMO" --restart no --network "container:$SERVER" \
  -v "$ROOT/mihomo-per-client.yaml:/etc/mihomo/config.yaml:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint /usr/local/bin/mihomo \
  s5m-smartdns-routed-lab -d /logs/mihomo -f /etc/mihomo/config.yaml >/dev/null
sleep 2
mihomo_state="$(docker inspect -f '{{.State.Status}}' "$MIHOMO")"
if [[ "$mihomo_state" != running ]]; then docker logs "$MIHOMO"; echo "Mihomo daemon failed to start (state=$mihomo_state)" >&2; exit 1; fi
for _ in $(seq 1 40); do
  if docker exec "$SERVER" python3 -c 'import socket; [socket.create_connection(("127.0.0.1", p), timeout=.2).close() for p in (16000,16001,16002)]' >/dev/null 2>&1; then break; fi
  sleep 0.25
done
docker exec "$SERVER" python3 -c 'import socket; [socket.create_connection(("127.0.0.1", p), timeout=1).close() for p in (16000,16001,16002)]' || { docker logs "$MIHOMO"; echo "Mihomo per-client listeners did not become ready" >&2; exit 1; }
echo "PASS: real Mihomo started all three loopback SOCKS listeners with distinct pinned outbound proxies."
log_count() { [[ -f "$1" ]] && wc -l < "$1" || echo 0; }
wait_for_log_increase() {
  local path="$1" before="$2"
  for _ in $(seq 1 40); do
    if (( $(log_count "$path") > before )); then return 0; fi
    sleep 0.25
  done
  return 1
}
wait_for_quiet() {
  local previous_a previous_b previous_c current_a current_b current_c stable=0
  previous_a="$(log_count "$LOG_DIR/proxy-a.log")"
  previous_b="$(log_count "$LOG_DIR/proxy-b.log")"
  previous_c="$(log_count "$LOG_DIR/proxy-c.log")"
  # SmartDNS can retry DoT attempts after a delay. Require a stable
  # interval before attributing subsequent CONNECTs to the next DNS question.
  for _ in $(seq 1 40); do
    sleep 0.25
    current_a="$(log_count "$LOG_DIR/proxy-a.log")"
    current_b="$(log_count "$LOG_DIR/proxy-b.log")"
    current_c="$(log_count "$LOG_DIR/proxy-c.log")"
    if [[ "$current_a" == "$previous_a" && "$current_b" == "$previous_b" && "$current_c" == "$previous_c" ]]; then
      stable=$((stable + 1))
      if (( stable >= 20 )); then return 0; fi
    else
      stable=0
    fi
    previous_a="$current_a"
    previous_b="$current_b"
    previous_c="$current_c"
  done
  echo "SOCKS relays did not become quiet; proxy-a log:" >&2
  cat "$LOG_DIR/proxy-a.log" 2>/dev/null >&2 || true
  echo "proxy-b log:" >&2
  cat "$LOG_DIR/proxy-b.log" "$LOG_DIR/proxy-c.log" 2>/dev/null >&2 || true
  return 1
}
assert_ipv6_client_route() {
  local domain="$1" qtype="$2" transport="$3"
  local a_before b_before c_before
  a_before="$(log_count "$LOG_DIR/proxy-a.log")"
  b_before="$(log_count "$LOG_DIR/proxy-b.log")"
  c_before="$(log_count "$LOG_DIR/proxy-c.log")"
  ip netns exec "$NS_A" python3 "$ROOT/dns-wire-query.py" \
    --server fd31:31:1::10 --port 6055 --qname "$domain" --qtype "$qtype" \
    --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
  for _ in $(seq 1 40); do
    grep -Fq "QUERY ${domain,,} $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null && break
    sleep 0.25
  done
  grep -Fq "QUERY ${domain,,} $qtype" "$LOG_DIR/dot-a.log" || {
    echo "IPv6 client query did not reach its assigned DoT upstream: $domain/$qtype" >&2
    exit 1
  }
  grep -Eq '^C CONNECT (1\.1\.1\.1|2606:4700:4700::1111|8\.8\.8\.8|2001:4860:4860::8888):853 -> 127\.0\.0\.1:8853
  local ns="$1" domain="$2" qtype="$3" expected_log="$4" other_log="$5" expected_dot="$6" other_dot="$7"
  local other_before domain_dns_canonical
  # DNS QNAME comparison is case-insensitive; SmartDNS and the DoT server
  # normalize labels to lowercase before logging. Keep the full transaction
  # name and QTYPE match, but compare against the canonical DNS spelling.
  domain_dns_canonical="${domain,,}"
  other_before="$(log_count "$other_log")"

  # Each unique request must complete a real TLS/DoT exchange and return the
  # deterministic A/AAAA answer. SmartDNS may reuse a pooled SOCKS/TLS session,
  # so a new CONNECT log line is not required for every DNS question.
  ip netns exec "$ns" python3 "$ROOT/dns-wire-query.py" \
    --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
    --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
  ip netns exec "$ns" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
  local expected_connects unexpected
  expected_connects="$(grep ' CONNECT ' "$expected_log" 2>/dev/null || true)"
  [[ -n "$expected_connects" ]] || {
    echo "query $domain/$qtype has no successful connection through its assigned SOCKS listener" >&2
    cat "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" 2>/dev/null || true
    docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null || true
    return 1
  }
  unexpected="$(printf '%s\n' "$expected_connects" | grep -Ev '^(A|B) CONNECT (1\.1\.1\.1|2606:4700:4700::1111|8\.8\.8\.8|2001:4860:4860::8888):853 -> 127\.0\.0\.1:(8853|8854)$' || true)"
  [[ -z "$unexpected" ]] || {
    echo "assigned SOCKS listener connected to an endpoint outside the generated DoT set: $unexpected" >&2
    return 1
  }
  for _ in $(seq 1 40); do
    grep -Fq "QUERY $domain_dns_canonical $qtype" "$expected_dot" 2>/dev/null && break
    sleep 0.25
  done
  grep -Fq "QUERY $domain_dns_canonical $qtype" "$expected_dot" || {
    echo "successful DNS transaction did not reach the DoT server assigned to this client: $domain/$qtype" >&2
    cat "$expected_dot" "$other_dot" 2>/dev/null || true
    return 1
  }
  if grep -Fq "QUERY $domain_dns_canonical $qtype" "$other_dot" 2>/dev/null; then
    echo "query $domain/$qtype leaked into the other client's DoT upstream" >&2
    return 1
  fi
  [[ "$(log_count "$other_log")" == "$other_before" ]] || {
    echo "query $domain leaked to the other client's SOCKS listener" >&2
    return 1
  }
}

# Exercise real IPv6 ingress from a mapped client and fail-closed behavior
# from an unmapped IPv6 source. Both A and AAAA are tested over UDP and TCP.
for transport in udp tcp; do
  for qtype in A AAAA; do
    assert_ipv6_client_route "client-v6-$transport-$qtype-$(date +%s%N).s5m-lab.test" "$qtype" "$transport"
    a_before="$(log_count "$LOG_DIR/proxy-a.log")"
    b_before="$(log_count "$LOG_DIR/proxy-b.log")"
    c_before="$(log_count "$LOG_DIR/proxy-c.log")"
    query_name="unmapped-v6-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    ip netns exec "$NS_C" python3 "$ROOT/dns-wire-query.py" \
      --server fd31:31:1::10 --port 6055 --qname "$query_name" --qtype "$qtype" \
      --transport "$transport" --expect-rcode SERVFAIL
    [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$a_before" && \
       "$(log_count "$LOG_DIR/proxy-b.log")" == "$b_before" && \
       "$(log_count "$LOG_DIR/proxy-c.log")" == "$c_before" ]] || {
      echo "unmapped IPv6 client unexpectedly reached a named SOCKS listener" >&2
      exit 1
    }
    if grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null || \
       grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null; then
      echo "unmapped IPv6 client query reached a successful DoT upstream: $query_name" >&2
      exit 1
    fi
  done
done

for transport in udp tcp; do
  for qtype in A AAAA; do
    assert_client_route "$NS_A" "client-a-$transport-$qtype-$(date +%s%N).s5m-lab.test" "$qtype" "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"
    assert_client_route "$NS_B" "client-b-$transport-$qtype-$(date +%s%N).s5m-lab.test" "$qtype" "$LOG_DIR/proxy-b.log" "$LOG_DIR/proxy-a.log" "$LOG_DIR/dot-b.log" "$LOG_DIR/dot-a.log"
  done

  # Unmapped client must receive SERVFAIL and must not reach either named
  # per-client SOCKS listener or either successful DoT upstream.
  for qtype in A AAAA; do
    a_before="$(log_count "$LOG_DIR/proxy-a.log")"
    b_before="$(log_count "$LOG_DIR/proxy-b.log")"
    query_name="unmapped-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    ip netns exec "$NS_C" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$query_name" --qtype "$qtype" \
      --transport "$transport" --expect-rcode SERVFAIL
    ip netns exec "$NS_C" python3 "$ROOT/client-query.py" \
      "$query_name" SERVFAIL "$transport" "$qtype"
    wait_for_quiet
    [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$a_before" && "$(log_count "$LOG_DIR/proxy-b.log")" == "$b_before" ]] || {
      echo "unmapped $qtype client unexpectedly reached a named SOCKS listener" >&2
      exit 1
    }
    # DoT servers may still log delayed retries from an earlier mapped query
    # on an already pooled connection. Attribute leakage by the unique QNAME,
    # not by unrelated aggregate sidecar log growth. This catches both a new
    # TLS connection and reuse of an existing TLS session for this client.
    if grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null || \
       grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null; then
      echo "unmapped $qtype client query reached a successful DoT upstream: $query_name" >&2
      exit 1
    fi
  done
done

# Re-query the exact same uncached name from both mapped clients. Per-client
# isolation must survive cache lookups: client B must perform its own upstream
# transaction through B's SOCKS/DoT path rather than inherit A's cached answer.
for transport in udp tcp; do
  for qtype in A AAAA; do
    domain="cross-client-cache-$transport-${qtype,,}-$(date +%s%N).s5m-lab.test"
    a_before="$(log_count "$LOG_DIR/dot-a.log")"
    b_before="$(log_count "$LOG_DIR/dot-b.log")"
    ip netns exec "$NS_A" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
      --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
    ip netns exec "$NS_A" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
    for _ in $(seq 1 40); do
      grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null && break
      sleep 0.25
    done
    grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-a.log" || {
      echo "same-name client-A query did not reach its assigned DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    [[ "$(log_count "$LOG_DIR/dot-b.log")" == "$b_before" ]] || {
      echo "same-name client-A query leaked into client-B DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    a_after="$(log_count "$LOG_DIR/dot-a.log")"
    ip netns exec "$NS_B" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
      --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
    ip netns exec "$NS_B" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
    for _ in $(seq 1 40); do
      grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null && break
      sleep 0.25
    done
    grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-b.log" || {
      echo "same-name client-B query was served without its own assigned DoT transaction (possible cross-client cache bypass): $domain/$qtype" >&2
      exit 1
    }
    [[ "$(log_count "$LOG_DIR/dot-a.log")" == "$a_after" ]] || {
      echo "same-name client-B query leaked into client-A DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    echo "PASS: same QNAME/QTYPE independently traversed client A and client B DoT paths ($transport/$qtype)."
  done
done

# SmartDNS pools DoT upstream TCP sessions. Replacing the test sidecar alone
# does not guarantee a fresh TLS handshake: the daemon may retain a connection
# to the previous listener. Restart only the SmartDNS process after each
# certificate swap so the next query must establish a new SOCKS/DoT session.
restart_smartdns_for_tls_negative() {
  docker exec "$SERVER" sh -c '
    pids="$(pidof smartdns 2>/dev/null || true)"
    [ -n "$pids" ] || { echo "SmartDNS process is not running before TLS negative restart" >&2; exit 1; }
    kill -TERM $pids
    stopped=0
    for _ in $(seq 1 40); do
      pids="$(pidof smartdns 2>/dev/null || true)"
      if [ -z "$pids" ]; then stopped=1; break; fi
      sleep 0.25
    done
    [ "$stopped" -eq 1 ] || { echo "SmartDNS did not stop before TLS negative restart" >&2; exit 1; }
  '
  docker exec -d "$SERVER" /bin/sh -c '/usr/sbin/smartdns -f -c /etc/smartdns/smartdns.conf >>/tmp/smartdns.log 2>&1'
  for _ in $(seq 1 40); do
    if docker exec "$SERVER" sh -c 'pidof smartdns >/dev/null 2>&1' && \
       docker exec "$SERVER" python3 -c 'import socket; s=socket.create_connection(("172.31.0.10",6055),timeout=1); s.close()' >/dev/null 2>&1; then
      echo "PASS: SmartDNS restarted with fresh DoT connection state for TLS negative control."
      return 0
    fi
    sleep 0.25
  done
  echo "FAIL: SmartDNS did not return with routed TCP ingress after TLS negative restart" >&2
  docker exec "$SERVER" cat /tmp/smartdns.log >&2 || true
  return 1
}

# Exercise certificate failures inside the real SmartDNS daemon, not only in a
# standalone TLS client. Each client-A DoT endpoint is routed through proxy A
# to this single local TLS server, so a failed handshake must produce SERVFAIL.
run_tls_negative_case() {
  local cert="$1" key="$2" label="$3"
  local bad_log="$LOG_DIR/dot-a-$label.log"
  local proxy_b_before
  docker rm -f "$DOT_A" >/dev/null 2>&1 || true
  docker run -d --name "$DOT_A" --restart no --network "container:$SERVER" \
    -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
    --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
    s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
    "/test-certs/$cert" "/test-certs/$key" 8853 "/logs/dot-a-$label.log" >/dev/null
  for _ in $(seq 1 40); do
    grep -q '^READY ' "$bad_log" 2>/dev/null && break
    sleep 0.25
  done
  grep -q '^READY ' "$bad_log" || { docker logs "$DOT_A"; echo "negative TLS server failed to start: $label" >&2; exit 1; }
  # The READY event is emitted only after the listener has bound successfully.
  # Avoid a synthetic TCP probe: the first accepted connection must come from
  # the real SmartDNS transaction under test.
  : > "$bad_log"
  restart_smartdns_for_tls_negative
  for transport in udp tcp; do
    for qtype in A AAAA; do
      proxy_a_before="$(log_count "$LOG_DIR/proxy-a.log")"
      proxy_b_before="$(log_count "$LOG_DIR/proxy-b.log")"
      proxy_a_connects_before="$(grep -c '^A CONNECT ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
      dot_accepts_before="$(grep -c '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || true)"
      query_name="tls-$label-$transport-$qtype-$(date +%s%N).s5m-lab.test"
      ip netns exec "$NS_A" python3 "$ROOT/client-query.py" \
        "$query_name" SERVFAIL "$transport" "$qtype"
      wait_for_quiet
      # Use the sidecar process stdout as the canonical event stream.
      docker logs "$DOT_A" > "$bad_log" 2>&1
      proxy_a_connects_after="$(grep -c '^A CONNECT ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
      dot_accepts_after="$(grep -c '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || true)"
      if (( proxy_a_connects_after <= proxy_a_connects_before )); then
        echo "FAIL: negative DNS query did not complete a fresh client-A SOCKS CONNECT ($label/$transport/$qtype)" >&2
        echo "--- proxy-A relay tail ---" >&2; tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
        echo "--- replacement DoT listener tail ---" >&2; tail -n 80 "$bad_log" >&2 || true
        docker exec "$SERVER" ss -ntlp >&2 || true
        exit 1
      fi
      if (( dot_accepts_after <= dot_accepts_before )); then
        echo "FAIL: SOCKS relay was reached but replacement DoT listener saw no fresh TCP connection ($label/$transport/$qtype)" >&2
        echo "--- proxy-A relay tail ---" >&2; tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
        echo "--- replacement DoT listener tail ---" >&2; tail -n 80 "$bad_log" >&2 || true
        docker exec "$SERVER" ss -lntp >&2 || true
        exit 1
      fi
      if [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$proxy_a_before" ]]; then
        echo "FAIL: client-A negative query did not reach its assigned SOCKS relay ($label/$transport/$qtype/$query_name)" >&2
        echo "--- SmartDNS console log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null >&2 || true
        echo "--- SmartDNS debug log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns-debug.log 2>/dev/null >&2 || true
        echo "--- Mihomo log ---" >&2
        docker logs "$MIHOMO" 2>&1 >&2 || true
        echo "--- client-A SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-a.log" 2>/dev/null >&2 || true
        echo "--- client-B SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-b.log" 2>/dev/null >&2 || true
        echo "--- SmartDNS namespace TCP sockets ---" >&2
        docker exec "$SERVER" ss -ntp 2>&1 >&2 || true
        exit 1
      fi
      # TLS server-side handshake completion is expected even when the TLS
      # client rejects the presented certificate: the server cannot validate
      # its own certificate's SAN/issuer. The client validates the server cert
      # after receiving it, then closes before sending any DNS frame. The
      # client-query helper independently asserts SERVFAIL. Require that
      # sequence: TCP_ACCEPT + TLS_ACCEPT + peer-close-without-DNS, no QUERY.
      for _ in $(seq 1 40); do
        if grep -q '^TLS_PEER_CLOSED_WITHOUT_DNS ' "$bad_log" 2>/dev/null || \
           grep -q '^QUERY ' "$bad_log" 2>/dev/null; then break; fi
        sleep 0.25
      done
      if ! grep -q '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || \
         ! grep -q '^TLS_ACCEPT ' "$bad_log" 2>/dev/null || \
         ! grep -q '^TLS_PEER_CLOSED_WITHOUT_DNS ' "$bad_log" 2>/dev/null || \
         grep -q '^TLS_REJECT ' "$bad_log" 2>/dev/null || \
         grep -q '^QUERY ' "$bad_log" 2>/dev/null; then
        echo "FAIL: negative TLS case did not show client-side certificate rejection before DNS ($label); expected TCP_ACCEPT + TLS_ACCEPT + TLS_PEER_CLOSED_WITHOUT_DNS and no QUERY" >&2
        echo "--- invalid-cert DoT server log ---" >&2
        cat "$bad_log" 2>/dev/null >&2 || true
        echo "--- assigned SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-a.log" 2>/dev/null >&2 || true
        echo "--- SmartDNS daemon log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null >&2 || true
        echo "--- DoT sidecar container log ---" >&2
        docker logs "$DOT_A" 2>&1 >&2 || true
        echo "--- SOCKS relay container log ---" >&2
        docker logs "$PROXY_A" 2>&1 >&2 || true
        echo "--- SmartDNS namespace TCP sockets ---" >&2
        docker exec "$SERVER" ss -ntp 2>&1 >&2 || true
        echo "--- SmartDNS namespace UDP sockets ---" >&2
        docker exec "$SERVER" ss -nup 2>&1 >&2 || true
        exit 1
      fi
      [[ "$(log_count "$LOG_DIR/proxy-b.log")" == "$proxy_b_before" ]] || {
        echo "client-A TLS failure escaped into client-B SOCKS route during $label test" >&2; exit 1;
      }
      ! grep -q '^QUERY ' "$bad_log" || {
        echo "invalid TLS certificate was accepted and a DNS query reached the upstream during $label test" >&2; exit 1;
      }
    done
  done
  echo "PASS: SmartDNS daemon returned SERVFAIL for A/AAAA over UDP/TCP with $label and did not complete an upstream DNS transaction."
}

# Capture the SmartDNS container network namespace while both TLS failure
# cases run. Any outbound UDP/TCP plaintext DNS packet to port 53 is a hard fail.
SMARTDNS_PID="$(docker inspect -f '{{.State.Pid}}' "$SERVER")"
nsenter -t "$SMARTDNS_PID" -n tcpdump -U -nn -i any -w "$LOG_DIR/unexpected-dns-egress.pcap" '(dst port 53 or dst port 443)' >"$LOG_DIR/tcpdump.log" 2>&1 &
CAPTURE_PID=$!
sleep 1
kill -0 "$CAPTURE_PID" 2>/dev/null || {
  cat "$LOG_DIR/tcpdump.log" >&2
  echo "FAIL: DNS/DoH egress capture did not start" >&2
  exit 1
}
run_tls_negative_case "wrong-host.crt" "wrong-host.key" "hostname-mismatch"
run_tls_negative_case "untrusted-dot.crt" "untrusted-dot.key" "untrusted-ca"
kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
wait "$CAPTURE_PID" >/dev/null 2>&1 || true
CAPTURE_PID=""
[[ -s "$LOG_DIR/unexpected-dns-egress.pcap" ]] || {
  cat "$LOG_DIR/tcpdump.log" >&2
  echo "FAIL: DNS/DoH egress capture produced no pcap file" >&2
  exit 1
}
tcpdump -nn -r "$LOG_DIR/unexpected-dns-egress.pcap" >"$LOG_DIR/unexpected-dns-egress.txt" 2>"$LOG_DIR/tcpdump-read.log" || {
  cat "$LOG_DIR/tcpdump-read.log" >&2
  echo "FAIL: unable to inspect DNS/DoH egress capture" >&2
  exit 1
}
if [[ -s "$LOG_DIR/unexpected-dns-egress.txt" ]]; then
  echo "FAIL: unexpected DNS/DoH egress to port 53 or 443 observed during TLS certificate failures:" >&2
  cat "$LOG_DIR/unexpected-dns-egress.txt" >&2
  exit 1
fi
echo "PASS: no outbound DNS/DoH packets to port 53 or 443 during invalid-CA/SNI failures."

# Restore the original trusted DoT endpoint after the invalid-certificate
# controls. Those controls intentionally replace DOT_A with a bad certificate;
# the outage/recovery test must not accidentally exercise the untrusted cert.
docker rm -f "$DOT_A" >/dev/null 2>&1 || true
: > "$LOG_DIR/dot-a.log"
docker run -d --name "$DOT_A" --restart no --network "container:$SERVER" \
  -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
  /test-certs/test-ca.crt /etc/ssl/private/s5m-test-dot.key 8853 /logs/dot-a.log >/dev/null
for _ in $(seq 1 40); do
  grep -q '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null && break
  sleep 0.25
done
grep -q '^READY ' "$LOG_DIR/dot-a.log" || {
  docker logs "$DOT_A" >&2 || true
  echo "FAIL: trusted DoT endpoint did not restart after TLS negative controls" >&2
  exit 1
}
transport=udp
trusted_probe="trusted-dot-restored-$(date +%s%N).s5m-lab.test"
assert_client_route "$NS_A" "$trusted_probe" A \
  "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"
echo "PASS: restored trusted DoT endpoint completed a fresh production SmartDNS DNS transaction."

# Exercise a complete outage of the client-A DoT pool. The two Cloudflare/Google
# upstream addresses in this isolated production-generated client group both
# traverse SOCKS relay A, which terminates at DOT_A. Stopping that one endpoint
# therefore makes every configured upstream for this client group unavailable.
# Capture the SmartDNS network namespace throughout the outage to reject both
# plaintext DNS and DoH fallback while every configured upstream is unavailable.
nsenter -t "$SMARTDNS_PID" -n tcpdump -U -nn -i any -w "$LOG_DIR/outage-dns-egress.pcap" '(dst port 53 or dst port 443)' >"$LOG_DIR/outage-tcpdump.log" 2>&1 &
CAPTURE_PID=$!
sleep 1
kill -0 "$CAPTURE_PID" 2>/dev/null || {
  cat "$LOG_DIR/outage-tcpdump.log" >&2
  echo "FAIL: upstream-outage DNS/DoH capture did not start" >&2
  exit 1
}
# Require SERVFAIL over both client transports and both address families, with
# no successful DNS transaction, then restore the endpoint and prove recovery.
dot_ready_before="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
proxy_failures_before="$(grep -c '^A UPSTREAM_CONNECT_FAILED ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
docker stop "$DOT_A" >/dev/null
for transport in udp tcp; do
  for qtype in A AAAA; do
    query_name="all-dot-upstreams-down-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    ip netns exec "$NS_A" python3 "$ROOT/client-query.py" \
      "$query_name" SERVFAIL "$transport" "$qtype"
    if grep -Fq "QUERY $query_name" "$LOG_DIR/dot-a.log"; then
      echo "FAIL: DNS query reached an unavailable DoT upstream: $query_name" >&2
      exit 1
    fi
  done
done
proxy_failures_after="$(grep -c '^A UPSTREAM_CONNECT_FAILED ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
(( proxy_failures_after > proxy_failures_before )) || {
  echo "FAIL: outage test did not observe a new failed upstream connection at the assigned SOCKS relay" >&2
  tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
  exit 1
}
echo "PASS: all client-A DoT upstreams unavailable returned SERVFAIL for A/AAAA over UDP/TCP."
kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
wait "$CAPTURE_PID" >/dev/null 2>&1 || true
CAPTURE_PID=""
[[ -s "$LOG_DIR/outage-dns-egress.pcap" ]] || {
  cat "$LOG_DIR/outage-tcpdump.log" >&2
  echo "FAIL: upstream-outage DNS/DoH capture produced no pcap file" >&2
  exit 1
}
tcpdump -nn -r "$LOG_DIR/outage-dns-egress.pcap" >"$LOG_DIR/outage-dns-egress.txt" 2>"$LOG_DIR/outage-tcpdump-read.log" || {
  cat "$LOG_DIR/outage-tcpdump-read.log" >&2
  echo "FAIL: unable to inspect upstream-outage DNS/DoH capture" >&2
  exit 1
}
if [[ -s "$LOG_DIR/outage-dns-egress.txt" ]]; then
  echo "FAIL: plaintext DNS/DoH egress observed while all client-A DoT upstreams were unavailable:" >&2
  cat "$LOG_DIR/outage-dns-egress.txt" >&2
  exit 1
fi
echo "PASS: no outbound DNS/DoH packets to port 53 or 443 during complete DoT outage."

docker start "$DOT_A" >/dev/null
for _ in $(seq 1 40); do
  # The bind-mounted log file is not updated while the stopped container is
  # down. Refresh it from Docker's retained stdout stream after every poll so
  # the new READY event emitted by the restarted process becomes observable.
  docker logs "$DOT_A" > "$LOG_DIR/dot-a.log" 2>&1
  ready_after="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
  if (( ready_after > dot_ready_before )); then break; fi
  sleep 0.25
done
docker logs "$DOT_A" > "$LOG_DIR/dot-a.log" 2>&1
ready_after="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
(( ready_after > dot_ready_before )) || {
  docker logs "$DOT_A" >&2 || true
  echo "FAIL: DoT endpoint did not recover after all-upstream outage" >&2
  exit 1
}
recovery_domain="all-dot-upstreams-recovered-$(date +%s%N).s5m-lab.test"
# assert_client_route uses the active transport loop variable; set it
# explicitly because the recovery probe runs after the UDP/TCP matrix.
transport=udp
if ! assert_client_route "$NS_A" "$recovery_domain" A \
  "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"; then
  echo "WARN: client-A DoT DNS did not recover with the existing SOCKS relay; run a controlled relay-restart diagnostic." >&2
  docker exec "$SERVER" sh -c 'tail -n 160 /tmp/smartdns.log' >&2 || true
  echo "=== proxy A relay log before diagnostic restart ===" >&2
  tail -n 160 "$LOG_DIR/proxy-a.log" >&2 || true
  echo "=== DoT A stdout ===" >&2
  docker logs "$DOT_A" >&2 || true
  # Restarting the relay deliberately destroys any pooled upstream TCP
  # connection without restarting SmartDNS. If a fresh DNS query succeeds
  # only after this action, the evidence points to stale upstream connection
  # reuse rather than a DoT daemon that failed to become ready. This remains
  # a test failure: production recovery must not require an operator to restart
  # the relay container.
  docker restart "$PROXY_A" >/dev/null
  relay_ready=0
  for _ in $(seq 1 40); do
    if grep -q '^A READY ' "$LOG_DIR/proxy-a.log" 2>/dev/null; then relay_ready=1; break; fi
    sleep 0.25
  done
  diagnostic_domain="relay-restart-diagnostic-$(date +%s%N).s5m-lab.test"
  if (( relay_ready == 1 )) && assert_client_route "$NS_A" "$diagnostic_domain" A \
    "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"; then
    echo "DIAGNOSTIC: DNS recovered only after SOCKS relay restart; stale pooled upstream connection is strongly suspected." >&2
  else
    echo "DIAGNOSTIC: DNS still failed after SOCKS relay restart; inspect SmartDNS state and DoT readiness." >&2
  fi
  echo "=== proxy A relay log after diagnostic restart ===" >&2
  tail -n 160 "$LOG_DIR/proxy-a.log" >&2 || true
  echo "=== proxy B relay log ===" >&2
  tail -n 80 "$LOG_DIR/proxy-b.log" >&2 || true
  echo "=== DoT A mounted log ===" >&2
  cat "$LOG_DIR/dot-a.log" >&2 || true
  exit 1
fi
echo "PASS: client-A DoT DNS routing recovered after the complete upstream outage."

echo "PASS: production-generated SmartDNS completed IPv4 and IPv6 A/AAAA UDP/TCP transactions, isolated mapped clients to their assigned SOCKS/DoT paths, and kept unmapped clients fail-closed."
echo "LIMIT: same-host dual-stack routed Docker lab only; physical LAN/router source-IP acceptance and production proxy egress remain separate acceptance gates."
 "$LOG_DIR/proxy-c.log" || {
    echo "IPv6 client query did not use its dedicated Mihomo SOCKS listener" >&2
    cat "$LOG_DIR/proxy-c.log" >&2
    exit 1
  }
  [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$a_before" && "$(log_count "$LOG_DIR/proxy-b.log")" == "$b_before" ]] || {
    echo "IPv6 client query leaked into an IPv4 client's SOCKS listener" >&2
    exit 1
  }
  [[ "$(log_count "$LOG_DIR/proxy-c.log")" -gt "$c_before" ]] || {
    echo "IPv6 client query did not increase its dedicated SOCKS transaction log" >&2
    exit 1
  }
  if grep -Fq "QUERY ${domain,,} $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null; then
    echo "IPv6 client query leaked into client-B DoT upstream" >&2
    exit 1
  fi
}
assert_client_route() {
  local ns="$1" domain="$2" qtype="$3" expected_log="$4" other_log="$5" expected_dot="$6" other_dot="$7"
  local other_before domain_dns_canonical
  # DNS QNAME comparison is case-insensitive; SmartDNS and the DoT server
  # normalize labels to lowercase before logging. Keep the full transaction
  # name and QTYPE match, but compare against the canonical DNS spelling.
  domain_dns_canonical="${domain,,}"
  other_before="$(log_count "$other_log")"

  # Each unique request must complete a real TLS/DoT exchange and return the
  # deterministic A/AAAA answer. SmartDNS may reuse a pooled SOCKS/TLS session,
  # so a new CONNECT log line is not required for every DNS question.
  ip netns exec "$ns" python3 "$ROOT/dns-wire-query.py" \
    --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
    --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
  ip netns exec "$ns" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
  local expected_connects unexpected
  expected_connects="$(grep ' CONNECT ' "$expected_log" 2>/dev/null || true)"
  [[ -n "$expected_connects" ]] || {
    echo "query $domain/$qtype has no successful connection through its assigned SOCKS listener" >&2
    cat "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" 2>/dev/null || true
    docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null || true
    return 1
  }
  unexpected="$(printf '%s\n' "$expected_connects" | grep -Ev '^(A|B) CONNECT (1\.1\.1\.1|2606:4700:4700::1111|8\.8\.8\.8|2001:4860:4860::8888):853 -> 127\.0\.0\.1:(8853|8854)$' || true)"
  [[ -z "$unexpected" ]] || {
    echo "assigned SOCKS listener connected to an endpoint outside the generated DoT set: $unexpected" >&2
    return 1
  }
  for _ in $(seq 1 40); do
    grep -Fq "QUERY $domain_dns_canonical $qtype" "$expected_dot" 2>/dev/null && break
    sleep 0.25
  done
  grep -Fq "QUERY $domain_dns_canonical $qtype" "$expected_dot" || {
    echo "successful DNS transaction did not reach the DoT server assigned to this client: $domain/$qtype" >&2
    cat "$expected_dot" "$other_dot" 2>/dev/null || true
    return 1
  }
  if grep -Fq "QUERY $domain_dns_canonical $qtype" "$other_dot" 2>/dev/null; then
    echo "query $domain/$qtype leaked into the other client's DoT upstream" >&2
    return 1
  fi
  [[ "$(log_count "$other_log")" == "$other_before" ]] || {
    echo "query $domain leaked to the other client's SOCKS listener" >&2
    return 1
  }
}

for transport in udp tcp; do
  for qtype in A AAAA; do
    assert_client_route "$NS_A" "client-a-$transport-$qtype-$(date +%s%N).s5m-lab.test" "$qtype" "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"
    assert_client_route "$NS_B" "client-b-$transport-$qtype-$(date +%s%N).s5m-lab.test" "$qtype" "$LOG_DIR/proxy-b.log" "$LOG_DIR/proxy-a.log" "$LOG_DIR/dot-b.log" "$LOG_DIR/dot-a.log"
  done

  # Unmapped client must receive SERVFAIL and must not reach either named
  # per-client SOCKS listener or either successful DoT upstream.
  for qtype in A AAAA; do
    a_before="$(log_count "$LOG_DIR/proxy-a.log")"
    b_before="$(log_count "$LOG_DIR/proxy-b.log")"
    query_name="unmapped-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    ip netns exec "$NS_C" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$query_name" --qtype "$qtype" \
      --transport "$transport" --expect-rcode SERVFAIL
    ip netns exec "$NS_C" python3 "$ROOT/client-query.py" \
      "$query_name" SERVFAIL "$transport" "$qtype"
    wait_for_quiet
    [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$a_before" && "$(log_count "$LOG_DIR/proxy-b.log")" == "$b_before" ]] || {
      echo "unmapped $qtype client unexpectedly reached a named SOCKS listener" >&2
      exit 1
    }
    # DoT servers may still log delayed retries from an earlier mapped query
    # on an already pooled connection. Attribute leakage by the unique QNAME,
    # not by unrelated aggregate sidecar log growth. This catches both a new
    # TLS connection and reuse of an existing TLS session for this client.
    if grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null || \
       grep -Fq "QUERY $query_name $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null; then
      echo "unmapped $qtype client query reached a successful DoT upstream: $query_name" >&2
      exit 1
    fi
  done
done

# Re-query the exact same uncached name from both mapped clients. Per-client
# isolation must survive cache lookups: client B must perform its own upstream
# transaction through B's SOCKS/DoT path rather than inherit A's cached answer.
for transport in udp tcp; do
  for qtype in A AAAA; do
    domain="cross-client-cache-$transport-${qtype,,}-$(date +%s%N).s5m-lab.test"
    a_before="$(log_count "$LOG_DIR/dot-a.log")"
    b_before="$(log_count "$LOG_DIR/dot-b.log")"
    ip netns exec "$NS_A" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
      --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
    ip netns exec "$NS_A" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
    for _ in $(seq 1 40); do
      grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-a.log" 2>/dev/null && break
      sleep 0.25
    done
    grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-a.log" || {
      echo "same-name client-A query did not reach its assigned DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    [[ "$(log_count "$LOG_DIR/dot-b.log")" == "$b_before" ]] || {
      echo "same-name client-A query leaked into client-B DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    a_after="$(log_count "$LOG_DIR/dot-a.log")"
    ip netns exec "$NS_B" python3 "$ROOT/dns-wire-query.py" \
      --server 172.31.0.10 --port 6055 --qname "$domain" --qtype "$qtype" \
      --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
    ip netns exec "$NS_B" python3 "$ROOT/client-probe.py" "$domain" "$transport" "$qtype"
    for _ in $(seq 1 40); do
      grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-b.log" 2>/dev/null && break
      sleep 0.25
    done
    grep -Fq "QUERY $domain $qtype" "$LOG_DIR/dot-b.log" || {
      echo "same-name client-B query was served without its own assigned DoT transaction (possible cross-client cache bypass): $domain/$qtype" >&2
      exit 1
    }
    [[ "$(log_count "$LOG_DIR/dot-a.log")" == "$a_after" ]] || {
      echo "same-name client-B query leaked into client-A DoT upstream: $domain/$qtype" >&2
      exit 1
    }
    echo "PASS: same QNAME/QTYPE independently traversed client A and client B DoT paths ($transport/$qtype)."
  done
done

# SmartDNS pools DoT upstream TCP sessions. Replacing the test sidecar alone
# does not guarantee a fresh TLS handshake: the daemon may retain a connection
# to the previous listener. Restart only the SmartDNS process after each
# certificate swap so the next query must establish a new SOCKS/DoT session.
restart_smartdns_for_tls_negative() {
  docker exec "$SERVER" sh -c '
    pids="$(pidof smartdns 2>/dev/null || true)"
    [ -n "$pids" ] || { echo "SmartDNS process is not running before TLS negative restart" >&2; exit 1; }
    kill -TERM $pids
    stopped=0
    for _ in $(seq 1 40); do
      pids="$(pidof smartdns 2>/dev/null || true)"
      if [ -z "$pids" ]; then stopped=1; break; fi
      sleep 0.25
    done
    [ "$stopped" -eq 1 ] || { echo "SmartDNS did not stop before TLS negative restart" >&2; exit 1; }
  '
  docker exec -d "$SERVER" /bin/sh -c '/usr/sbin/smartdns -f -c /etc/smartdns/smartdns.conf >>/tmp/smartdns.log 2>&1'
  for _ in $(seq 1 40); do
    if docker exec "$SERVER" sh -c 'pidof smartdns >/dev/null 2>&1' && \
       docker exec "$SERVER" python3 -c 'import socket; s=socket.create_connection(("172.31.0.10",6055),timeout=1); s.close()' >/dev/null 2>&1; then
      echo "PASS: SmartDNS restarted with fresh DoT connection state for TLS negative control."
      return 0
    fi
    sleep 0.25
  done
  echo "FAIL: SmartDNS did not return with routed TCP ingress after TLS negative restart" >&2
  docker exec "$SERVER" cat /tmp/smartdns.log >&2 || true
  return 1
}

# Exercise certificate failures inside the real SmartDNS daemon, not only in a
# standalone TLS client. Each client-A DoT endpoint is routed through proxy A
# to this single local TLS server, so a failed handshake must produce SERVFAIL.
run_tls_negative_case() {
  local cert="$1" key="$2" label="$3"
  local bad_log="$LOG_DIR/dot-a-$label.log"
  local proxy_b_before
  docker rm -f "$DOT_A" >/dev/null 2>&1 || true
  docker run -d --name "$DOT_A" --restart no --network "container:$SERVER" \
    -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
    --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
    s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
    "/test-certs/$cert" "/test-certs/$key" 8853 "/logs/dot-a-$label.log" >/dev/null
  for _ in $(seq 1 40); do
    grep -q '^READY ' "$bad_log" 2>/dev/null && break
    sleep 0.25
  done
  grep -q '^READY ' "$bad_log" || { docker logs "$DOT_A"; echo "negative TLS server failed to start: $label" >&2; exit 1; }
  # The READY event is emitted only after the listener has bound successfully.
  # Avoid a synthetic TCP probe: the first accepted connection must come from
  # the real SmartDNS transaction under test.
  : > "$bad_log"
  restart_smartdns_for_tls_negative
  for transport in udp tcp; do
    for qtype in A AAAA; do
      proxy_a_before="$(log_count "$LOG_DIR/proxy-a.log")"
      proxy_b_before="$(log_count "$LOG_DIR/proxy-b.log")"
      proxy_a_connects_before="$(grep -c '^A CONNECT ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
      dot_accepts_before="$(grep -c '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || true)"
      query_name="tls-$label-$transport-$qtype-$(date +%s%N).s5m-lab.test"
      ip netns exec "$NS_A" python3 "$ROOT/client-query.py" \
        "$query_name" SERVFAIL "$transport" "$qtype"
      wait_for_quiet
      # Use the sidecar process stdout as the canonical event stream.
      docker logs "$DOT_A" > "$bad_log" 2>&1
      proxy_a_connects_after="$(grep -c '^A CONNECT ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
      dot_accepts_after="$(grep -c '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || true)"
      if (( proxy_a_connects_after <= proxy_a_connects_before )); then
        echo "FAIL: negative DNS query did not complete a fresh client-A SOCKS CONNECT ($label/$transport/$qtype)" >&2
        echo "--- proxy-A relay tail ---" >&2; tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
        echo "--- replacement DoT listener tail ---" >&2; tail -n 80 "$bad_log" >&2 || true
        docker exec "$SERVER" ss -ntlp >&2 || true
        exit 1
      fi
      if (( dot_accepts_after <= dot_accepts_before )); then
        echo "FAIL: SOCKS relay was reached but replacement DoT listener saw no fresh TCP connection ($label/$transport/$qtype)" >&2
        echo "--- proxy-A relay tail ---" >&2; tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
        echo "--- replacement DoT listener tail ---" >&2; tail -n 80 "$bad_log" >&2 || true
        docker exec "$SERVER" ss -lntp >&2 || true
        exit 1
      fi
      if [[ "$(log_count "$LOG_DIR/proxy-a.log")" == "$proxy_a_before" ]]; then
        echo "FAIL: client-A negative query did not reach its assigned SOCKS relay ($label/$transport/$qtype/$query_name)" >&2
        echo "--- SmartDNS console log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null >&2 || true
        echo "--- SmartDNS debug log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns-debug.log 2>/dev/null >&2 || true
        echo "--- Mihomo log ---" >&2
        docker logs "$MIHOMO" 2>&1 >&2 || true
        echo "--- client-A SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-a.log" 2>/dev/null >&2 || true
        echo "--- client-B SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-b.log" 2>/dev/null >&2 || true
        echo "--- SmartDNS namespace TCP sockets ---" >&2
        docker exec "$SERVER" ss -ntp 2>&1 >&2 || true
        exit 1
      fi
      # TLS server-side handshake completion is expected even when the TLS
      # client rejects the presented certificate: the server cannot validate
      # its own certificate's SAN/issuer. The client validates the server cert
      # after receiving it, then closes before sending any DNS frame. The
      # client-query helper independently asserts SERVFAIL. Require that
      # sequence: TCP_ACCEPT + TLS_ACCEPT + peer-close-without-DNS, no QUERY.
      for _ in $(seq 1 40); do
        if grep -q '^TLS_PEER_CLOSED_WITHOUT_DNS ' "$bad_log" 2>/dev/null || \
           grep -q '^QUERY ' "$bad_log" 2>/dev/null; then break; fi
        sleep 0.25
      done
      if ! grep -q '^TCP_ACCEPT ' "$bad_log" 2>/dev/null || \
         ! grep -q '^TLS_ACCEPT ' "$bad_log" 2>/dev/null || \
         ! grep -q '^TLS_PEER_CLOSED_WITHOUT_DNS ' "$bad_log" 2>/dev/null || \
         grep -q '^TLS_REJECT ' "$bad_log" 2>/dev/null || \
         grep -q '^QUERY ' "$bad_log" 2>/dev/null; then
        echo "FAIL: negative TLS case did not show client-side certificate rejection before DNS ($label); expected TCP_ACCEPT + TLS_ACCEPT + TLS_PEER_CLOSED_WITHOUT_DNS and no QUERY" >&2
        echo "--- invalid-cert DoT server log ---" >&2
        cat "$bad_log" 2>/dev/null >&2 || true
        echo "--- assigned SOCKS relay log ---" >&2
        cat "$LOG_DIR/proxy-a.log" 2>/dev/null >&2 || true
        echo "--- SmartDNS daemon log ---" >&2
        docker exec "$SERVER" cat /tmp/smartdns.log 2>/dev/null >&2 || true
        echo "--- DoT sidecar container log ---" >&2
        docker logs "$DOT_A" 2>&1 >&2 || true
        echo "--- SOCKS relay container log ---" >&2
        docker logs "$PROXY_A" 2>&1 >&2 || true
        echo "--- SmartDNS namespace TCP sockets ---" >&2
        docker exec "$SERVER" ss -ntp 2>&1 >&2 || true
        echo "--- SmartDNS namespace UDP sockets ---" >&2
        docker exec "$SERVER" ss -nup 2>&1 >&2 || true
        exit 1
      fi
      [[ "$(log_count "$LOG_DIR/proxy-b.log")" == "$proxy_b_before" ]] || {
        echo "client-A TLS failure escaped into client-B SOCKS route during $label test" >&2; exit 1;
      }
      ! grep -q '^QUERY ' "$bad_log" || {
        echo "invalid TLS certificate was accepted and a DNS query reached the upstream during $label test" >&2; exit 1;
      }
    done
  done
  echo "PASS: SmartDNS daemon returned SERVFAIL for A/AAAA over UDP/TCP with $label and did not complete an upstream DNS transaction."
}

# Capture the SmartDNS container network namespace while both TLS failure
# cases run. Any outbound UDP/TCP plaintext DNS packet to port 53 is a hard fail.
SMARTDNS_PID="$(docker inspect -f '{{.State.Pid}}' "$SERVER")"
nsenter -t "$SMARTDNS_PID" -n tcpdump -U -nn -i any -w "$LOG_DIR/unexpected-dns-egress.pcap" '(dst port 53 or dst port 443)' >"$LOG_DIR/tcpdump.log" 2>&1 &
CAPTURE_PID=$!
sleep 1
kill -0 "$CAPTURE_PID" 2>/dev/null || {
  cat "$LOG_DIR/tcpdump.log" >&2
  echo "FAIL: DNS/DoH egress capture did not start" >&2
  exit 1
}
run_tls_negative_case "wrong-host.crt" "wrong-host.key" "hostname-mismatch"
run_tls_negative_case "untrusted-dot.crt" "untrusted-dot.key" "untrusted-ca"
kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
wait "$CAPTURE_PID" >/dev/null 2>&1 || true
CAPTURE_PID=""
[[ -s "$LOG_DIR/unexpected-dns-egress.pcap" ]] || {
  cat "$LOG_DIR/tcpdump.log" >&2
  echo "FAIL: DNS/DoH egress capture produced no pcap file" >&2
  exit 1
}
tcpdump -nn -r "$LOG_DIR/unexpected-dns-egress.pcap" >"$LOG_DIR/unexpected-dns-egress.txt" 2>"$LOG_DIR/tcpdump-read.log" || {
  cat "$LOG_DIR/tcpdump-read.log" >&2
  echo "FAIL: unable to inspect DNS/DoH egress capture" >&2
  exit 1
}
if [[ -s "$LOG_DIR/unexpected-dns-egress.txt" ]]; then
  echo "FAIL: unexpected DNS/DoH egress to port 53 or 443 observed during TLS certificate failures:" >&2
  cat "$LOG_DIR/unexpected-dns-egress.txt" >&2
  exit 1
fi
echo "PASS: no outbound DNS/DoH packets to port 53 or 443 during invalid-CA/SNI failures."

# Restore the original trusted DoT endpoint after the invalid-certificate
# controls. Those controls intentionally replace DOT_A with a bad certificate;
# the outage/recovery test must not accidentally exercise the untrusted cert.
docker rm -f "$DOT_A" >/dev/null 2>&1 || true
: > "$LOG_DIR/dot-a.log"
docker run -d --name "$DOT_A" --restart no --network "container:$SERVER" \
  -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
  /test-certs/test-ca.crt /etc/ssl/private/s5m-test-dot.key 8853 /logs/dot-a.log >/dev/null
for _ in $(seq 1 40); do
  grep -q '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null && break
  sleep 0.25
done
grep -q '^READY ' "$LOG_DIR/dot-a.log" || {
  docker logs "$DOT_A" >&2 || true
  echo "FAIL: trusted DoT endpoint did not restart after TLS negative controls" >&2
  exit 1
}
transport=udp
trusted_probe="trusted-dot-restored-$(date +%s%N).s5m-lab.test"
assert_client_route "$NS_A" "$trusted_probe" A \
  "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"
echo "PASS: restored trusted DoT endpoint completed a fresh production SmartDNS DNS transaction."

# Exercise a complete outage of the client-A DoT pool. The two Cloudflare/Google
# upstream addresses in this isolated production-generated client group both
# traverse SOCKS relay A, which terminates at DOT_A. Stopping that one endpoint
# therefore makes every configured upstream for this client group unavailable.
# Capture the SmartDNS network namespace throughout the outage to reject both
# plaintext DNS and DoH fallback while every configured upstream is unavailable.
nsenter -t "$SMARTDNS_PID" -n tcpdump -U -nn -i any -w "$LOG_DIR/outage-dns-egress.pcap" '(dst port 53 or dst port 443)' >"$LOG_DIR/outage-tcpdump.log" 2>&1 &
CAPTURE_PID=$!
sleep 1
kill -0 "$CAPTURE_PID" 2>/dev/null || {
  cat "$LOG_DIR/outage-tcpdump.log" >&2
  echo "FAIL: upstream-outage DNS/DoH capture did not start" >&2
  exit 1
}
# Require SERVFAIL over both client transports and both address families, with
# no successful DNS transaction, then restore the endpoint and prove recovery.
dot_ready_before="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
proxy_failures_before="$(grep -c '^A UPSTREAM_CONNECT_FAILED ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
docker stop "$DOT_A" >/dev/null
for transport in udp tcp; do
  for qtype in A AAAA; do
    query_name="all-dot-upstreams-down-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    ip netns exec "$NS_A" python3 "$ROOT/client-query.py" \
      "$query_name" SERVFAIL "$transport" "$qtype"
    if grep -Fq "QUERY $query_name" "$LOG_DIR/dot-a.log"; then
      echo "FAIL: DNS query reached an unavailable DoT upstream: $query_name" >&2
      exit 1
    fi
  done
done
proxy_failures_after="$(grep -c '^A UPSTREAM_CONNECT_FAILED ' "$LOG_DIR/proxy-a.log" 2>/dev/null || true)"
(( proxy_failures_after > proxy_failures_before )) || {
  echo "FAIL: outage test did not observe a new failed upstream connection at the assigned SOCKS relay" >&2
  tail -n 80 "$LOG_DIR/proxy-a.log" >&2 || true
  exit 1
}
echo "PASS: all client-A DoT upstreams unavailable returned SERVFAIL for A/AAAA over UDP/TCP."
kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
wait "$CAPTURE_PID" >/dev/null 2>&1 || true
CAPTURE_PID=""
[[ -s "$LOG_DIR/outage-dns-egress.pcap" ]] || {
  cat "$LOG_DIR/outage-tcpdump.log" >&2
  echo "FAIL: upstream-outage DNS/DoH capture produced no pcap file" >&2
  exit 1
}
tcpdump -nn -r "$LOG_DIR/outage-dns-egress.pcap" >"$LOG_DIR/outage-dns-egress.txt" 2>"$LOG_DIR/outage-tcpdump-read.log" || {
  cat "$LOG_DIR/outage-tcpdump-read.log" >&2
  echo "FAIL: unable to inspect upstream-outage DNS/DoH capture" >&2
  exit 1
}
if [[ -s "$LOG_DIR/outage-dns-egress.txt" ]]; then
  echo "FAIL: plaintext DNS/DoH egress observed while all client-A DoT upstreams were unavailable:" >&2
  cat "$LOG_DIR/outage-dns-egress.txt" >&2
  exit 1
fi
echo "PASS: no outbound DNS/DoH packets to port 53 or 443 during complete DoT outage."

docker start "$DOT_A" >/dev/null
for _ in $(seq 1 40); do
  # The bind-mounted log file is not updated while the stopped container is
  # down. Refresh it from Docker's retained stdout stream after every poll so
  # the new READY event emitted by the restarted process becomes observable.
  docker logs "$DOT_A" > "$LOG_DIR/dot-a.log" 2>&1
  ready_after="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
  if (( ready_after > dot_ready_before )); then break; fi
  sleep 0.25
done
docker logs "$DOT_A" > "$LOG_DIR/dot-a.log" 2>&1
ready_after="$(grep -c '^READY ' "$LOG_DIR/dot-a.log" 2>/dev/null || true)"
(( ready_after > dot_ready_before )) || {
  docker logs "$DOT_A" >&2 || true
  echo "FAIL: DoT endpoint did not recover after all-upstream outage" >&2
  exit 1
}
recovery_domain="all-dot-upstreams-recovered-$(date +%s%N).s5m-lab.test"
# assert_client_route uses the active transport loop variable; set it
# explicitly because the recovery probe runs after the UDP/TCP matrix.
transport=udp
if ! assert_client_route "$NS_A" "$recovery_domain" A \
  "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"; then
  echo "WARN: client-A DoT DNS did not recover with the existing SOCKS relay; run a controlled relay-restart diagnostic." >&2
  docker exec "$SERVER" sh -c 'tail -n 160 /tmp/smartdns.log' >&2 || true
  echo "=== proxy A relay log before diagnostic restart ===" >&2
  tail -n 160 "$LOG_DIR/proxy-a.log" >&2 || true
  echo "=== DoT A stdout ===" >&2
  docker logs "$DOT_A" >&2 || true
  # Restarting the relay deliberately destroys any pooled upstream TCP
  # connection without restarting SmartDNS. If a fresh DNS query succeeds
  # only after this action, the evidence points to stale upstream connection
  # reuse rather than a DoT daemon that failed to become ready. This remains
  # a test failure: production recovery must not require an operator to restart
  # the relay container.
  docker restart "$PROXY_A" >/dev/null
  relay_ready=0
  for _ in $(seq 1 40); do
    if grep -q '^A READY ' "$LOG_DIR/proxy-a.log" 2>/dev/null; then relay_ready=1; break; fi
    sleep 0.25
  done
  diagnostic_domain="relay-restart-diagnostic-$(date +%s%N).s5m-lab.test"
  if (( relay_ready == 1 )) && assert_client_route "$NS_A" "$diagnostic_domain" A \
    "$LOG_DIR/proxy-a.log" "$LOG_DIR/proxy-b.log" "$LOG_DIR/dot-a.log" "$LOG_DIR/dot-b.log"; then
    echo "DIAGNOSTIC: DNS recovered only after SOCKS relay restart; stale pooled upstream connection is strongly suspected." >&2
  else
    echo "DIAGNOSTIC: DNS still failed after SOCKS relay restart; inspect SmartDNS state and DoT readiness." >&2
  fi
  echo "=== proxy A relay log after diagnostic restart ===" >&2
  tail -n 160 "$LOG_DIR/proxy-a.log" >&2 || true
  echo "=== proxy B relay log ===" >&2
  tail -n 80 "$LOG_DIR/proxy-b.log" >&2 || true
  echo "=== DoT A mounted log ===" >&2
  cat "$LOG_DIR/dot-a.log" >&2 || true
  exit 1
fi
echo "PASS: client-A DoT DNS routing recovered after the complete upstream outage."

echo "PASS: production-generated SmartDNS completed verified TLS/DoT DNS transactions for A and AAAA over UDP and TCP, isolated each client to its assigned SOCKS/DoT path, and kept unmapped clients fail-closed."
echo "LIMIT: same-host IPv4 ingress lab only; Agent deployment, IPv6 client ingress, physical LAN/router acceptance and production proxy egress remain separate acceptance gates."
