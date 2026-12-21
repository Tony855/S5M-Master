#!/usr/bin/env bash
set -euo pipefail

assert_image_override() {
  local file="$1" variable="$2" default_image="$3" expected count
  [[ -f "$file" ]] || { echo "missing Compose file: $file" >&2; exit 1; }
  printf -v expected 'image: ${%s:-%s}' "$variable" "$default_image"
  grep -Fqx "    $expected" "$file" || {
    echo "$file must use $expected" >&2
    exit 1
  }
  count="$(grep -Fc "    $expected" "$file")"
  [[ "$count" == 1 ]] || { echo "$file has unexpected image override count: $count" >&2; exit 1; }
}

assert_image_override "server/docker-compose.yml" "S5M_SERVER_IMAGE" "ghcr.io/tony855/s5m-server:latest"
if ! grep -Fq '"${S5M_SERVER_BIND_IP:-127.0.0.1}:${S5M_SERVER_PORT:-18081}:8080"' server/docker-compose.yml; then
  echo 'Controller Compose HTTP port must bind to loopback by default' >&2
  exit 1
fi
if grep -Eq '^[[:space:]]+mihomo:' server/docker-compose.yml; then
  echo 'Native Compose must not run a controller-local Mihomo service' >&2
  exit 1
fi
if grep -Fq 'MIHOMO_IMAGE' server/docker-compose.yml; then
  echo 'Native Compose must not expose a controller-local Mihomo image override' >&2
  exit 1
fi
if grep -Eq 'pull .*mihomo|pull .*s5m-server mihomo|mihomo-config' server/DOCKER_DEPLOY.md; then
  echo 'Compose deployment guide references a Mihomo service or volume that is not defined' >&2
  exit 1
fi
grep -Fq 'docker compose -p s5m-master pull s5m-server' server/DOCKER_DEPLOY.md || {
  echo 'Compose deployment guide must pull only the declared Master service' >&2
  exit 1
}

if grep -Fq 'S5M-Agent-SmartDNS' scripts/install.sh; then
  echo 'installer still points to the legacy Agent repository' >&2
  exit 1
fi

echo "Master Controller Compose image override references verified."
