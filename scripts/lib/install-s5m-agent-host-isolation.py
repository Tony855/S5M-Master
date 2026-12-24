#!/usr/bin/env python3
"""Install the Linux Docker Agent Host isolation controller and systemd units."""
from __future__ import annotations
import argparse, json, os, platform, shutil, stat, subprocess, sys, tempfile
from pathlib import Path

SOURCE_FILES = {
    "lib/linux-docker-host-isolation.py": "linux-docker-host-isolation.py",
    "lib/s5m-agent-host-isolation-events.py": "s5m-agent-host-isolation-events.py",
    "lib/s5m-agent-host-isolation-executor.py": "s5m-agent-host-isolation-executor.py",
}
UNIT_FILES = {
    "systemd/s5m-agent-host-isolation-events.service": "s5m-agent-host-isolation-events.service",
    "systemd/s5m-agent-host-isolation-executor.service": "s5m-agent-host-isolation-executor.service",
    "systemd/s5m-agent-host-isolation-reconcile.service": "s5m-agent-host-isolation-reconcile.service",
    "systemd/s5m-agent-host-isolation-reconcile.timer": "s5m-agent-host-isolation-reconcile.timer",
    "systemd/s5m-agent-host-isolation-boot-guard.service": "s5m-agent-host-isolation-boot-guard.service",
}
DEFAULT_POLICY = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": []}}

class InstallError(RuntimeError):
    pass

def is_routeros_image(image: str) -> bool:
    return image.startswith("ghcr.io/tony855/s5m-agent-routeros:")

def _safe_directory(path: Path) -> None:
    if path.exists() or path.is_symlink():
        if path.is_symlink() or not path.is_dir():
            raise InstallError(f"unsafe directory path: {path}")
    else:
        path.mkdir(parents=True, mode=0o755)
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_mode & 0o022:
        raise InstallError(f"unsafe or group/world-writable directory: {path}")
    if os.geteuid() == 0:
        if info.st_uid != 0:
            raise InstallError(f"directory is not root-owned: {path}")
        os.chown(path, 0, 0)

def _atomic_install(source: Path, destination: Path, mode: int) -> None:
    if source.is_symlink() or not source.is_file():
        raise InstallError(f"source must be a regular non-symlink file: {source}")
    if destination.is_symlink():
        raise InstallError(f"refusing symlink destination: {destination}")
    fd, temporary = tempfile.mkstemp(prefix=".s5m-install.", dir=str(destination.parent))
    try:
        with os.fdopen(fd, "wb") as out, source.open("rb") as inp:
            shutil.copyfileobj(inp, out)
            out.flush()
            os.fsync(out.fileno())
        os.chmod(temporary, mode)
        if os.geteuid() == 0:
            os.chown(temporary, 0, 0)
        os.replace(temporary, destination)
    except Exception:
        try: os.unlink(temporary)
        except OSError: pass
        raise

def _ensure_policy(path: Path) -> bool:
    if path.exists() or path.is_symlink():
        if path.is_symlink() or not path.is_file():
            raise InstallError("existing Host isolation policy is not a regular file")
        # Never silently replace or chmod an operator-managed policy.
        return False
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | getattr(os, "O_NOFOLLOW", 0), 0o600)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(DEFAULT_POLICY, stream, sort_keys=True)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        if os.geteuid() == 0:
            os.chown(path, 0, 0)
        os.chmod(path, 0o600)
    except Exception:
        try: path.unlink()
        except OSError: pass
        raise
    return True

