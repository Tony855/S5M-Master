#!/usr/bin/env bash
set -Eeuo pipefail

CONFIG_FILE="${CONFIG_FILE:-/etc/default/s5m-agent}"
LEGACY_CONFIG_FILE="${LEGACY_CONFIG_FILE:-/etc/default/s5m-agent-smartdns}"



log() { printf '[S5M-Agent] %s\n' "$*"; }
die() { if declare -F s5m_host_isolation_restore_monitors >/dev/null; then s5m_host_isolation_restore_monitors || printf '[S5M-Agent][ERROR] Host 监控单元恢复失败，需人工检查 systemd 状态。\n' >&2; fi; printf '[S5M-Agent][ERROR] %s\n' "$*" >&2; exit 1; }

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
HOST_ISOLATION_RUNTIME="${SCRIPT_DIR}/lib/s5m-agent-host-isolation-runtime.sh"
if [[ -L "${SCRIPT_DIR}/lib" || -L "${HOST_ISOLATION_RUNTIME}" || ( -e "${HOST_ISOLATION_RUNTIME}" && ! -f "${HOST_ISOLATION_RUNTIME}" ) ]]; then die "Host 隔离辅助库路径不安全（必须是普通文件且不能经过符号链接）。"; fi
SCRIPT_REF="${S5M_SCRIPT_REF:-main}"
[[ "${SCRIPT_REF}" == "main" || "${SCRIPT_REF}" =~ ^([0-9a-fA-F]{40}|v[0-9]+\.[0-9]+\.[0-9]+)$ ]] || die "S5M_SCRIPT_REF 仅允许 main、完整 commit SHA 或正式 vX.Y.Z tag。"
if [[ ! "${SCRIPT_REF}" =~ ^[0-9a-fA-F]{40}$ ]]; then
  command -v curl >/dev/null 2>&1 || { printf '[S5M-Agent][ERROR] 缺少 curl，无法解析 main 最新版本。\\n' >&2; exit 1; }
  command -v python3 >/dev/null 2>&1 || { printf '[S5M-Agent][ERROR] 缺少 python3，无法解析 main 最新版本。\\n' >&2; exit 1; }
  main_metadata="$(curl --fail --location --silent --show-error https://api.github.com/repos/Tony855/S5M-Master/commits/${SCRIPT_REF})" || {
    printf '[S5M-Agent][ERROR] 无法解析指定的 S5M-Master 源码引用。\\n' >&2; exit 1;
  }
  SCRIPT_REF="$(printf '%s' "${main_metadata}" | python3 -c 'import json,re,sys; d=json.load(sys.stdin); s=d.get("sha",""); print(s); sys.exit(0 if re.fullmatch(r"[0-9a-f]{40}",s) else 1)' 2>/dev/null)" || {
    printf '[S5M-Agent][ERROR] GitHub main 提交元数据无效。\\n' >&2; exit 1;
  }
  printf '[S5M-Agent] 已解析源码引用为不可变提交：%s\\n' "${SCRIPT_REF}" >&2
fi
export S5M_SCRIPT_REF="${SCRIPT_REF}"

verify_git_blob() {
  local file="$1" expected="$2" actual
  [[ -f "$file" && ! -L "$file" && "$expected" =~ ^[0-9a-f]{40}$ ]] || return 1
  actual="$(python3 - "$file" <<'PY'
import hashlib, pathlib, sys
data = pathlib.Path(sys.argv[1]).read_bytes()
print(hashlib.sha1(b"blob " + str(len(data)).encode() + b"\0" + data).hexdigest())
PY
)" || return 1
  [[ "$actual" == "$expected" ]]
}

