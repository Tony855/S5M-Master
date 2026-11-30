# shellcheck shell=bash
# S5M-Master installer phase 2: 02-dependencies.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 域名格式校验
if [[ -n "$S5M_DOMAIN" && ! "$S5M_DOMAIN" =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$ ]]; then
  echo "❌ S5M_DOMAIN 格式无效：$S5M_DOMAIN" >&2
  exit 1
fi
if [[ -n "$S5M_DOMAIN" && "$HTTPS_ALREADY_CONFIGURED" -eq 0 && -z "$S5M_EMAIL" ]]; then
  S5M_EMAIL="v2wallid@gmail.com"
fi
BIN="/opt/S5M-Server/S5M-Server"

# 检测是否已存在 S5M Next，避免覆盖
if systemctl is-active --quiet s5m-next 2>/dev/null || [[ -x /opt/s5m-next/bin/s5m-next ]]; then
  echo "检测到现有 S5M Next 部署。为防止覆盖数据库/服务，安装器已停止。" >&2
  exit 2
fi

# 检查前端资源是否完整
for f in web/index.html web/app.js web/vendor/vue.global.prod.js web/vendor/element-plus.full.js web/vendor/element-plus.css; do
  if [[ ! -s "$SRC/$f" ]]; then echo "❌ 缺少前端资源: $SRC/$f" >&2; exit 1; fi
done

# 在 apt 安装任何可选服务前记录原始状态；APT 的 maintainer scripts 可能启动服务。
source "$ROOT/scripts/installer-service-state.sh"
declare -A PRE_INSTALL_ENABLED PRE_INSTALL_ACTIVE
PRE_INSTALL_SERVICES=("$UNIT" mihomo nginx certbot.service certbot.timer)
for service_name in "${PRE_INSTALL_SERVICES[@]}"; do
  PRE_INSTALL_ENABLED["$service_name"]="$(systemctl is-enabled "$service_name" 2>/dev/null || true)"
  PRE_INSTALL_ACTIVE["$service_name"]="$(systemctl is-active "$service_name" 2>/dev/null || true)"
  PRE_INSTALL_ENABLED["$service_name"]="${PRE_INSTALL_ENABLED[$service_name]:-not-found}"
  PRE_INSTALL_ACTIVE["$service_name"]="${PRE_INSTALL_ACTIVE[$service_name]:-inactive}"
done

# 安装系统依赖（含可选的 nginx/certbot）。此时完整文件/数据库快照尚未建立，
# 因此 APT 任一步骤失败时，只恢复本次可能触及服务的安装前状态，不清理已安装软件包。
apt_packages=(ca-certificates curl git build-essential golang-go sqlite3 libcap2-bin openssl python3 gzip)
if [[ -n "$S5M_DOMAIN" ]]; then apt_packages+=(nginx certbot python3-certbot-nginx); fi
if installer_apt_with_service_rollback "${PRE_INSTALL_SERVICES[@]}" apt-get update -qq; then
  :
else
  apt_status=$?
  echo "❌ apt-get update 失败，请检查网络或 apt 源配置（退出码：$apt_status）" >&2
  exit "$apt_status"
fi
if installer_apt_with_service_rollback "${PRE_INSTALL_SERVICES[@]}" apt-get install -y -qq "${apt_packages[@]}" > /dev/null; then
  :
else
  apt_status=$?
  echo "❌ apt-get install 失败：${apt_packages[*]}（退出码：$apt_status）" >&2
  exit "$apt_status"
fi

# 判断 S5M 后端监听端口
PORT_TO_USE=""
if [[ -n "$S5M_DOMAIN" ]]; then
  # HTTPS 模式下固定走 127.0.0.1:8080
  PORT_TO_USE=8080
elif [[ -r "$ENV_FILE" ]]; then
  # 无域名但已有 env：沿用原 S5M_ADDR 端口
  EXISTING_ADDR="$(sed -n 's/^S5M_ADDR=//p' "$ENV_FILE" | tail -n1)"
  if [[ "$EXISTING_ADDR" =~ :([0-9]+)$ ]]; then PORT_TO_USE="${BASH_REMATCH[1]}"; fi
fi
if [[ -z "$PORT_TO_USE" ]]; then
  if command -v nginx >/dev/null 2>&1 && systemctl is-active --quiet nginx 2>/dev/null; then
    PORT_TO_USE=8080
  else
    PORT_TO_USE=80
  fi
fi

# 端口冲突检测，识别占用进程
if ss -lntp 2>/dev/null | grep -Eq "[:.]${PORT_TO_USE}[[:space:]]"; then
    echo "⚠️ S5M 后端端口 ${PORT_TO_USE} 已被占用，正在识别进程..."
    OLD_PID="$(ss -lntp 2>/dev/null | grep -E "[:.]${PORT_TO_USE}[[:space:]]" | grep -oP 'pid=\K[0-9]+' | head -n1 || true)"
    OLD_CMD="$(ps -p "$OLD_PID" -o comm= 2>/dev/null || true)"
    if [[ "$OLD_CMD" == *"S5M-Server"* ]]; then
        echo "ℹ️ 检测到现有 S5M-Server（PID: $OLD_PID），保留进程，不强制停止。"
    elif [[ "$OLD_CMD" == *"nginx"* && "$PORT_TO_USE" == "80" ]]; then
        echo "ℹ️ 端口 80 是现有 Nginx 的公共入口；不将其误判为 S5M 后端冲突。"
    else
        echo "❌ S5M 后端端口 ${PORT_TO_USE} 被其他程序 ($OLD_CMD, PID: ${OLD_PID:-未知}) 占用！" >&2
        echo "为避免中断现有服务，安装器停止操作；请先确认后端端口配置。" >&2
        exit 1
    fi
fi
