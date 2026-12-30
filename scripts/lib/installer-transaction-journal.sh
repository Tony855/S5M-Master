#!/usr/bin/env bash
# Durable fail-closed transaction journal for the native S5M-Server installer.
# This first layer detects interrupted transactions; it does not yet auto-recover.

s5m_journal_root() {
  printf '%s\n' "${S5M_INSTALLER_STATE_DIR:-/var/lib/s5m-server-installer/transactions}"
}

_s5m_journal_sync_path() {
  local path="$1"
  sync -f "$path"
}

_s5m_journal_atomic_write() {
  local path="$1" value="$2" directory temporary
  directory="$(dirname "$path")"
  temporary="$directory/.journal-write.$$-$RANDOM"
  (umask 077; printf '%s\n' "$value" > "$temporary") || return 1
  chmod 0600 "$temporary" || { rm -f -- "$temporary"; return 1; }
  _s5m_journal_sync_path "$temporary" || { rm -f -- "$temporary"; return 1; }
  mv -f -- "$temporary" "$path" || { rm -f -- "$temporary"; return 1; }
  _s5m_journal_sync_path "$directory"
}

s5m_journal_get_status() {
  [[ -n "${S5M_INSTALLER_TRANSACTION_DIR:-}" && -f "$S5M_INSTALLER_TRANSACTION_DIR/status" ]] || return 1
  cat -- "$S5M_INSTALLER_TRANSACTION_DIR/status"
}

s5m_journal_set_status() {
  local status="$1"
  case "$status" in
    active|committed|rolled_back|manual_intervention_required) ;;
    *) echo "Invalid installer journal status: $status" >&2; return 2 ;;
  esac
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/status" "$status" || return 1
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/updated_at" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
}

s5m_journal_write_snapshot() {
  local name="$1" value="$2" snapshot_dir
  [[ "$name" =~ ^[a-z][a-z0-9_-]{0,63}$ ]] || { echo "Invalid installer snapshot name." >&2; return 2; }
  snapshot_dir="$S5M_INSTALLER_TRANSACTION_DIR/preflight"
  install -d -m 0700 "$snapshot_dir" || return 1
  _s5m_journal_atomic_write "$snapshot_dir/$name" "$value"
}

s5m_journal_set_phase() {
  local phase="$1"
  [[ "$phase" =~ ^[a-z][a-z0-9_]{0,63}$ ]] || { echo "Invalid installer journal phase." >&2; return 2; }
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/phase" "$phase" || return 1
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/updated_at" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
}

s5m_journal_begin() {
  local root base entry status phase transaction_id
  root="$(s5m_journal_root)"
  base="$(dirname "$root")"
  if [[ -L "$base" || -L "$root" ]]; then
    echo "❌ 安装事务日志目录不能是符号链接：$root" >&2
    return 1
  fi
  install -d -m 0700 "$base" "$root" || return 1
  chmod 0700 "$base" "$root" || return 1

  for entry in "$root"/*; do
    [[ -d "$entry" ]] || continue
    [[ ! -L "$entry" ]] || { echo "❌ 发现符号链接事务目录，拒绝继续：$entry" >&2; return 1; }
    status=""
    phase=""
    [[ -f "$entry/status" ]] && status="$(cat -- "$entry/status")"
    [[ -f "$entry/phase" ]] && phase="$(cat -- "$entry/phase")"
    case "$status" in
      committed|rolled_back) continue ;;
      *)
        transaction_id="${entry##*/}"
        echo "❌ 检测到未完成或状态不可信的安装事务，已阻止启动新安装。" >&2
        echo "   事务 ID：$transaction_id" >&2
        echo "   状态：${status:-缺失/损坏}；阶段：${phase:-未知}" >&2
        echo "   事务证据保留于：$entry" >&2
        echo "   当前版本仅提供崩溃事务检测与 fail-closed 门禁，尚不支持自动恢复；请先完成核查。" >&2
        return 1
        ;;
    esac
  done

  transaction_id="$(date -u +%Y%m%dT%H%M%SZ)-$$-$RANDOM"
  S5M_INSTALLER_TRANSACTION_DIR="$root/$transaction_id"
  if ! mkdir -m 0700 -- "$S5M_INSTALLER_TRANSACTION_DIR"; then
    echo "❌ 无法创建安装事务日志目录。" >&2
    return 1
  fi
  export S5M_INSTALLER_TRANSACTION_DIR
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/transaction_id" "$transaction_id" || return 1
  _s5m_journal_atomic_write "$S5M_INSTALLER_TRANSACTION_DIR/created_at" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" || return 1
  s5m_journal_set_status active || return 1
  s5m_journal_set_phase created || return 1
  echo "ℹ️ 安装事务日志：$S5M_INSTALLER_TRANSACTION_DIR"
}
