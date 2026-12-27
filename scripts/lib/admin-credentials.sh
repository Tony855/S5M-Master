#!/usr/bin/env bash
# Bootstrap administrator credentials only when the target database has no users.
# Existing databases own their authentication state; never synthesize or overwrite
# a recovery password from an installer environment variable during upgrades.
ensure_admin_credentials() {
  local env_file="$1"
  local credentials_file="$2"
  local database_url="$3"
  local admin_user admin_pass users_table_exists admin_exists tmp_file database_state

  if [[ ! -f "$env_file" || ! -r "$env_file" ]]; then
    echo "❌ 管理员凭据环境文件不可读取：$env_file" >&2
    return 1
  fi
  if [[ -z "$database_url" ]]; then
    echo "❌ 数据库连接地址为空，无法确认是否需要初始化管理员账户。" >&2
    return 1
  fi

  admin_user="$(python3 - "$env_file" "S5M_ADMIN_USER" <<'PY'
import pathlib, shlex, sys
path, key = pathlib.Path(sys.argv[1]), sys.argv[2]
value = ""
for line in path.read_text(encoding="utf-8").splitlines():
    if line.startswith(key + "="):
        raw = line.split("=", 1)[1].strip()
        if not raw:
            value = ""
            continue
        parsed = shlex.split(raw, comments=False, posix=True)
        if len(parsed) != 1:
            raise SystemExit("invalid environment value for " + key)
        value = parsed[0]
print(value)
PY
)" || {
    echo "❌ 无法安全读取管理员用户名。" >&2
    return 1
  }
  admin_pass="$(python3 - "$env_file" "S5M_ADMIN_PASSWORD" <<'PY'
import pathlib, shlex, sys
path, key = pathlib.Path(sys.argv[1]), sys.argv[2]
value = ""
for line in path.read_text(encoding="utf-8").splitlines():
    if line.startswith(key + "="):
        raw = line.split("=", 1)[1].strip()
        if not raw:
            value = ""
            continue
        parsed = shlex.split(raw, comments=False, posix=True)
        if len(parsed) != 1:
            raise SystemExit("invalid environment value for " + key)
        value = parsed[0]
print(value)
PY
)" || {
    echo "❌ 无法安全读取管理员密码配置。" >&2
    return 1
  }

  # Never place a credential-bearing PostgreSQL URI in psql argv. Move
  # the decoded password into a short-lived, owner-only PGPASSFILE and invoke
  # psql with a sanitized URI. The subshell trap removes the secret file on
  # success, query failure, or interruption.
  if ! database_state="$(
    set -Eeuo pipefail
    pgpass_file="$(mktemp "${TMPDIR:-/tmp}/s5m-admin-pgpass.XXXXXX")"
    chmod 0600 "$pgpass_file"
    trap 'rm -f -- "$pgpass_file"' EXIT
    safe_database_url="$(python3 -c '
import pathlib, sys
from urllib.parse import unquote, urlsplit, urlunsplit

raw = sys.stdin.read().strip()
try:
    parsed = urlsplit(raw)
    host = parsed.hostname
    port = parsed.port
    password = parsed.password
except ValueError as exc:
    raise SystemExit("invalid PostgreSQL connection URI: " + str(exc))
if parsed.scheme not in ("postgres", "postgresql") or not host:
    raise SystemExit("expected a PostgreSQL URI with a host")

if password is not None:
    def escape(value):
        return value.replace("\\", "\\\\").replace(":", "\\:")
    database = unquote(parsed.path.lstrip("/")) or "*"
    username = unquote(parsed.username or "*")
    fields = [host, str(port or 5432), database, username, unquote(password)]
    pathlib.Path(sys.argv[1]).write_text(":".join(escape(item) for item in fields) + "\n", encoding="utf-8")
    pathlib.Path(sys.argv[1]).chmod(0o600)

safe_host = "[" + host + "]" if ":" in host and not host.startswith("[") else host
netloc = ((parsed.username + "@") if parsed.username else "") + safe_host
if port is not None:
    netloc += ":" + str(port)
