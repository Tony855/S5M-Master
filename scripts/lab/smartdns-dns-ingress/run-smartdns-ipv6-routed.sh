#!/usr/bin/env bash
set -Eeuxo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
[[ "$EUID" -eq 0 ]] || { echo "run with sudo/root" >&2; exit 1; }
for cmd in docker ip sysctl nft python3; do command -v "$cmd" >/dev/null || { echo "$cmd is required" >&2; exit 1; }; done
[[ -s "$ROOT/.runtime/production-smartdns-ipv6.conf" ]] || { echo "missing production-generated IPv6 SmartDNS config" >&2; exit 1; }
[[ -s "$ROOT/.runtime/smartdns" ]] || { echo "missing pinned SmartDNS binary" >&2; exit 1; }

SERVER=s5m-smartdns-ipv6-real-daemon
NET_IN=s5m-smartdns-ipv6-routed
LAN_BR=br-s5m-lan-v6
NS_A=s5m-smart-client-v6-a
NS_C=s5m-smart-client-v6-unmapped
DOT=s5m-smartdns-ipv6-dot
PROXY=s5m-smartdns-ipv6-proxy
MIHOMO=s5m-smartdns-ipv6-mihomo
LOG_DIR="$(mktemp -d /tmp/s5m-smartdns-ipv6.XXXXXX)"
LIFECYCLE_DIR=""
CAPTURE_PID=""
cleanup() {
  if [[ -n "$CAPTURE_PID" ]]; then kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true; wait "$CAPTURE_PID" >/dev/null 2>&1 || true; fi
  docker rm -f "$MIHOMO" "$PROXY" "$DOT" "$SERVER" >/dev/null 2>&1 || true
  docker network rm "$NET_IN" >/dev/null 2>&1 || true
  if [[ -n "$LIFECYCLE_DIR" && -f "$LIFECYCLE_DIR/attestation.json" ]]; then
    S5M_INGRESS_ATTESTATION="$LIFECYCLE_DIR/attestation.json" \
    S5M_INGRESS_LOCK="$LIFECYCLE_DIR/controller.lock" \
      python3 "$ROOT/../../host-ingress/controller.py" remove --attestation "$LIFECYCLE_DIR/attestation.json" >/dev/null 2>&1 || true
  fi
  ip netns del "$NS_A" >/dev/null 2>&1 || true
  ip netns del "$NS_C" >/dev/null 2>&1 || true
  ip link del v6a-host >/dev/null 2>&1 || true
  ip link del v6c-host >/dev/null 2>&1 || true
  ip link set "$LAN_BR" down >/dev/null 2>&1 || true
  ip link del "$LAN_BR" >/dev/null 2>&1 || true
  [[ -z "$LIFECYCLE_DIR" ]] || rm -rf "$LIFECYCLE_DIR"
  rm -rf "$LOG_DIR"
}
trap cleanup EXIT
cleanup
mkdir -p "$LOG_DIR/data" "$LOG_DIR/mihomo"
chmod 0777 "$LOG_DIR" "$LOG_DIR/data"

ip link del v6a-host >/dev/null 2>&1 || true
ip link del v6c-host >/dev/null 2>&1 || true
ip link del "$LAN_BR" >/dev/null 2>&1 || true
ip link add "$LAN_BR" type bridge
ip addr replace 192.168.60.1/24 dev "$LAN_BR"
ip -6 addr replace fd31:50::1/64 dev "$LAN_BR"
ip link set "$LAN_BR" up
sysctl -w net.ipv4.ip_forward=1 >/dev/null
sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null
for spec in "$NS_A 192.168.60.10 fd31:50::10 v6a" "$NS_C 192.168.60.30 fd31:50::30 v6c"; do
  read -r ns address address6 veth <<<"$spec"
  ip netns add "$ns"
  ip link add "${veth}-host" type veth peer name eth0 netns "$ns"
  ip link set "${veth}-host" master "$LAN_BR"
  ip link set "${veth}-host" up
  ip -n "$ns" link set lo up
  ip -n "$ns" addr add "$address/24" dev eth0
  ip -n "$ns" -6 addr add "$address6/64" dev eth0
  ip -n "$ns" link set eth0 up
  ip -n "$ns" route add 172.31.10.0/24 via 192.168.60.1
  ip -n "$ns" -6 route add fd31:31:10::/64 via fd31:50::1
done

# The production lifecycle helper provisions the actual dual-stack routed
# bridge. Docker's ordinary bridge remains the container's default egress path.
docker create --name "$SERVER" --restart no --network bridge \
  -p 127.0.0.1::6055/udp -p 127.0.0.1::6055/tcp \
  -p '[::1]::6055/udp' -p '[::1]::6055/tcp' \
  -v "$ROOT/.runtime/production-smartdns-ipv6.conf:/etc/smartdns/smartdns.conf:ro" \
  -v "$LOG_DIR/data:/data" \
  --cap-drop ALL --security-opt no-new-privileges:true \
  --entrypoint /bin/sh s5m-smartdns-routed-lab -c 'sleep 3600' >/dev/null
