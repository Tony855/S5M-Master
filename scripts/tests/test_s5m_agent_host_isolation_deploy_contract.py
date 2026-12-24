#!/usr/bin/env python3
from pathlib import Path
ROOT=Path(__file__).resolve().parents[1]
agent=(ROOT/"deploy-agent.sh").read_text(encoding="utf-8")
interactive=(ROOT/"deploy-s5m-agent.sh").read_text(encoding="utf-8")
runtime=(ROOT/"lib/s5m-agent-host-isolation-runtime.sh").read_text(encoding="utf-8")
def before(source,first,second,label):
 assert first in source,f"{label}: missing {first}"
 assert second in source,f"{label}: missing {second}"
 assert source.index(first)<source.index(second),f"{label}: wrong order"
for source,label,stop_call in ((agent,"deploy-agent", "stop_existing_container_checked \"$CONTAINER_NAME\""),(interactive,"deploy-s5m-agent", "stop_container_checked \"${CONTAINER_NAME}\"")):
 before(source,"s5m_host_isolation_prepare ",stop_call,label)
 before(source,"s5m_host_isolation_reconcile ","if ! verify_container; then" if label=="deploy-s5m-agent" else "wait_for_agent_container_startup\nhandle_agent_business_readiness",label)
 assert "pre-start guard 安装或验证失败" in source
 assert "Host 动态规则接管失败" in source
 assert "host_publish_args+=(--publish" in source
assert 'ghcr.io/tony855/s5m-agent-routeros:*)' in runtime
assert "跳过 Linux Host firewall controller" in runtime
assert 'ghcr.io/tony855/s5m-agent:*)' in runtime
assert "--apply-prestart" in runtime and "--apply --container" in runtime
assert runtime.index('systemctl stop "$unit"') < runtime.index("--apply-prestart")
assert runtime.index("--apply-prestart") < runtime.index("systemctl enable --now s5m-agent-host-isolation-boot-guard.service")
assert runtime.index("--apply --container") < runtime.index("systemctl enable --now s5m-agent-host-isolation-events.service")
assert "/var/lib/s5m-agent-host-isolation/published-bindings.json" in runtime
assert "--write-evidence" in runtime
assert "current-bindings" in runtime
assert "S5M_HOST_ISOLATION_PAUSED_UNITS" in runtime
assert "s5m_host_isolation_restore_monitors" in runtime
assert runtime.index('S5M_HOST_ISOLATION_PAUSED_UNITS+=("$unit")') < runtime.index('systemctl stop "$unit"')
assert 'pending+=("$unit")' in runtime
assert 'S5M_HOST_ISOLATION_PAUSED_UNITS=("${pending[@]}")' in runtime
assert "s5m_host_isolation_restore_monitors || true' EXIT" in agent
assert "s5m_host_isolation_restore_monitors || true; trap - RETURN' RETURN" in interactive
assert "s5m_host_isolation_restore_monitors || true; trap - EXIT' EXIT" in interactive
assert runtime.index("S5M_AGENT_CONTAINER=%s") < runtime.index("if python3 - \"$bindings_file\"")
# The executor unit has ReadWritePaths under /run; that directory must exist before systemd starts it.
assert runtime.index("install -d -m 0700 /run/s5m-agent-host-isolation") < runtime.index("systemctl enable --now s5m-agent-host-isolation-executor.service")
prepare=runtime.split("s5m_host_isolation_prepare() {",1)[1].split("\ns5m_host_isolation_reconcile() {",1)[0]
assert prepare.index("install -d -m 0700 /run/s5m-agent-host-isolation") < prepare.index("systemctl enable --now s5m-agent-host-isolation-executor.service")
assert prepare.index("systemctl enable --now s5m-agent-host-isolation-executor.service") < prepare.index("s5m_host_isolation_wait_for_executor_socket || return 1")
assert 'local socket="/run/s5m-agent-host-isolation/control/control.sock"' in runtime
assert "s5m_host_isolation_wait_for_executor_socket()" in runtime
assert runtime.count("s5m_host_isolation_wait_for_executor_socket ||") == 2
assert "attempt<50" in runtime and "sleep 0.1" in runtime
assert "Type=simple becomes active before Python necessarily finishes binding" in runtime
assert "systemctl disable --now s5m-agent-host-isolation-boot-guard.service" in runtime
assert runtime.index("install -d -m 0700 /run/s5m-agent-host-isolation") < runtime.index('mktemp /run/s5m-agent-host-isolation/.current-bindings')
print("Linux Docker Agent Host isolation deployment integration contract passed.")

assert "S5M_AGENT_CONTAINER=%s" in runtime
assert "host-isolation.env" in runtime
assert 'EnvironmentFile=-/etc/s5m-agent/host-isolation.env' in (ROOT/"systemd/s5m-agent-host-isolation-reconcile.service").read_text(encoding="utf-8")
assert 'EnvironmentFile=-/etc/s5m-agent/host-isolation.env' in (ROOT/"systemd/s5m-agent-host-isolation-events.service").read_text(encoding="utf-8")
assert '"policy_sha256"' in (ROOT/"lib/linux-docker-host-isolation.py").read_text(encoding="utf-8")
assert '"docker_daemon"' in (ROOT/"lib/linux-docker-host-isolation.py").read_text(encoding="utf-8")
assert '"last_reconcile"' in (ROOT/"lib/linux-docker-host-isolation.py").read_text(encoding="utf-8")
# Removing the Agent container must not silently remove its last-known Host guard.
assert 'Host isolation policy/boot guard/last-known firewall protection 均保留' in interactive
assert 'Host firewall protection 不会随容器卸载自动删除' in interactive
assert 'There is no automated Host-controller uninstall operation' in (ROOT.parent/"docs/architecture/linux-docker-agent-host-isolation.md").read_text(encoding="utf-8")

# The container receives only the dedicated executor socket directory, never Docker's socket.
assert '-v "/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro"' in interactive
assert '-v "/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro"' in agent
assert "s5m-agent-host-isolation-executor.service" in runtime
assert "control/control.sock" in runtime
assert "s5m-agent-host-isolation-executor.py" in runtime
executor_unit=(ROOT/"systemd/s5m-agent-host-isolation-executor.service").read_text(encoding="utf-8")
assert "NoNewPrivileges=true" in executor_unit
assert "ProtectSystem=strict" in executor_unit
assert "ReadWritePaths=/run/s5m-agent-host-isolation" in executor_unit
assert "s5m-agent-host-isolation-executor.service" in (ROOT/"lib/install-s5m-agent-host-isolation.py").read_text(encoding="utf-8")

# Full-reinstall archives are retained on every failure path and cleaned only
# after the candidate container passes verification. The exact data-dir glob
# also cleans archives from a prior failed attempt, without touching other paths.
recreate=interactive.split("do_recreate() {",1)[1].split("# ---------- 生命周期控制 ----------",1)[0]
assert 'local -a successful_wipe_backups=("${DATA_DIR}".backup.*.tar.gz)' in recreate
assert '[[ -f "${backup_file}" && ! -L "${backup_file}" ]] || continue' in recreate
assert recreate.rindex("if ! verify_container; then") < recreate.index("local -a successful_wipe_backups=")
assert 'if [[ "${wipe_data}" == "true" ]]; then' in recreate
assert recreate.index('if [[ "${wipe_data}" == "true" ]]; then') < recreate.index("local -a successful_wipe_backups=")
assert "永久保留" not in recreate
