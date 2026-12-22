#!/usr/bin/env bash
# Build an isolated APT source view for bootstrap dependencies. Only PGDG
# entries are omitted; the host's source files are never edited.
s5m_create_bootstrap_apt_sources() {
  local system_list="${1:?system sources.list required}"
  local system_parts="${2:?system sourceparts required}"
  local destination="${3:?destination directory required}"
  local output_list="$destination/sources.list"
  local output_parts="$destination/sources.list.d"
  local file base

  [[ ! -L "$system_list" ]] || { echo "Refusing symlink APT source list: $system_list" >&2; return 1; }
  [[ ! -L "$system_parts" ]] || { echo "Refusing symlink APT source directory: $system_parts" >&2; return 1; }
  [[ ! -e "$system_list" || -f "$system_list" ]] || { echo "APT source list is not a regular file: $system_list" >&2; return 1; }
  [[ ! -e "$system_parts" || -d "$system_parts" ]] || { echo "APT source parts path is not a directory: $system_parts" >&2; return 1; }

  install -d -m 0755 -- "$destination" "$output_parts" || return 1
  : > "$output_list" || return 1
  chmod 0644 "$output_list" || return 1
  if [[ -f "$system_list" ]]; then
    awk 'tolower($0) !~ /apt\\.postgresql\\.org/' "$system_list" > "$output_list" || return 1
  fi

  if [[ -d "$system_parts" ]]; then
    shopt -s nullglob
    for file in "$system_parts"/*.list "$system_parts"/*.sources; do
      [[ -e "$file" || -L "$file" ]] || continue
      [[ ! -L "$file" && -f "$file" ]] || {
        echo "Refusing non-regular APT source entry: $file" >&2
        return 1
      }
      base="${file##*/}"
      if [[ "$file" == *.list ]]; then
        awk 'tolower($0) !~ /apt\\.postgresql\\.org/' "$file" > "$output_parts/$base" || return 1
      else
        # Deb822 source files are paragraph-oriented. Drop only paragraphs
        # referencing PGDG, preserving every unrelated source stanza verbatim.
        awk 'BEGIN { RS=""; ORS="\\n\\n" } tolower($0) !~ /apt\\.postgresql\\.org/ { print }' \
          "$file" > "$output_parts/$base" || return 1
      fi
      chmod 0644 "$output_parts/$base" || return 1
    done
    shopt -u nullglob
  fi

  if ! grep -Eiq '^[[:space:]]*(deb[[:space:]]|Types:[[:space:]]*deb)' "$output_list" "$output_parts"/* 2>/dev/null; then
    echo "No non-PGDG APT package sources remain for bootstrap." >&2
    return 1
  fi
}

s5m_apt_get_update_without_pgdg() {
  local source_dir="${1:?isolated source directory required}"
  apt-get \
    -o "Dir::Etc::sourcelist=$source_dir/sources.list" \
    -o "Dir::Etc::sourceparts=$source_dir/sources.list.d" \
    -o APT::Get::List-Cleanup=0 \
    update -qq
}
