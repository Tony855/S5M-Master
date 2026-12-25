#!/usr/bin/env sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)"
INIT="$ROOT/agent/cont-init.d/10-mihomo-config"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT HUP INT TERM

printf 'secret: test-secret\n' > "$TMP/default.yaml"
chmod 0644 "$TMP/default.yaml"
printf '#!/bin/sh\nexit 0\n' > "$TMP/mihomo"
chmod 0755 "$TMP/mihomo"
printf '#!/bin/sh\nprintf "%%s\\n" "$1" >> "$S5M_AGENT_CALLS"\ncase "$1" in --recover-config-transaction-before-services|--ensure-v2net-dns-bootstrap-before-services) exit 0 ;; *) exit 2 ;; esac\n' > "$TMP/s5m-agent-stub"
chmod 0755 "$TMP/s5m-agent-stub"
export S5M_AGENT_BINARY="$TMP/s5m-agent-stub"
export S5M_AGENT_CALLS="$TMP/agent-calls"

run_init() {
  MIHOMO_HOME="$1" \
  MIHOMO_BIN="$TMP/mihomo-installed" \
  DEFAULT_CONFIG_PATH="${2:-$TMP/default.yaml}" \
    sh "$INIT"
}

# First boot creates a private config using an exclusive same-directory temp file.
DATA="$TMP/data"
mkdir -p "$DATA"
run_init "$DATA"
test -f "$DATA/config.yaml"
test "$(stat -c '%a' "$DATA/config.yaml")" = 600
test "$(stat -c '%a' "$DATA")" = 700
grep -q '^secret: test-secret$' "$DATA/config.yaml"

# A generated-secret placeholder must be replaced with a valid quoted 64-hex secret.
printf 'secret: __S5M_GENERATED_SECRET__\n' > "$TMP/default-placeholder.yaml"
PLACEHOLDER_DATA="$TMP/placeholder-data"
run_init "$PLACEHOLDER_DATA" "$TMP/default-placeholder.yaml"
grep -Eq '^secret: "[0-9a-f]{64}"$' "$PLACEHOLDER_DATA/config.yaml"
test "$(stat -c '%a' "$PLACEHOLDER_DATA/config.yaml")" = 600

# A failed default-config copy must not leave a partial persistent config.
FAIL_COPY_BIN="$TMP/standard-fail-copy-bin"
mkdir -p "$FAIL_COPY_BIN"
REAL_CP="$(command -v cp)"
cat > "$FAIL_COPY_BIN/cp" <<'EOF'
#!/bin/sh
if [ "$1" = "$S5M_FAIL_COPY_SOURCE" ]; then
  printf 'partial-config\n' > "$2"
  exit 1
fi
exec "$S5M_REAL_CP" "$@"
EOF
chmod 0755 "$FAIL_COPY_BIN/cp"
FAIL_DEFAULT="$TMP/standard-fail-default.yaml"
printf 'secret: test-secret\n' > "$FAIL_DEFAULT"
FAIL_DATA="$TMP/standard-copy-failure"
if PATH="$FAIL_COPY_BIN:$PATH" \
  S5M_REAL_CP="$REAL_CP" \
  S5M_FAIL_COPY_SOURCE="$FAIL_DEFAULT" \
  MIHOMO_HOME="$FAIL_DATA" \
  MIHOMO_BIN="$TMP/mihomo-installed" \
  DEFAULT_CONFIG_PATH="$FAIL_DEFAULT" \
  S5M_AGENT_BINARY="$S5M_AGENT_BINARY" \
  S5M_AGENT_CALLS="$S5M_AGENT_CALLS" \
  sh "$INIT"; then
  echo "standard image accepted a failed initial config copy" >&2
  exit 1
fi
test ! -e "$FAIL_DATA/config.yaml"
test -z "$(find "$FAIL_DATA" -maxdepth 1 -name 'config.yaml.tmp.*' -print -quit)"

# The interrupted transaction is recovered before the DNS bootstrap is enforced.
test "$(sed -n '1p' "$S5M_AGENT_CALLS")" = "--recover-config-transaction-before-services"
test "$(sed -n '2p' "$S5M_AGENT_CALLS")" = "--ensure-v2net-dns-bootstrap-before-services"

# RouterOS image must run the same lifecycle recovery before DNS bootstrap.
ROUTEROS_INIT="$ROOT/agent/routeros/cont-init.d/10-mihomo-config"
ROUTEROS_DATA="$TMP/routeros-data"
: > "$S5M_AGENT_CALLS"
MIHOMO_HOME="$ROUTEROS_DATA" \
MIHOMO_INITIAL_BIN="$TMP/mihomo" \
DEFAULT_CONFIG_PATH="$TMP/default.yaml" \
S5M_AGENT_BINARY="$S5M_AGENT_BINARY" \
S5M_AGENT_CALLS="$S5M_AGENT_CALLS" \
  sh "$ROUTEROS_INIT"