s5m_fetch_verified_asset() {
  local relative="$1" destination="$2" metadata expected url metadata_tmp http_code
  [[ "$relative" =~ ^[A-Za-z0-9._/-]+$ && "$relative" != *".."* ]] || return 1
  url="https://raw.githubusercontent.com/Tony855/S5M-Master/${S5M_SCRIPT_REF}/${relative}"
  metadata_tmp="$(mktemp)" || return 1
  http_code="$(curl --location --silent --show-error -o "$metadata_tmp" -w '%{http_code}' \
    -H 'Accept: application/vnd.github+json' \
    "https://api.github.com/repos/Tony855/S5M-Master/contents/${relative}?ref=${S5M_SCRIPT_REF}")" || {
      rm -f -- "$metadata_tmp"; return 1;
    }
  if [[ "$http_code" == "200" ]]; then
    metadata="$(cat "$metadata_tmp")"
    expected="$(printf '%s' "$metadata" | python3 -c 'import json,re,sys; d=json.load(sys.stdin); s=d.get("sha",""); print(s); sys.exit(0 if d.get("type")=="file" and re.fullmatch(r"[0-9a-f]{40}",s) else 1)' 2>/dev/null)" || {
      rm -f -- "$metadata_tmp"; return 1;
    }
    rm -f -- "$metadata_tmp"
    if ! curl --fail --location --silent --show-error "$url" -o "$destination" ||
       ! verify_git_blob "$destination" "$expected"; then
      rm -f -- "$destination"
      printf '[S5M-Agent][ERROR] Git Blob 完整性验证失败：%s\\n' "$relative" >&2
      return 1
    fi
    return 0
  fi
  rm -f -- "$metadata_tmp"
  if [[ "$http_code" == "403" ]]; then
    # The URL is pinned to the resolved immutable commit SHA. Keep caller-side
    # bash syntax and required-symbol checks mandatory in this fallback path.
    if curl --fail --location --silent --show-error "$url" -o "$destination" && [[ -s "$destination" ]]; then
      printf '[S5M-Agent][WARN] GitHub Contents API 返回 403；改用固定提交的 raw 文件并执行结构校验。\\n' >&2
      return 0
    fi
    rm -f -- "$destination"
  fi
  printf '[S5M-Agent][ERROR] GitHub Contents API 请求失败（HTTP %s）：%s\\n' "$http_code" "$relative" >&2
  return 1
}

command -v python3 >/dev/null 2>&1 || die "缺少 python3，无法校验 Host 隔离辅助库。"
command -v curl >/dev/null 2>&1 || die "缺少 curl，无法更新 Host 隔离辅助库。"
install -d -m 0755 "${SCRIPT_DIR}/lib"
runtime_tmp="$(mktemp "${SCRIPT_DIR}/lib/.host-runtime.XXXXXX")" || die "无法创建 Host 隔离辅助库临时文件。"
runtime_url="https://raw.githubusercontent.com/Tony855/S5M-Master/${SCRIPT_REF}/scripts/lib/s5m-agent-host-isolation-runtime.sh"
if ! s5m_fetch_verified_asset "scripts/lib/s5m-agent-host-isolation-runtime.sh" "${runtime_tmp}" ||
   ! bash -n "${runtime_tmp}" || ! grep -Fq 's5m_host_isolation_prepare()' "${runtime_tmp}"; then
  rm -f -- "${runtime_tmp}"; die "Host 隔离辅助库下载或结构校验失败；未触碰现有容器。"
fi
chmod 0644 "${runtime_tmp}" && mv -f -- "${runtime_tmp}" "${HOST_ISOLATION_RUNTIME}" || { rm -f -- "${runtime_tmp}"; die "无法安装 Host 隔离辅助库。"; }
source "${HOST_ISOLATION_RUNTIME}"
# Any fatal exit after pausing Host monitors must restore the pre-deploy active set.
trap 's5m_host_isolation_restore_monitors || true' EXIT

# Resolve the pulled tag/digest to its immutable local image ID before touching
# the existing container. docker run must use this ID, not a mutable tag.
resolve_image_id() {
  local image_ref="$1" image_id
  image_id="$(docker image inspect --format '{{.Id}}' "$image_ref")" || {
    printf '无法解析本地镜像 ID：%s\n' "$image_ref" >&2
    return 1
  }
  [[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ ]] || {
    printf 'Docker 返回了无效的镜像 ID：%s\n' "$image_id" >&2
    return 1
  }
  printf '%s\n' "$image_id"
}

