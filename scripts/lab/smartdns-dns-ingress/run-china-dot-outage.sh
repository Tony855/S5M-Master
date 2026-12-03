#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
RUNTIME="$ROOT/.runtime"
[[ "$EUID" -eq 0 ]] || { echo "run as root" >&2; exit 1; }
for cmd in docker nft nsenter tcpdump; do command -v "$cmd" >/dev/null || { echo "missing $cmd" >&2; exit 1; }; done
[[ -s "$RUNTIME/china-dot-smartdns.conf" && -s "$RUNTIME/test-ca.crt" && -s "$RUNTIME/test-dot.key" ]] || { echo "missing generated lab artifacts" >&2; exit 1; }
DNS=s5m-china-dot-daemon
V4=s5m-china-dot-v4
V6=s5m-china-dot-v6
NETWORK=s5m-china-dot-lab
LOG="$(mktemp -d)"
PCAP="$LOG/dns-leak.pcap"
PID=""
CAPTURE=""
cleanup() {
  [[ -z "$CAPTURE" ]] || kill -INT "$CAPTURE" >/dev/null 2>&1 || true
  docker rm -f "$V4" "$V6" "$DNS" >/dev/null 2>&1 || true
  docker network rm "$NETWORK" >/dev/null 2>&1 || true
  rm -rf "$LOG"
}
trap cleanup EXIT
cleanup
mkdir -p "$LOG"
chmod 0777 "$LOG"
docker network create --driver bridge --ipv6 \
  --subnet 172.31.253.0/24 --subnet fd00:172:253::/64 "$NETWORK" >/dev/null
docker run -d --name "$DNS" --restart no --network "$NETWORK" \
  --cap-drop ALL --security-opt no-new-privileges:true \
  -v "$RUNTIME/china-dot-smartdns.conf:/etc/smartdns/smartdns.conf:ro" \
  --entrypoint /usr/sbin/smartdns s5m-smartdns-routed-lab -f -c /etc/smartdns/smartdns.conf >/dev/null
for _ in $(seq 1 40); do
  PID="$(docker inspect -f '{{.State.Pid}}' "$DNS" 2>/dev/null || true)"
  [[ -n "$PID" && "$PID" != 0 ]] && break
  sleep .25
done
[[ -n "$PID" && "$PID" != 0 ]] || { docker logs "$DNS"; exit 1; }
container_id_before="$(docker inspect -f '{{.Id}}' "$DNS")"
restart_count_before="$(docker inspect -f '{{.RestartCount}}' "$DNS")"
nsenter -t "$PID" -n nft add table inet s5m_china_dot_lab
nsenter -t "$PID" -n nft 'add chain inet s5m_china_dot_lab output { type nat hook output priority -100; policy accept; }'
nsenter -t "$PID" -n nft add rule inet s5m_china_dot_lab output ip daddr '{' 223.5.5.5, 223.6.6.6, 1.12.12.12, 120.53.53.53 '}' tcp dport 853 counter dnat to 127.0.0.1:8853
nsenter -t "$PID" -n nft add rule inet s5m_china_dot_lab output ip6 daddr '{' 2400:3200::1, 2400:3200:baba::1 '}' tcp dport 853 counter dnat to '[::1]:8854'
start_servers() {
  : >"$LOG/v4.log"
  : >"$LOG/v6.log"
  docker run -d --name "$V4" --restart no --network "container:$DNS" -v "$LOG:/logs" \
    --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
    s5m-smartdns-routed-lab /usr/local/bin/china-dot-test-server.py v4 \
    /usr/local/share/ca-certificates/s5m-test-dot-ca.crt /etc/ssl/private/s5m-test-dot.key 8853 /logs/v4.log >/dev/null
  docker run -d --name "$V6" --restart no --network "container:$DNS" -v "$LOG:/logs" \
    --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
    s5m-smartdns-routed-lab /usr/local/bin/china-dot-test-server.py v6 \
    /usr/local/share/ca-certificates/s5m-test-dot-ca.crt /etc/ssl/private/s5m-test-dot.key 8854 /logs/v6.log >/dev/null
  for _ in $(seq 1 40); do
    grep -q '^READY ' "$LOG/v4.log" 2>/dev/null && grep -q '^READY ' "$LOG/v6.log" 2>/dev/null && return 0
    sleep .25
  done
  docker logs "$V4" >&2 || true
  docker logs "$V6" >&2 || true
  return 1
}
stop_servers() {
  docker rm -f "$V4" "$V6" >/dev/null 2>&1 || true
}
start_servers
query_ok() {
  local qname="$1" qtype="$2" tcp="$3" expected="$4" output
  local -a args=(dig @127.0.0.1 -p 6054 "$qname" "$qtype" +time=8 +tries=1 +noall +comments +answer)
  [[ "$tcp" != yes ]] || args+=(+tcp)
  output="$(docker exec "$DNS" "${args[@]}" 2>&1)" || { echo "$output" >&2; return 1; }
  grep -q 'status: NOERROR' <<<"$output" && grep -Fq "$expected" <<<"$output" || { echo "$output" >&2; return 1; }
}
query_servfail() {
  local qname="$1" qtype="$2" tcp="$3" output rc=0
  local -a args=(dig @127.0.0.1 -p 6054 "$qname" "$qtype" +time=12 +tries=1 +noall +comments +answer)
  [[ "$tcp" != yes ]] || args+=(+tcp)
  output="$(docker exec "$DNS" "${args[@]}" 2>&1)" || rc=$?
  grep -q 'status: SERVFAIL' <<<"$output" || { echo "expected SERVFAIL (dig rc=$rc): $output" >&2; return 1; }
}
stamp="baseline-$RANDOM"
for spec in "A no 198.51.100.53" "AAAA no 2001:db8::53" "A yes 198.51.100.53" "AAAA yes 2001:db8::53"; do
  read -r type tcp expected <<<"$spec"
  query_ok "$stamp-$type-$tcp.example.com" "$type" "$tcp" "$expected"
