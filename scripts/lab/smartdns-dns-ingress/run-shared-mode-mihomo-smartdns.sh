#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
RUNTIME="$ROOT/.runtime"
[[ "$EUID" -eq 0 ]] || exit 1
for cmd in docker nft nsenter tcpdump dig; do command -v "$cmd" >/dev/null || exit 1; done
[[ -s "$RUNTIME/shared-mode-smartdns.conf" && -s "$RUNTIME/test-ca.crt" && -s "$RUNTIME/test-dot.key" ]] || exit 1
DNS=s5m-shared-smartdns
MIHOMO=s5m-shared-mihomo
D4=s5m-shared-default-v4
D6=s5m-shared-default-v6
C4=s5m-shared-china-v4
C6=s5m-shared-china-v6
BOOT=s5m-shared-bootstrap
NET=s5m-shared-mode-net
LOG="$(mktemp -d)"
PID=""
CAPTURE=""
cleanup() {
  if [[ -n "$CAPTURE" ]]; then kill -INT "$CAPTURE" >/dev/null 2>&1 || true; wait "$CAPTURE" >/dev/null 2>&1 || true; fi
  docker rm -f "$MIHOMO" "$D4" "$D6" "$C4" "$C6" "$BOOT" "$DNS" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  rm -rf "$LOG"
}
trap cleanup EXIT
cleanup
mkdir -p "$LOG"; chmod 0777 "$LOG"
docker network create --driver bridge --ipv6 --subnet 172.31.254.0/24 --subnet fd00:172:254::/64 "$NET" >/dev/null
docker run -d --name "$DNS" --restart no --network "$NET" --cap-drop ALL --security-opt no-new-privileges:true -v "$RUNTIME/shared-mode-smartdns.conf:/etc/smartdns/smartdns.conf:ro" --entrypoint /usr/sbin/smartdns s5m-smartdns-routed-lab -f -c /etc/smartdns/smartdns.conf >/dev/null
for _ in $(seq 1 40); do PID="$(docker inspect -f '{{.State.Pid}}' "$DNS" 2>/dev/null || true)"; [[ -n "$PID" && "$PID" != 0 ]] && break; sleep .25; done
[[ -n "$PID" && "$PID" != 0 ]] || { docker logs "$DNS"; exit 1; }
docker cp "$ROOT/dns-wire-query.py" "$DNS:/tmp/dns-wire-query.py" >/dev/null
nsenter -t "$PID" -n nft add table inet s5m_shared_mode
nsenter -t "$PID" -n nft 'add chain inet s5m_shared_mode output { type nat hook output priority -100; policy accept; }'
nsenter -t "$PID" -n nft add rule inet s5m_shared_mode output ip daddr '{' 1.1.1.1, 8.8.8.8 '}' tcp dport 853 dnat to 127.0.0.1:8853
nsenter -t "$PID" -n nft add rule inet s5m_shared_mode output ip6 daddr '{' 2606:4700:4700::1111, 2001:4860:4860::8888 '}' tcp dport 853 dnat to '[::1]:8854'
nsenter -t "$PID" -n nft add rule inet s5m_shared_mode output ip daddr '{' 223.5.5.5, 223.6.6.6, 1.12.12.12, 120.53.53.53 '}' tcp dport 853 dnat to 127.0.0.1:8855
nsenter -t "$PID" -n nft add rule inet s5m_shared_mode output ip6 daddr '{' 2400:3200::1, 2400:3200:baba::1 '}' tcp dport 853 dnat to '[::1]:8856'
nsenter -t "$PID" -n nft add rule inet s5m_shared_mode output ip daddr '{' 198.51.100.1, 198.51.100.2 '}' tcp dport 853 dnat to 127.0.0.1:8857
start_server() {
  docker run -d --name "$1" --restart no --network "container:$DNS" -v "$LOG:/logs" --cap-drop ALL --security-opt no-new-privileges:true --entrypoint python3 s5m-smartdns-routed-lab /usr/local/bin/china-dot-test-server.py "$2" /usr/local/share/ca-certificates/s5m-test-dot-ca.crt /etc/ssl/private/s5m-test-dot.key "$3" "/logs/$4" >/dev/null
}
wait_ready() {
  for _ in $(seq 1 60); do grep -q '^READY ' "$LOG/$1" 2>/dev/null && return 0; sleep .25; done
  echo "DoT sidecar not ready: $1" >&2; return 1
}
start_server "$D4" v4 8853 default-v4.log
start_server "$D6" v6 8854 default-v6.log
start_server "$C4" v4 8855 china-v4.log
start_server "$C6" v6 8856 china-v6.log
start_server "$BOOT" v4 8857 bootstrap.log
for f in default-v4.log default-v6.log china-v4.log china-v6.log bootstrap.log; do wait_ready "$f"; done
MIHOMO_CONFIG="$LOG/mihomo.yaml"
# redir-host forces Mihomo to resolve upstream names immediately; fake-ip can
# synthesize an address without exercising the SmartDNS nameserver-policy path.
sed -e 's/enhanced-mode: fake-ip/enhanced-mode: redir-host/' \
  -e 's|tls://223.5.5.5|tls://198.51.100.1|' \
  -e 's|tls://223.6.6.6|tls://198.51.100.2|' \
  -e 's|IP-CIDR,223.5.5.5/32,DIRECT,no-resolve|IP-CIDR,198.51.100.1/32,DIRECT,no-resolve|' \
  -e 's|IP-CIDR,223.6.6.6/32,DIRECT,no-resolve|IP-CIDR,198.51.100.2/32,DIRECT,no-resolve|' \
  -e 's/secret: __S5M_GENERATED_SECRET__/secret: "s5m-shared-lab-secret"/' \
  -e '/^tun:/,/^[^ ]/ s/  enable: true/  enable: false/' \
  "$ROOT/../../../server/internal/app/testdata/agent-smartdns-default-config.yaml" > "$MIHOMO_CONFIG"