validate_data_dir_path() {
  local path="$DATA_DIR" current="" component
  local -a components=()
  if [[ -z "$path" || "$path" != /* || "$path" == "/" || "$path" == */ ||
        "$path" == *"//"* || "$path" == *"/./"* || "$path" == *"/." ||
        "$path" == *"/../"* || "$path" == *"/.." ]]; then
    printf '拒绝不安全的数据目录路径：%q\n' "$path" >&2
    return 1
  fi
  IFS='/' read -r -a components <<< "${path#/}"
  if (("${#components[@]}" < 2)); then
    printf '数据目录必须是独立子目录\n' >&2
    return 1
  fi
  for component in "${components[@]}"; do
    if [[ -z "$component" || "$component" == "." || "$component" == ".." ]]; then
      printf '数据目录包含不安全路径组件：%q\n' "$path" >&2
      return 1
    fi
    current+="/$component"
    if [[ -L "$current" ]]; then
      printf '数据目录路径包含符号链接：%s\n' "$current" >&2
      return 1
    fi
    if [[ -e "$current" && ! -d "$current" ]]; then
      printf '数据目录路径组件不是目录：%s\n' "$current" >&2
      return 1
    fi
  done
}


[[ "${EUID}" -eq 0 ]] || die "请使用 root 运行。"
command -v docker >/dev/null 2>&1 || die "未检测到 Docker，请先安装并启动 Docker。"

if [[ ! -e "$CONFIG_FILE" && ( -e "$LEGACY_CONFIG_FILE" || -L "$LEGACY_CONFIG_FILE" ) ]]; then
  [[ -f "$LEGACY_CONFIG_FILE" && ! -L "$LEGACY_CONFIG_FILE" ]] || die "旧配置路径不是安全的普通文件：$LEGACY_CONFIG_FILE"
  install -d -m 0755 "$(dirname "$CONFIG_FILE")"
  install -m 0600 -- "$LEGACY_CONFIG_FILE" "$CONFIG_FILE" || die "无法迁移旧 Agent 配置文件。"
  log "已迁移旧配置文件：$LEGACY_CONFIG_FILE -> $CONFIG_FILE"
fi

if [[ -L "$CONFIG_FILE" ]]; then
  die "配置文件不能是符号链接：$CONFIG_FILE"
fi
if [[ ! -e "$CONFIG_FILE" ]]; then
  install -d -m 0755 "$(dirname "$CONFIG_FILE")"
  cat >"$CONFIG_FILE" <<'CONFIG'
# S5M-Master 一键部署配置
IMAGE="ghcr.io/tony855/s5m-agent:latest"
CONTAINER_NAME="s5m-agent"
S5M_HOSTNAME=""
BIND_IP="0.0.0.0"
# Publish the Agent registration UI/API on every IPv4 host interface.
# The Linux Host isolation controller still applies its trusted-source policy.
WEB_BIND_IP="0.0.0.0"
WEB_PORT="80"
# 代理端口默认不映射；启用时默认只绑定本机回环地址。
PROXY_PORT="0"
PROXY_BIND_IP="127.0.0.1"
DATA_DIR="/opt/s5m-agent/data"
RESTART_POLICY="unless-stopped"
ENABLE_TUN="1"
EXTRA_ENV_FILE=""
PULL_IMAGE="1"
CONFIG
  chmod 600 "$CONFIG_FILE"
  log "已生成配置文件：$CONFIG_FILE"
fi
[[ -f "$CONFIG_FILE" ]] || die "配置路径不是普通文件：$CONFIG_FILE"
chmod 600 "$CONFIG_FILE"

# shellcheck disable=SC1090
source "$CONFIG_FILE"
LEGACY_IMAGE_MIGRATED=0
if [[ "$IMAGE" =~ ^ghcr\.io/tony855/s5m-agent-(smartdns|no-smartdns):([A-Za-z0-9_][A-Za-z0-9_.-]{0,127})$ ]]; then
  legacy_tag="${BASH_REMATCH[2]#v}"
  IMAGE="ghcr.io/tony855/s5m-agent:${legacy_tag}"
  LEGACY_IMAGE_MIGRATED=1
  log "已将旧 Agent 镜像引用迁移到统一镜像：$IMAGE"