def _install_impl(source_dir: Path, root: Path = Path("/"), runner=subprocess.run,
            enable_systemd: bool = True, require_root: bool = True) -> dict:
    if platform.system() != "Linux":
        raise InstallError("Linux Docker Host isolation is Linux-only")
    if require_root and os.geteuid() != 0:
        raise InstallError("run the Host isolation installer as root")
    source_dir = source_dir.resolve()
    if not source_dir.is_dir():
        raise InstallError(f"source directory does not exist: {source_dir}")
    docker = runner(["docker", "info"], text=True, capture_output=True, check=False)
    if docker.returncode != 0:
        raise InstallError("Docker daemon is unavailable: " + (docker.stderr or "").strip())
    nft = runner(["nft", "--version"], text=True, capture_output=True, check=False)
    if nft.returncode != 0:
        raise InstallError("nftables userspace is unavailable: " + (nft.stderr or "").strip())
    root = root.resolve()
    lib_dir = root / "usr/lib/s5m-agent"
    unit_dir = root / "etc/systemd/system"
    policy_dir = root / "etc/s5m-agent"
    state_dir = root / "var/lib/s5m-agent-host-isolation"
    for directory in (lib_dir, unit_dir, policy_dir, state_dir):
        _safe_directory(directory)

    policy_path = policy_dir / "host-isolation.json"
    created_policy = _ensure_policy(policy_path)
    # Validate policy with the source controller before replacing any installed
    # controller or systemd unit. An invalid operator policy must not leave a
    # mixed-version installation behind.
    validation = runner(["/usr/bin/python3", str(source_dir / "lib/linux-docker-host-isolation.py"),
                         "--policy", str(policy_path), "--validate-policy"],
                        text=True, capture_output=True, check=False)
    if validation.returncode != 0:
        if created_policy:
            try:
                policy_path.unlink()
            except OSError:
                pass
        raise InstallError("Host isolation policy validation failed: " + (validation.stderr or "").strip())

    # Only publish the new controller and units after policy validation passes.
    for source_name, target_name in SOURCE_FILES.items():
        _atomic_install(source_dir / source_name, lib_dir / target_name, 0o755)
    for source_name, target_name in UNIT_FILES.items():
        source = source_dir / source_name
        if source_name.endswith(".service"):
            content = source.read_text(encoding="utf-8")
            content = content.replace("/usr/lib/s5m-agent/", str(lib_dir) + "/")
            fd, temporary = tempfile.mkstemp(prefix=".s5m-unit.", dir=str(unit_dir))
            try:
                with os.fdopen(fd, "w", encoding="utf-8") as stream:
                    stream.write(content)
                    stream.flush()
                    os.fsync(stream.fileno())
                os.chmod(temporary, 0o644)
                if os.geteuid() == 0: os.chown(temporary, 0, 0)
                os.replace(temporary, unit_dir / target_name)
            except Exception:
                try: os.unlink(temporary)
                except OSError: pass
                raise
        else:
            _atomic_install(source, unit_dir / target_name, 0o644)

    if enable_systemd:
        for command in (["systemctl", "daemon-reload"],
                        ["systemctl", "enable", "s5m-agent-host-isolation-boot-guard.service"],
                        ["systemctl", "enable", "--now", "s5m-agent-host-isolation-executor.service"],
                        ["systemctl", "enable", "--now", "s5m-agent-host-isolation-events.service"],
                        ["systemctl", "enable", "--now", "s5m-agent-host-isolation-reconcile.timer"]):
            result = runner(command, text=True, capture_output=True, check=False)
            if result.returncode != 0:
                raise InstallError("systemd setup failed: " + " ".join(command) + ": " + (result.stderr or "").strip())
        required_states = (
            ("is-enabled", "s5m-agent-host-isolation-boot-guard.service"),
            ("is-active", "s5m-agent-host-isolation-executor.service"),
            ("is-enabled", "s5m-agent-host-isolation-executor.service"),
            ("is-active", "s5m-agent-host-isolation-events.service"),
            ("is-enabled", "s5m-agent-host-isolation-events.service"),
            ("is-active", "s5m-agent-host-isolation-reconcile.timer"),
            ("is-enabled", "s5m-agent-host-isolation-reconcile.timer"),
        )
        for verb, unit in required_states:
            verified = runner(["systemctl", verb, unit], text=True, capture_output=True, check=False)
            if verified.returncode != 0:
                raise InstallError(f"systemd post-install verification failed: {verb} {unit}")
    return {"installed": True, "policy_created": created_policy,
            "policy_path": str(policy_path), "systemd_enabled": enable_systemd,
            "scope": "linux-docker-host"}


