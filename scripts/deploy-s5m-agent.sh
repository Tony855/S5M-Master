#!/usr/bin/env bash
# /root/deploy-s5m-agent.sh
# 交互式管理 s5m-agent（Mihomo）容器
#   用法:
#     ./deploy-s5m-agent.sh          # 进入交互菜单
#     ./deploy-s5m-agent.sh deploy   # 直接执行自动部署（兼容原脚本行为）
set -euo pipefail

# Prefer the legacy system-wide config when present so the interactive
# manager continues to operate on an existing installation. An explicit
# CONFIG_FILE always takes precedence.
if [[ -z "${CONFIG_FILE:-}" ]]; then
  if [[ -f /root/.s5m-agent.conf ]]; then
    CONFIG_FILE="/root/.s5m-agent.conf"
  elif [[ -f /etc/default/s5m-agent ]]; then
    CONFIG_FILE="/etc/default/s5m-agent"
  else
    CONFIG_FILE="/root/.s5m-agent.conf"
  fi
fi

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
HELPER_DIR="${SCRIPT_DIR}/lib"
HELPER_FILE="${HELPER_DIR}/agent-image-export.sh"

# Reject unsafe helper paths instead of sourcing an unexpected file.
if [[ -L "${HELPER_DIR}" || ( -e "${HELPER_DIR}" && ! -d "${HELPER_DIR}" ) ]]; then
  printf '[S5M-Agent][ERROR] 辅助库目录不安全：%s\n' "${HELPER_DIR}" >&2
  exit 1
fi
if [[ -L "${HELPER_FILE}" || ( -e "${HELPER_FILE}" && ! -f "${HELPER_FILE}" ) ]]; then
  printf '[S5M-Agent][ERROR] 辅助库路径不是安全的普通文件：%s\n' "${HELPER_FILE}" >&2
  exit 1
fi

# Standalone mode follows the repository's current main branch by default.
# Resolve it once per run so all helper assets come from the same source revision.
SCRIPT_REF="${S5M_SCRIPT_REF:-main}"
[[ "${SCRIPT_REF}" == "main" || "${SCRIPT_REF}" =~ ^([0-9a-fA-F]{40}|v[0-9]+\.[0-9]+\.[0-9]+)$ ]] || {
  printf '[S5M-Agent][ERROR] S5M_SCRIPT_REF 仅允许 main、完整 commit SHA 或正式 vX.Y.Z tag。\n' >&2
  exit 1
}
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


# Refresh helpers from the resolved main commit before loading or sourcing.
if [[ -L "${HELPER_FILE}" || ( -e "${HELPER_FILE}" && ! -f "${HELPER_FILE}" ) ]]; then
  printf '[S5M-Agent][ERROR] 镜像导出辅助库路径不安全：%s\\n' "${HELPER_FILE}" >&2; exit 1
fi
command -v curl >/dev/null 2>&1 || { printf '[S5M-Agent][ERROR] 缺少 curl，无法更新辅助库。\\n' >&2; exit 1; }
install -d -m 0755 -- "${HELPER_DIR}"
HELPER_TMP="$(mktemp "${HELPER_DIR}/.agent-image-export.XXXXXX")"
HELPER_URL="https://raw.githubusercontent.com/Tony855/S5M-Master/${SCRIPT_REF}/scripts/lib/agent-image-export.sh"
if ! s5m_fetch_verified_asset "scripts/lib/agent-image-export.sh" "${HELPER_TMP}" ||
   ! bash -n "${HELPER_TMP}" || ! grep -Fq 's5m_export_agent_image()' "${HELPER_TMP}"; then
  rm -f -- "${HELPER_TMP}"
  printf '[S5M-Agent][ERROR] 辅助库下载或结构校验失败；未执行部署。\\n' >&2
  exit 1
fi
chmod 0644 "${HELPER_TMP}" && mv -f -- "${HELPER_TMP}" "${HELPER_FILE}" || { rm -f -- "${HELPER_TMP}"; exit 1; }

# shellcheck source=scripts/lib/agent-image-export.sh
source "${HELPER_FILE}"

HOST_ISOLATION_RUNTIME="${HELPER_DIR}/s5m-agent-host-isolation-runtime.sh"
if [[ -L "${HOST_ISOLATION_RUNTIME}" || ( -e "${HOST_ISOLATION_RUNTIME}" && ! -f "${HOST_ISOLATION_RUNTIME}" ) ]]; then
  printf '[S5M-Agent][ERROR] Host 隔离辅助库路径不安全：%s\\n' "${HOST_ISOLATION_RUNTIME}" >&2; exit 1
fi
runtime_tmp="$(mktemp "${HELPER_DIR}/.host-runtime.XXXXXX")" || exit 1
runtime_url="https://raw.githubusercontent.com/Tony855/S5M-Master/${SCRIPT_REF}/scripts/lib/s5m-agent-host-isolation-runtime.sh"
if ! s5m_fetch_verified_asset "scripts/lib/s5m-agent-host-isolation-runtime.sh" "${runtime_tmp}" ||
   ! bash -n "${runtime_tmp}" || ! grep -Fq 's5m_host_isolation_prepare()' "${runtime_tmp}"; then
  rm -f -- "${runtime_tmp}"; printf '[S5M-Agent][ERROR] Host 隔离辅助库下载或结构校验失败\\n' >&2; exit 1
fi
chmod 0644 "${runtime_tmp}" && mv -f -- "${runtime_tmp}" "${HOST_ISOLATION_RUNTIME}" || { rm -f -- "${runtime_tmp}"; exit 1; }
source "${HOST_ISOLATION_RUNTIME}"

# Test-only exit used by the isolated helper-bootstrap regression test.
if [[ "${S5M_DEPLOY_LIB_ONLY:-0}" == "1" ]]; then
  exit 0
fi

# ================= 默认配置 =================
CONTAINER_NAME="s5m-agent"
IMAGE="ghcr.io/tony855/s5m-agent:latest"
DATA_DIR="/opt/s5m-agent/data"
TZ_VAL="Asia/Shanghai"
RESTART_POLICY="unless-stopped"

# 端口映射（数组内成对出现：参数 值 参数 值 ...）
# Agent Web registration/API is published on all IPv4 host interfaces.
# Mihomo remains loopback-only and is never exposed by this mapping.
PORT_MAP=(
  "-p" "0.0.0.0:80:80/tcp"
  "-p" "127.0.0.1:7890:7890/tcp"
  "-p" "127.0.0.1:7890:7890/udp"
)

# TUN 设备映射：宿主机 /dev/net/tun → 容器 /dev/net/tun
# 缺了它，Mihomo 会报 "configure tun interface: no such file or directory"
DEVICE_MAP=(
  "--device" "/dev/net/tun:/dev/net/tun"
)