fi
# shellcheck disable=SC1091
# Shared OCI identity checks for both supported Agent deployment entry points.
# This intentionally accepts only the two canonical GHCR packages from this repo.
S5M_OFFICIAL_IMAGE_SOURCE="https://github.com/Tony855/S5M-Master"

s5m_validate_image_identity() {
  local image_ref="${1:-}" metadata source revision
  case "$image_ref" in
    ghcr.io/tony855/s5m-agent:*|ghcr.io/tony855/s5m-agent-routeros:*) ;;
    *) printf '[S5M-Agent][ERROR] 拒绝非官方 Agent 镜像：%s\n' "$image_ref" >&2; return 1 ;;
  esac
  [[ "$image_ref" =~ ^ghcr\.io/tony855/s5m-agent(-routeros)?:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$ ]] || return 1
  metadata="$(docker image inspect --format '{{ index .Config.Labels "org.opencontainers.image.source" }}|{{ index .Config.Labels "org.opencontainers.image.revision" }}' "$image_ref" 2>/dev/null)" || return 1
  source="${metadata%%|*}"; revision="${metadata#*|}"
  [[ "$source" == "$S5M_OFFICIAL_IMAGE_SOURCE" && "$revision" =~ ^[0-9a-f]{40}([0-9a-f]{24})?$ ]] || return 1
  printf '[S5M-Agent] 镜像身份验证通过：%s（%s）\n' "$image_ref" "$revision"
}

IMAGE="${IMAGE:-ghcr.io/tony855/s5m-agent:latest}"
CONTAINER_NAME="${CONTAINER_NAME:-s5m-agent}"
S5M_HOSTNAME="${S5M_HOSTNAME:-$(hostname)}"
BIND_IP="${BIND_IP:-0.0.0.0}"
WEB_BIND_IP="${WEB_BIND_IP:-0.0.0.0}"
# Migrate the former loopback-only default to the requested all-interface bind.
if [[ "$WEB_BIND_IP" == "127.0.0.1" ]]; then
  log "迁移旧 Agent Web 监听地址：127.0.0.1 -> 0.0.0.0"
  WEB_BIND_IP="0.0.0.0"
fi
WEB_PORT="${WEB_PORT:-80}"
PROXY_PORT="${PROXY_PORT:-0}"
# Legacy config files without PROXY_BIND_IP retain their previous BIND_IP behavior.
PROXY_BIND_IP="${PROXY_BIND_IP:-$BIND_IP}"
DATA_DIR="${DATA_DIR:-/opt/s5m-agent/data}"
RESTART_POLICY="${RESTART_POLICY:-unless-stopped}"
ENABLE_TUN="${ENABLE_TUN:-1}"
EXTRA_ENV_FILE="${EXTRA_ENV_FILE:-}"
PULL_IMAGE="${PULL_IMAGE:-1}"
WIPE_DATA="${WIPE_DATA:-0}"
FULL_RESET="${FULL_RESET:-false}"
if [[ "$FULL_RESET" == "true" ]]; then WIPE_DATA=1; fi

valid_port() {
  local p="$1" name="$2"
  [[ "$p" =~ ^[0-9]+$ ]] || die "$name 必须是 0-65535 的整数。"
  (( p >= 0 && p <= 65535 )) || die "$name 超出范围。"
}
valid_port "$WEB_PORT" WEB_PORT
(( WEB_PORT > 0 )) || die "WEB_PORT 必须大于 0，首次注册页面不能禁用。"
valid_port "$PROXY_PORT" PROXY_PORT
[[ "$PULL_IMAGE" == "0" || "$PULL_IMAGE" == "1" ]] || die "PULL_IMAGE 只能是 0 或 1。"
[[ "$BIND_IP" =~ ^[0-9a-fA-F:.]+$ ]] || die "BIND_IP 格式不正确。"
if (( WEB_PORT > 0 )); then
  [[ "$WEB_BIND_IP" =~ ^[0-9a-fA-F:.]+$ ]] || die "WEB_BIND_IP 格式不正确。"
