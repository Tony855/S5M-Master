#!/usr/bin/env bash
# Keep the first-install administrator secret recoverable without resetting it
# during later upgrades. The caller provides set_env_value() from 30-runtime.sh.
ensure_admin_credentials() {
  local env_file="$1"
  local credentials_file="$2"
  local admin_user admin_pass tmp_file

  if [[ ! -f "$env_file" || ! -r "$env_file" ]]; then
    echo "❌ 管理员凭据环境文件不可读取：$env_file" >&2
    return 1
  fi

  admin_user="$(awk -F= '$1 == "S5M_ADMIN_USER" { sub(/^[^=]*=/, ""); value=$0 } END { print value }' "$env_file")"
  if [[ -z "$admin_user" ]]; then
    admin_user="admin"
    set_env_value S5M_ADMIN_USER "$admin_user"
  fi

  admin_pass="$(awk -F= '$1 == "S5M_ADMIN_PASSWORD" { sub(/^[^=]*=/, ""); value=$0 } END { print value }' "$env_file")"
  if [[ -z "$admin_pass" ]]; then
    admin_pass="$(openssl rand -hex 24)"
    set_env_value S5M_ADMIN_PASSWORD "$admin_pass"
  fi

  # Write atomically and replace symlinks rather than following them.
  install -d -m 0700 "$(dirname "$credentials_file")"
  tmp_file="$(mktemp "${credentials_file}.XXXXXX")"
  if ! {
    printf '用户名: %s\n密码: %s\n' "$admin_user" "$admin_pass" >"$tmp_file" &&
      chmod 0600 "$tmp_file" &&
      mv -f -- "$tmp_file" "$credentials_file"
  }; then
    rm -f -- "$tmp_file"
    echo "❌ 管理员凭据文件写入失败：$credentials_file" >&2
    return 1
  fi
  chmod 0600 "$credentials_file"
}
