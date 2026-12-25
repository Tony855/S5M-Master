#!/usr/bin/env sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
INIT="$ROOT/agent/routeros/cont-init.d/10-mihomo-config"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

printf '#!/bin/sh\nexit 0\n' > "$TMP/mihomo.initial"
chmod 0755 "$TMP/mihomo.initial"
printf 'secret: test-secret\n' > "$TMP/default-config.yaml"
cat > "$TMP/s5m-agent-stub" <<'STUB'
#!/bin/sh
case "$1" in
  --recover-config-transaction-before-services|--ensure-v2net-dns-bootstrap-before-services) exit 0 ;;
  *) exit 2 ;;
esac
STUB
chmod 0755 "$TMP/s5m-agent-stub"

run_init() {
  MIHOMO_HOME="$1" MIHOMO_INITIAL_BIN="$TMP/mihomo.initial" \
    DEFAULT_CONFIG_PATH="$TMP/default-config.yaml" \
    S5M_AGENT_BINARY="$TMP/s5m-agent-stub" sh "$INIT"
}

# First boot seeds the kernel and config into the persistent volume.
DATA="$TMP/data"
mkdir -p "$DATA/bin"
run_init "$DATA"
test -x "$DATA/bin/mihomo"
test "$(stat -c '%a' "$DATA/bin/mihomo")" = 700
test "$(stat -c '%a' "$DATA/config.yaml")" = 600
grep -q '^secret: test-secret$' "$DATA/config.yaml"

# A non-empty existing config is preserved; only its permissions are tightened.
printf 'secret: existing-volume-secret\n' > "$DATA/config.yaml"
chmod 0644 "$DATA/config.yaml"
run_init "$DATA"
test "$(stat -c '%a' "$DATA/config.yaml")" = 600
grep -q '^secret: existing-volume-secret$' "$DATA/config.yaml"

# A symlinked config must not overwrite its target.
BAD_CONFIG="$TMP/bad-config"
mkdir -p "$BAD_CONFIG/bin"
printf 'sentinel\n' > "$TMP/sentinel"
ln -s "$TMP/sentinel" "$BAD_CONFIG/config.yaml"
if run_init "$BAD_CONFIG"; then
  echo "symlinked config unexpectedly accepted" >&2
  exit 1
fi
test "$(cat "$TMP/sentinel")" = sentinel

# A failed default-config copy must not leave a partial config or temp file.
FAIL_COPY_BIN="$TMP/fail-copy-bin"
mkdir -p "$FAIL_COPY_BIN"
REAL_CP="$(command -v cp)"
cat > "$FAIL_COPY_BIN/cp" <<'COPY'
#!/bin/sh
if [ "$1" = "$S5M_FAIL_COPY_SOURCE" ]; then
  printf 'partial-config\n' > "$2"
  exit 1
fi
exec "$S5M_REAL_CP" "$@"
COPY
chmod 0755 "$FAIL_COPY_BIN/cp"
FAIL_DATA="$TMP/copy-failure"
if PATH="$FAIL_COPY_BIN:$PATH" \
  S5M_REAL_CP="$REAL_CP" \
  S5M_FAIL_COPY_SOURCE="$TMP/default-config.yaml" \
  MIHOMO_HOME="$FAIL_DATA" \
  MIHOMO_INITIAL_BIN="$TMP/mihomo.initial" \
  DEFAULT_CONFIG_PATH="$TMP/default-config.yaml" \
  S5M_AGENT_BINARY="$TMP/s5m-agent-stub" \
  sh "$INIT"; then
  echo "RouterOS accepted a failed initial config copy" >&2
  exit 1
fi
test ! -e "$FAIL_DATA/config.yaml"
test -z "$(find "$FAIL_DATA" -maxdepth 1 -name 'config.yaml.tmp.*' -print -quit)"

# Reject symlinks in the data directory and its parent components.
REAL_PARENT="$TMP/real-parent"
LINK_PARENT="$TMP/link-parent"
mkdir -p "$REAL_PARENT"
ln -s "$REAL_PARENT" "$LINK_PARENT"
if run_init "$LINK_PARENT/nested"; then
  echo "symlinked parent data directory unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$REAL_PARENT/nested"

echo "RouterOS persistent-volume initialization tests passed."
