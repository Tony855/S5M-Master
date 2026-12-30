#!/usr/bin/env bash
# Snapshot only the PGDG files and directory metadata that Native preflight owns.
# This deliberately avoids restoring packages or touching unrelated APT state.
s5m_snapshot_pgdg_state() {
  local snapshot_dir="$1" keyring_dir="$2" keyring_file="$3" source_file="$4"
  local target name

  install -d -m 0700 "$snapshot_dir" || return 1
  for target in "$keyring_file" "$source_file"; do
    case "$target" in
      "$keyring_file") name="keyring" ;;
      "$source_file") name="source" ;;
    esac
    if [[ -L "$target" ]]; then
      echo "Refusing to snapshot a symlink PGDG file: $target" >&2
      return 1
    elif [[ -e "$target" ]]; then
      [[ -f "$target" ]] || {
        echo "PGDG path is not a regular file: $target" >&2
        return 1
      }
      cp -a -- "$target" "$snapshot_dir/$name" || return 1
      : > "$snapshot_dir/$name.present"
    else
      : > "$snapshot_dir/$name.absent"
    fi
  done

  if [[ -L "$keyring_dir" ]]; then
    echo "Refusing to snapshot a symlink PGDG directory: $keyring_dir" >&2
    return 1
  elif [[ -e "$keyring_dir" ]]; then
    [[ -d "$keyring_dir" ]] || {
      echo "PGDG keyring path is not a directory: $keyring_dir" >&2
      return 1
    }
    stat -c '%a %u %g' -- "$keyring_dir" > "$snapshot_dir/keyring-dir.meta" || return 1
    : > "$snapshot_dir/keyring-dir.present"
  else
    : > "$snapshot_dir/keyring-dir.absent"
  fi

  find "$snapshot_dir" -type f -exec sync -f {} \; || return 1
  sync -f "$snapshot_dir"
}

_s5m_restore_pgdg_file() {
  local snapshot_dir="$1" name="$2" target="$3" staged
  if [[ -f "$snapshot_dir/$name.present" ]]; then
    if [[ -L "$target" || ( -e "$target" && ! -f "$target" ) ]]; then
      echo "Refusing to overwrite an unexpected PGDG path during restore: $target" >&2
      return 1
    fi
    staged="$(mktemp "$(dirname "$target")/.s5m-pgdg-restore.XXXXXX")" || return 1
    if ! cp -a -- "$snapshot_dir/$name" "$staged" || ! mv -f -- "$staged" "$target"; then
      rm -f -- "$staged"
      echo "Failed to restore PGDG file: $target" >&2
      return 1
    fi
  elif [[ -f "$snapshot_dir/$name.absent" ]]; then
    if [[ -L "$target" ]]; then
      echo "Refusing to remove an unexpected PGDG symlink during restore: $target" >&2
      return 1
    elif [[ -e "$target" ]]; then
      [[ -f "$target" ]] || {
        echo "Refusing to remove an unexpected PGDG path during restore: $target" >&2
        return 1
      }
      rm -f -- "$target" || return 1
    fi
  fi
}

s5m_restore_pgdg_state() {
  local snapshot_dir="$1" keyring_dir="$2" keyring_file="$3" source_file="$4"
  local result=0 mode owner group

  _s5m_restore_pgdg_file "$snapshot_dir" keyring "$keyring_file" || result=1
  _s5m_restore_pgdg_file "$snapshot_dir" source "$source_file" || result=1

  if [[ -f "$snapshot_dir/keyring-dir.present" ]]; then
    if [[ -L "$keyring_dir" || ( -e "$keyring_dir" && ! -d "$keyring_dir" ) ]]; then
      echo "Refusing to restore unexpected PGDG directory path: $keyring_dir" >&2
      result=1
    else
      [[ -d "$keyring_dir" ]] || install -d "$keyring_dir" || result=1
      if [[ -d "$keyring_dir" ]]; then
        read -r mode owner group < "$snapshot_dir/keyring-dir.meta" || result=1
        chown "$owner:$group" "$keyring_dir" && chmod "$mode" "$keyring_dir" || result=1
      fi
    fi
  elif [[ -f "$snapshot_dir/keyring-dir.absent" && -d "$keyring_dir" && ! -L "$keyring_dir" ]]; then
    # Never recursively remove a directory: another package/process may have
    # placed unrelated files there after preflight created it.
    rmdir -- "$keyring_dir" 2>/dev/null || {
      echo "PGDG directory was absent before install but is no longer empty; preserving it: $keyring_dir" >&2
      result=1
    }
  fi
  return "$result"
}
