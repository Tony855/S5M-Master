#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
RUNTIME="$ROOT/.runtime"
[[ "$EUID" -eq 0 ]] || { echo "run as root" >&2; exit 1; }
for cmd in docker nsenter tcpdump dig; do
  command -v "$cmd" >/dev/null || { echo "missing required command: $cmd" >&2; exit 1; }
done
for artifact in smartdns test-ca.crt test-dot.key wrong-host.crt wrong-host.key untrusted-dot.crt untrusted-dot.key; do
  [[ -s "$RUNTIME/$artifact" ]] || { echo "missing runtime artifact: $RUNTIME/$artifact" >&2; exit 1; }
done

DNS=s5m-smartdns-tls-verify
GOOD=s5m-dot-good-cert
BAD_HOST=s5m-dot-wrong-host
BAD_CA=s5m-dot-untrusted-ca
LOG="$(mktemp -d /tmp/s5m-smartdns-tls-verify.XXXXXX)"
PCAP="$LOG/failed-upstream-egress.pcap"
CONFIG="$LOG/smartdns-tls-verify.conf"
PID=""
CAPTURE=""

cleanup() {
  if [[ -n "$CAPTURE" ]]; then
    kill -INT "$CAPTURE" >/dev/null 2>&1 || true
    wait "$CAPTURE" >/dev/null 2>&1 || true
  fi
  docker rm -f "$GOOD" "$BAD_HOST" "$BAD_CA" "$DNS" >/dev/null 2>&1 || true
  rm -rf "$LOG"
}
trap cleanup EXIT
cleanup
mkdir -m 0777 "$LOG"

cat >"$CONFIG" <<'CONF'
# Isolated daemon-level certificate verification lab.
# The explicit CA bundle is the only trust root for all three test upstreams.
ca-file /test-certs/test-ca.crt
bind 127.0.0.1:6054 -group trusted
bind-tcp 127.0.0.1:6054 -group trusted
bind 127.0.0.1:6056 -group wrong-host
bind-tcp 127.0.0.1:6056 -group wrong-host
bind 127.0.0.1:6058 -group untrusted
bind-tcp 127.0.0.1:6058 -group untrusted
server-tls 127.0.0.1:8853 -host-name dns.alidns.com -tls-host-verify dns.alidns.com -group trusted -exclude-default-group
server-tls 127.0.0.1:8854 -host-name dns.alidns.com -tls-host-verify dns.alidns.com -group wrong-host -exclude-default-group
server-tls 127.0.0.1:8855 -host-name dns.alidns.com -tls-host-verify dns.alidns.com -group untrusted -exclude-default-group
cache-size 0
prefetch-domain no
serve-expired no
log-level debug
log-console yes
log-syslog no
CONF

docker run -d --name "$DNS" --restart no --network bridge \
  --cap-drop ALL --security-opt no-new-privileges:true \
  -v "$CONFIG:/etc/smartdns/tls-verify.conf:ro" \
  -v "$RUNTIME:/test-certs:ro" \
  --entrypoint /usr/sbin/smartdns s5m-smartdns-routed-lab -f -c /etc/smartdns/tls-verify.conf >/dev/null

for _ in $(seq 1 40); do
  PID="$(docker inspect -f '{{.State.Pid}}' "$DNS" 2>/dev/null || true)"
  [[ -n "$PID" && "$PID" != 0 ]] && break
  sleep .25
done
[[ -n "$PID" && "$PID" != 0 ]] || { docker logs "$DNS"; echo "SmartDNS failed to start" >&2; exit 1; }
DAEMON_PID_BEFORE="$PID"

start_endpoint() {
  local name="$1" cert="$2" key="$3" port="$4" log="$5"
  docker run -d --name "$name" --restart no --network "container:$DNS" \
    -v "$RUNTIME:/test-certs:ro" -v "$LOG:/logs" \
    --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 \
    s5m-smartdns-routed-lab /usr/local/bin/dot-test-server.py \
    "/test-certs/$cert" "/test-certs/$key" "$port" "/logs/$log" >/dev/null
  for _ in $(seq 1 40); do
    grep -q '^READY ' "$LOG/$log" 2>/dev/null && return 0
    sleep .25
  done
  docker logs "$name" >&2 || true
  return 1
}

start_endpoint "$GOOD" test-ca.crt test-dot.key 8853 good.log
start_endpoint "$BAD_HOST" wrong-host.crt wrong-host.key 8854 wrong-host.log
start_endpoint "$BAD_CA" untrusted-dot.crt untrusted-dot.key 8855 untrusted-ca.log

query_status() {
  local port="$1" qname="$2" qtype="$3" transport="$4" expected="$5" output
  local -a args=(dig @127.0.0.1 -p "$port" "$qname" "$qtype" +time=2 +tries=1 +noall +comments +answer)
  [[ "$transport" != tcp ]] || args+=(+tcp)
  output="$(docker exec "$DNS" "${args[@]}" 2>&1 || true)"
  if ! grep -q "status: $expected" <<<"$output"; then
    echo "FAIL: port=$port qname=$qname qtype=$qtype transport=$transport expected=$expected" >&2
    echo "$output" >&2
    docker logs "$DNS" >&2 || true
    return 1
  fi
  if [[ "$expected" == NOERROR ]]; then
    local answer
    case "$qtype" in
      A) answer="198.51.100.53" ;;
      AAAA) answer="2001:db8::53" ;;
      *) echo "unsupported qtype $qtype" >&2; return 1 ;;
    esac
    grep -Fq "$answer" <<<"$output" || { echo "FAIL: expected answer $answer: $output" >&2; return 1; }
  fi
}