test -x "$ROUTEROS_DATA/bin/mihomo"
test "$(sed -n '1p' "$S5M_AGENT_CALLS")" = "--recover-config-transaction-before-services"
test "$(sed -n '2p' "$S5M_AGENT_CALLS")" = "--ensure-v2net-dns-bootstrap-before-services"

# Existing config is protected on every boot.
: > "$S5M_AGENT_CALLS"
chmod 0644 "$DATA/config.yaml"
run_init "$DATA"
test "$(stat -c '%a' "$DATA/config.yaml")" = 600

# A symlinked data root or any symlinked parent component is rejected.
mkdir -p "$TMP/outside"
ln -s "$TMP/outside" "$TMP/data-link"
if run_init "$TMP/data-link"; then
  echo "symlinked MIHOMO_HOME unexpectedly accepted" >&2
  exit 1
fi
if run_init "$TMP/data-link/child"; then
  echo "symlinked MIHOMO_HOME parent unexpectedly accepted" >&2
  exit 1
fi
if run_init "/tmp"; then
  echo "system root-level temporary directory unexpectedly accepted" >&2
  exit 1
fi

# A symlinked config must not overwrite its target.
BAD_CONFIG="$TMP/bad-config"
mkdir -p "$BAD_CONFIG"
printf 'sentinel\n' > "$TMP/sentinel"
ln -s "$TMP/sentinel" "$BAD_CONFIG/config.yaml"
if run_init "$BAD_CONFIG"; then
  echo "symlinked config unexpectedly accepted" >&2
  exit 1
fi
test "$(cat "$TMP/sentinel")" = sentinel

# A symlinked installed kernel must not be followed.
BAD_KERNEL="$TMP/bad-kernel"
mkdir -p "$BAD_KERNEL"
if MIHOMO_HOME="$BAD_KERNEL" MIHOMO_BIN="$TMP/kernel-link" DEFAULT_CONFIG_PATH="$TMP/default.yaml" sh -c 'ln -s "$1" "$2"' _ "$TMP/sentinel" "$TMP/kernel-link"; then :; fi
if MIHOMO_HOME="$BAD_KERNEL" MIHOMO_BIN="$TMP/kernel-link" DEFAULT_CONFIG_PATH="$TMP/default.yaml" LEGACY_CONFIG_PATH="$TMP/legacy/config.yaml" sh "$INIT"; then
  echo "symlinked kernel unexpectedly accepted" >&2
  exit 1
fi
rm -f "$TMP/kernel-link"
CANDIDATE_KERNEL="$TMP/kernel-candidate"
printf 'candidate-kernel\n' > "$CANDIDATE_KERNEL"
chmod 0755 "$CANDIDATE_KERNEL"
printf 'stale-previous-kernel\n' > "$CANDIDATE_KERNEL.previous"
chmod 0755 "$CANDIDATE_KERNEL.previous"
MIHOMO_HOME="$BAD_KERNEL" MIHOMO_BIN="$CANDIDATE_KERNEL" DEFAULT_CONFIG_PATH="$TMP/default.yaml" sh "$INIT"
test "$(cat "$CANDIDATE_KERNEL")" = candidate-kernel
test "$(cat "$CANDIDATE_KERNEL.previous")" = stale-previous-kernel
test "$(cat "$TMP/sentinel")" = sentinel

# RouterOS first-boot config seeding must not leave a partial persistent file
# when copying the bundled default fails midway.
FAIL_COPY_BIN="$TMP/fail-copy-bin"
mkdir -p "$FAIL_COPY_BIN"
REAL_CP="$(command -v cp)"
cat > "$FAIL_COPY_BIN/cp" <<'EOF'
#!/bin/sh
if [ "$1" = "$S5M_FAIL_COPY_SOURCE" ]; then
  printf 'partial-config\n' > "$2"
  exit 1
fi
exec "$S5M_REAL_CP" "$@"
EOF
chmod 0755 "$FAIL_COPY_BIN/cp"
FAIL_DEFAULT="$TMP/fail-default.yaml"
printf 'secret: test-secret\n' > "$FAIL_DEFAULT"
FAIL_DATA="$TMP/routeros-copy-failure"
if PATH="$FAIL_COPY_BIN:$PATH" \
  S5M_REAL_CP="$REAL_CP" \
  S5M_FAIL_COPY_SOURCE="$FAIL_DEFAULT" \
  MIHOMO_HOME="$FAIL_DATA" \
  MIHOMO_INITIAL_BIN="$TMP/mihomo" \
  DEFAULT_CONFIG_PATH="$FAIL_DEFAULT" \
  S5M_AGENT_BINARY="$S5M_AGENT_BINARY" \
  S5M_AGENT_CALLS="$S5M_AGENT_CALLS" \
  sh "$ROUTEROS_INIT"; then
  echo "RouterOS accepted a failed initial config copy" >&2
  exit 1
fi
test ! -e "$FAIL_DATA/config.yaml"
test -z "$(find "$FAIL_DATA" -maxdepth 1 -name 'config.yaml.tmp.*' -print -quit)"

echo "Mihomo persistent-volume initialization safety tests passed."
