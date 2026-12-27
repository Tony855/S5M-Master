#!/usr/bin/env python3
"""Static regression contract for the pinned, checksum-verified Server Go toolchain."""
from pathlib import Path

version = "1.27.5"
helper = Path("scripts/lib/go-toolchain.sh").read_text(encoding="utf-8")
preflight = Path("scripts/server-installer/00-preflight.sh").read_text(encoding="utf-8")
runtime = Path("scripts/server-installer/30-runtime.sh").read_text(encoding="utf-8")
module = Path("server/go.mod").read_text(encoding="utf-8")
sums = Path("server/go.sum").read_text(encoding="utf-8")
dockerfile = Path("server/Dockerfile").read_text(encoding="utf-8")

assert f'version="{version}"' in helper
assert 'amd64)' in helper and 'arm64)' in helper
assert '174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91' in helper
assert '6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb' in helper
assert 'https://go.dev/dl/go$version.linux-$arch.tar.gz' in helper
assert 'sha256sum -c -' in helper
assert 'GOTOOLCHAIN=local' in helper
assert 'export PATH="$destination/bin:$PATH"' in helper
assert 's5m_install_go_toolchain' in preflight
assert preflight.index('apt-get install -y -qq "${apt_packages[@]}"') < preflight.index('s5m_install_go_toolchain || exit 1')
apt_line = next(line for line in preflight.splitlines() if line.startswith("apt_packages=("))
assert "golang-go" not in apt_line
assert 'go env GOVERSION' in runtime and 'go1.27.5' in runtime
assert 'go 1.27.0' in module and 'toolchain go1.27.5' in module
assert 'github.com/jackc/pgx/v5 v5.9.2' in module
assert 'golang.org/x/crypto v0.54.0' in module
assert 'golang.org/x/net v0.56.0' in module
assert 'golang.org/x/sync v0.22.0' in module
assert 'golang.org/x/sys v0.47.0' in module
assert 'golang.org/x/term v0.45.0' in module
assert 'golang.org/x/text v0.41.0' in module
assert 'golang:1.27.5-alpine' in dockerfile
for checksum_line in (
    'github.com/jackc/pgx/v5 v5.9.2 h1:3ZhOzMWnR4yJ+RW1XImIPsD1aNSz4T4fyP7zlQb56hw=',
    'golang.org/x/crypto v0.54.0 h1:YLIA59K4fiNzHzjnZt2tUJQjQtUWfWbeHBqKtk3eScw=',
    'golang.org/x/net v0.56.0 h1:Rw8j/hFzGvJUZwNBXnAtf5sVDVt+65SK2C7IxCxZt5o=',
    'golang.org/x/sync v0.22.0 h1:SZjpbeLmrCk4xhRSZFNZW5gFUeCeFgjekvI/+gfScek=',
    'golang.org/x/sys v0.47.0 h1:o7XGOvZQCADBQQ4Y7VNq2dRWQR7JmOUW8Kxx4ZsNgWs=',
    'golang.org/x/term v0.45.0 h1:NwWyBmoJCbfTHpxrWoZ9C6/VxOf7ic219I8xZZFdrf0=',
    'golang.org/x/text v0.41.0 h1:vz/seA0lnX87Othu2f/0L24RcgrXD9/YFTSuGjj3rH8=',
):
    assert checksum_line in sums, checksum_line
for workflow in (
    ".github/workflows/server-ci.yml",
    ".github/workflows/installer-validation.yml",
    ".github/workflows/source-archive-validation.yml",
    ".github/workflows/mihomo-dns-core-integration.yml",
    ".github/workflows/server-source-release.yml",
):
    workflow_text = Path(workflow).read_text(encoding="utf-8")
    assert '"1.27.5"' in workflow_text or "'1.27.5'" in workflow_text, workflow
print("Pinned Go 1.27.5 toolchain, architecture checksums, module and CI contracts verified.")