docker start "$SERVER" >/dev/null
sleep 1

LIFECYCLE_DIR="$(mktemp -d /run/s5m-smartdns-ipv6-lifecycle.XXXXXX)"
cat >"$LIFECYCLE_DIR/network.json" <<EOF
{
  "version": 1,
  "network": "$NET_IN",
  "container": "$SERVER",
  "interface": "$LAN_BR",
  "ipv4_subnet": "172.31.10.0/24",
  "ipv4_gateway": "172.31.10.1",
  "ipv4_address": "172.31.10.10",
  "ipv6_subnet": "fd31:31:10::/64",
  "ipv6_gateway": "fd31:31:10::1",
  "ipv6_address": "fd31:31:10::10",
  "client_cidrs": ["192.168.60.0/24", "fd31:50::/64"]
}
EOF
cat >"$LIFECYCLE_DIR/firewall.json" <<EOF
{
  "version": 1,
  "interface": "$LAN_BR",
  "ipv4_address": "172.31.10.10",
  "ipv6_address": "fd31:31:10::10",
  "client_cidrs": ["192.168.60.0/24", "fd31:50::/64"]
}
EOF
chmod 0600 "$LIFECYCLE_DIR/network.json" "$LIFECYCLE_DIR/firewall.json"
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

docker exec -d "$SERVER" /bin/sh -c '/usr/sbin/smartdns -f -c /etc/smartdns/smartdns.conf >/tmp/smartdns-ipv6.log 2>&1'
for attempt in $(seq 1 40); do
  if docker exec "$SERVER" python3 -c 'import socket; socket.create_connection(("fd31:31:10::10",6055),timeout=.5).close()' >/dev/null 2>&1; then break; fi
  sleep 0.25
done
docker exec "$SERVER" python3 -c 'import socket; socket.create_connection(("fd31:31:10::10",6055),timeout=1).close()'
networks="$(docker inspect -f '{{range $name, $net := .NetworkSettings.Networks}}{{$name}}={{$net.IPAddress}}/{{$net.GlobalIPv6Address}} {{end}}' "$SERVER")"
[[ "$networks" == *"$NET_IN=172.31.10.10/fd31:31:10::10"* ]] || { echo "dual-stack routed endpoint missing: $networks" >&2; exit 1; }
gateway6="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.IPv6Gateway}}' "$SERVER")"
route6="$(docker exec "$SERVER" ip -6 route show default)"
[[ "$route6" == *"via $gateway6"* ]] || { echo "IPv6 default egress route changed: $route6 (expected $gateway6)" >&2; exit 1; }

docker run -d --name "$DOT" --restart no --network "container:$SERVER" \
  -v "$ROOT/.runtime:/test-certs:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
  /test-certs/test-ca.crt /etc/ssl/private/s5m-test-dot.key 8853 /logs/dot-v6.log >/dev/null
docker run -d --name "$PROXY" --restart no --network "container:$SERVER" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
  s5m-smartdns-routed-lab /usr/local/bin/socks-dot-relay.py 19093 C 8853 /logs/proxy-v6.log >/dev/null
docker run -d --name "$MIHOMO" --restart no --network "container:$SERVER" \
  -v "$ROOT/mihomo-per-client-ipv6.yaml:/etc/mihomo/config.yaml:ro" -v "$LOG_DIR:/logs" \
  --cap-drop ALL --security-opt no-new-privileges:true --entrypoint /usr/local/bin/mihomo \
  s5m-smartdns-routed-lab -d /logs/mihomo -f /etc/mihomo/config.yaml >/dev/null
for attempt in $(seq 1 40); do
  if grep -q '^READY ' "$LOG_DIR/dot-v6.log" 2>/dev/null && \
     grep -q '^C READY ' "$LOG_DIR/proxy-v6.log" 2>/dev/null && \
     docker exec "$SERVER" python3 -c 'import socket; socket.create_connection(("127.0.0.1",16002),timeout=.3).close()' >/dev/null 2>&1; then break; fi
  sleep 0.25
done
grep -q '^READY ' "$LOG_DIR/dot-v6.log"
grep -q '^C READY ' "$LOG_DIR/proxy-v6.log"
docker exec "$SERVER" python3 -c 'import socket; socket.create_connection(("127.0.0.1",16002),timeout=1).close()'