def install(source_dir: Path, root: Path = Path("/"), runner=subprocess.run,
            enable_systemd: bool = True, require_root: bool = True) -> dict:
    """Run installation as a rollback-capable transaction."""
    root = root.resolve()
    lib_dir, unit_dir = root / "usr/lib/s5m-agent", root / "etc/systemd/system"
    policy_dir, state_dir = root / "etc/s5m-agent", root / "var/lib/s5m-agent-host-isolation"
    destinations = ([lib_dir / name for name in SOURCE_FILES.values()] +
                    [unit_dir / name for name in UNIT_FILES.values()])
    policy = policy_dir / "host-isolation.json"
    prior = {}
    for path in destinations + [policy]:
        if path.is_symlink():
            raise InstallError(f"refusing symlink destination: {path}")
        if path.exists():
            if not path.is_file():
                raise InstallError(f"destination is not a regular file: {path}")
            info = path.stat()
            prior[path] = (path.read_bytes(), stat.S_IMODE(info.st_mode), info.st_uid, info.st_gid)
        else:
            prior[path] = None
    prior_dirs = {p: p.exists() for p in (lib_dir, unit_dir, policy_dir, state_dir)}
    states = {}
    if enable_systemd:
        for unit in UNIT_FILES.values():
            # Capture manager state before touching files. "not-found" is a
            # valid first-install state; other query failures abort preflight.
            snapshot = runner(["systemctl", "show", "--no-pager",
                               "--property=LoadState", "--property=UnitFileState",
                               "--property=ActiveState", unit],
                              text=True, capture_output=True, check=False)
            if snapshot.returncode != 0:
                raise InstallError(f"cannot snapshot systemd state for {unit}: " +
                                   (snapshot.stderr or snapshot.stdout or "").strip())
            fields = {}
            for line in (snapshot.stdout or "").splitlines():
                if "=" in line:
                    key, value = line.split("=", 1)
                    fields[key] = value
            if not {"LoadState", "UnitFileState", "ActiveState"} <= fields.keys():
                raise InstallError(f"incomplete systemd state snapshot for {unit}")
            load_state = fields["LoadState"]
            unit_file_state = fields["UnitFileState"]
            active_state = fields["ActiveState"]
            if load_state not in ("not-found", "loaded", "masked"):
                raise InstallError(f"unsupported systemd LoadState for {unit}: {load_state}")
            if load_state in ("loaded", "masked") and active_state not in ("active", "inactive", "failed"):
                raise InstallError(f"unsupported systemd ActiveState for {unit}: {active_state}")
            if load_state in ("loaded", "masked") and unit_file_state not in (
                    "enabled", "enabled-runtime", "disabled", "masked", "masked-runtime",
                    "static", "indirect", "generated", "transient", "linked", "linked-runtime",
                    "alias", ""):
                raise InstallError(f"unsupported systemd UnitFileState for {unit}: {unit_file_state}")
            states[unit] = (load_state, unit_file_state, active_state)
    try:
        return _install_impl(source_dir, root, runner, enable_systemd, require_root)
    except Exception as original:
        rollback_errors = []

        def rollback_command(command: list[str], label: str) -> None:
            try:
                result = runner(command, text=True, capture_output=True, check=False)
                if result.returncode != 0:
                    detail = (result.stderr or result.stdout or "").strip()
                    rollback_errors.append(f"{label} (exit {result.returncode}): {detail}")
            except Exception as exc:
                rollback_errors.append(f"{label}: {exc}")

        # Stop the newly installed units before restoring their unit files.
        if enable_systemd:
            for unit in reversed(list(UNIT_FILES.values())):
                rollback_command(["systemctl", "stop", unit], f"stop {unit}")

        for path, value in reversed(list(prior.items())):
            try:
                if value is None:
                    path.unlink(missing_ok=True)
                else:
                    content, mode, uid, gid = value
                    fd, temporary = tempfile.mkstemp(prefix=".s5m-rollback.", dir=str(path.parent))
                    try:
                        with os.fdopen(fd, "wb") as stream:
                            stream.write(content)
                            stream.flush()
                            os.fsync(stream.fileno())
                        os.chmod(temporary, mode)
                        if os.geteuid() == 0:
                            os.chown(temporary, uid, gid)
                        os.replace(temporary, path)
                    finally:
                        try: os.unlink(temporary)
                        except OSError: pass
            except OSError as exc:
                rollback_errors.append(f"{path}: {exc}")
        if enable_systemd:
            rollback_command(["systemctl", "daemon-reload"], "daemon-reload after restoring unit files")
            for unit, (load_state, unit_file_state, active_state) in states.items():
                # A unit absent before installation must remain absent. Once
                # its restored unit file is gone, do not issue disable/stop
                # commands against a unit systemd never knew.
                if load_state == "not-found":
                    continue
                if unit_file_state in ("enabled", "enabled-runtime"):
                    command = ["systemctl", "enable"]
                    if unit_file_state == "enabled-runtime":
                        command.append("--runtime")
                    rollback_command(command + [unit], f"restore enabled state for {unit}")
                elif unit_file_state in ("disabled", "masked", "masked-runtime"):
                    if unit_file_state.startswith("masked"):
                        command = ["systemctl", "mask"]
                        if unit_file_state == "masked-runtime":
                            command.append("--runtime")
                        rollback_command(command + [unit], f"restore masked state for {unit}")
                    else:
                        rollback_command(["systemctl", "disable", unit], f"restore disabled state for {unit}")
                # static/indirect/generated/transient/linked/alias states are
                # determined by the restored unit files and are not toggled.
                if active_state == "active":
                    rollback_command(["systemctl", "start", unit], f"restore active state for {unit}")
                elif active_state in ("inactive", "failed"):
                    rollback_command(["systemctl", "stop", unit], f"restore inactive state for {unit}")
            for unit, (load_state, unit_file_state, active_state) in states.items():
                if load_state == "not-found":
                    continue
                try:
                    verified = runner(["systemctl", "show", "--no-pager",
                                       "--property=LoadState", "--property=UnitFileState",
                                       "--property=ActiveState", unit],
                                      text=True, capture_output=True, check=False)
                    fields = {}
                    for line in (verified.stdout or "").splitlines():
                        if "=" in line:
                            key, value = line.split("=", 1)
                            fields[key] = value
                    if verified.returncode != 0 or fields.get("LoadState") != load_state:
                        rollback_errors.append(f"verify restored LoadState for {unit} failed")
                        continue
                    if active_state in ("active", "inactive") and fields.get("ActiveState") != active_state:
                        rollback_errors.append(f"verify restored ActiveState for {unit}: expected {active_state}, got {fields.get('ActiveState')}")
                    if active_state == "failed" and fields.get("ActiveState") not in ("failed", "inactive"):
                        rollback_errors.append(f"verify restored failed/inactive ActiveState for {unit}: got {fields.get('ActiveState')}")
                    if unit_file_state in ("enabled", "enabled-runtime", "disabled", "masked", "masked-runtime") and fields.get("UnitFileState") != unit_file_state:
                        rollback_errors.append(f"verify restored UnitFileState for {unit}: expected {unit_file_state}, got {fields.get('UnitFileState')}")
                except Exception as exc:
                    rollback_errors.append(f"verify restored systemd state for {unit}: {exc}")
        for directory, existed in reversed(list(prior_dirs.items())):
            if not existed:
                try: directory.rmdir()
                except OSError: pass
        if rollback_errors:
            raise InstallError(f"{original}; rollback incomplete: {'; '.join(rollback_errors)}") from original
        if isinstance(original, InstallError):
            raise
        raise InstallError(f"installation failed and was rolled back: {original}") from original


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", required=True, help="Agent image reference; RouterOS images are skipped")
    parser.add_argument("--source-dir", default=str(Path(__file__).resolve().parent.parent))
    parser.add_argument("--no-systemd", action="store_true", help="install files and validate policy without enabling units")
    args = parser.parse_args()
    if is_routeros_image(args.image):
        print(json.dumps({"installed": False, "skipped": True, "reason": "routeros-image"}))
        return 0
    if not args.image.startswith("ghcr.io/tony855/s5m-agent:"):
        print("host-isolation-install: refusing unsupported Agent image", file=sys.stderr)
        return 2
    try:
        result = install(Path(args.source_dir), enable_systemd=not args.no_systemd)
        print(json.dumps(result, sort_keys=True))
        return 0
    except (InstallError, OSError, ValueError) as exc:
        print(f"host-isolation-install: {exc}", file=sys.stderr)
        return 1

if __name__ == "__main__":
    raise SystemExit(main())