stamp="$(date +%s)-$RANDOM"
for spec in "A udp" "AAAA udp" "A tcp" "AAAA tcp"; do
  read -r qtype transport <<<"$spec"
  query_status 6054 "trusted-$stamp-$qtype-$transport.example.com" "$qtype" "$transport" NOERROR
done
echo "PASS: SmartDNS daemon accepted a trusted CA and matching TLS hostname for A/AAAA UDP/TCP."

# Capture only outbound cleartext DNS and HTTPS/DoH while the two invalid
# certificate groups are queried. The only configured upstreams are DoT.
nsenter -t "$PID" -n tcpdump -i any -U -w "$PCAP" \
  '(udp dst port 53 or tcp dst port 53 or tcp dst port 443)' >/dev/null 2>&1 &
CAPTURE=$!
sleep .5

for port in 6056 6058; do
  for spec in "A udp" "AAAA udp" "A tcp" "AAAA tcp"; do
    read -r qtype transport <<<"$spec"
    query_status "$port" "rejected-$stamp-$port-$qtype-$transport.example.com" "$qtype" "$transport" SERVFAIL
  done
done
sleep .5
kill -INT "$CAPTURE" >/dev/null 2>&1 || true
wait "$CAPTURE" >/dev/null 2>&1 || true
CAPTURE=""
leaks="$(tcpdump -nn -r "$PCAP" 2>/dev/null | wc -l)"
[[ "$leaks" -eq 0 ]] || {
  echo "FAIL: captured $leaks outbound plaintext DNS/DoH packets during invalid-certificate failures" >&2
  tcpdump -nn -r "$PCAP" >&2 || true
  exit 1
}
echo "PASS: wrong hostname and untrusted CA each produced SERVFAIL for A/AAAA UDP/TCP; no plaintext DNS/DoH egress captured."
for log in "$LOG/wrong-host.log" "$LOG/untrusted-ca.log"; do
  grep -q '^TLS_HANDSHAKE_BEGIN ' "$log" || { echo "FAIL: SmartDNS never attempted the invalid DoT endpoint recorded in $log" >&2; exit 1; }
  if grep -q '^QUERY ' "$log"; then
    echo "FAIL: an invalid-certificate DoT endpoint completed a DNS query: $log" >&2
    cat "$log" >&2
    exit 1
  fi
done

# Restore a trusted certificate at the same endpoint and prove SmartDNS
# recovers without restarting its daemon process/container.
docker rm -f "$BAD_HOST" >/dev/null
start_endpoint "$BAD_HOST" test-ca.crt test-dot.key 8854 wrong-host-restored.log
recovered=0
for attempt in $(seq 1 45); do
  if query_status 6056 "restored-host-$stamp-$attempt.example.com" A udp NOERROR >/dev/null 2>&1; then
    recovered=1
    break
  fi
  sleep 2
done
[[ "$recovered" -eq 1 ]] || { echo "FAIL: SmartDNS did not recover after trusted certificate restoration" >&2; docker logs "$DNS" >&2 || true; exit 1; }
for spec in "A udp" "AAAA udp" "A tcp" "AAAA tcp"; do
  read -r qtype transport <<<"$spec"
  query_status 6056 "restored-host-final-$stamp-$qtype-$transport.example.com" "$qtype" "$transport" NOERROR
done

docker rm -f "$BAD_CA" >/dev/null
start_endpoint "$BAD_CA" test-ca.crt test-dot.key 8855 untrusted-restored.log
recovered=0
for attempt in $(seq 1 45); do
  if query_status 6058 "restored-ca-$stamp-$attempt.example.com" AAAA tcp NOERROR >/dev/null 2>&1; then
    recovered=1
    break
  fi
  sleep 2
done
[[ "$recovered" -eq 1 ]] || { echo "FAIL: SmartDNS did not recover after trusted CA restoration" >&2; docker logs "$DNS" >&2 || true; exit 1; }
for spec in "A udp" "AAAA udp" "A tcp" "AAAA tcp"; do
  read -r qtype transport <<<"$spec"
  query_status 6058 "restored-ca-final-$stamp-$qtype-$transport.example.com" "$qtype" "$transport" NOERROR
done

[[ "$(docker inspect -f '{{.State.Running}}' "$DNS")" == true ]] || { echo "FAIL: SmartDNS daemon stopped during certificate failure/recovery" >&2; exit 1; }
[[ "$(docker inspect -f '{{.State.Pid}}' "$DNS")" == "$DAEMON_PID_BEFORE" ]] || { echo "FAIL: SmartDNS daemon process restarted during certificate recovery" >&2; exit 1; }
echo "PASS: SmartDNS daemon recovered after replacing invalid certificates with trusted ones, without daemon restart."
echo "LIMIT: isolated same-host daemon TLS validation; not physical LAN, RouterOS, production CA store, or public upstream egress acceptance."
