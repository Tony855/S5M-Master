#!/usr/bin/env python3
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
agent=(ROOT/"deploy-agent.sh").read_text(encoding="utf-8")
interactive=(ROOT/"deploy-s5m-agent.sh").read_text(encoding="utf-8")
runtime=(ROOT/"lib/s5m-agent-host-isolation-runtime.sh").read_text(encoding="utf-8")
installer=(ROOT/"lib/install-s5m-agent-host-isolation.py").read_text(encoding="utf-8")
controller=(ROOT/"lib/linux-docker-host-isolation.py").read_text(encoding="utf-8")
executor=(ROOT/"lib/s5m-agent-host-isolation-executor.py").read_text(encoding="utf-8")

def before(source,first,second,label):
 assert first in source,f"{label}: missing {first}"
 assert second in source,f"{label}: missing {second}"
 assert source.index(first)<source.index(second),f"{label}: wrong order"

# Both install paths bootstrap only the fixed executor before replacing a
# container. Neither path applies a firewall policy or a Docker publication guard.
for source,label,stop_call in (
 (agent,"deploy-agent",'stop_existing_container_checked "$CONTAINER_NAME"'),
 (interactive,"deploy-s5m-agent",'stop_container_checked "${CONTAINER_NAME}"'),
):
 before(source,"s5m_host_isolation_prepare ",stop_call,label)
 assert "s5m_host_isolation_reconcile " not in source,f"{label}: deploy must not apply firewall rules"
 assert "pre-start guard 安装或验证失败" not in source
 assert "Host 动态规则接管失败" not in source
 assert "-v \"/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro\"" in source

# Runtime bootstrap installs and starts only the privileged command executor.
prepare=runtime.split("s5m_host_isolation_prepare() {",1)[1].split("\ns5m_host_isolation_reconcile() {",1)[0]
assert 'install-s5m-agent-host-isolation.py" --image "$image" --source-dir "$root" --no-systemd' in prepare
assert 'systemctl enable --now s5m-agent-host-isolation-executor.service' in prepare
assert 'systemctl restart s5m-agent-host-isolation-executor.service' in prepare
assert 's5m_host_isolation_wait_for_executor_socket || return 1' in prepare
assert 'S5M_AGENT_CONTAINER=%s' not in prepare
assert 'S5M_AGENT_CONTAINER=$container' in prepare
assert 'systemctl restart s5m-agent-host-isolation-events.service' in prepare
assert 'if systemctl is-active --quiet s5m-agent-host-isolation-events.service' in prepare
assert "Host Isolation 默认关闭" in prepare
assert "S5M_HOST_ISOLATION_ACTIVE=1" not in runtime
assert "--apply-prestart" not in runtime
assert "--apply --container" not in runtime
assert "systemctl enable --now s5m-agent-host-isolation-events.service" not in runtime
assert "systemctl enable --now s5m-agent-host-isolation-reconcile.timer" not in runtime
assert "systemctl enable --now s5m-agent-host-isolation-boot-guard.service" not in runtime
assert "return 0" in runtime.split("s5m_host_isolation_reconcile() {",1)[1]

# Installing the controller must not activate any enforcement monitors. The
# executor is available for the later authenticated Master opt-in command.
assert '["systemctl", "enable", "--now", "s5m-agent-host-isolation-executor.service"]' in installer
for unit in ("s5m-agent-host-isolation-events.service",
             "s5m-agent-host-isolation-reconcile.timer",
             "s5m-agent-host-isolation-boot-guard.service"):
 assert f'"systemctl", "enable", "--now", "{unit}"' not in installer
assert "enable_host_isolation_units()" in controller
assert '["systemctl", "enable", "--now", unit]' in controller
assert 'if request["enabled"] is False:' in executor

# The Agent receives only the dedicated executor socket, never the Docker socket.
assert "-v \"/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro\"" in agent
assert "-v \"/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro\"" in interactive
executor_unit=(ROOT/"systemd/s5m-agent-host-isolation-executor.service").read_text(encoding="utf-8")
assert "NoNewPrivileges=true" in executor_unit
assert "ProtectSystem=strict" in executor_unit
assert "ReadWritePaths=/run/s5m-agent-host-isolation" in executor_unit

# Full-reinstall archives are retained on every failure path and cleaned only
# after the candidate container passes verification.
recreate=interactive.split("do_recreate() {",1)[1].split("# ---------- 生命周期控制 ----------",1)[0]
assert 'local -a successful_wipe_backups=("${DATA_DIR}".backup.*.tar.gz)' in recreate
assert '[[ -f "${backup_file}" && ! -L "${backup_file}" ]] || continue' in recreate
assert recreate.rindex("if ! verify_container; then") < recreate.index("local -a successful_wipe_backups=")
assert 'if [[ "${wipe_data}" == "true" ]]; then' in recreate
assert recreate.index('if [[ "${wipe_data}" == "true" ]]; then') < recreate.index("local -a successful_wipe_backups=")
assert "永久保留" not in recreate

print("Host Isolation remains disabled on install/update; explicit Master opt-in executor path verified.")