# Keep the real production geosite:cn key and add a deterministic private
# suffix alongside it. The latter remains useful for fault-injection cases;
# it must never replace coverage of the actual Mihomo geosite database.
sed -i '/"geosite:cn": 127.0.0.1:6054/a\    "+.s5m-cn.test": 127.0.0.1:6054' "$MIHOMO_CONFIG"
docker run -d --name "$MIHOMO" --restart no --network "container:$DNS" -v "$MIHOMO_CONFIG:/etc/mihomo.yaml:ro" --cap-drop ALL --security-opt no-new-privileges:true --entrypoint /usr/local/bin/mihomo s5m-smartdns-routed-lab -d /tmp/mihomo -f /etc/mihomo.yaml >/dev/null
for _ in $(seq 1 60); do docker exec "$DNS" python3 -c 'import socket; s=socket.create_connection(("127.0.0.1",5353),timeout=.3); s.close()' >/dev/null 2>&1 && break; sleep .25; done
[[ "$(docker inspect -f '{{.State.Running}}' "$MIHOMO")" == true ]] || { docker logs "$MIHOMO"; exit 1; }
wait_query() {
  local qname="${1,,}"
  for _ in $(seq 1 60); do grep -Fq "QUERY $qname $2" "$LOG/$3" 2>/dev/null && return 0; sleep .25; done
  echo "query $1/$2 missing from $3" >&2
  for f in "$LOG"/*.log; do echo "--- $f"; tail -n 30 "$f" || true; done
  return 1
}
assert_absent() {
  local qname="${1,,}"
  if grep -Fq "QUERY $qname $2" "$LOG/$3" 2>/dev/null; then echo "wrong DNS pool: $3" >&2; return 1; fi
}
diagnose_query_failure() {
  echo "DNS acceptance failed for $1/$2 over $3; collecting resolver diagnostics" >&2
  docker logs "$DNS" >&2 || true
  docker logs "$MIHOMO" >&2 || true
  for f in default-v4.log default-v6.log china-v4.log china-v6.log bootstrap.log; do
    echo "--- $f" >&2
    tail -n 40 "$LOG/$f" >&2 || true
  done
}
query_udp() {
  docker exec "$DNS" python3 /tmp/dns-wire-query.py --server 127.0.0.1 --port 5353 \
    --qname "$1" --qtype "$2" --transport udp --expect-rcode NOERROR --expect-answer-family "$2" || {
      diagnose_query_failure "$1" "$2" udp
      return 1
    }
}
query_tcp() {
  docker exec "$DNS" python3 /tmp/dns-wire-query.py --server 127.0.0.1 --port 5353 \
    --qname "$1" --qtype "$2" --transport tcp --expect-rcode NOERROR --expect-answer-family "$2" || {
      diagnose_query_failure "$1" "$2" tcp
      return 1
    }
}
stamp="$(date +%s%N)"
for proto in udp tcp; do
  for t in A AAAA; do
    q="intl-$stamp-$proto-$t.s5m-lab.test"
    if [[ "$proto" == tcp ]]; then query_tcp "$q" "$t"; else query_udp "$q" "$t"; fi
    if grep -Fq "QUERY $q $t" "$LOG/default-v4.log" 2>/dev/null; then wait_query "$q" "$t" default-v4.log; else wait_query "$q" "$t" default-v6.log; fi
    assert_absent "$q" "$t" china-v4.log; assert_absent "$q" "$t" china-v6.log; assert_absent "$q" "$t" bootstrap.log
    q="cn-$stamp-$proto-$t.s5m-cn.test"
    if [[ "$proto" == tcp ]]; then query_tcp "$q" "$t"; else query_udp "$q" "$t"; fi
    if grep -Fq "QUERY $q $t" "$LOG/china-v4.log" 2>/dev/null; then wait_query "$q" "$t" china-v4.log; else wait_query "$q" "$t" china-v6.log; fi
    assert_absent "$q" "$t" default-v4.log; assert_absent "$q" "$t" default-v6.log; assert_absent "$q" "$t" bootstrap.log
  done
done
echo "PASS: deterministic private-suffix control selected SmartDNS 6053 default and 6054 domestic pools."

# Exercise the unmodified production geosite:cn key against Mihomo's actual
# downloaded geosite database. A unique subdomain avoids DNS-cache reuse while
# remaining under baidu.com, a stable China-domain entry in the geosite set.
for proto in udp tcp; do
  for t in A AAAA; do
    q="ci-$stamp-$proto-${t,,}.baidu.com"
    if [[ "$proto" == tcp ]]; then query_tcp "$q" "$t"; else query_udp "$q" "$t"; fi
    if grep -Fq "QUERY $q $t" "$LOG/china-v4.log" 2>/dev/null; then
      wait_query "$q" "$t" china-v4.log
    else
      wait_query "$q" "$t" china-v6.log
    fi
    assert_absent "$q" "$t" default-v4.log
    assert_absent "$q" "$t" default-v6.log
    assert_absent "$q" "$t" bootstrap.log
  done
done
echo "PASS: actual geosite:cn database selected the domestic 6054 DoT pool for A/AAAA UDP/TCP."

q="bootstrap-$stamp.v2net.cc"
query_udp "$q" A
wait_query "$q" A bootstrap.log
assert_absent "$q" A default-v4.log; assert_absent "$q" A default-v6.log; assert_absent "$q" A china-v4.log; assert_absent "$q" A china-v6.log
echo "PASS: controller suffix used independent literal-IP DoT bootstrap."
dns_id="$(docker inspect -f '{{.Id}}' "$DNS")"
mihomo_id="$(docker inspect -f '{{.Id}}' "$MIHOMO")"
smartdns_pid="$(docker exec "$DNS" pidof smartdns)"
mihomo_pid="$(docker inspect -f '{{.State.Pid}}' "$MIHOMO")"
# Capture plaintext DNS and HTTPS to well-known public DoH resolver endpoints.
# Do not classify arbitrary TCP/443 as DoH: Mihomo may legitimately fetch
# geodata/control-plane assets over HTTPS (e.g. GitHub), which is not DNS egress.
LEAK_BPF='dst port 53 or (dst port 443 and (dst host 1.1.1.1 or dst host 1.0.0.1 or dst host 8.8.8.8 or dst host 8.8.4.4 or dst host 9.9.9.9 or dst host 149.112.112.112 or dst host 94.140.14.14 or dst host 94.140.15.15 or dst host 208.67.222.222 or dst host 208.67.220.220 or dst host 2606:4700:4700::1111 or dst host 2606:4700:4700::1001 or dst host 2001:4860:4860::8888 or dst host 2001:4860:4860::8844 or dst host 2620:fe::fe or dst host 2620:fe::9 or dst host 2a10:50c0::ad1:ff or dst host 2a10:50c0::ad2:ff or dst host 2620:119:35::35 or dst host 2620:119:53::53))'
tcpdump -d "$LEAK_BPF" >/dev/null
nsenter -t "$PID" -n tcpdump -i any -U -w "$LOG/leak.pcap" "$LEAK_BPF" >/dev/null 2>&1 &
CAPTURE=$!
sleep 1
docker rm -f "$C4" "$C6" >/dev/null 2>&1 || true
for proto in udp tcp; do
  for t in A AAAA; do
    q="cn-outage-$stamp-$proto-$t.s5m-cn.test"
    docker exec "$DNS" python3 /tmp/dns-wire-query.py --server 127.0.0.1 --port 5353 \
      --qname "$q" --qtype "$t" --transport "$proto" --expect-rcode SERVFAIL
    assert_absent "$q" "$t" default-v4.log; assert_absent "$q" "$t" default-v6.log; assert_absent "$q" "$t" bootstrap.log
  done
done
# The same actual geosite:cn path must also fail closed when the domestic pool
# is unavailable; it must not escape to the default 6053 pool.
for proto in udp tcp; do
  for t in A AAAA; do
    q="ci-outage-$stamp-$proto-${t,,}.baidu.com"
    docker exec "$DNS" python3 /tmp/dns-wire-query.py --server 127.0.0.1 --port 5353 \
      --qname "$q" --qtype "$t" --transport "$proto" --expect-rcode SERVFAIL
    assert_absent "$q" "$t" default-v4.log
    assert_absent "$q" "$t" default-v6.log
    assert_absent "$q" "$t" bootstrap.log
  done
done
sleep .5
kill -INT "$CAPTURE" >/dev/null 2>&1 || true; wait "$CAPTURE" >/dev/null 2>&1 || true; CAPTURE=""
tcpdump -nn -r "$LOG/leak.pcap" > "$LOG/leak.txt" 2>/dev/null || true
[[ ! -s "$LOG/leak.txt" ]] || { cat "$LOG/leak.txt" >&2; exit 1; }
[[ "$(docker inspect -f '{{.Id}}' "$DNS")" == "$dns_id" && "$(docker inspect -f '{{.Id}}' "$MIHOMO")" == "$mihomo_id" ]]
[[ "$(docker exec "$DNS" pidof smartdns)" == "$smartdns_pid" && "$(docker inspect -f '{{.State.Pid}}' "$MIHOMO")" == "$mihomo_pid" ]]
echo "PASS: domestic outage failed closed without 6053 fallback, plaintext DNS/DoH egress, or daemon restart."
start_server "$C4" v4 8855 china-recovery-v4.log
start_server "$C6" v6 8856 china-recovery-v6.log
wait_ready china-recovery-v4.log; wait_ready china-recovery-v6.log
q="cn-recovery-$stamp.s5m-cn.test"
query_udp "$q" A
if grep -Fq "QUERY $q A" "$LOG/china-recovery-v4.log" 2>/dev/null; then wait_query "$q" A china-recovery-v4.log; else wait_query "$q" A china-recovery-v6.log; fi
[[ "$(docker exec "$DNS" pidof smartdns)" == "$smartdns_pid" && "$(docker inspect -f '{{.State.Pid}}' "$MIHOMO")" == "$mihomo_pid" ]]
echo "PASS: domestic resolver recovered without restarting either daemon."
echo "LIMIT: same-host isolated lab; actual geosite:cn database and deterministic private-suffix control both tested. Does not prove real public proxy egress or physical router acceptance."