# Capture outbound traffic from the SmartDNS container's default-bridge
# addresses while exercising IPv6 clients. Any direct DNS, DoH, or DoT
# egress bypassing the dedicated SOCKS/DoT relay is a hard failure.
bridge_ipv4="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.IPAddress}}' "$SERVER")"
bridge_ipv6="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.GlobalIPv6Address}}' "$SERVER")"
[[ -n "$bridge_ipv4" && -n "$bridge_ipv6" ]] || { echo "SmartDNS container lacks dual-stack default-bridge addresses" >&2; exit 1; }
# SmartDNS performs TCP/443 reachability probes against returned A/AAAA
# answers using the synthetic TEST-NET fixtures below. Those two exact
# destinations are test-answer speed probes, not DoH upstreams. Keep detecting
# all DNS/DoT egress and all other TCP/UDP 443 destinations from this namespace.
egress_filter="(src host $bridge_ipv4 or src host $bridge_ipv6) and ((udp port 53 or tcp port 53 or tcp port 853 or udp port 853) or ((tcp port 443 or udp port 443) and not (dst host 198.51.100.53 or dst host 2001:db8::53)))"
tcpdump -d "$egress_filter" >/dev/null
tcpdump -i any -nn -U -w "$LOG_DIR/ipv6-egress.pcap" "$egress_filter" >/dev/null 2>&1 &
CAPTURE_PID=$!
sleep 0.5

wait_for_dot_quiet() {
  local previous current stable=0
  previous="$(wc -l < "$LOG_DIR/dot-v6.log")"
  for attempt in $(seq 1 40); do
    sleep 0.25
    current="$(wc -l < "$LOG_DIR/dot-v6.log")"
    if [[ "$current" == "$previous" ]]; then
      stable=$((stable + 1))
      if (( stable >= 8 )); then return 0; fi
    else
      stable=0
    fi
    previous="$current"
  done
  echo "IPv6 DoT server did not become quiet after a mapped query" >&2
  cat "$LOG_DIR/dot-v6.log" >&2
  return 1
}

for transport in udp tcp; do
  for qtype in A AAAA; do
    domain="mapped-v6-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    domain_dns_canonical="$(printf '%s' "$domain" | tr '[:upper:]' '[:lower:]')"
    ip netns exec "$NS_A" python3 "$ROOT/dns-wire-query.py" \
      --server fd31:31:10::10 --port 6055 --qname "$domain" --qtype "$qtype" \
      --transport "$transport" --expect-rcode NOERROR --expect-answer-family "$qtype"
    for attempt in $(seq 1 40); do
      grep -Fq "QUERY $domain_dns_canonical $qtype" "$LOG_DIR/dot-v6.log" 2>/dev/null && break
      sleep 0.25
    done
    grep -Fq "QUERY $domain_dns_canonical $qtype" "$LOG_DIR/dot-v6.log" || {
      echo "mapped IPv6 query missed its assigned DoT path: $domain/$qtype" >&2
      cat "$LOG_DIR/proxy-v6.log" "$LOG_DIR/dot-v6.log" >&2 || true
      docker exec "$SERVER" cat /tmp/smartdns-ipv6.log >&2 || true
      docker logs "$MIHOMO" >&2 || true
      exit 1
    }
    wait_for_dot_quiet
    grep -q '^C CONNECT ' "$LOG_DIR/proxy-v6.log" || { echo "mapped IPv6 query did not use its dedicated SOCKS listener" >&2; exit 1; }

    before="$(wc -l < "$LOG_DIR/proxy-v6.log")"
    unmapped="unmapped-v6-$transport-$qtype-$(date +%s%N).s5m-lab.test"
    unmapped_dns_canonical="$(printf '%s' "$unmapped" | tr '[:upper:]' '[:lower:]')"
    ip netns exec "$NS_C" python3 "$ROOT/dns-wire-query.py" \
      --server fd31:31:10::10 --port 6055 --qname "$unmapped" --qtype "$qtype" \
      --transport "$transport" --expect-rcode SERVFAIL
    after="$(wc -l < "$LOG_DIR/proxy-v6.log")"
    [[ "$after" == "$before" ]] || { echo "unmapped IPv6 query reached SOCKS upstream" >&2; exit 1; }
    if grep -Fq "QUERY $unmapped_dns_canonical $qtype" "$LOG_DIR/dot-v6.log"; then
      echo "unmapped IPv6 query reached the DoT upstream: $unmapped" >&2
      exit 1
    fi
  done
done

kill -INT "$CAPTURE_PID" >/dev/null 2>&1 || true
wait "$CAPTURE_PID" >/dev/null 2>&1 || true
CAPTURE_PID=""
egress_packets="$(tcpdump -nn -r "$LOG_DIR/ipv6-egress.pcap" 2>/dev/null || true)"
if [[ -n "$egress_packets" ]]; then
  echo "unexpected plaintext DNS/DoH/direct-DoT egress from SmartDNS container during IPv6 ingress tests:" >&2
  printf '%s\n' "$egress_packets" >&2
  exit 1
fi

echo "PASS: production-generated IPv6 client /128 completed A/AAAA UDP/TCP over routed ingress; unmapped IPv6 source returned SERVFAIL without SOCKS/DoT egress."
echo "PASS: IPv6 ingress transactions produced no direct UDP/TCP 53, DoH 443, or DoT 853 egress from the SmartDNS container."
echo "LIMIT: same-host Docker routed-ingress lab; physical RouterOS/LAN source-IP and public proxy egress remain separate acceptance gates."
