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
  local root="${S5M_HOST_ISOLATION_ROOT:-}"
  local -a publish_args=()
  S5M_HOST_ISOLATION_ACTIVE=0
  case "$image" in
    ghcr.io/tony855/s5m-agent-routeros:*) echo "[S5M-Agent] RouterOS 镜像：跳过 Linux Host firewall controller"; return 0 ;;
    ghcr.io/tony855/s5m-agent:*) ;;
    *) echo "[S5M-Agent][ERROR] Host 隔离拒绝不支持的镜像：$image" >&2; return 1 ;;
  esac
  [[ -n "$root" && -d "$root/lib" ]] || { echo "[S5M-Agent][ERROR] Host 隔离组件尚未初始化" >&2; return 1; }
  while (($#)); do
    [[ "$1" == "--publish" && $# -ge 2 ]] || { echo "[S5M-Agent][ERROR] 无效的 Host 端口映射参数" >&2; return 1; }
    publish_args+=(--publish "$2"); shift 2
  done
  python3 "$root/lib/install-s5m-agent-host-isolation.py" --image "$image" --source-dir "$root" --no-systemd || return 1
  # systemd applies ReadWritePaths before ExecStart; create its allowed runtime
  # root first, otherwise the executor cannot start and therefore cannot bind
  # the control socket that the pre-start guard verifies below.
  install -d -m 0700 /run/s5m-agent-host-isolation || return 1
  systemctl daemon-reload || { echo "[S5M-Agent][ERROR] Host executor systemd daemon-reload 失败" >&2; return 1; }
  systemctl enable --now s5m-agent-host-isolation-executor.service || { echo "[S5M-Agent][ERROR] Host policy executor 启动失败；拒绝启动 Agent 容器" >&2; return 1; }
  systemctl is-active --quiet s5m-agent-host-isolation-executor.service || { echo "[S5M-Agent][ERROR] Host policy executor 未处于 active 状态" >&2; return 1; }
  s5m_host_isolation_wait_for_executor_socket || return 1
  command -v systemctl >/dev/null 2>&1 || { echo "[S5M-Agent][ERROR] 缺少 systemctl，无法安全暂停 Host reconcile" >&2; return 1; }
  local unit
  for unit in s5m-agent-host-isolation-reconcile.timer s5m-agent-host-isolation-events.service s5m-agent-host-isolation-reconcile.service; do
    if systemctl is-active --quiet "$unit"; then
      S5M_HOST_ISOLATION_PAUSED_UNITS+=("$unit")
      systemctl stop "$unit" || { echo "[S5M-Agent][ERROR] 无法暂停 Host reconcile 单元：$unit" >&2; s5m_host_isolation_restore_monitors || true; return 1; }
      if systemctl is-active --quiet "$unit"; then
        echo "[S5M-Agent][ERROR] Host reconcile 单元仍在运行：$unit" >&2
        s5m_host_isolation_restore_monitors || true
        return 1
      fi
    fi
  done
  python3 "$root/lib/s5m-agent-host-isolation-deploy.py" --container "$container" --output "$bindings_file" "${publish_args[@]}" || return 1
  [[ "$container" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]] || {
    echo "[S5M-Agent][ERROR] 自定义容器名不符合安全格式，拒绝配置 Host reconcile" >&2
    return 1
  }
  local env_tmp
  env_tmp="$(mktemp /etc/s5m-agent/.host-isolation-env.XXXXXX)" || return 1
  if ! printf 'S5M_AGENT_CONTAINER=%s\n' "$container" > "$env_tmp" ||
     ! chmod 0600 "$env_tmp" ||
     ! mv -f -- "$env_tmp" /etc/s5m-agent/host-isolation.env; then
    rm -f -- "$env_tmp"
    echo "[S5M-Agent][ERROR] 无法持久化自定义容器名；旧容器保持不动" >&2
    return 1
  fi
  systemctl restart s5m-agent-host-isolation-executor.service || { echo "[S5M-Agent][ERROR] 无法将 Host executor 切换到当前 Agent 容器身份" >&2; return 1; }
  systemctl is-active --quiet s5m-agent-host-isolation-executor.service || { echo "[S5M-Agent][ERROR] Host executor 重启后未处于 active 状态" >&2; return 1; }
  s5m_host_isolation_wait_for_executor_socket || { echo "[S5M-Agent][ERROR] Host executor socket 重建验证失败" >&2; return 1; }
  if python3 - "$bindings_file" <<'PY'
import json,sys
with open(sys.argv[1],encoding="utf-8") as stream: value=json.load(stream)
raise SystemExit(0 if value.get("bindings") else 1)
PY
  then
    python3 "$root/lib/linux-docker-host-isolation.py" --apply-prestart --bindings-file "$bindings_file" || return 1
    install -d -m 0700 /var/lib/s5m-agent-host-isolation || return 1
    local persisted_tmp
    persisted_tmp="$(mktemp /var/lib/s5m-agent-host-isolation/.published-bindings.XXXXXX)" || return 1
    if ! install -m 0600 -- "$bindings_file" "$persisted_tmp" || ! mv -f -- "$persisted_tmp" /var/lib/s5m-agent-host-isolation/published-bindings.json; then
      rm -f -- "$persisted_tmp"
      echo "[S5M-Agent][ERROR] 无法持久化 Docker publication bindings；旧容器保持不动" >&2
      return 1
    fi
    systemctl daemon-reload || return 1
    systemctl enable --now s5m-agent-host-isolation-boot-guard.service || {
      echo "[S5M-Agent][ERROR] 无法启用 Docker 启动前 Host guard；旧容器保持不动" >&2
      return 1
    }
  else echo "[S5M-Agent] 当前无旧/新发布端口，跳过 pre-start publication guard"; fi
  S5M_HOST_ISOLATION_ACTIVE=1
  echo "[S5M-Agent] Linux Docker Host pre-start publication guard 已验证"
}
s5m_host_isolation_reconcile() {
  local container="$1" root="${S5M_HOST_ISOLATION_ROOT:-}"
  [[ "${S5M_HOST_ISOLATION_ACTIVE:-0}" == "1" ]] || return 0
  python3 "$root/lib/linux-docker-host-isolation.py" --apply --container "$container" || { echo "[S5M-Agent][ERROR] Host 动态规则接管失败；保留 pre-start guard，不允许将部署标记为成功" >&2; return 1; }
  local current_bindings persisted_current
  install -d -m 0700 /run/s5m-agent-host-isolation || {
    echo "[S5M-Agent][ERROR] 无法创建 Host isolation runtime 临时目录；保留 pre-start guard" >&2
    return 1
  }
  current_bindings="$(mktemp /run/s5m-agent-host-isolation/.current-bindings.XXXXXX)" || return 1
  persisted_current="$(mktemp /var/lib/s5m-agent-host-isolation/.published-bindings.XXXXXX)" || { rm -f -- "$current_bindings"; return 1; }
  if ! python3 "$root/lib/s5m-agent-host-isolation-deploy.py" --container "$container" --output "$current_bindings"; then
    rm -f -- "$current_bindings" "$persisted_current"
    echo "[S5M-Agent][ERROR] 无法读取当前容器发布端口；保留之前更严格的持久化保护" >&2
    return 1
  fi
  if python3 - "$current_bindings" <<'PY'
import json,sys
with open(sys.argv[1],encoding="utf-8") as stream: value=json.load(stream)
raise SystemExit(0 if value.get("bindings") else 1)
PY
  then
    if ! install -m 0600 -- "$current_bindings" "$persisted_current" ||
       ! mv -f -- "$persisted_current" /var/lib/s5m-agent-host-isolation/published-bindings.json; then
      rm -f -- "$current_bindings" "$persisted_current"
      echo "[S5M-Agent][ERROR] 无法收敛开机保护绑定；保留之前更严格的持久化保护" >&2
      return 1
    fi
    systemctl enable --now s5m-agent-host-isolation-boot-guard.service || {
      rm -f -- "$current_bindings" "$persisted_current"
      echo "[S5M-Agent][ERROR] 更新后的 Docker 启动保护无法验证" >&2
      return 1
    }
  else
    rm -f -- /var/lib/s5m-agent-host-isolation/published-bindings.json "$persisted_current"
    systemctl disable --now s5m-agent-host-isolation-boot-guard.service || {
      rm -f -- "$current_bindings"
      echo "[S5M-Agent][ERROR] 无发布端口但无法停用旧 boot guard；拒绝标记部署成功" >&2
      return 1
    }
  fi
  rm -f -- "$current_bindings"
  systemctl daemon-reload || { echo "[S5M-Agent][ERROR] systemd daemon-reload 失败；Host 动态规则仍已应用" >&2; return 1; }
  systemctl enable --now s5m-agent-host-isolation-events.service || { echo "[S5M-Agent][ERROR] Host Docker events watcher 启动失败；Host 动态规则仍已应用" >&2; return 1; }
  systemctl enable --now s5m-agent-host-isolation-reconcile.timer || { echo "[S5M-Agent][ERROR] Host reconcile timer 启动失败；Host 动态规则仍已应用" >&2; return 1; }
  python3 "$root/lib/linux-docker-host-isolation.py" --write-evidence --container "$container" || {
    echo "[S5M-Agent][ERROR] 独立 linux-docker-host evidence 不完整；部署不得标记为安全或成功" >&2
    return 1
  }
  S5M_HOST_ISOLATION_PAUSED_UNITS=()
  echo "[S5M-Agent] Linux Docker Host 动态规则、独立 evidence 及监控服务验证通过"
}
