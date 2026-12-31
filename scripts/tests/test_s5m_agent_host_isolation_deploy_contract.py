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

# Both install paths prepare the fixed executor before replacing a container.
# Ordinary fresh installs must not apply firewall rules; only a previously
# enabled administrator policy may use the guarded replacement path.
for source,label,stop_call in (
 (agent,"deploy-agent",'stop_existing_container_checked "$CONTAINER_NAME"'),
 (interactive,"deploy-s5m-agent",'stop_container_checked "${CONTAINER_NAME}"'),
):
 before(source,"s5m_host_isolation_prepare ",stop_call,label)
 assert "s5m_host_isolation_reconcile " in source
 assert 'host_publish_args+=(--publish' in source
 assert "-v \"/run/s5m-agent-host-isolation/control:/run/s5m-agent-host-isolation/control:ro\"" in source

prepare=runtime.split("s5m_host_isolation_prepare() {",1)[1].split("\ns5m_host_isolation_reconcile() {",1)[0]
assert 'install-s5m-agent-host-isolation.py" --image "$image" --source-dir "$root" --no-systemd' in prepare
assert 'systemctl enable --now s5m-agent-host-isolation-executor.service' in prepare
assert 's5m_host_isolation_wait_for_executor_socket || return 1' in prepare
assert 'if systemctl is-enabled --quiet s5m-agent-host-isolation-reconcile.timer' in prepare
assert 'local applied_state="/var/lib/s5m-agent-host-isolation/applied-policy.json"' in prepare
assert 'python3 "$root/lib/linux-docker-host-isolation.py" --disable' in prepare
assert 'A journal identifies a policy explicitly' in prepare
assert 'if [[ "$isolation_enabled" != "1" ]]; then' in prepare
assert prepare.index('if [[ "$isolation_enabled" != "1" ]]; then') < prepare.index('--apply-prestart')
assert '--apply-prestart --bindings-file "$bindings_file"' in prepare
assert 'S5M_HOST_ISOLATION_ACTIVE=1' in prepare
assert "Host Isolation 默认关闭" in prepare
assert "systemctl enable --now s5m-agent-host-isolation-events.service" not in prepare
assert "systemctl enable --now s5m-agent-host-isolation-reconcile.timer" not in prepare

# The installer makes the root executor available but never activates firewall
# monitors. Those are started only by the explicit controller apply operation.
assert '["systemctl", "enable", "--now", "s5m-agent-host-isolation-executor.service"]' in installer
for unit in ("s5m-agent-host-isolation-events.service",
             "s5m-agent-host-isolation-reconcile.timer",
             "s5m-agent-host-isolation-boot-guard.service"):
 assert f'"systemctl", "enable", "--now", "{unit}"' not in installer
assert "enable_host_isolation_units()" in controller
assert '["systemctl", "enable", "--now", unit]' in controller
assert 'if request["enabled"] is False:' in executor

# Agent gets only the fixed executor socket, never the Docker socket.
executor_unit=(ROOT/"systemd/s5m-agent-host-isolation-executor.service").read_text(encoding="utf-8")
assert "NoNewPrivileges=true" in executor_unit
assert "ProtectSystem=strict" in executor_unit
assert "ReadWritePaths=/run/s5m-agent-host-isolation" in executor_unit

# Full-reinstall archives are retained on every failure path and cleaned only
# after the candidate container passes verification. The old writer must be
# stopped only after guards are prepared and before the archive is created.
recreate=interactive.split("do_recreate() {",1)[1].split("# ---------- 生命周期控制 ----------",1)[0]
assert 'local -a successful_wipe_backups=("${DATA_DIR}".backup.*.tar.gz)' in recreate
assert '[[ -f "${backup_file}" && ! -L "${backup_file}" ]] || continue' in recreate
assert recreate.rindex("if ! verify_container; then") < recreate.index("local -a successful_wipe_backups=")
assert 'if [[ "${wipe_data}" == "true" ]]; then' in recreate
assert recreate.index('s5m_host_isolation_prepare "$IMAGE"') < recreate.index('stop_container_checked "${CONTAINER_NAME}"')
assert recreate.index('docker inspect "${CONTAINER_NAME}" --format \'{{.State.Status}}\'') < recreate.index('stop_container_checked "${CONTAINER_NAME}"')
assert 'old_container_was_running=true' in recreate
assert recreate.index('stop_container_checked "${CONTAINER_NAME}"') < recreate.index('tar -C "$(dirname -- "${DATA_DIR}")"')
assert recreate.index('tar -C "$(dirname -- "${DATA_DIR}")"') < recreate.index('docker rm "${CONTAINER_NAME}"')
assert 'docker start "${CONTAINER_NAME}"' in recreate
assert "备份失败，旧容器已重新启动；原数据目录未删除" in recreate
assert "永久保留" not in recreate

print("Host Isolation default-off and opt-in upgrade protection contract passed.")
