#!/usr/bin/env bash
# Install the exact supported Go toolchain without trusting the distro snapshot.
# This file is sourced by scripts/server-installer/00-preflight.sh.

s5m_install_go_toolchain() {
  local version="1.27.5"
  local arch checksum
  case "$(dpkg --print-architecture)" in
    amd64)
      arch="amd64"
      checksum="174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91"
      ;;
    arm64)
      arch="arm64"
      checksum="6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb"
      ;;
    *)
      echo "❌ 当前系统架构不受 Go ${version} 安装器支持：$(dpkg --print-architecture)" >&2
      return 1
      ;;
  esac

  local root="/opt/s5m-toolchains"
  local destination="$root/go$version"
  local marker="$destination/.s5m-toolchain"
  if [[ -e "$destination" || -L "$destination" ]]; then
    if [[ -L "$destination" || ! -d "$destination" || ! -x "$destination/bin/go" || ! -f "$marker" ]]; then
      echo "❌ 已存在但不完整或不可信的 Go 工具链目录：$destination" >&2
      return 1
    fi
    local installed_version installed_arch installed_checksum actual_version
    read -r installed_version installed_arch installed_checksum < "$marker" || return 1
    actual_version="$("$destination/bin/go" env GOVERSION 2>/dev/null)" || return 1
    if [[ "$installed_version" != "$version" || "$installed_arch" != "$arch" || "$installed_checksum" != "$checksum" || "$actual_version" != "go$version" ]]; then
      echo "❌ 已安装 Go 工具链标记或版本校验失败：$destination" >&2
      return 1
    fi
  else
    if [[ -L "$root" || ( -e "$root" && ! -d "$root" ) ]]; then
      echo "❌ Go 工具链根目录不是可信普通目录：$root" >&2
      return 1
    fi
    install -d -o root -g root -m 0755 "$root"
    local temp_dir archive
    temp_dir="$(mktemp -d "${INSTALL_TMP_DIR:-/tmp}/go-toolchain.XXXXXX")" || return 1
    archive="$temp_dir/go.tar.gz"
    if ! curl -fsSL --retry 3 --retry-all-errors "https://go.dev/dl/go$version.linux-$arch.tar.gz" -o "$archive"; then
      rm -rf -- "$temp_dir"
      echo "❌ 下载 Go ${version}（linux/${arch}）失败。" >&2
      return 1
    fi
    if ! printf '%s  %s\n' "$checksum" "$archive" | sha256sum -c -; then
      rm -rf -- "$temp_dir"
      echo "❌ Go ${version}（linux/${arch}）SHA-256 校验失败，拒绝安装。" >&2
      return 1
    fi
    if ! tar -xzf "$archive" -C "$temp_dir" || [[ ! -x "$temp_dir/go/bin/go" ]]; then
      rm -rf -- "$temp_dir"
      echo "❌ Go ${version}（linux/${arch}）归档解压失败。" >&2
      return 1
    fi
    printf '%s %s %s\n' "$version" "$arch" "$checksum" > "$temp_dir/go/.s5m-toolchain"
    chown -R root:root "$temp_dir/go"
    chmod -R a-w "$temp_dir/go"
    if ! mv "$temp_dir/go" "$destination"; then
      rm -rf -- "$temp_dir"
      echo "❌ 无法原子安装 Go 工具链到：$destination" >&2
      return 1
    fi
    rm -rf -- "$temp_dir"
  fi

  export PATH="$destination/bin:$PATH"
  export GOTOOLCHAIN=local
  local active_version
  active_version="$(go env GOVERSION 2>/dev/null)" || return 1
  if [[ "$active_version" != "go$version" ]]; then
    echo "❌ PATH 中实际 Go 版本不匹配：需要 go$version，当前为 ${active_version:-未知}" >&2
    return 1
  fi
  echo "ℹ️ 已启用 SHA-256 校验通过的 Go $version（linux/$arch）。"
}
