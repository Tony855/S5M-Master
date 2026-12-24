#!/usr/bin/env bash
# Shared runtime integration for Linux Docker Agent Host isolation.
# shellcheck shell=bash

# Units paused for the container publication transition. Restore only units
# that were active before deployment; successful reconcile clears this list.
S5M_HOST_ISOLATION_PAUSED_UNITS=()

s5m_host_isolation_restore_monitors() {
  local unit failed=0 idx
  local -a pending=()
  command -v systemctl >/dev/null 2>&1 || return 1
  for ((idx=${#S5M_HOST_ISOLATION_PAUSED_UNITS[@]}-1; idx>=0; idx--)); do
    unit="${S5M_HOST_ISOLATION_PAUSED_UNITS[$idx]}"
    if ! systemctl start "$unit" || ! systemctl is-active --quiet "$unit"; then
      echo "[S5M-Agent][ERROR] 无法恢复部署前处于 active 的 Host 监控单元：$unit" >&2
      pending+=("$unit")
      failed=1
    fi
  done
  S5M_HOST_ISOLATION_PAUSED_UNITS=("${pending[@]}")
  return "$failed"
}
s5m_host_isolation_bootstrap_assets() {
  local root="$1" ref="${S5M_SCRIPT_REF:-main}" relative target tmp url
  [[ "$ref" == "main" || "$ref" =~ ^([0-9a-fA-F]{40}|v[0-9]+\.[0-9]+\.[0-9]+)$ ]] || { echo "[S5M-Agent][ERROR] S5M_SCRIPT_REF 格式无效" >&2; return 1; }
  command -v curl >/dev/null 2>&1 || { echo "[S5M-Agent][ERROR] 缺少 curl，无法安装 Host 隔离组件" >&2; return 1; }
  command -v python3 >/dev/null 2>&1 || { echo "[S5M-Agent][ERROR] 缺少 python3，无法安装 Host 隔离组件" >&2; return 1; }
  local -a assets=("scripts/lib/linux-docker-host-isolation.py" "scripts/lib/s5m-agent-host-isolation-events.py" "scripts/lib/s5m-agent-host-isolation-deploy.py" "scripts/lib/install-s5m-agent-host-isolation.py" "scripts/lib/s5m-agent-host-isolation-executor.py" "scripts/systemd/s5m-agent-host-isolation-executor.service" "scripts/systemd/s5m-agent-host-isolation-events.service" "scripts/systemd/s5m-agent-host-isolation-reconcile.service" "scripts/systemd/s5m-agent-host-isolation-reconcile.timer" "scripts/systemd/s5m-agent-host-isolation-boot-guard.service")
  for relative in "${assets[@]}"; do
    target="$root/${relative#scripts/}"
    install -d -m 0755 -- "$(dirname -- "$target")" || return 1
    [[ ! -L "$target" && ( ! -e "$target" || -f "$target" ) ]] || { echo "[S5M-Agent][ERROR] Host 隔离组件路径不安全：$target" >&2; return 1; }
    tmp="$(mktemp "$(dirname -- "$target")/.s5m-host-asset.XXXXXX")" || return 1
    url="https://raw.githubusercontent.com/Tony855/S5M-Master/$ref/$relative"
    if ! declare -F s5m_fetch_verified_asset >/dev/null || ! s5m_fetch_verified_asset "$relative" "$tmp"; then rm -f -- "$tmp"; echo "[S5M-Agent][ERROR] Host 隔离组件下载或 Git Blob 验证失败：$relative" >&2; return 1; fi
    if [[ "$target" == *.py ]]; then
      if ! python3 -c 'import pathlib,sys; compile(pathlib.Path(sys.argv[1]).read_text(encoding="utf-8"),sys.argv[1],"exec")' "$tmp"; then rm -f -- "$tmp"; echo "[S5M-Agent][ERROR] Host 隔离 Python 组件语法校验失败：$relative" >&2; return 1; fi
      chmod 0755 "$tmp"
    else chmod 0644 "$tmp"; fi
    mv -f -- "$tmp" "$target" || { rm -f -- "$tmp"; return 1; }
  done
  S5M_HOST_ISOLATION_ROOT="$root"
}
s5m_host_isolation_wait_for_executor_socket() {
  local socket="/run/s5m-agent-host-isolation/control/control.sock" attempt
  # Type=simple becomes active before Python necessarily finishes binding.
  # Wait briefly for the socket instead of treating process activation as readiness.
  for ((attempt=0; attempt<50; attempt++)); do
    if [[ -L "$socket" ]]; then
      echo "[S5M-Agent][ERROR] Host executor socket 路径变成符号链接，拒绝使用" >&2
      return 1
    fi
    [[ -S "$socket" ]] && return 0
    sleep 0.1
  done
  echo "[S5M-Agent][ERROR] Host executor 未能在 5 秒内创建 Unix socket" >&2
  return 1
}
s5m_host_isolation_prepare() {
  local image="$1" container="$2" bindings_file="$3"; shift 3
  local root="${S5M_HOST_ISOLATION_ROOT:-}" env_tmp unit
  # Keep parsing the caller's Docker publication arguments for contract safety,
  # but never install a pre-start firewall guard during ordinary deployment.
  while (($#)); do
    [[ "$1" == "--publish" && $# -ge 2 ]] || {
      echo "[S5M-Agent][ERROR] 无效的 Docker 端口映射参数" >&2
      return 1
    }
    shift 2
  done
  case "$image" in
    ghcr.io/tony855/s5m-agent-routeros:*)
      echo "[S5M-Agent] RouterOS 镜像：跳过 Linux Host isolation executor"
      S5M_HOST_ISOLATION_ACTIVE=0
      return 0
      ;;
    ghcr.io/tony855/s5m-agent:*) ;;
    *)
      echo "[S5M-Agent][ERROR] Host isolation 拒绝不支持的镜像：$image" >&2
      return 1
      ;;
  esac
  [[ -n "$root" && -d "$root/lib" ]] || {
    echo "[S5M-Agent][ERROR] Host isolation 组件尚未初始化" >&2
    return 1
  }
  [[ "$container" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$ ]] || {
    echo "[S5M-Agent][ERROR] 自定义容器名不符合安全格式" >&2
    return 1
  }

  # Install the fixed root executor and its controller files, but do not apply
  # a firewall policy, create a publication guard, or start reconcile monitors.
  # Host Isolation remains off until an administrator enables it in Master.
  python3 "$root/lib/install-s5m-agent-host-isolation.py" --image "$image" --source-dir "$root" --no-systemd || return 1
  install -d -m 0700 /run/s5m-agent-host-isolation || return 1
  install -d -m 0700 /etc/s5m-agent || return 1
  env_tmp="$(mktemp /etc/s5m-agent/.host-isolation-env.XXXXXX)" || return 1
  if ! printf 'S5M_AGENT_CONTAINER=%s\n' "$container" > "$env_tmp" ||
     ! chmod 0600 "$env_tmp" ||
     ! mv -f -- "$env_tmp" /etc/s5m-agent/host-isolation.env; then
    rm -f -- "$env_tmp"
    echo "[S5M-Agent][ERROR] 无法持久化 Host executor 容器身份" >&2
    return 1
  fi
  systemctl daemon-reload || return 1
  systemctl enable --now s5m-agent-host-isolation-executor.service || {
    echo "[S5M-Agent][ERROR] Host policy executor 启动失败" >&2
    return 1
  }
  systemctl restart s5m-agent-host-isolation-executor.service || return 1
  systemctl is-active --quiet s5m-agent-host-isolation-executor.service || {
    echo "[S5M-Agent][ERROR] Host policy executor 未处于 active 状态" >&2
    return 1
  }
  s5m_host_isolation_wait_for_executor_socket || return 1

  # Existing explicitly enabled policies keep their own event/timer/boot-guard
  # lifecycle. Updating the executor's container identity must not turn them on
  # for a fresh Agent or silently remove an administrator's existing policy.
  if systemctl is-active --quiet s5m-agent-host-isolation-events.service; then
    systemctl restart s5m-agent-host-isolation-events.service || return 1
  fi
  S5M_HOST_ISOLATION_ACTIVE=0
  echo "[S5M-Agent] Host Isolation 默认关闭；仅主控端管理员主动启用且配置非空白名单后才会应用"
}

s5m_host_isolation_reconcile() {
  # Firewall policy activation is driven only by an authenticated Master
  # host_isolation.apply command. Ordinary install/update must not apply it.
  return 0
}