print(urlunsplit(parsed._replace(netloc=netloc)))
' "$pgpass_file" <<< "$database_url")"
    users_table_exists="$(PGPASSFILE="$pgpass_file" PGCONNECT_TIMEOUT=5 psql "$safe_database_url" -X -A -t -v ON_ERROR_STOP=1 -c "SELECT (to_regclass('public.users') IS NOT NULL)::text" 2>/dev/null)"
    users_table_exists="${users_table_exists//[[:space:]]/}"
    case "$users_table_exists" in
      true)
        admin_exists="$(PGPASSFILE="$pgpass_file" PGCONNECT_TIMEOUT=5 psql "$safe_database_url" -X -A -t -v ON_ERROR_STOP=1 -c "SELECT EXISTS (SELECT 1 FROM public.users LIMIT 1)::text" 2>/dev/null)"
        admin_exists="${admin_exists//[[:space:]]/}"
        ;;
      false)
        admin_exists="false"
        ;;
      *)
        echo "unrecognized users-table state: $users_table_exists" >&2
        exit 1
        ;;
    esac
    printf '%s\n%s\n' "$users_table_exists" "$admin_exists"
  )"; then
    echo "❌ 无法确认目标数据库是否已有管理员账户；拒绝生成或覆盖凭据。" >&2
    return 1
  fi
  IFS=$'\n' read -r users_table_exists admin_exists <<< "$database_state"
  case "$admin_exists" in
    true)
      echo "ℹ️ 数据库已存在用户，保留现有数据库认证状态；跳过初始密码生成和恢复文件覆盖。"
      if [[ -f "$credentials_file" ]]; then
        echo "⚠️ 现有凭据文件仅代表首次安装时的初始凭据；管理员修改密码后，该文件可能已失效。"
      fi
      return 0
      ;;
    false)
      ;;
    *)
      echo "❌ 数据库返回了无法识别的用户存在状态：$admin_exists" >&2
      return 1
      ;;
  esac

  if [[ -z "$admin_user" ]]; then
    admin_user="admin"
    set_env_value S5M_ADMIN_USER "$admin_user"
  fi
  if [[ -z "$admin_pass" ]]; then
    if ! command -v openssl >/dev/null 2>&1; then
      echo "❌ 缺少 openssl，无法生成安全的首次管理员密码。" >&2
      return 1
    fi
    if ! admin_pass="$(openssl rand -hex 32)" || [[ ! "$admin_pass" =~ ^[0-9a-f]{64}$ ]]; then
      echo "❌ 无法生成 256 位随机管理员密码；拒绝使用固定或可预测的默认密码。" >&2
      return 1
    fi
    set_env_value S5M_ADMIN_PASSWORD "$admin_pass"
  fi

  if ! python3 - "$admin_pass" <<'PY'
import sys
password = sys.argv[1]
if len(password) < 12 or len(password.encode("utf-8")) > 72:
    raise SystemExit("initial administrator password must be at least 12 characters and at most 72 UTF-8 bytes")
PY
  then
    echo "❌ 首次管理员密码不符合安全要求：至少 12 个字符，且不超过 72 个 UTF-8 字节。" >&2
    return 1
  fi

  # Write atomically and replace symlinks rather than following them.
  install -d -m 0700 "$(dirname "$credentials_file")"
  tmp_file="$(mktemp "${credentials_file}.XXXXXX")"
  if ! {
    printf '# 首次安装管理员初始凭据；管理员修改密码后，此文件中的密码将失效。\n用户名: %s\n密码: %s\n' "$admin_user" "$admin_pass" >"$tmp_file" &&
      chmod 0600 "$tmp_file" &&
      mv -f -- "$tmp_file" "$credentials_file"
  }; then
    rm -f -- "$tmp_file"
    echo "❌ 管理员凭据文件写入失败：$credentials_file" >&2
    return 1
  fi
  chmod 0600 "$credentials_file"
  chmod 0600 "$env_file"
}
\\n'*}"
  admin_exists="${database_state#*

  case "$admin_exists" in
    true)
      echo "ℹ️ 数据库已存在用户，保留现有数据库认证状态；跳过初始密码生成和恢复文件覆盖。"
      if [[ -f "$credentials_file" ]]; then
        echo "⚠️ 现有凭据文件仅代表首次安装时的初始凭据；管理员修改密码后，该文件可能已失效。"
      fi
      return 0
      ;;
    false)
      ;;
    *)
      echo "❌ 数据库返回了无法识别的用户存在状态：$admin_exists" >&2
      return 1
      ;;
  esac

  if [[ -z "$admin_user" ]]; then
    admin_user="admin"
    set_env_value S5M_ADMIN_USER "$admin_user"
  fi
  if [[ -z "$admin_pass" ]]; then
    if ! command -v openssl >/dev/null 2>&1; then
      echo "❌ 缺少 openssl，无法生成安全的首次管理员密码。" >&2
      return 1
    fi
    if ! admin_pass="$(openssl rand -hex 32)" || [[ ! "$admin_pass" =~ ^[0-9a-f]{64}$ ]]; then
      echo "❌ 无法生成 256 位随机管理员密码；拒绝使用固定或可预测的默认密码。" >&2
      return 1
    fi
    set_env_value S5M_ADMIN_PASSWORD "$admin_pass"
  fi

  if ! python3 - "$admin_pass" <<'PY'
