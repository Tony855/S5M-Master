#!/usr/bin/env bash
set -Eeuo pipefail
ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
grep -Fq 'https://raw.githubusercontent.com/Tony855/S5M-Agent-SmartDNS/${SCRIPT_REF}/scripts/lib/agent-image-export.sh' "$ROOT/scripts/deploy-s5m-agent.sh"
if grep -Fq 'raw.githubusercontent.com/Tony855/S5M-Master/' "$ROOT/scripts/deploy-s5m-agent.sh"; then
  echo "Master must not own or host the Agent image-export helper" >&2
  exit 1
fi
TMP="$(mktemp -d)"
trap 'rm -rf -- "$TMP"' EXIT
MOCK_BIN="$TMP/bin"
mkdir -p "$MOCK_BIN"
cat >"$MOCK_BIN/curl" <<'MOCK'
#!/usr/bin/env bash
set -Eeuo pipefail
[[ "${MOCK_CURL_MODE:-ok}" == "ok" ]] || exit 22
out=""
while (($#)); do
  if [[ "$1" == "-o" ]]; then out="$2"; shift 2; else shift; fi
done
[[ -n "$out" ]]
printf '%s\n' 's5m_export_agent_image() { :; }' >"$out"
MOCK
chmod +x "$MOCK_BIN/curl"
mkdir -p "$TMP/single"
cp "$ROOT/scripts/deploy-s5m-agent.sh" "$TMP/single/deploy-s5m-agent.sh"
(cd "$TMP" && PATH="$MOCK_BIN:$PATH" S5M_DEPLOY_LIB_ONLY=1 bash "$TMP/single/deploy-s5m-agent.sh")
[[ -f "$TMP/single/lib/agent-image-export.sh" ]]
grep -Fq 's5m_export_agent_image()' "$TMP/single/lib/agent-image-export.sh"
[[ "$(stat -c '%a' "$TMP/single/lib/agent-image-export.sh")" == "644" ]]
mkdir -p "$TMP/checkout/scripts/lib"
cp "$ROOT/scripts/deploy-s5m-agent.sh" "$TMP/checkout/scripts/deploy-s5m-agent.sh"
printf '%s\n' 's5m_export_agent_image() { :; }' >"$TMP/checkout/scripts/lib/agent-image-export.sh"
PATH="$TMP:$PATH" S5M_DEPLOY_LIB_ONLY=1 bash "$TMP/checkout/scripts/deploy-s5m-agent.sh"
mkdir -p "$TMP/failure"
cp "$ROOT/scripts/deploy-s5m-agent.sh" "$TMP/failure/deploy-s5m-agent.sh"
if PATH="$MOCK_BIN:$PATH" MOCK_CURL_MODE=fail S5M_DEPLOY_LIB_ONLY=1 bash "$TMP/failure/deploy-s5m-agent.sh" >/dev/null 2>&1; then
  echo "expected helper download failure" >&2
  exit 1
fi
[[ ! -e "$TMP/failure/lib/agent-image-export.sh" ]]
mkdir -p "$TMP/real-lib" "$TMP/symlink-case"
ln -s "$TMP/real-lib" "$TMP/symlink-case/lib"
cp "$ROOT/scripts/deploy-s5m-agent.sh" "$TMP/symlink-case/deploy-s5m-agent.sh"
if S5M_DEPLOY_LIB_ONLY=1 bash "$TMP/symlink-case/deploy-s5m-agent.sh" >/dev/null 2>&1; then
  echo "expected symlink helper directory rejection" >&2
  exit 1
fi
echo "deploy-s5m-agent helper bootstrap tests passed"