done
if docker exec "$DNS" dig @127.0.0.1 -p 6053 isolated-control.example.com A +time=2 +tries=1 +noall +comments 2>&1 | grep -q 'status: NOERROR'; then
  echo "FAIL: unmatched 6053 client unexpectedly resolved via shared 6054" >&2; exit 1
fi
nsenter -t "$PID" -n tcpdump -i any -U -w "$PCAP" '(udp dst port 53 or tcp dst port 53 or tcp dst port 443)' >/dev/null 2>&1 &
CAPTURE=$!
sleep .5
stop_servers
for spec in "A no" "AAAA no" "A yes" "AAAA yes"; do
  read -r type tcp <<<"$spec"
  query_servfail "outage-$RANDOM-$type-$tcp.example.com" "$type" "$tcp"
done
sleep .5
kill -INT "$CAPTURE" >/dev/null 2>&1 || true
wait "$CAPTURE" >/dev/null 2>&1 || true
CAPTURE=""
leaks="$(tcpdump -nn -r "$PCAP" 2>/dev/null | wc -l)"
[[ "$leaks" -eq 0 ]] || { echo "FAIL: observed $leaks plaintext DNS/DoH packets inside SmartDNS network namespace" >&2; tcpdump -nn -r "$PCAP" >&2 || true; exit 1; }
start_servers
[[ "$(docker inspect -f '{{.State.Running}}' "$DNS")" == true ]] || { docker logs "$DNS"; echo "SmartDNS daemon exited during upstream outage" >&2; exit 1; }
[[ "$(docker inspect -f '{{.Id}}' "$DNS")" == "$container_id_before" ]] || { echo "SmartDNS container was replaced during recovery" >&2; exit 1; }
[[ "$(docker inspect -f '{{.RestartCount}}' "$DNS")" == "$restart_count_before" ]] || { echo "SmartDNS container restarted during recovery" >&2; exit 1; }
for spec in "A no 198.51.100.53" "AAAA no 2001:db8::53" "A yes 198.51.100.53" "AAAA yes 2001:db8::53"; do
  read -r type tcp expected <<<"$spec"
  query_ok "recovery-$RANDOM-$type-$tcp.example.com" "$type" "$tcp" "$expected"
done
echo "PASS: production-generated 6054 china-dot pool completed A/AAAA UDP/TCP baseline, full-pool outage SERVFAIL, zero captured plaintext DNS/DoH egress, and recovery without restarting SmartDNS."
echo "LIMIT: isolated same-host daemon lab only; not physical RouterOS/LAN or production upstream route evidence."
