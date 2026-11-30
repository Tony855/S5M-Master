#!/usr/bin/env bash
# Helpers for restoring only the systemd units an installer may touch before
# its full filesystem/database rollback snapshot is ready.

installer_restore_preinstall_services() {
  local service_name enabled_state active_state current_active
  systemctl daemon-reload >/dev/null 2>&1 || true

  for service_name in "$@"; do
    enabled_state="${PRE_INSTALL_ENABLED[$service_name]:-not-found}"
    active_state="${PRE_INSTALL_ACTIVE[$service_name]:-inactive}"

    case "$enabled_state" in
      enabled|enabled-runtime)
        systemctl unmask "$service_name" >/dev/null 2>&1 || true
        if [[ "$enabled_state" == "enabled-runtime" ]]; then
          systemctl enable --runtime "$service_name" >/dev/null 2>&1 || true
        else
          systemctl enable "$service_name" >/dev/null 2>&1 || true
        fi
        ;;
      disabled)
        systemctl unmask "$service_name" >/dev/null 2>&1 || true
        systemctl disable "$service_name" >/dev/null 2>&1 || true
        ;;
      masked)
        systemctl mask "$service_name" >/dev/null 2>&1 || true
        ;;
      masked-runtime)
        systemctl mask --runtime "$service_name" >/dev/null 2>&1 || true
        ;;
      not-found)
        # A package may have introduced this unit during a partial install.
        # Disable only this named unit; do not remove its package or unit file.
        systemctl disable "$service_name" >/dev/null 2>&1 || true
        ;;
      static|indirect|generated|transient|alias|linked|linked-runtime|"")
        # These unit-file states are not safely enable/disable reversible here.
        ;;
      *)
        echo "⚠️ 无法识别 $service_name 的安装前 enabled 状态：$enabled_state；保留现状。" >&2
        ;;
    esac

    current_active="$(systemctl is-active "$service_name" 2>/dev/null || true)"
    if [[ "$active_state" == "active" ]]; then
      if [[ "$current_active" != "active" ]]; then
        systemctl start "$service_name" >/dev/null 2>&1 || echo "⚠️ 无法恢复 $service_name 的 active 状态。" >&2
      fi
    elif [[ "$active_state" == "inactive" || -z "$active_state" ]]; then
      if [[ "$current_active" == "active" || "$current_active" == "activating" ]]; then
        systemctl stop "$service_name" >/dev/null 2>&1 || echo "⚠️ 无法恢复 $service_name 的 inactive 状态。" >&2
      fi
    else
      echo "⚠️ 无法识别 $service_name 的安装前 active 状态：$active_state；不主动停止服务。" >&2
    fi
  done
}

installer_apt_with_service_rollback() {
  local service_name
  local -a affected_services=()
  while [[ "$#" -gt 0 && "$1" != "apt-get" ]]; do
    affected_services+=("$1")
    shift
  done
  if [[ "$#" -eq 0 ]]; then
    echo "installer_apt_with_service_rollback: missing apt command" >&2
    return 2
  fi

  if "$@"; then
    return 0
  else
    local apt_status=$?
    echo "⚠️ APT 操作失败，正在恢复安装前的 systemd 服务状态（不卸载软件包）..." >&2
    installer_restore_preinstall_services "${affected_services[@]}"
    return "$apt_status"
  fi
}
