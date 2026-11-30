# shellcheck shell=bash
# S5M-Master installer phase 3: 03-mihomo.sh
# Sourced by scripts/install.sh in a single strict-mode shell.
# 确保主控 Mihomo 存在；已存在的正常版本直接复用
MIHOMO_DIR="/opt/mihomo"
MIHOMO_BIN="$MIHOMO_DIR/mihomo"
ensure_mihomo() {
  if [[ -e "$MIHOMO_BIN" ]]; then
    if [[ -x "$MIHOMO_BIN" ]] && "$MIHOMO_BIN" -v >/tmp/s5m-mihomo-version.txt 2>&1; then
      echo "✅ 检测到主控 Mihomo 已安装：$(head -n 1 /tmp/s5m-mihomo-version.txt)"
      echo "   按要求跳过内核下载与替换。"
      return 0
    fi
    echo "❌ 检测到 $MIHOMO_BIN 已存在，但无法成功执行版本检查。" >&2
    echo "   为避免覆盖现有内核，安装器不会自动替换；请先检查文件和权限。" >&2
    return 1
  fi

  local arch asset_url release_tag tmpdir archive candidate
  # 识别 CPU 架构
  case "$(uname -m)" in
    x86_64|amd64) arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    *)
      echo "❌ 当前架构 $(uname -m) 暂不支持自动安装 Mihomo（仅支持 amd64/arm64）。" >&2
      return 1
      ;;
  esac

  echo "ℹ️ 未检测到主控 Mihomo，正在查询 GitHub 最新稳定版..."
  # 拉取 GitHub 最新 release 信息
  local release_json
  release_json="$(curl -fsSL --retry 3 --connect-timeout 10 --max-time 60 \
    -H 'Accept: application/vnd.github+json' \
    -H 'X-GitHub-Api-Version: 2022-11-28' \
    https://api.github.com/repos/MetaCubeX/mihomo/releases/latest)" || {
      echo "❌ 无法读取 Mihomo 最新稳定版发布信息。" >&2
      return 1
    }

  # 按发行标签严格匹配资产名，不猜测；先初始化变量以兼容 set -u。
  # 由独立解析器统一处理 JSON 校验、资产匹配和错误诊断，避免失败后再次解析异常响应。
  local release_info
  if ! release_info="$(python3 "$ROOT/scripts/parse-mihomo-release.py" "$arch" <<<"$release_json")"; then
    echo "❌ Mihomo Release 响应无法解析或没有唯一匹配的官方 Linux/$arch 资产。" >&2
    return 1
  fi
  IFS=$'\t' read -r release_tag asset_url <<<"$release_info"
  if [[ -z "$release_tag" || -z "$asset_url" ]]; then
    echo "❌ Mihomo Release 解析结果不完整，拒绝继续安装。" >&2
    return 1
  fi

  tmpdir="$(mktemp -d)"
  trap 'rm -rf "${tmpdir:-}"' RETURN
  archive="$tmpdir/mihomo.gz"
  candidate="$tmpdir/mihomo"
  echo "⬇️ 正在下载 Mihomo $release_tag（linux/$arch）..."
  if ! curl -fL --retry 3 --connect-timeout 10 --max-time 180 "$asset_url" -o "$archive"; then
    echo "❌ Mihomo 下载失败。" >&2
    return 1
  fi
  # 校验并解压
  if ! gzip -t "$archive" || ! gzip -dc "$archive" > "$candidate"; then
    echo "❌ Mihomo 压缩包校验或解压失败。" >&2
    return 1
  fi
  chmod 0755 "$candidate"
  # 试运行确认可执行
  if ! "$candidate" -v >/tmp/s5m-mihomo-candidate-version.txt 2>&1; then
    echo "❌ 下载的 Mihomo 二进制无法运行，拒绝安装。" >&2
    cat /tmp/s5m-mihomo-candidate-version.txt >&2 || true
    return 1
  fi

  install -d -o root -g root -m 0755 "$MIHOMO_DIR"
  install -o root -g root -m 0755 "$candidate" "$MIHOMO_BIN"
  if ! "$MIHOMO_BIN" -v >/tmp/s5m-mihomo-version.txt 2>&1; then
    echo "❌ Mihomo 安装后版本检查失败。" >&2
    rm -f "$MIHOMO_BIN"
    return 1
  fi
  echo "✅ 已安装主控 Mihomo：$(head -n 1 /tmp/s5m-mihomo-version.txt)"
}
# Mihomo 安装延后到完整快照建立并启用错误回滚后执行。
