#!/usr/bin/env bash
# Compatibility entry point. Interactive Agent deployment is implemented in
# Tony855/S5M-Agent-SmartDNS and is fetched from that canonical repository.
set -Eeuo pipefail
REF="${S5M_SCRIPT_REF:-main}"
if [[ ! "$REF" =~ ^[A-Za-z0-9][A-Za-z0-9._/-]*$ || "$REF" == *..* || "$REF" == */ || "$REF" == *//* ]]; then
  echo "[S5M-Agent][ERROR] Invalid S5M_SCRIPT_REF: $REF" >&2
  exit 2
fi
command -v curl >/dev/null 2>&1 || { echo "[S5M-Agent][ERROR] curl is required" >&2; exit 1; }
TMP="$(mktemp "${TMPDIR:-/tmp}/s5m-agent-manager.XXXXXX")"
trap 'rm -f -- "$TMP"' EXIT
URL="https://raw.githubusercontent.com/Tony855/S5M-Agent-SmartDNS/$REF/scripts/deploy-s5m-agent.sh"
curl --fail --location --silent --show-error --proto '=https' --tlsv1.2 "$URL" -o "$TMP"
bash -n "$TMP"
grep -Fq 'S5M-Agent-SmartDNS' "$TMP" || { echo "[S5M-Agent][ERROR] Downloaded script is not the canonical Agent manager" >&2; exit 1; }
S5M_SCRIPT_REF="$REF" bash "$TMP" "$@"