# 容器 Capability：
#   NET_ADMIN —— 创建/管理 TUN 接口、修改路由（必需）
#   NET_RAW   —— 部分底层网络操作（建议，兼容 sniffer 等场景）
CAP_ADD=(
  "--cap-add" "NET_ADMIN"
  "--cap-add" "NET_RAW"
)

# 额外环境变量（成对: -e KEY=VALUE）
EXTRA_ENVS=()

# The config is executable Bash input because this script sources it as root.
# Accept only a root-owned regular file, reject symlinks and group/world-writable
# files, and tighten legacy readable files before sourcing.
if [[ -e "${CONFIG_FILE}" || -L "${CONFIG_FILE}" ]]; then
  if [[ -L "${CONFIG_FILE}" || ! -f "${CONFIG_FILE}" ]]; then
    printf '[x] 拒绝加载非普通文件或符号链接配置：%s\n' "${CONFIG_FILE}" >&2
    exit 1
  fi
  config_uid="$(stat -c '%u' -- "${CONFIG_FILE}")" || {
    printf '[x] 无法检查配置文件所有者：%s\n' "${CONFIG_FILE}" >&2
    exit 1
  }
  config_mode="$(stat -c '%a' -- "${CONFIG_FILE}")" || {
    printf '[x] 无法检查配置文件权限：%s\n' "${CONFIG_FILE}" >&2
    exit 1
  }
  if [[ "${config_uid}" != "0" ]] || (( (8#${config_mode}) & 022 )); then
    printf '[x] 配置文件必须由 root 拥有且不得允许组或其他用户写入：%s\n' "${CONFIG_FILE}" >&2
    exit 1
  fi
  chmod 0600 -- "${CONFIG_FILE}" || {
    printf '[x] 无法将配置文件权限收紧为 0600：%s\n' "${CONFIG_FILE}" >&2
    exit 1
  }
  # shellcheck disable=SC1090
  source "${CONFIG_FILE}"
fi

# Migrate the former default Web publication to all IPv4 host interfaces.
# Preserve every other saved port mapping, especially Mihomo's loopback-only API.
WEB_BIND_MIGRATED="false"
for ((port_i=0; port_i<${#PORT_MAP[@]}; port_i++)); do
  if [[ "${PORT_MAP[$port_i]}" == "-p" ]]; then
    if [[ "${PORT_MAP[$((port_i + 1))]:-}" == "127.0.0.1:80:80/tcp" ]]; then
      PORT_MAP[$((port_i + 1))]="0.0.0.0:80:80/tcp"
      WEB_BIND_MIGRATED="true"
    fi
    port_i=$((port_i + 1))
  fi
done

s5m_validate_image_identity() {
  local image_ref="${1:-}" metadata source revision
  case "$image_ref" in
    ghcr.io/tony855/s5m-agent:*|ghcr.io/tony855/s5m-agent-routeros:*) ;;
    *) err "拒绝非官方 Agent 镜像：$image_ref"; return 1 ;;
  esac
  [[ "$image_ref" =~ ^ghcr\.io/tony855/s5m-agent(-routeros)?:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$ ]] || return 1
  metadata="$(docker image inspect --format '{{ index .Config.Labels "org.opencontainers.image.source" }}|{{ index .Config.Labels "org.opencontainers.image.revision" }}' "$image_ref" 2>/dev/null)" || return 1
  source="${metadata%%|*}"; revision="${metadata#*|}"
  [[ "$source" == "https://github.com/Tony855/S5M-Master" && "$revision" =~ ^[0-9a-f]{40}([0-9a-f]{24})?$ ]] || return 1
  log "镜像身份验证通过：$image_ref"
}
log()  { printf '[S5M-Agent] %s\n' "$*"; }
warn() { printf '\033[1;33m[!]\033[0m %s\n' "$*"; }
err()  { printf '\033[1;31m[x]\033[0m %s\n' "$*" >&2; }

normalize_data_wipe_flag() {
  case "${1,,}" in
    1|true|yes|on) printf 'true\n' ;;
    0|false|no|off|'') printf 'false\n' ;;
    *) err "WIPE_DATA 只能是 true/false、1/0、yes/no 或 on/off"; return 1 ;;
  esac
}
# Destructive operations are opt-in only; an unset variable means disabled.
FULL_RESET="${FULL_RESET:-false}"
WIPE_DATA="${WIPE_DATA:-false}"
FULL_RESET="$(normalize_data_wipe_flag "$FULL_RESET")" || exit 2
WIPE_DATA="$(normalize_data_wipe_flag "$WIPE_DATA")" || exit 2
[[ "$FULL_RESET" == "true" ]] && WIPE_DATA="true"
# ============================================

# Resolve the pulled image reference to a content-addressed local image ID.
# The configured IMAGE remains unchanged for subsequent update/pull operations.
resolve_image_id() {
  local image_ref="$1" image_id
  image_id="$(docker image inspect --format '{{.Id}}' "$image_ref")" || {
    err "无法解析本地镜像 ID：$image_ref"
    return 1
  }
  [[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ ]] || {
    err "Docker 返回了无效的镜像 ID：$image_id"
    return 1
  }
  printf '%s\n' "$image_id"
}


validate_data_dir_path() {
  local path="${DATA_DIR}" current="" component
  local -a components=()
  if [[ -z "$path" || "$path" != /* || "$path" == "/" || "$path" == */ ||
        "$path" == *"//"* || "$path" == *"/./"* || "$path" == *"/." ||
        "$path" == *"/../"* || "$path" == *"/.." ]]; then
    err "拒绝不安全的数据目录路径：${path@Q}"
    return 1
  fi
  IFS='/' read -r -a components <<< "${path#/}"
  if (("${#components[@]}" < 2)); then
    err "数据目录必须是独立子目录，拒绝使用系统根目录"
    return 1
  fi
  for component in "${components[@]}"; do
    if [[ -z "$component" || "$component" == "." || "$component" == ".." ]]; then
      err "数据目录包含不安全路径组件：${path@Q}"
      return 1
    fi
    current+="/$component"
    if [[ -L "$current" ]]; then
      err "数据目录路径包含符号链接，拒绝继续：$current"
      return 1
    fi
    if [[ -e "$current" && ! -d "$current" ]]; then
      err "数据目录路径组件不是目录：$current"
      return 1
    fi
  done
}

# Destructive data removal is opt-in through the explicit full-reinstall
# menu choice (YES). Automation must separately set ALLOW_DATA_WIPE=true.
# Keep path and mount checks even though the redundant exact-path prompt is gone.
ensure_no_data_dir_mounts() {
  local mount_targets mount_target
  if ! command -v findmnt >/dev/null 2>&1; then
    err "无法检查数据目录挂载点，拒绝递归清理"
    return 1
  fi
  mount_targets="$(findmnt -rn -o TARGET)" || {
    err "读取系统挂载表失败，拒绝递归清理"
    return 1
  }
  while IFS= read -r mount_target; do
    case "$mount_target" in
      "$DATA_DIR"|"$DATA_DIR"/*)
        err "数据目录包含挂载点，拒绝递归清理：$mount_target"
        return 1
        ;;
    esac
  done <<< "$mount_targets"
}

validate_data_wipe_target() {
  validate_data_dir_path || return 1
  ensure_no_data_dir_mounts || return 1
  if [[ ! -t 0 && "${ALLOW_DATA_WIPE:-false}" != "true" ]]; then
    err "非交互模式禁止删除数据；如确需清除，必须设置 ALLOW_DATA_WIPE=true"
    return 1
  fi
  return 0
}

# ---------- 环境检查 ----------
require_root() {
  if [[ $EUID -ne 0 ]]; then err "请用 root 运行"; exit 1; fi
  command -v docker >/dev/null 2>&1 || { err "未找到 docker，请先安装"; exit 1; }
  docker info >/dev/null 2>&1 || { err "docker 守护进程未运行"; exit 1; }
}

# Normalize the image healthcheck's legacy escaped "\\n" suffix before
# comparing the registration-pending state. Older published images emit the
# two-character sequence rather than a real line feed.
s5m_registration_health_last_line() {
  printf '%s' "$1" | sed '/^[[:space:]]*$/d; s/\\n$//' | tail -n 1
}

# ---------- 工具函数 ----------
container_exists() {
  docker ps -a --format '{{.Names}}' 2>/dev/null | grep -qx "${CONTAINER_NAME}"
}

container_status() {
  if container_exists; then
    local st hl health_log health_last_line
    st=$(docker inspect "${CONTAINER_NAME}" --format '{{.State.Status}}' 2>/dev/null || echo unknown)
    hl=$(docker inspect "${CONTAINER_NAME}" --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}n/a{{end}}' 2>/dev/null || echo n/a)
    if [[ "${st}" == "running" && "${hl}" == "unhealthy" ]]; then
      health_log=$(docker inspect "${CONTAINER_NAME}" --format '{{range .State.Health.Log}}{{.Output}}{{end}}' 2>/dev/null || true)
      health_last_line="$(s5m_registration_health_last_line "${health_log}")"
      case "${health_last_line}" in
        *'Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready'*|\
        *'Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready'*|\
        *'Registration pending: Agent is not bound; DNS is NOT ready'*)
          echo "${st} (registration pending; DNS not ready)"
          return 0
          ;;
      esac
    fi
    echo "${st} (${hl})"
  else
    echo "未创建"
  fi
}

ports_display() {
  local out=() p
  for p in "${PORT_MAP[@]+"${PORT_MAP[@]}"}"; do
    [[ "${p}" == "-p" ]] && continue
    out+=("${p}")
  done
  if [[ ${#out[@]} -eq 0 ]]; then
    echo "（无）"
  else
    echo "${out[*]}"
  fi
}

device_display() {
  if [[ ${#DEVICE_MAP[@]} -eq 0 ]]; then
    echo "（无）"
  else
    local out=() skip=0 d
    for d in "${DEVICE_MAP[@]}"; do
      if (( skip )); then out+=("${d}"); skip=0; else skip=1; fi
    done
    echo "${out[*]}"
  fi
}

caps_display() {
  if [[ ${#CAP_ADD[@]} -eq 0 ]]; then
    echo "（无）"
  else
    local out=() skip=0 c
    for c in "${CAP_ADD[@]}"; do
      if (( skip )); then out+=("${c}"); skip=0; else skip=1; fi
    done
    echo "${out[*]}"
  fi
}

# 宿主机 TUN 设备自检（仅提示，不阻断）
check_host_tun() {
  if [[ ! -e /dev/net/tun ]]; then
    warn "宿主机未找到 /dev/net/tun（TUN 模式将不可用）"
    warn "可尝试: modprobe tun  （持久化: echo tun > /etc/modules-load.d/tun.conf）"
    return 1
  fi
  log "宿主机 /dev/net/tun 存在 ✓"
  return 0
}

# 端口占用预检（host 端口是否被其他容器占用）
check_port_conflict() {
  local spec hp owner
  for spec in "${PORT_MAP[@]+"${PORT_MAP[@]}"}"; do
    [[ "${spec}" == "-p" ]] && continue
    hp="${spec%%/*}"      # 80:80          / 127.0.0.1:7890:7890
    hp="${hp%:*}"         # 80             / 127.0.0.1:7890
    hp="${hp##*:}"        # 80             / 7890
    owner=$(docker ps --format '{{.Names}}|{{.Ports}}' | \
      awk -F'|' -v p=":${hp}->" -v me="${CONTAINER_NAME}" \
        '$1!=me && index($2,p){print $1; exit}')
    if [[ -n "${owner}" ]]; then
      err "宿主机端口 ${hp} 已被容器 ${owner} 占用"
      err "请先停止/删除 ${owner}，或修改端口映射后重试"
      return 1
    fi
  done
  return 0
}

# ---------- 配置持久化 ----------
write_config_array() {
  local array_name="$1" value
  local -n values="$array_name"
  printf '%s=(\n' "$array_name"
  for value in "${values[@]}"; do
    printf '  %q\n' "$value"
  done
  printf ')\n'
}

# Build a complete private temporary file in the same directory, then atomically
# replace the previous config. A failed write must never truncate the last
# known-good deployment settings.
save_config() {
  local config_dir temp_file
  config_dir="$(dirname -- "$CONFIG_FILE")"
  [[ -d "$config_dir" ]] || { err "配置目录不存在：$config_dir"; return 1; }
  temp_file="$(mktemp "${CONFIG_FILE}.tmp.XXXXXX")" || {
    err "无法创建临时配置文件"
    return 1
  }

  if ! {
    printf '# s5m-agent 配置文件（由 deploy-s5m-agent.sh 自动生成）\n'
    printf 'CONTAINER_NAME=%q\n' "$CONTAINER_NAME"
    printf 'IMAGE=%q\n' "$IMAGE"
    printf 'DATA_DIR=%q\n' "$DATA_DIR"
    printf 'TZ_VAL=%q\n' "$TZ_VAL"
    printf 'RESTART_POLICY=%q\n' "$RESTART_POLICY"
        write_config_array PORT_MAP
    write_config_array DEVICE_MAP
    write_config_array CAP_ADD
    write_config_array EXTRA_ENVS
  } > "$temp_file"; then
    rm -f -- "$temp_file"
    err "写入临时配置失败，旧配置保持不变"
    return 1
  fi

  if ! chmod 0600 -- "$temp_file" || ! mv -f -- "$temp_file" "$CONFIG_FILE"; then
    rm -f -- "$temp_file"
    err "保存配置失败，旧配置保持不变"
    return 1
  fi
  log "配置已安全保存到 ${CONFIG_FILE}"
}

# Persist the Web-bind migration atomically so the next menu run retains the same public Web binding.
if [[ "${WEB_BIND_MIGRATED}" == "true" ]]; then
  save_config
fi

# ---------- 验证 ----------
DEPLOYMENT_REGISTRATION_PENDING=0

verify_container() {
  log "等待容器进入健康状态（最多 120 秒）..."
  local deadline=$((SECONDS + 120)) state="unknown" health="unknown" health_log="" health_last_line=""
  DEPLOYMENT_REGISTRATION_PENDING=0
  while (( SECONDS < deadline )); do
    state="$(docker inspect "${CONTAINER_NAME}" --format '{{.State.Status}}' 2>/dev/null || echo missing)"
    health="$(docker inspect "${CONTAINER_NAME}" --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}n/a{{end}}' 2>/dev/null || echo unknown)"
    if [[ "${state}" != "running" ]]; then
      err "新容器未处于 running 状态：${state}"
      break
    fi
    case "${health}" in
      healthy|n/a) break ;;
      unhealthy)
        # The image healthcheck emits this exact state only after MMDB
        # verification and a successful local Agent registration API probe.
        # DNS is intentionally not ready until the Master binds the Agent.
        health_log="$(docker inspect "${CONTAINER_NAME}" --format '{{range .State.Health.Log}}{{.Output}}{{end}}' 2>/dev/null || true)"
        health_last_line="$(s5m_registration_health_last_line "${health_log}")"
        case "${health_last_line}" in
          *'Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready'*|\
          *'Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready'*|\
          *'Registration pending: Agent is not bound; DNS is NOT ready'*)
            DEPLOYMENT_REGISTRATION_PENDING=1
            warn "Agent 已进入注册等待模式：注册页面可用，DNS 尚未就绪；保留容器，不触发回滚"
            break
            ;;
          *)
            err "新容器健康检查失败（不是受支持的注册等待状态）"
            break
            ;;
        esac
        ;;
      starting) sleep 2 ;;
      *) err "无法读取容器健康状态：${health}"; break ;;
    esac
  done
  if [[ "${state}" != "running" || ( "${health}" != "healthy" && "${health}" != "n/a" && "${DEPLOYMENT_REGISTRATION_PENDING}" != "1" ) ]]; then
    err "容器启动/健康验证失败（state=${state}, health=${health}）"
    docker logs --tail=80 "${CONTAINER_NAME}" 2>&1 || true
    return 1
  fi


  log "当前状态："
  docker ps --filter "name=^/${CONTAINER_NAME}$" || true
  if [[ "${DEPLOYMENT_REGISTRATION_PENDING}" == "1" ]]; then
    warn "部署已完成，但仍在等待绑定主控；Docker health=unhealthy 是预期状态，DNS 不可用且  保持 fail-closed"
  else
    log "Health: ${health}"
  fi
  log "容器设备与权限："
  docker inspect "${CONTAINER_NAME}" --format '  Devices: {{json .HostConfig.Devices}} CapAdd: {{json .HostConfig.CapAdd}}' 2>/dev/null || true
  log "镜像 digest（确认是刚拉下来的最新版）："
  docker image inspect "${IMAGE}" --format '  {{.Id}}  {{index .RepoDigests 0}}' 2>/dev/null || true
  log "最近 50 行日志："
  docker logs --tail=50 "${CONTAINER_NAME}" 2>&1 || true
  log "TUN 相关日志（若有）："
  docker logs "${CONTAINER_NAME}" 2>&1 | grep -iE 'tun|error|fatal' | tail -10 || true
  log "监听端口："
  ss -lntup 2>/dev/null | grep -E ':(80|7890|)\\b' || echo "  （无匹配，稍后再查看）"
  log "容器基础启动验证通过；Agent readiness 由主控绑定、Mihomo 进程及健康检查决定。数据目录：${DATA_DIR}"
  return 0
}

# ---------- 拉取镜像 ----------
# GHCR's latest tag is updated only for stable releases by release.yml.
# Pull the registry tag directly, then derive and pin the immutable version
# from the OCI metadata carried by the image itself.
s5m_image_version() {
  local image_ref="$1" version
  version="$(docker image inspect --format '{{ index .Config.Labels "org.opencontainers.image.version" }}' "$image_ref" 2>/dev/null)" || {
    err "无法读取镜像 OCI version 标签：$image_ref"
    return 1
  }
  if [[ ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
    err "镜像不是有效的稳定正式版本（OCI version=$version）：$image_ref"
    return 1
  fi
  printf '%s\n' "$version"
}

pull_latest_release_image() {
  local repository="${IMAGE%:*}" latest
  latest="${repository}:latest"
  docker pull "$latest" || { err "GHCR latest 镜像拉取失败"; return 1; }
  s5m_validate_image_identity "$latest" || { err "Agent 镜像身份校验失败"; return 1; }
}
do_pull() {
  local repository latest resolved_version
  repository="${IMAGE%:*}"
  latest="${repository}:latest"
  pull_latest_release_image || { err "最新 Agent 镜像拉取/验证失败；当前配置保持不变"; return 1; }
  resolved_version="$(s5m_image_version "$latest")" || return 1
  docker tag "$latest" "${repository}:$resolved_version" || { err "无法将 latest 固定为正式版本标签；当前配置保持不变"; return 1; }
  IMAGE="${repository}:$resolved_version"
  save_config || return 1
  log "Agent 镜像已更新到 v${resolved_version}：${IMAGE}"
  warn "仅拉取镜像不会重启容器；如需应用更新，请执行安装 / 更新"
}

do_pull_custom_version() {
  local version repository candidate
  repository="${IMAGE%:*}"
  read -r -p "输入要拉取的正式版本号（例如 2.0.2；留空取消）: " version || return 1
  [[ -n "$version" ]] || { warn "已取消"; return 0; }
  version="${version#v}"
  [[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || {
    err "版本号格式无效，请输入稳定正式版本，例如 2.0.2"
    return 1
  }
  candidate="$repository:$version"
  docker pull "$candidate" || { err "自定义版本镜像拉取失败；当前配置保持不变"; return 1; }
  s5m_validate_image_identity "$candidate" || { err "自定义版本镜像身份校验失败；当前配置保持不变"; return 1; }
  local image_version
  image_version="$(s5m_image_version "$candidate")" || return 1
  [[ "$image_version" == "$version" ]] || {
    err "请求版本 $version 与镜像 OCI 版本 $image_version 不一致；当前配置保持不变"
    return 1
  }
  IMAGE="$candidate"
  save_config || return 1
  log "已拉取并保存自定义版本：$IMAGE"
  warn "仅拉取镜像不会重启容器；如需应用更新，请执行安装 / 更新"
}

# A failed docker stop must never be treated as success.
# A failed docker stop must never be treated as success. Verify the
# daemon's observed state before removing a container or deleting its data.
stop_container_checked() {
  local name="$1" state
  if ! docker stop "${name}" >/dev/null 2>&1; then
    state="$(docker inspect "${name}" --format '{{.State.Status}}' 2>/dev/null)" || {
      err "停止命令失败且无法确认容器状态：${name}"
      return 1
    }
    if [[ "${state}" != "exited" && "${state}" != "created" ]]; then
      err "停止容器失败，当前状态为 ${state}：${name}"
      return 1
    fi
  fi
  state="$(docker inspect "${name}" --format '{{.State.Status}}' 2>/dev/null)" || {
    err "停止后无法确认容器状态：${name}"
    return 1
  }
  [[ "${state}" == "exited" || "${state}" == "created" ]] || {
    err "容器仍未停止（${state}）：${name}"
    return 1
  }
}

# ---------- 重建 / 部署 ----------
do_recreate() {
  # Restore previously active Host monitors on every failed or early return.
  # Successful reconcile clears the paused-unit set before this trap runs.
  trap 's5m_host_isolation_restore_monitors || true; trap - RETURN' RETURN
  # Also cover abrupt shell exit/signals; RETURN alone is not guaranteed on exit.
  trap 's5m_host_isolation_restore_monitors || true; trap - EXIT' EXIT
  local wipe_data="${2:-false}"
  local wipe_backup_path=""

  validate_data_dir_path || return 1
  if [[ "${wipe_data}" == "true" ]] && ! validate_data_wipe_target; then
    return 1
  fi
  if [[ ${#DEVICE_MAP[@]} -gt 0 ]]; then
    check_host_tun || warn "宿主机 TUN 不可用，Mihomo 的 TUN 模式可能无法启动（其余功能不受影响）"
  fi
  if ! check_port_conflict; then
    err "端口预检失败，已中止"
    return 1
  fi

  # Resolve latest to a verified immutable release before downtime.
  if [[ "${IMAGE}" == ghcr.io/tony855/s5m-agent:latest || "${IMAGE}" == ghcr.io/tony855/s5m-agent-routeros:latest ]]; then
    local latest_ref latest_version
    latest_ref="${IMAGE}"
    docker pull "${latest_ref}" || { err "GHCR latest 镜像拉取失败；现有容器和数据保持不变"; return 1; }
    s5m_validate_image_identity "${latest_ref}" || { err "GHCR latest 镜像身份校验失败"; return 1; }
    latest_version="$(s5m_image_version "${latest_ref}")" || return 1
    IMAGE="${latest_ref%:latest}:${latest_version}"
    docker tag "${latest_ref}" "${IMAGE}" || { err "无法固定 GHCR 镜像版本标签"; return 1; }
  fi

  log "拉取镜像 ${IMAGE}"
  if ! docker pull "${IMAGE}"; then
    err "拉取镜像失败，现有容器保持不变"
    return 1
  fi
  if ! s5m_validate_image_identity "${IMAGE}"; then
    err "镜像来源或 revision 校验失败，现有容器和数据保持不变"
    return 1
  fi
  local image_id
  if ! image_id="$(resolve_image_id "${IMAGE}")"; then
    err "镜像校验失败，现有容器和数据保持不变"
    return 1
  fi
  log "已固定本次部署镜像：${image_id}"

  local -a effective_port_map=("${PORT_MAP[@]}")

  local -a host_publish_args=()
  local host_i
  for ((host_i=0; host_i<${#effective_port_map[@]}; host_i++)); do
    if [[ "${effective_port_map[$host_i]}" == "-p" ]]; then
      (( host_i + 1 < ${#effective_port_map[@]} )) || { err "Docker -p 参数缺少端口映射"; return 1; }
      host_publish_args+=(--publish "${effective_port_map[$((host_i + 1))]}")
      ((host_i+=1))
    fi
  done
  local host_bindings_file="/run/s5m-agent-host-isolation/deploy-s5m-agent.${BASHPID}.json"
  if ! s5m_host_isolation_bootstrap_assets "$SCRIPT_DIR"; then err "Linux Docker Host 执行器组件初始化失败；未停止旧容器"; return 1; fi
  if ! s5m_host_isolation_prepare "$IMAGE" "$CONTAINER_NAME" "$host_bindings_file" "${host_publish_args[@]}"; then err "Host Isolation 执行器或已启用策略准备失败；未停止旧容器"; return 1; fi

  # Full reset must snapshot a quiescent data directory. Prepare all guards
  # first, then stop the old writer before creating the recovery archive.
  local old_container_stopped=false old_container_was_running=false old_container_state
  if container_exists; then
    old_container_state="$(docker inspect "${CONTAINER_NAME}" --format '{{.State.Status}}' 2>/dev/null)" || {
      err "无法读取旧容器状态；拒绝停止容器或操作数据目录"
      return 1
    }
    [[ "${old_container_state}" == "running" ]] && old_container_was_running=true
    log "停止旧容器：${CONTAINER_NAME}（先静默数据目录，再备份）"
    if ! stop_container_checked "${CONTAINER_NAME}"; then
      err "无法确认旧容器已停止；拒绝备份或删除数据"
      return 1
    fi
    old_container_stopped=true
  fi

  if [[ "${wipe_data}" == "true" && -d "${DATA_DIR}" ]]; then
    command -v tar >/dev/null 2>&1 || {
      err "找不到 tar，拒绝删除持久化数据"
      if [[ "${old_container_was_running}" == "true" ]] && ! docker start "${CONTAINER_NAME}" >/dev/null; then
        err "备份前置条件失败，且旧容器重新启动失败；请人工检查容器状态"
      fi
      return 1
    }
    wipe_backup_path="$(umask 077; mktemp --suffix=.tar.gz "${DATA_DIR}.backup.$(date -u +%Y%m%dT%H%M%SZ).${BASHPID}.XXXXXX")" || {
      err "无法创建 root 私有数据备份"
      if [[ "${old_container_was_running}" == "true" ]] && ! docker start "${CONTAINER_NAME}" >/dev/null; then
        err "备份创建失败，且旧容器重新启动失败；请人工检查容器状态"
      fi
      return 1
    }
    log "完整重装前备份持久化数据到 ${wipe_backup_path}"
    if ! (umask 077; tar -C "$(dirname -- "${DATA_DIR}")" -czf "${wipe_backup_path}" "$(basename -- "${DATA_DIR}")") ||
       ! chmod 0600 -- "${wipe_backup_path}" ||
       ! tar -tzf "${wipe_backup_path}" >/dev/null 2>&1; then
      err "数据备份、权限或完整性校验失败，拒绝删除数据；保留备份现场：${wipe_backup_path}"
      if [[ "${old_container_was_running}" == "true" ]]; then
        if docker start "${CONTAINER_NAME}" >/dev/null; then
          log "备份失败，旧容器已重新启动；原数据目录未删除"
        else
          err "备份失败且旧容器重新启动失败；请人工检查容器状态，原数据目录仍保留"
        fi
      fi
      return 1
    fi
    log "数据备份完整性验证通过；仅在完整重装验收成功后自动清理：${wipe_backup_path}"
  fi

  # Once the verified snapshot exists, remove the stopped old container.
  if container_exists; then
    if ! docker rm "${CONTAINER_NAME}" >/dev/null; then
      err "旧容器删除失败；部署停止，备份保留：${wipe_backup_path:-无}"
      if [[ "${old_container_stopped}" == "true" ]]; then
        warn "旧容器仍保留但已停止；请检查后手动启动，避免覆盖现场"
      fi
      return 1
    fi
    if docker container inspect "${CONTAINER_NAME}" >/dev/null 2>&1; then
      err "旧容器删除后仍可见；部署停止，备份保留：${wipe_backup_path:-无}"
      return 1
    fi
  fi

  if [[ "${wipe_data}" == "true" ]]; then
    if [[ -d "${DATA_DIR}" || -L "${DATA_DIR}" ]]; then
      rm -rf -- "${DATA_DIR}" || {
        err "完整重装删除旧数据目录失败；备份保留：${wipe_backup_path:-无}"
        return 1
      }
    fi
    install -d -m 0700 -- "${DATA_DIR}" || {
      err "无法创建新的 Agent 数据目录；备份保留：${wipe_backup_path:-无}"
      return 1
    }
  else
    warn "保留现有数据目录 ${DATA_DIR}"
    install -d -m 0700 -- "${DATA_DIR}" || {
      err "无法确认 Agent 数据目录；部署停止"
      return 1
    }
  fi


  local -a host_executor_mount=()
  case "$IMAGE" in
    ghcr.io/tony855/s5m-agent-routeros:*) ;;
    ghcr.io/tony855/s5m-agent:*) host_executor_mount=(-v "/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro") ;;
    *) err "不支持的 Agent 镜像，拒绝创建容器"; return 1 ;;
  esac

  log "启动候选容器 ${CONTAINER_NAME}"
  if ! docker run -d \
      --name "${CONTAINER_NAME}" \
      --restart "${RESTART_POLICY}" \
      "${effective_port_map[@]}" \
      "${DEVICE_MAP[@]}" \
      "${CAP_ADD[@]}" \
      -v "${DATA_DIR}:/data" \
      "${host_executor_mount[@]}" \
      -e TZ="${TZ_VAL}" \
      "${EXTRA_ENVS[@]}" \
      "${image_id}" >/dev/null; then
    err "候选容器启动命令失败；保留现场，不恢复旧容器"
    if docker container inspect "${CONTAINER_NAME}" >/dev/null 2>&1; then
      docker logs --tail=100 "${CONTAINER_NAME}" 2>&1 || true
    fi
    return 1
  fi

  if ! s5m_host_isolation_reconcile "$CONTAINER_NAME"; then
    err "已启用 Host Isolation 动态规则接管失败；pre-start guard 保留，部署不标记成功"
    docker logs --tail=100 "$CONTAINER_NAME" 2>&1 || true
    return 1
  fi

  if ! verify_container; then
    err "候选容器健康检查未通过；保留容器和日志，不恢复旧容器"
    docker logs --tail=100 "${CONTAINER_NAME}" 2>&1 || true
    return 1
  fi


  if [[ "${wipe_data}" == "true" ]]; then
    # Clean only archives generated for this exact Agent data directory.
    # This also removes a backup left by an earlier failed full-reinstall
    # attempt, but never touches unrelated files or symlink targets.
    local backup_file
    local -a successful_wipe_backups=("${DATA_DIR}".backup.*.tar.gz)
    for backup_file in "${successful_wipe_backups[@]}"; do
      [[ -f "${backup_file}" && ! -L "${backup_file}" ]] || continue
      if ! rm -f -- "${backup_file}"; then
        warn "重装已通过验证，但备份清理失败，请手动检查：${backup_file}"
      else
        log "完整重装验收成功，已清理备份：${backup_file}"
      fi
    done
  fi
  log "Agent 部署及容器健康验证通过"
  return 0
}

# ---------- 生命周期控制 ----------
do_start() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在，请先部署"; return 1; fi
  log "启动 ${CONTAINER_NAME}"
  docker start "${CONTAINER_NAME}"
}

do_stop() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在"; return 1; fi
  log "停止 ${CONTAINER_NAME}"
  docker stop "${CONTAINER_NAME}"
}

do_restart() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在，请先部署"; return 1; fi
  log "重启 ${CONTAINER_NAME}"
  docker restart "${CONTAINER_NAME}"
}

do_status() {
  if ! container_exists; then
    warn "Agent 容器不存在"
    return 1
  fi
  docker inspect "${CONTAINER_NAME}" --format '容器：{{.Name}}\n状态：{{.State.Status}}\n健康：{{if .State.Health}}{{.State.Health.Status}}{{else}}未配置 HEALTHCHECK{{end}}\n镜像：{{.Config.Image}}\n镜像 ID：{{.Image}}'
}

do_remove() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在"; return 1; fi
  read -r -p "确认卸载 Agent 容器 ${CONTAINER_NAME}？数据目录和镜像将保留 [y/N]: " ans || return 1
  [[ "${ans}" =~ ^[Yy]$ ]] || { warn "已取消"; return 1; }
  local state
  state="$(docker inspect --format '{{.State.Status}}' "${CONTAINER_NAME}")" || return 1
  if [[ "$state" == "running" ]]; then
    docker stop "${CONTAINER_NAME}" >/dev/null || { err "停止 Agent 失败，未卸载容器"; return 1; }
    state="$(docker inspect --format '{{.State.Status}}' "${CONTAINER_NAME}")" || return 1
    [[ "$state" != "running" ]] || { err "Agent 仍在运行，拒绝卸载"; return 1; }
  fi
  docker rm "${CONTAINER_NAME}" >/dev/null || { err "删除 Agent 容器失败"; return 1; }
  if docker container inspect "${CONTAINER_NAME}" >/dev/null 2>&1; then
    err "卸载后容器仍存在：${CONTAINER_NAME}"
    return 1
  fi
  log "Agent 容器已卸载；持久化数据、本地镜像及 Host isolation policy/boot guard/last-known firewall protection 均保留。"
  log "Host firewall protection 不会随容器卸载自动删除；确认没有残留 Agent publication 后，才可单独执行经过审查的 Host controller 清理。"
}

# ---------- 查看：日志 / 详情 / 镜像 / 容器 ----------
do_logs_follow() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在"; return 1; fi
  echo "按 Ctrl+C 停止查看日志，返回菜单"
  local pid
  docker logs -f --tail=100 "${CONTAINER_NAME}" &
  pid=$!
  trap "kill ${pid} 2>/dev/null || true" INT
  wait "${pid}" 2>/dev/null || true
  trap - INT
  echo
}

do_logs_tail() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在"; return 1; fi
  docker logs --tail=200 "${CONTAINER_NAME}" 2>&1
}

do_inspect() {
  if ! container_exists; then warn "容器 ${CONTAINER_NAME} 不存在"; return 1; fi
  docker inspect "${CONTAINER_NAME}" | sed -n '1,200p'
}

do_list_images() {
  log "本地镜像列表："
  echo
  docker images \
    --format 'table {{.Repository}}\t{{.Tag}}\t{{.ID}}\t{{.Size}}\t{{.CreatedSince}}' \
    || { warn "获取镜像列表失败"; return 1; }
  echo
  if docker image inspect "${IMAGE}" >/dev/null 2>&1; then
    log "当前配置镜像：${IMAGE}（本地已存在）"
    docker image inspect "${IMAGE}" --format \
'  ID     : {{.Id}}
  Digest : {{index .RepoDigests 0}}
  Size   : {{.Size}}
  Created: {{.Created}}'
  else
    warn "当前配置镜像：${IMAGE}（本地不存在，需先拉取）"
  fi
}

do_list_containers() {
  log "全部容器（含已停止）："
  echo
  docker ps -a \
    --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}' \
    || { warn "获取容器列表失败"; return 1; }
  echo
  if container_exists; then
    log "当前管理容器 ${CONTAINER_NAME} 状态：$(container_status)"
  else
    warn "当前管理容器 ${CONTAINER_NAME} 不存在"
  fi
}

# ---------- 交互式修改配置 ----------
change_name() {
  read -rp "新容器名称 [${CONTAINER_NAME}]: " input
  [[ -z "${input}" ]] && { warn "未修改"; return; }
  CONTAINER_NAME="${input}"
  log "容器名称已更新（需重建容器生效）"
  warn "提示：要长期生效请选 19) 保存配置"
}

change_image() {
  echo "请选择官方 Agent 镜像："
  echo "  1) 标准版 ghcr.io/tony855/s5m-agent"
  echo "  2) RouterOS 版 ghcr.io/tony855/s5m-agent-routeros"
  read -rp "选择 [1/2，默认标准版]: " input
  [[ -z "${input}" ]] && { warn "保持当前镜像不变"; return; }

  local repository tag_input candidate
  case "${input:-1}" in
    1) repository="ghcr.io/tony855/s5m-agent" ;;
    2) repository="ghcr.io/tony855/s5m-agent-routeros" ;;
    *) warn "无效选择"; return 1 ;;
  esac
  read -rp "输入镜像标签 [latest]: " tag_input
  tag_input="${tag_input:-latest}"
  [[ "$tag_input" =~ ^(latest|[0-9]+\.[0-9]+\.[0-9]+(-((alpha|beta|rc)\.[0-9]+))?|[0-9]+\.[0-9]+)$ ]] || { err "镜像标签格式无效"; return 1; }
  candidate="$repository:$tag_input"
  docker pull "$candidate" || { err "镜像拉取失败，当前配置保持不变"; return 1; }
  s5m_validate_image_identity "$candidate" || { err "镜像身份校验失败，当前配置保持不变"; return 1; }
  IMAGE="$candidate"
  save_config
  log "镜像选择已保存：${IMAGE}"
  warn "当前运行中的容器不会被更改；选择 1) 重新部署后生效，数据目录将保留"
}

change_data_dir() {
  read -rp "新数据目录 [${DATA_DIR}]: " input
  [[ -z "${input}" ]] && { warn "未修改"; return; }
  DATA_DIR="${input}"
  log "数据目录已更新（需重建容器生效）"
  warn "提示：要长期生效请选 19) 保存配置"
}

change_ports() {
  echo "当前端口映射: $(ports_display)"
  echo "请输入新的端口映射，用空格分隔，带协议（例如: 0.0.0.0:80:80/tcp 127.0.0.1:7890:7890/tcp 127.0.0.1:7890:7890/udp）"
  read -rp "> " input
  [[ -z "${input}" ]] && { warn "未修改"; return; }
  local new_ports=() m
  for m in ${input}; do
    new_ports+=("-p" "${m}")
  done
  PORT_MAP=("${new_ports[@]}")
  log "端口映射已更新（需重建容器生效）"
  warn "提示：要长期生效请选 19) 保存配置"
}

change_tz() {
  read -rp "新时区 [${TZ_VAL}]: " input
  [[ -z "${input}" ]] && { warn "未修改"; return; }
  TZ_VAL="${input}"
  log "时区已更新（需重建容器生效）"
  warn "提示：要长期生效请选 19) 保存配置"
}

change_restart_policy() {
  echo "可选: no | on-failure | always | unless-stopped"
  read -rp "新重启策略 [${RESTART_POLICY}]: " input
  [[ -z "${input}" ]] && { warn "未修改"; return; }
  case "${input}" in
    no|on-failure|always|unless-stopped) RESTART_POLICY="${input}"; log "重启策略已更新（需重建容器生效）" ;;
    *) warn "无效的重启策略" ;;
  esac
  warn "提示：要长期生效请选 19) 保存配置"
}

# 切换 TUN 映射（设备 + 权限）
toggle_tun() {
  echo "当前 TUN 设备映射: $(device_display)"
  echo "当前 Capability  : $(caps_display)"
  read -rp "启用 TUN 设备映射与 NET_ADMIN/NET_RAW？[Y/n]: " ans
  if [[ "${ans}" =~ ^[Nn]$ ]]; then
    DEVICE_MAP=()
    CAP_ADD=()
    log "已关闭 TUN 映射与相关 Capability（需重建容器生效）"
  else
    DEVICE_MAP=( "--device" "/dev/net/tun:/dev/net/tun" )
    CAP_ADD=( "--cap-add" "NET_ADMIN" "--cap-add" "NET_RAW" )
    log "已开启 TUN 映射与 NET_ADMIN/NET_RAW（需重建容器生效）"
    check_host_tun || true
  fi
  warn "提示：要长期生效请选 19) 保存配置"
}

# ---------- 分层交互菜单 ----------
show_submenu() {
  local title="$1"
  shift
  echo
  echo "=============================================="
  printf "             %s\n" "$title"
  echo "=============================================="
  while (($#)); do
    printf "  %s\n" "$1"
    shift
  done
  echo "  0. 返回上一级"
  echo "=============================================="
}

run_submenu() {
  local title="$1" handler="$2"
  shift 2
  local choice
  while true; do
    show_submenu "$title" "$@"
    read -r -p "请选择操作: " choice || return 0
    case "$choice" in
      0|q|Q|back) return 0 ;;
      *) "$handler" "$choice" || true ;;
    esac
  done
}

deployment_actions() {
  case "$1" in
    1) change_image || warn "镜像选择失败" ;;
    2) do_recreate false false || warn "安装 / 更新失败" ;;
    3)
      warn "完整重装将删除 Agent 数据目录；脚本会先创建并验证备份。"
      read -r -p "确认进入完整重装？请输入 YES: " confirmation || return 1
      [[ "$confirmation" == "YES" ]] || { warn "已取消"; return 0; }
      do_recreate false true || warn "完整重装失败"
      ;;
    4) do_pull || warn "最新正式版镜像同步失败" ;;
    5) do_pull_custom_version || warn "自定义版本镜像同步失败" ;;
    6) do_list_images || warn "读取本地镜像列表失败" ;;
    7) s5m_export_agent_image "${CONTAINER_NAME}" || warn "镜像导出失败" ;;
    8) do_remove || true ;;
    *) warn "无效选项，请重新选择" ;;
  esac
}

runtime_actions() {
  case "$1" in
    1) do_start || warn "启动失败" ;;
    2) do_stop || warn "停止失败" ;;
    3) do_restart || warn "重启失败" ;;
    *) warn "无效选项，请重新选择" ;;
  esac
}

config_actions() {
  case "$1" in
    1) change_name ;;
    2) change_data_dir ;;
    3) change_ports ;;
    4) change_tz ;;
    5) change_restart_policy ;;
    6) toggle_tun ;;
    7) save_config && log "配置已保存到 ${CONFIG_FILE}" ;;
    *) warn "无效选项，请重新选择" ;;
  esac
}

diagnostic_actions() {
  case "$1" in
    1) do_status || true ;;
    2) do_logs_tail || warn "读取运行日志失败" ;;
    3) do_logs_follow || warn "跟踪运行日志失败" ;;
    4) do_inspect || warn "读取容器详情失败" ;;
    5) do_list_containers || warn "读取容器列表失败" ;;
    *) warn "无效选项，请重新选择" ;;
  esac
}

show_menu() {
  echo
  echo "=============================================="
  echo "             S5M Agent 管理工具"
  echo "=============================================="
  printf "  容器：%s\n" "${CONTAINER_NAME}"
  printf "  镜像：%s\n" "${IMAGE}"
  printf "  状态：%s\n" "$(container_status)"
  echo "----------------------------------------------"
  echo "  1. 镜像安装管理"
  echo "  2. 容器运行管理"
  echo "  3. Agent 配置"
  echo "  4. 状态、日志与诊断"
  echo
  echo "  0. 退出"
  echo "=============================================="
}

main_menu() {
  require_root
  local choice
  while true; do
    show_menu
    read -r -p "请选择功能分类: " choice || break
    case "$choice" in
      1) run_submenu "镜像安装管理" deployment_actions \
           "1. 选择镜像（标准版 / RouterOS 版）" \
           "2. 安装 / 更新（保留现有数据）" \
           "3. 完整重装（先备份，再清空 Agent 数据）" \
           "4. 自动拉取最新稳定正式版（不重启）" \
           "5. 自定义正式版本并拉取（不重启）" \
           "6. 查看本地镜像" "7. 导出当前 Agent 镜像" \
           "8. 卸载容器（保留数据和镜像）" ;;
      2) run_submenu "容器运行管理" runtime_actions \
           "1. 启动 Agent" "2. 停止 Agent" "3. 重启 Agent" ;;
      3) run_submenu "Agent 配置" config_actions \
           "1. 修改容器名称" "2. 修改数据目录" "3. 修改端口映射" \
           "4. 修改时区" "5. 修改容器重启策略" \
           "6. 启用 / 关闭 TUN 映射与权限" "7. 保存配置" ;;
      4) run_submenu "状态、日志与诊断" diagnostic_actions \
           "1. 查看运行状态" "2. 查看最近 200 行日志" \
           "3. 实时跟踪日志（Ctrl+C 返回）" \
           "4. 查看容器详细信息" "5. 查看全部容器" ;;
      0|q|Q|exit) log "退出"; break ;;
      *) warn "无效选项，请重新选择" ;;
    esac
  done
}

# ---------- 自动化部署（兼容原脚本） ----------
exec_deploy_auto() {
  require_root

  local wipe="${WIPE_DATA}"

  if [[ "${FULL_RESET}" == "true" ]]; then
    wipe="true"
  fi

  if [[ "${CLEAN_LEGACY_IMAGES}" == "true" ]]; then
    log "清理旧仓库 s5m-agent:local / s5m-agent:amd64-test"
    docker rmi -f s5m-agent:local s5m-agent:amd64-test >/dev/null 2>&1 || true
  fi

  do_recreate false "${wipe}"

  log "常用命令："
  echo "  docker logs -f ${CONTAINER_NAME}"
  echo "  docker restart ${CONTAINER_NAME}"
  echo "  docker inspect ${CONTAINER_NAME} --format '{{.State.Health.Status}}'"
  echo
  echo "提示：不带参数运行本脚本可进入交互式管理菜单"
}

# ---------- 入口 ----------
case "${1:-menu}" in
  deploy|--auto|auto)
    exec_deploy_auto
    ;;
  menu|"")
    main_menu
    ;;
  -h|--help|help)
    cat <<EOF
用法: $0 [menu|deploy]
  menu   交互式管理菜单（默认）
  deploy 直接执行自动部署（读取环境变量 FULL_RESET / WIPE_DATA / CLEAN_LEGACY_IMAGES）

配置文件: ${CONFIG_FILE}（保存后下次启动自动加载）
EOF
    ;;
  *)
    err "未知参数: $1"
    echo "使用 '$0 --help' 查看帮助"
    exit 1
    ;;
esac
