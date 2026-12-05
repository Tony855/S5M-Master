#!/usr/bin/env bash
# Exercise the real deployment script against a real Docker daemon. The only
# fault injection is at the candidate docker run boundary; stop/rename/start,
# health inspection, bind mounts and rollback all use the real Docker CLI.
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
DEPLOY_SCRIPT="$ROOT/scripts/deploy-s5m-agent.sh"
REAL_DOCKER="$(command -v docker)"
IMAGE_REF="ghcr.io/tony855/s5m-master-agent-smartdns:ci-rollback-test"
OLD_IMAGE="s5m-agent-rollback-old:ci"
UNHEALTHY_IMAGE="s5m-agent-rollback-unhealthy:ci"
TEST_ROOT="$(mktemp -d /tmp/s5m-agent-live-rollback.XXXXXX)"
DATA_DIR="$TEST_ROOT/data"
CONFIG_FILE="$TEST_ROOT/agent.conf"
WRAPPER_DIR="$TEST_ROOT/bin"
CONTAINER_NAME="s5m-agent"

cleanup() {
  "$REAL_DOCKER" rm -f "$CONTAINER_NAME" >/dev/null 2>&1 || true
  rm -rf -- "$TEST_ROOT"
}
trap cleanup EXIT

[[ "$EUID" -eq 0 ]] || { echo "run this integration test as root" >&2; exit 1; }
"$REAL_DOCKER" info >/dev/null

# The old container is deliberately minimal and has no healthcheck. Its
# identity and bind-mounted marker let the test prove the exact old container
# (not merely a replacement with the same name) was restored.
"$REAL_DOCKER" build -t "$OLD_IMAGE" - <<'DOCKER'
FROM alpine:3.20
HEALTHCHECK NONE
CMD ["sh", "-c", "sleep 3600"]
DOCKER

# Candidate health-failure fixture. The deployment script still validates and
# resolves the real, provenance-labelled S5M image; the wrapper substitutes
# this local image only at docker run to force a genuine unhealthy container.
"$REAL_DOCKER" build -t "$UNHEALTHY_IMAGE" - <<'DOCKER'
FROM alpine:3.20
HEALTHCHECK --interval=1s --timeout=1s --retries=1 CMD ["sh", "-c", "exit 1"]
CMD ["sh", "-c", "sleep 3600"]
DOCKER

# The combined image is built earlier in the same CI job. Add the exact commit
# revision label required by the production deployer's OCI identity gate.
"$REAL_DOCKER" tag s5m-agent-smartdns:test "$IMAGE_REF"
revision="${GITHUB_SHA:-}"
[[ "$revision" =~ ^[0-9a-f]{40}([0-9a-f]{24})?$ ]] || {
  echo "GITHUB_SHA must be a full commit SHA for OCI provenance validation" >&2
  exit 1
}
actual_revision="$("$REAL_DOCKER" image inspect --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}' "$IMAGE_REF")"
[[ "$actual_revision" == "$revision" ]] || {
  echo "candidate image revision label mismatch: $actual_revision != $revision" >&2
  exit 1
}

mkdir -p "$DATA_DIR" "$WRAPPER_DIR"
chmod 0700 "$TEST_ROOT" "$DATA_DIR" "$WRAPPER_DIR"
cat >"$CONFIG_FILE" <<EOF
CONTAINER_NAME='s5m-agent'
IMAGE='$IMAGE_REF'
DATA_DIR='$DATA_DIR'
TZ_VAL='UTC'
RESTART_POLICY='no'
ENABLE_PER_CLIENT_INGRESS='0'
ENABLE_PER_CLIENT_INGRESS_IPV6='0'
PORT_MAP=()
CAP_ADD=('--cap-add' 'NET_ADMIN' '--cap-add' 'NET_RAW')
DEVICE_MAP=('--device' '/dev/net/tun:/dev/net/tun')
EXTRA_ENVS=()
EOF
chmod 0600 "$CONFIG_FILE"

cat >"$WRAPPER_DIR/docker" <<'WRAPPER'
#!/usr/bin/env bash
set -Eeuo pipefail
real="${DOCKER_REAL_BIN:?}"
# CI already built and locally tagged the verified candidate. Avoid a network
# registry dependency while preserving all image-inspect/provenance operations.
if [[ "${1:-}" == "pull" ]]; then
  printf 'PASS: using locally built provenance-verified candidate image\n'
  exit 0