import sys
password = sys.argv[1]
if len(password) < 12 or len(password.encode("utf-8")) > 72:
    raise SystemExit("initial administrator password must be at least 12 characters and at most 72 UTF-8 bytes")
PY
  then
    echo "❌ 首次管理员密码不符合安全要求：至少 12 个字符，且不超过 72 个 UTF-8 字节。" >&2
    return 1
  fi

  # Write atomically and replace symlinks rather than following them.
  install -d -m 0700 "$(dirname "$credentials_file")"
  tmp_file="$(mktemp "${credentials_file}.XXXXXX")"
  if ! {
    printf '# 首次安装管理员初始凭据；管理员修改密码后，此文件中的密码将失效。\n用户名: %s\n密码: %s\n' "$admin_user" "$admin_pass" >"$tmp_file" &&
      chmod 0600 "$tmp_file" &&
      mv -f -- "$tmp_file" "$credentials_file"
  }; then
    rm -f -- "$tmp_file"
    echo "❌ 管理员凭据文件写入失败：$credentials_file" >&2
    return 1
  fi
  chmod 0600 "$credentials_file"
  chmod 0600 "$env_file"
}
\\n'}"
  users_table_exists="${users_table_exists//[[:space:]]/}"
  admin_exists="${admin_exists//[[:space:]]/}"

  case "$admin_exists" in
    true)
      echo "ℹ️ 数据库已存在用户，保留现有数据库认证状态；跳过初始密码生成和恢复文件覆盖。"
      if [[ -f "$credentials_file" ]]; then
        echo "⚠️ 现有凭据文件仅代表首次安装时的初始凭据；管理员修改密码后，该文件可能已失效。"
      fi
      return 0
      ;;
    false)
      ;;
    *)
      echo "❌ 数据库返回了无法识别的用户存在状态：$admin_exists" >&2
      return 1
      ;;
  esac

  if [[ -z "$admin_user" ]]; then
    admin_user="admin"
    set_env_value S5M_ADMIN_USER "$admin_user"
  fi
  if [[ -z "$admin_pass" ]]; then
    if ! command -v openssl >/dev/null 2>&1; then
      echo "❌ 缺少 openssl，无法生成安全的首次管理员密码。" >&2
      return 1
    fi
    if ! admin_pass="$(openssl rand -hex 32)" || [[ ! "$admin_pass" =~ ^[0-9a-f]{64}$ ]]; then
      echo "❌ 无法生成 256 位随机管理员密码；拒绝使用固定或可预测的默认密码。" >&2
      return 1
    fi
    set_env_value S5M_ADMIN_PASSWORD "$admin_pass"
  fi

  if ! python3 - "$admin_pass" <<'PY'
import sys
password = sys.argv[1]
if len(password) < 12 or len(password.encode("utf-8")) > 72:
    raise SystemExit("initial administrator password must be at least 12 characters and at most 72 UTF-8 bytes")
PY
  then
    echo "❌ 首次管理员密码不符合安全要求：至少 12 个字符，且不超过 72 个 UTF-8 字节。" >&2
    return 1
  fi

  # Write atomically and replace symlinks rather than following them.
  install -d -m 0700 "$(dirname "$credentials_file")"
  tmp_file="$(mktemp "${credentials_file}.XXXXXX")"
  if ! {
    printf '# 首次安装管理员初始凭据；管理员修改密码后，此文件中的密码将失效。\n用户名: %s\n密码: %s\n' "$admin_user" "$admin_pass" >"$tmp_file" &&
      chmod 0600 "$tmp_file" &&
      mv -f -- "$tmp_file" "$credentials_file"
  }; then
    rm -f -- "$tmp_file"
    echo "❌ 管理员凭据文件写入失败：$credentials_file" >&2
    return 1
  fi
  chmod 0600 "$credentials_file"
  chmod 0600 "$env_file"
}
