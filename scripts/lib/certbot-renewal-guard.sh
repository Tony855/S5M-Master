#!/usr/bin/env bash
# Stop timer-triggered renewals and wait for an already-running Certbot job.
# Never kill an in-flight renewal: abort the installer if it cannot quiesce.
s5m_pause_certbot_renewal() {
  local timeout_seconds="${1:-120}"
  local elapsed state

  if [[ ! "$timeout_seconds" =~ ^[1-9][0-9]*$ ]]; then
    echo "❌ Certbot 续期等待时限必须是正整数。" >&2
    return 2
  fi

  if ! systemctl stop certbot.timer; then
    echo "❌ 无法暂停 Certbot 自动续期定时器。" >&2
    return 1
  fi
  if systemctl is-active --quiet certbot.timer; then
    echo "❌ Certbot 自动续期定时器停止后仍处于活动状态。" >&2
    return 1
  fi

  for ((elapsed = 0; elapsed < timeout_seconds; elapsed++)); do
    if ! state="$(systemctl show --property=ActiveState --value certbot.service 2>/dev/null)"; then
      echo "❌ 无法确认 Certbot 正在运行的续期服务状态。" >&2
      return 1
    fi
    case "$state" in
      inactive|failed)
        return 0
        ;;
      active|activating|deactivating)
        sleep 1
        ;;
      *)
        echo "❌ Certbot 续期服务状态不明确：${state:-unknown}。" >&2
        return 1
        ;;
    esac
  done

  if ! state="$(systemctl show --property=ActiveState --value certbot.service 2>/dev/null)"; then
    echo "❌ 等待结束后仍无法确认 Certbot 续期服务状态。" >&2
    return 1
  fi
  case "$state" in
    inactive|failed) return 0 ;;
    *)
      echo "❌ Certbot 续期任务在 ${timeout_seconds} 秒内未结束（当前状态：${state:-unknown}）；安装已中止。" >&2
      return 1
      ;;
  esac
}