fi
if (( PROXY_PORT > 0 )); then
  [[ "$PROXY_BIND_IP" =~ ^[0-9a-fA-F:.]+$ ]] || die "PROXY_BIND_IP 格式不正确。"
fi
[[ "$RESTART_POLICY" =~ ^(no|always|unless-stopped|on-failure(:[0-9]+)?)$ ]] || die "RESTART_POLICY 不合法。"

if [[ -n "$EXTRA_ENV_FILE" ]]; then
  [[ -f "$EXTRA_ENV_FILE" && ! -L "$EXTRA_ENV_FILE" ]] || die "EXTRA_ENV_FILE 必须指向普通文件且不能是符号链接。"
  chmod 600 "$EXTRA_ENV_FILE"
fi
if [[ "$ENABLE_TUN" == "1" && ! -c /dev/net/tun ]]; then
  die "已启用 TUN，但宿主机不存在字符设备 /dev/net/tun。"
fi

# Do not silently launch an existing TUN-enabled Mihomo config without the
# required NET_ADMIN capability and /dev/net/tun device.
config_uses_tun() {
  awk '
    /^tun:[[:space:]]*(#.*)?$/ { in_tun=1; next }
    in_tun && /^[^[:space:]#]/ { in_tun=0 }
    in_tun && /^[[:space:]]+enable:[[:space:]]*true([[:space:]]*(#.*)?)?$/ { found=1 }
    END { exit !found }
  ' "$1"
}
validate_data_dir_path || die "数据目录路径不安全，拒绝挂载。"
[[ "$WIPE_DATA" == "0" || "$WIPE_DATA" == "1" ]] || die "WIPE_DATA 只能是 0 或 1。"
confirm_data_wipe() {
  [[ "$WIPE_DATA" == "0" ]] && return 0
  local expected="DELETE:${DATA_DIR}"
  [[ "${CONFIRM_DATA_WIPE:-}" == "$expected" ]] || {
    printf '[S5M-Agent][ERROR] 清空数据需要显式确认：CONFIRM_DATA_WIPE=%s\n' "$expected" >&2
    return 1
  }
}
confirm_data_wipe || die "数据清空确认失败，未触碰现有 Agent。"

if [[ "$ENABLE_TUN" == "0" && -f "$DATA_DIR/config.yaml" ]] && config_uses_tun "$DATA_DIR/config.yaml"; then
  die "现有 config.yaml 中 tun.enable=true；为避免升级后 TUN 失效，请使用 ENABLE_TUN=1 或先明确关闭 TUN。"
fi

if [[ ! -d "$DATA_DIR" ]]; then install -d -m 0700 "$DATA_DIR" || die "无法创建 Agent 数据目录。"; fi

if [[ "$PULL_IMAGE" == "1" ]]; then
  log "拉取镜像：$IMAGE"
  docker pull "$IMAGE"
fi
# Resolve before stopping/renaming the existing container. The original IMAGE
# remains in the config; only this deployment transaction uses the immutable ID.
s5m_validate_image_identity "$IMAGE" || die "镜像来源或 revision 校验失败，未触碰现有容器。"
IMAGE_ID="$(resolve_image_id "$IMAGE")" || die "镜像校验失败，未触碰现有容器。"
log "已固定本次部署镜像：$IMAGE_ID"

WEB_BIND_ADDR="$WEB_BIND_IP"
[[ "$WEB_BIND_IP" == *:* ]] && WEB_BIND_ADDR="[$WEB_BIND_IP]"
PROXY_BIND_ADDR="$PROXY_BIND_IP"
[[ "$PROXY_BIND_IP" == *:* ]] && PROXY_BIND_ADDR="[$PROXY_BIND_IP]"
args=(run -d --name "$CONTAINER_NAME" --restart "$RESTART_POLICY")
args+=(-e "S5M_HOSTNAME=$S5M_HOSTNAME" -v "$DATA_DIR:/data" )
if [[ "$IMAGE" == ghcr.io/tony855/s5m-agent:* ]]; then
  args+=(-v "/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro")
fi
[[ -n "$EXTRA_ENV_FILE" ]] && args+=(--env-file "$EXTRA_ENV_FILE")
(( WEB_PORT > 0 )) && args+=(-p "$WEB_BIND_ADDR:$WEB_PORT:80/tcp")
(( PROXY_PORT > 0 )) && args+=(-p "$PROXY_BIND_ADDR:$PROXY_PORT:7890/tcp")
if [[ "$ENABLE_TUN" == "1" ]]; then
  args+=(--cap-add NET_ADMIN --device /dev/net/tun:/dev/net/tun)
fi

# A failed docker stop is accepted only when Docker independently confirms
# that the container is already stopped. Never issue an automatic restart.
stop_existing_container_checked() {
  local name="$1" state
  if ! docker stop "$name" >/dev/null 2>&1; then
    state="$(docker inspect -f '{{.State.Status}}' "$name" 2>/dev/null)" || state="unknown"
    if [[ "$state" != "exited" && "$state" != "created" && "$state" != "dead" ]]; then
      log "停止旧容器失败（状态：${state}），部署停止；不会自动重新启动旧容器。"
      return 1
    fi
  fi
  state="$(docker inspect -f '{{.State.Status}}' "$name" 2>/dev/null)" || state="unknown"
  if [[ "$state" != "exited" && "$state" != "created" && "$state" != "dead" ]]; then
    log "无法确认旧容器已停止（状态：${state}），部署停止；不会自动重新启动旧容器。"
    return 1
  fi
}

prepare_agent_data_dir() {
  if [[ "$WIPE_DATA" == "1" ]]; then
    if [[ -e "$DATA_DIR" || -L "$DATA_DIR" ]]; then
      [[ -d "$DATA_DIR" && ! -L "$DATA_DIR" ]] || { log "拒绝清理非普通 Agent 数据目录：$DATA_DIR"; return 1; }
      BACKUP_DATA_DIR="${DATA_DIR}.backup.$(date -u +%Y%m%dT%H%M%SZ).${BASHPID}"
      [[ ! -e "$BACKUP_DATA_DIR" && ! -L "$BACKUP_DATA_DIR" ]] || { log "数据备份路径已存在，拒绝覆盖：$BACKUP_DATA_DIR"; return 1; }
      mv -- "$DATA_DIR" "$BACKUP_DATA_DIR" || { log "无法保留旧 Agent 数据目录，部署停止；未清空数据。"; return 1; }
      log "完整重装：旧 Agent 数据永久保留于 $BACKUP_DATA_DIR"
    fi
    DATA_RESET=1
    install -d -m 0700 "$DATA_DIR" || { log "无法创建全新的 Agent 数据目录；旧数据备份保留。"; return 1; }
    log "完整重装：已创建空 Agent 数据目录。"
  else
    DATA_RESET=0
    if [[ ! -d "$DATA_DIR" ]]; then
      install -d -m 0700 "$DATA_DIR" || { log "无法确保 Agent 数据目录存在。"; return 1; }
    fi
    log "普通安装 / 更新：保留现有 Agent 数据、目录权限和主控绑定配置。"
  fi
}

# A failed deployment preserves its candidate, logs and any full-reset data
# archive. It never removes the candidate or restores the previous container.
HAD_OLD=0
DATA_RESET=0
REGISTRATION_PENDING=0
BACKUP_DATA_DIR=""
deployment_failed() {
  local message="$1"
if docker container inspect "$CONTAINER_NAME" >/dev/null 2>&1; then
    docker logs --tail 100 "$CONTAINER_NAME" 2>/dev/null || true
  fi
  log "部署失败即停止：${message}"
  log "不自动删除候选容器、不恢复旧容器或旧数据；保留诊断现场供人工检查。"
  die "$message"
}

agent_mmdb_readiness() {
  docker exec "$CONTAINER_NAME" sh -ec '
    expected_sha256=4d6e48b9e08fc4e7c5caa7dcda5f12d56648e515dcfc9303954b27c28963dfd9
    database=/data/Country.mmdb
    status_file=/data/mmdb-bootstrap.status
    [ -f "$status_file" ] && [ ! -L "$status_file" ] || { echo "GeoIP MMDB readiness status is missing or unsafe" >&2; exit 1; }
    grep -Fxq "state=ready" "$status_file" || { cat "$status_file" >&2; echo "GeoIP MMDB bootstrap is not ready" >&2; exit 1; }
    grep -Fxq "expected_sha256=$expected_sha256" "$status_file" || { cat "$status_file" >&2; echo "GeoIP MMDB expected digest does not match this image" >&2; exit 1; }
    grep -Fxq "actual_sha256=$expected_sha256" "$status_file" || { cat "$status_file" >&2; echo "GeoIP MMDB status digest is invalid" >&2; exit 1; }
    [ -f "$database" ] && [ ! -L "$database" ] || { echo "GeoIP MMDB database is missing or unsafe" >&2; exit 1; }
    digest_output="$(sha256sum "$database")"
    actual_sha256="${digest_output%% *}"
    [ "$actual_sha256" = "$expected_sha256" ] || { echo "GeoIP MMDB digest mismatch: $actual_sha256" >&2; exit 1; }
  '
}

agent_business_readiness() {
  local config_json
  agent_mmdb_readiness || return 1
  config_json="$(docker exec "$CONTAINER_NAME" wget -q -T 3 -O - http://127.0.0.1:80/api/config)" || return 1
  if printf '%s' "$config_json" | python3 -c 'import json,sys; d=json.load(sys.stdin); sys.exit(0 if d.get("config_exists") is False and d.get("config_readable") is True and d.get("config_valid") is True and d.get("has_token") is False else 1)' >/dev/null 2>&1; then
    return 2
  fi
  docker exec "$CONTAINER_NAME" /healthcheck.sh >/dev/null 2>&1 || return 1
  return 0
}

handle_agent_business_readiness() {
  local readiness_status
  if agent_business_readiness; then
    log "Agent 生产就绪检查通过（Agent 健康检查通过）。"
    return 0
  else
    readiness_status=$?
  fi

  if [[ "$readiness_status" == "2" && ( "$HAD_OLD" == "0" || "$DATA_RESET" == "1" ) ]]; then
    REGISTRATION_PENDING=1
    log "等待绑定主控：注册页面已启动并保留；绑定后将重新执行 Agent 健康检查，当前尚未生产就绪。"
    return 0
  fi
  if [[ "$readiness_status" == "2" ]]; then
    deployment_failed "未执行数据重置但候选容器意外未绑定主控；为保护原有绑定服务，保留候选现场，不自动恢复旧容器。"
    return 1
  fi
  deployment_failed "Agent 生产就绪验收失败（配置应用、Agent 健康检查未通过），保留候选现场，不自动恢复旧容器。"
  return 1
}

# Wait for the container process without confusing registration-pending with DNS-ready.
# An unbound clean install deliberately has an unhealthy Docker health status until binding;
# keep the running container only when this is a first install or an intentional DATA_DIR reset.
wait_for_agent_container_startup() {
  local state health readiness_status
  log "等待容器启动检查（最多 120 秒）..."
  for _ in $(seq 1 60); do
    state="$(docker inspect -f '{{.State.Status}}' "$CONTAINER_NAME" 2>/dev/null || true)"
    health="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$CONTAINER_NAME" 2>/dev/null || true)"

    if [[ "$state" == "running" ]]; then
      if [[ "$health" == "healthy" || "$health" == "none" ]]; then
        return 0
      fi
      if [[ "$health" == "starting" || "$health" == "unhealthy" ]]; then
        if agent_business_readiness; then
          return 0
        else
          readiness_status=$?
        fi
        if [[ "$readiness_status" == "2" && ( "$HAD_OLD" == "0" || "$DATA_RESET" == "1" ) ]]; then
          log "容器进程已启动但 Agent 尚未绑定主控；保留注册页面，Docker 健康状态保持 unhealthy，直到绑定后Agent 健康检查通过。"
          return 0
        fi
        if [[ "$health" == "unhealthy" ]]; then
          deployment_failed "新容器启动或业务健康检查失败，保留候选现场，不自动恢复旧容器。"
          return 1
        fi
      fi
    fi

    if [[ "$state" == "exited" || "$state" == "dead" ]]; then
      deployment_failed "新容器启动失败，保留候选现场，不自动恢复旧容器。"
      return 1
    fi
    sleep 2
  done
  deployment_failed "等待新容器启动超时，保留候选现场，不自动恢复旧容器。"
  return 1
}

HOST_BINDINGS_FILE="/run/s5m-agent-host-isolation/deploy-agent.${BASHPID}.json"
host_publish_args=()
for ((host_i=0; host_i<${#args[@]}; host_i++)); do
  if [[ "${args[$host_i]}" == "-p" ]]; then
    (( host_i + 1 < ${#args[@]} )) || die "Docker -p 参数缺少端口映射。"
    host_publish_args+=(--publish "${args[$((host_i + 1))]}")
    ((host_i+=1))
  fi
done
s5m_host_isolation_bootstrap_assets "$SCRIPT_DIR" || die "Linux Docker Host 执行器组件初始化失败；未触碰现有容器。"
s5m_host_isolation_prepare "$IMAGE" "$CONTAINER_NAME" "$HOST_BINDINGS_FILE" "${host_publish_args[@]}" || die "Host Isolation 执行器或已启用策略准备失败；未触碰现有容器。"

if docker container inspect "$CONTAINER_NAME" >/dev/null 2>&1; then
  HAD_OLD=1
  log "停止旧容器：$CONTAINER_NAME"
  if ! stop_existing_container_checked "$CONTAINER_NAME"; then
    die "无法安全停止旧容器；部署停止，不自动恢复。"
  fi
  if ! docker rm "$CONTAINER_NAME" >/dev/null; then
    die "删除已停止的旧容器失败；部署停止，不自动重新启动旧容器。"
  fi
  if docker container inspect "$CONTAINER_NAME" >/dev/null 2>&1; then
    die "旧容器删除后仍存在；部署停止，不自动恢复。"
  fi
fi

# Runtime data is preserved for normal deployments. An explicit full reset
# retains the previous directory under a unique backup name; it is never moved back.
prepare_agent_data_dir || deployment_failed "Agent 数据目录准备失败；旧数据备份（如有）保留。"

# Do not add --init: the image uses s6-overlay /init as PID 1.
args+=("$IMAGE_ID")
log "启动候选容器：$CONTAINER_NAME"
if ! docker "${args[@]}"; then
  deployment_failed "候选容器创建失败；保留候选现场，不恢复旧容器。"
fi

s5m_host_isolation_reconcile "$CONTAINER_NAME" || deployment_failed "已启用 Host Isolation 动态规则接管失败；保留 pre-start guard。"
wait_for_agent_container_startup
handle_agent_business_readiness


if [[ -n "$BACKUP_DATA_DIR" ]]; then
  log "完整重装数据备份永久保留供人工检查：$BACKUP_DATA_DIR"
fi


printf '\n===== 容器状态 =====\n'
docker ps --filter "name=^/${CONTAINER_NAME}$" --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
printf '\n===== 已发布端口 =====\n'
docker port "$CONTAINER_NAME" || true
printf '\n===== 最近日志 =====\n'
docker logs --tail 40 "$CONTAINER_NAME" || true
printf '\n配置文件：%s\n数据目录：%s\n' "$CONFIG_FILE" "$DATA_DIR"
if (( REGISTRATION_PENDING )); then
  log "Agent 注册模式运行中：等待绑定主控；Agent 尚未完成主控绑定。"
else
  log "Agent 生产就绪：Agent 健康检查通过。"
fi
