#!/usr/bin/env sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)"
INIT="$ROOT/agent/routeros/cont-init.d/10-mihomo-config"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM
printf '#!/bin/sh\nexit 0\n' > "$TMP/mihomo.initial"
chmod 0755 "$TMP/mihomo.initial"
printf 'secret: test-secret\n' > "$TMP/default-config.yaml"
cat > "$TMP/s5m-agent-stub" <<'EOF'
#!/bin/sh
case "$1" in
  --recover-config-transaction-before-services|--ensure-v2net-dns-bootstrap-before-services) exit 0 ;;
  *) exit 2 ;;
esac
EOF
chmod 0755 "$TMP/s5m-agent-stub"

run_init() {
  MIHOMO_HOME="$1" MIHOMO_INITIAL_BIN="$TMP/mihomo.initial" \
    DEFAULT_CONFIG_PATH="$TMP/default-config.yaml" \
    S5M_AGENT_BINARY="$TMP/s5m-agent-stub" sh "$INIT"
}

DATA="$TMP/data"
mkdir -p "$DATA/bin"
printf 'attacker-controlled sentinel\n' > "$TMP/sentinel"
ln -s "$TMP/sentinel" "$DATA/bin/mihomo.tmp.$"
run_init "$DATA"
test -x "$DATA/bin/mihomo"
test "$(stat -c '%a' "$DATA/bin/mihomo")" = 700
test "$(stat -c '%a' "$DATA/config.yaml")" = 600
test "$(cat "$TMP/sentinel")" = "attacker-controlled sentinel"
test -L "$DATA/bin/mihomo.tmp.$"
if find "$DATA/bin" -maxdepth 1 -type f -name 'mihomo.tmp.*' | grep -q .; then
  echo "kernel temporary file was not cleaned up" >&2
  exit 1
fi

printf 'secret: existing-volume-secret\\n' > "$DATA/config.yaml"
chmod 0644 "$DATA/config.yaml"
run_init "$DATA"
test "$(stat -c '%a' "$DATA/config.yaml")" = 600
grep -q '^secret: existing-volume-secret

BAD_CONFIG="$TMP/bad-config"
mkdir -p "$BAD_CONFIG/bin"
ln -s "$TMP/sentinel" "$BAD_CONFIG/config.yaml"
if run_init "$BAD_CONFIG"; then
  echo "symlinked config unexpectedly accepted" >&2
  exit 1
fi
test "$(cat "$TMP/sentinel")" = "attacker-controlled sentinel"

BAD_BIN="$TMP/bad-bin"
mkdir -p "$BAD_BIN/bin"
ln -s "$TMP/sentinel" "$BAD_BIN/bin/mihomo"
if run_init "$BAD_BIN"; then
  echo "symlinked kernel unexpectedly accepted" >&2
  exit 1
fi
BAD_BACKUP="$TMP/bad-backup"
mkdir -p "$BAD_BACKUP/bin"
printf 'candidate-routeros-kernel\n' > "$BAD_BACKUP/bin/mihomo"
chmod 0700 "$BAD_BACKUP/bin/mihomo"
ln -s "$TMP/sentinel" "$BAD_BACKUP/bin/mihomo.previous"
run_init "$BAD_BACKUP"
test "$(cat "$BAD_BACKUP/bin/mihomo")" = candidate-routeros-kernel
test -L "$BAD_BACKUP/bin/mihomo.previous"
test "$(cat "$TMP/sentinel")" = "attacker-controlled sentinel"


BAD_DIR="$TMP/bad-dir"
mkdir -p "$BAD_DIR"
ln -s "$TMP/outside" "$BAD_DIR/bin"
if run_init "$BAD_DIR"; then
  echo "symlinked bin directory unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$TMP/outside"

# Reject a symlink in any parent component, not only the final data directory.
REAL_PARENT="$TMP/real-parent"
LINK_PARENT="$TMP/link-parent"
mkdir -p "$REAL_PARENT"
ln -s "$REAL_PARENT" "$LINK_PARENT"
if run_init "$LINK_PARENT/nested"; then
  echo "symlinked parent data directory unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$REAL_PARENT/nested"

# Reject relative paths and traversal before creating or changing anything.
if run_init "relative-data"; then
  echo "relative MIHOMO_HOME unexpectedly accepted" >&2
  exit 1
fi
OUTSIDE_DATA="$TMP/../outside-data-$"
if run_init "$OUTSIDE_DATA"; then
  echo "traversal MIHOMO_HOME unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$OUTSIDE_DATA"

echo "RouterOS persistent-volume initialization security tests passed."
 "$DATA/config.yaml"

BAD_CONFIG="$TMP/bad-config"
mkdir -p "$BAD_CONFIG/bin"
ln -s "$TMP/sentinel" "$BAD_CONFIG/config.yaml"
if run_init "$BAD_CONFIG"; then
  echo "symlinked config unexpectedly accepted" >&2
  exit 1
fi
test "$(cat "$TMP/sentinel")" = "attacker-controlled sentinel"

BAD_BIN="$TMP/bad-bin"
mkdir -p "$BAD_BIN/bin"
ln -s "$TMP/sentinel" "$BAD_BIN/bin/mihomo"
if run_init "$BAD_BIN"; then
  echo "symlinked kernel unexpectedly accepted" >&2
  exit 1
fi
BAD_BACKUP="$TMP/bad-backup"
mkdir -p "$BAD_BACKUP/bin"
printf 'candidate-routeros-kernel\n' > "$BAD_BACKUP/bin/mihomo"
chmod 0700 "$BAD_BACKUP/bin/mihomo"
ln -s "$TMP/sentinel" "$BAD_BACKUP/bin/mihomo.previous"
run_init "$BAD_BACKUP"
test "$(cat "$BAD_BACKUP/bin/mihomo")" = candidate-routeros-kernel
test -L "$BAD_BACKUP/bin/mihomo.previous"
test "$(cat "$TMP/sentinel")" = "attacker-controlled sentinel"


BAD_DIR="$TMP/bad-dir"
mkdir -p "$BAD_DIR"
ln -s "$TMP/outside" "$BAD_DIR/bin"
if run_init "$BAD_DIR"; then
  echo "symlinked bin directory unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$TMP/outside"

# Reject a symlink in any parent component, not only the final data directory.
REAL_PARENT="$TMP/real-parent"
LINK_PARENT="$TMP/link-parent"
mkdir -p "$REAL_PARENT"
ln -s "$REAL_PARENT" "$LINK_PARENT"
if run_init "$LINK_PARENT/nested"; then
  echo "symlinked parent data directory unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$REAL_PARENT/nested"

# Reject relative paths and traversal before creating or changing anything.
if run_init "relative-data"; then
  echo "relative MIHOMO_HOME unexpectedly accepted" >&2
  exit 1
fi
OUTSIDE_DATA="$TMP/../outside-data-$"
if run_init "$OUTSIDE_DATA"; then
  echo "traversal MIHOMO_HOME unexpectedly accepted" >&2
  exit 1
fi
test ! -e "$OUTSIDE_DATA"

echo "RouterOS persistent-volume initialization security tests passed."