fi
if [[ "${1:-}" == "run" ]]; then
  args=("$@")
  name=""
  for ((i=0; i<${#args[@]}; i++)); do
    if [[ "${args[$i]}" == "--name" && $((i+1)) -lt ${#args[@]} ]]; then
      name="${args[$((i+1))]}"
      break
    fi
  done
  if [[ "$name" == "s5m-agent" ]]; then
    case "${INJECT_CANDIDATE_MODE:-}" in
      run-failure)
        echo "INJECTED: candidate docker run failure" >&2
        exit 86
        ;;
      unhealthy)
        args[$((${#args[@]}-1))]="${UNHEALTHY_IMAGE:?}"
        exec "$real" "${args[@]}"
        ;;
    esac
  fi
fi
exec "$real" "$@"
WRAPPER
chmod 0755 "$WRAPPER_DIR/docker"

run_case() {
  local mode="$1" marker="$2" old_id restored_id state inject_mode
  local -a deploy_flags=()
  inject_mode="$mode"
  if [[ "$mode" == "full-reset-run-failure" ]]; then
    inject_mode="run-failure"
    deploy_flags+=(FULL_RESET=true WIPE_DATA=true ALLOW_DATA_WIPE=true "CONFIRM_DATA_WIPE=DELETE:$DATA_DIR")
  fi
  printf '%s\n' "$marker" >"$DATA_DIR/rollback-marker"
  # A preserve-data upgrade must start from an actually bound Agent fixture.
  # An empty binding state is intentionally unhealthy and is only valid for
  # first install or explicit full reset, not a normal in-place upgrade.
  if [[ "$mode" != "full-reset-run-failure" ]]; then
    printf '%s\n' '{"central_url":"https://master.invalid","token":"ci-test-binding-token"}' >"$DATA_DIR/agent.json"
    chmod 0600 "$DATA_DIR/agent.json"
  fi
  "$REAL_DOCKER" run -d --name "$CONTAINER_NAME" --restart no \
    -v "$DATA_DIR:/data" "$OLD_IMAGE" >/dev/null
  old_id="$("$REAL_DOCKER" inspect --format '{{.Id}}' "$CONTAINER_NAME")"
  state="$("$REAL_DOCKER" inspect --format '{{.State.Status}}' "$CONTAINER_NAME")"
  [[ "$state" == "running" ]] || { echo "old fixture did not start" >&2; exit 1; }

  if env PATH="$WRAPPER_DIR:$PATH" DOCKER_REAL_BIN="$REAL_DOCKER" \
      INJECT_CANDIDATE_MODE="$inject_mode" UNHEALTHY_IMAGE="$UNHEALTHY_IMAGE" \
      CONFIG_FILE="$CONFIG_FILE" "${deploy_flags[@]}" bash "$DEPLOY_SCRIPT" deploy; then
    echo "deployment unexpectedly succeeded for injected mode: $mode" >&2
    exit 1
  fi

  restored_id="$("$REAL_DOCKER" inspect --format '{{.Id}}' "$CONTAINER_NAME")"
  state="$("$REAL_DOCKER" inspect --format '{{.State.Status}}' "$CONTAINER_NAME")"
  [[ "$restored_id" == "$old_id" ]] || {
    echo "rollback restored a different container: old=$old_id restored=$restored_id" >&2
    exit 1
  }
  [[ "$state" == "running" ]] || {
    echo "restored old container is not running: $state" >&2
    exit 1
  }
  mounts="$("$REAL_DOCKER" inspect --format '{{range .Mounts}}{{.Source}}:{{.Destination}} {{end}}' "$CONTAINER_NAME")"
  [[ "$mounts" == *"$DATA_DIR:/data"* ]] || {
    echo "restored old container lost its original /data bind mount: $mounts" >&2
    exit 1
  }
  [[ "$(cat "$DATA_DIR/rollback-marker")" == "$marker" ]] || {
    echo "persistent bind-mounted data changed during rollback ($mode)" >&2
    exit 1
  }
  [[ "$("$REAL_DOCKER" exec "$CONTAINER_NAME" cat /data/rollback-marker)" == "$marker" ]] || {
    echo "restored container cannot read the restored /data marker ($mode)" >&2
    exit 1
  }
  if [[ "$mode" == "full-reset-run-failure" ]]; then
    backup_path="$(find "$(dirname "$DATA_DIR")" -maxdepth 1 -type f -name "$(basename "$DATA_DIR").backup.*.tar.gz" -print -quit)"
    [[ -n "$backup_path" && "$(stat -c '%u' "$backup_path")" == "0" && "$(stat -c '%a' "$backup_path")" == "600" ]] || {
      echo "full-reset rollback archive was not retained as root-owned mode 0600" >&2
      exit 1
    }
  fi
  if "$REAL_DOCKER" ps -a --format '{{.Names}}' | grep -q '^s5m-agent-rollback-'; then
    echo "rollback left an unexpected named backup container behind" >&2
    exit 1
  fi
  printf 'PASS: real Docker %s rollback restored the same container ID and /data marker\n' "$mode"
  "$REAL_DOCKER" rm -f "$CONTAINER_NAME" >/dev/null
}

run_successful_upgrade_case() {
  local marker="preserve-across-successful-upgrade-and-restart" old_id new_id state health mounts
  printf '%s\n' "$marker" >"$DATA_DIR/rollback-marker"
  "$REAL_DOCKER" run -d --name "$CONTAINER_NAME" --restart no \
    -v "$DATA_DIR:/data" "$OLD_IMAGE" >/dev/null
  old_id="$("$REAL_DOCKER" inspect --format '{{.Id}}' "$CONTAINER_NAME")"
  env PATH="$WRAPPER_DIR:$PATH" DOCKER_REAL_BIN="$REAL_DOCKER" \
    CONFIG_FILE="$CONFIG_FILE" bash "$DEPLOY_SCRIPT" deploy
  new_id="$("$REAL_DOCKER" inspect --format '{{.Id}}' "$CONTAINER_NAME")"
  [[ "$new_id" != "$old_id" ]] || {
    echo "successful upgrade did not replace the old container identity" >&2
    exit 1
  }
  state="$("$REAL_DOCKER" inspect --format '{{.State.Status}}' "$CONTAINER_NAME")"
  health="$("$REAL_DOCKER" inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}n/a{{end}}' "$CONTAINER_NAME")"
  [[ "$state" == "running" && ( "$health" == "healthy" || "$health" == "n/a" ) ]] || {
    echo "new candidate did not pass post-upgrade runtime gate: state=$state health=$health" >&2
    "$REAL_DOCKER" logs "$CONTAINER_NAME" >&2 || true
    exit 1
  }
  mounts="$("$REAL_DOCKER" inspect --format '{{range .Mounts}}{{.Source}}:{{.Destination}} {{end}}' "$CONTAINER_NAME")"
  [[ "$mounts" == *"$DATA_DIR:/data"* ]] || {
    echo "successful upgrade lost the original /data bind mount: $mounts" >&2
    exit 1
  }
  [[ "$(cat "$DATA_DIR/rollback-marker")" == "$marker" && \
     "$("$REAL_DOCKER" exec "$CONTAINER_NAME" cat /data/rollback-marker)" == "$marker" ]] || {
    echo "successful upgrade did not preserve host and in-container /data marker" >&2
    exit 1
  }
  "$REAL_DOCKER" restart "$CONTAINER_NAME" >/dev/null
  for attempt in $(seq 1 45); do
    state="$("$REAL_DOCKER" inspect --format '{{.State.Status}}' "$CONTAINER_NAME")"
    health="$("$REAL_DOCKER" inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}n/a{{end}}' "$CONTAINER_NAME")"
    [[ "$state" == "running" && ( "$health" == "healthy" || "$health" == "n/a" ) ]] && break
    sleep 2
  done
  [[ "$state" == "running" && ( "$health" == "healthy" || "$health" == "n/a" ) ]] || {
    echo "upgraded container failed after explicit restart: state=$state health=$health" >&2
    "$REAL_DOCKER" logs "$CONTAINER_NAME" >&2 || true
    exit 1
  }
  [[ "$("$REAL_DOCKER" exec "$CONTAINER_NAME" cat /data/rollback-marker)" == "$marker" ]] || {
    echo "persistent /data marker disappeared after upgraded container restart" >&2
    exit 1
  }
  if "$REAL_DOCKER" ps -a --format '{{.Names}}' | grep -q '^s5m-agent-rollback-'; then
    echo "successful upgrade left an unexpected rollback container behind" >&2
    exit 1
  fi
  printf 'PASS: real Docker successful image replacement and restart preserved the original /data bind mount\n'
  "$REAL_DOCKER" rm -f "$CONTAINER_NAME" >/dev/null
}

run_case run-failure "preserve-after-start-failure"
run_case unhealthy "preserve-after-health-failure"
run_case full-reset-run-failure "restore-after-full-reset-start-failure"
run_successful_upgrade_case
