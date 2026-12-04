#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
IMAGE_ID_OK="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

mock_docker() {
  [[ "$1" == image && "$2" == inspect && "$3" == --format && "$4" == '{{.Id}}' ]] || {
    echo "unexpected docker invocation: $*" >&2
    return 90
  }
  [[ "${MOCK_INSPECT_FAIL:-0}" != 1 ]] || return 1
  printf '%s\n' "${MOCK_IMAGE_ID:-$IMAGE_ID_OK}"
}

for deploy_script in scripts/deploy-agent.sh scripts/deploy-s5m-agent.sh; do
  awk '
    /^resolve_image_id\(\)/ { copy=1 }
    copy { print }
    copy && /^}/ { exit }
  ' "$ROOT/$deploy_script" >"$TMP/resolve.sh"
  [[ -s "$TMP/resolve.sh" ]] || { echo "$deploy_script: resolver missing" >&2; exit 1; }

  docker() { mock_docker "$@"; }
  err() { :; }
  # shellcheck disable=SC1091
  source "$TMP/resolve.sh"

  resolved="$(resolve_image_id ghcr.io/tony855/s5m-master-agent-smartdns:dev)"
  [[ "$resolved" == "$IMAGE_ID_OK" ]]

  if MOCK_IMAGE_ID="not-an-image-id" resolve_image_id test:tag >/dev/null 2>&1; then
    echo "$deploy_script: invalid image ID was accepted" >&2
    exit 1
  fi
  if MOCK_INSPECT_FAIL=1 resolve_image_id test:tag >/dev/null 2>&1; then
    echo "$deploy_script: failed image inspect was accepted" >&2
    exit 1
  fi
done

agent="$ROOT/scripts/deploy-agent.sh"
legacy="$ROOT/scripts/deploy-s5m-agent.sh"
grep -Fq 'IMAGE_ID="$(resolve_image_id "$IMAGE")" || die' "$agent"
grep -Fq 'args+=("$IMAGE_ID")' "$agent"
if grep -Fq 'args+=("$IMAGE")' "$agent"; then
  echo "deploy-agent.sh still launches mutable image reference" >&2
  exit 1
fi

grep -Fq 'image_id="$(resolve_image_id "${IMAGE}")"' "$legacy"
grep -Fq '"${image_id}" >/dev/null; then' "$legacy"
if grep -Fq '"${IMAGE}" >/dev/null; then' "$legacy"; then
  echo "deploy-s5m-agent.sh still launches mutable image reference" >&2
  exit 1
fi

bash -n "$agent" "$legacy"
echo "Agent deployment immutable local image-ID pinning tests passed."
