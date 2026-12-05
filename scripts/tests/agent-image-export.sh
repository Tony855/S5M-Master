#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck disable=SC1091
source "$ROOT/scripts/lib/agent-image-export.sh"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export MOCK_IMAGE_ID="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
export MOCK_TAG="ghcr.io/tony855/s5m-master-agent-smartdns:v1.0.0"
export MOCK_ARCH="amd64"
export MOCK_SIZE="1024"

docker() {
  case "$1 $2" in
    "container inspect")
      if [[ "${3:-}" == "--format" ]]; then printf '%s\n' "$MOCK_IMAGE_ID"; else return 0; fi
      ;;
    "image inspect")
      case "${3:-}" in
        --format)
          case "$4" in
            *Architecture*) printf '%s|linux|%s\n' "$MOCK_ARCH" "$MOCK_SIZE" ;;
            *RepoTags*) printf '%s\n' "$MOCK_TAG" ;;
            *Config.Labels*) printf '%s|%s\n' "https://github.com/Tony855/S5M-Master" "0123456789abcdef0123456789abcdef01234567" ;;
            *'{{.Id}}'*) printf '%s\n' "$MOCK_IMAGE_ID" ;;
            *) return 2 ;;
          esac
          ;;
        *) return 2 ;;
      esac
      ;;
    "image save")
      [[ "$3" == --output ]] || return 3
      printf 'mock image payload\n' > "$4"
      tar -cf "$4" -C "$tmp" --files-from /dev/null
      printf 'manifest.json\n' > "$tmp/manifest.json"
      tar -rf "$4" -C "$tmp" manifest.json
      ;;
    *) printf 'unexpected docker call: %s\n' "$*" >&2; return 90 ;;
  esac
}

df() { printf 'Filesystem 1B-blocks Used Available Use%% Mounted on\nmock 1000000000 1 900000000 1%% %s\n' "$1"; }
export -f docker df

test_path="$tmp/agent.tar"
s5m_export_agent_image s5m-agent "$test_path"
[[ -s "$test_path" ]]
tar -tf "$test_path" | grep -Fxq manifest.json
if s5m_export_agent_image missing "$tmp/missing.tar"; then
  echo "missing container unexpectedly exported" >&2
  exit 1
fi
echo "Agent image export tests passed"
