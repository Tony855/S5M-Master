#!/usr/bin/env python3
"""Hold Mihomo maintenance locks for the full lifetime of the installer child."""

import errno
import fcntl
import grp
import os
import signal
import stat
import subprocess
import sys

LOCK_DIR = os.environ.get("MIHOMO_INSTALL_LOCK_DIR", "/run/lock/s5m-master-server")
NEW_LOCK = os.environ.get("MIHOMO_UPDATE_LOCK_FILE", os.path.join(LOCK_DIR, "mihomo-update.lock"))
LEGACY_LOCK = os.environ.get("MIHOMO_LEGACY_UPDATE_LOCK_FILE", "/var/lib/s5m-master-server/.mihomo-update.lock")


def fail(message):
    print("Mihomo installer lock: " + message, file=sys.stderr)
    raise SystemExit(1)


def open_and_lock(path, create=False):
    flags = os.O_RDWR | getattr(os, "O_CLOEXEC", 0) | getattr(os, "O_NOFOLLOW", 0)
    if create:
        flags |= os.O_CREAT
    try:
        fd = os.open(path, flags, 0o600)
    except OSError as exc:
        fail("cannot safely open %s: %s" % (path, exc))
    if not stat.S_ISREG(os.fstat(fd).st_mode):
        os.close(fd)
        fail("not a regular file: %s" % path)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError as exc:
        os.close(fd)
        if exc.errno in (errno.EACCES, errno.EAGAIN):
            fail("another Mihomo update or installation is active")
        fail("cannot lock %s: %s" % (path, exc))
    return fd


def create_and_lock_legacy(path, service_gid, owner_uid=0):
    flags = (os.O_RDWR | os.O_CREAT | os.O_EXCL |
             getattr(os, "O_CLOEXEC", 0) | getattr(os, "O_NOFOLLOW", 0))
    try:
        fd = os.open(path, flags, 0o600)
    except FileExistsError:
        return open_and_lock(path)
    except OSError as exc:
        fail("cannot create legacy compatibility lock %s: %s" % (path, exc))
    try:
        if not stat.S_ISREG(os.fstat(fd).st_mode):
            fail("not a regular file: %s" % path)
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        os.fchown(fd, owner_uid, service_gid)
        os.fchmod(fd, 0o660)
    except OSError as exc:
        os.close(fd)
        fail("cannot initialize legacy compatibility lock %s: %s" % (path, exc))
    return fd


def validate_lock_directory(path, expected_uid=0):
    try:
        info = os.stat(path, follow_symlinks=False)
    except OSError as exc:
        fail("cannot inspect lock directory %s: %s" % (path, exc))
    mode = stat.S_IMODE(info.st_mode)
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != expected_uid:
        fail("lock directory must be owned by uid %s and be a real directory" % expected_uid)
    if mode != 0o755:
        fail("lock directory must have mode 0755 (got %04o)" % mode)


def run_locked_command(command, lock_fds, env=None):
    """Run the installer without releasing either lock during child execution.

    The parent deliberately keeps its descriptors open. The child receives
    duplicates via pass_fds, so a successful exec in the Bash entrypoint also
    retains the same flock open-file descriptions. No lock path is unlinked.
    """
    child = None
    pending_signals = []
    watched = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)
    previous_handlers = {}

    def forward(signum, _frame):
        if child is None:
            pending_signals.append(signum)
            return
        try:
            os.killpg(child.pid, signum)
        except ProcessLookupError:
            pass

    try:
        for signum in watched:
            previous_handlers[signum] = signal.signal(signum, forward)
        child = subprocess.Popen(command, env=env, pass_fds=tuple(lock_fds), start_new_session=True)
        for signum in pending_signals:
            try:
                os.killpg(child.pid, signum)
            except ProcessLookupError:
                pass
        while True:
            try:
                returncode = child.wait()
                break
            except InterruptedError:
                continue
        return 128 - returncode if returncode < 0 else returncode
    finally:
        for signum, handler in previous_handlers.items():
            signal.signal(signum, handler)
        # The descriptors remain held through child termination and are
        # released only as this parent exits this function.
        for fd in lock_fds:
            try:
                os.close(fd)
            except OSError:
                pass


def main():
    if os.geteuid() != 0:
        fail("run the installer as root")
    if len(sys.argv) < 3 or sys.argv[1] != "--":
        fail("expected -- followed by the installer command")

    lock_fds = []
    try:
        if os.path.lexists(LEGACY_LOCK):
            lock_fds.append(open_and_lock(LEGACY_LOCK))
        else:
            active = subprocess.run(
                ["systemctl", "is-active", "--quiet", "s5m-server"],
                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False,
            )
            if active.returncode == 0:
                try:
                    service_gid = grp.getgrnam("s5m-server").gr_gid
                except KeyError:
                    fail("s5m-server group is missing while the service is active")
                lock_fds.append(create_and_lock_legacy(LEGACY_LOCK, service_gid))

        os.makedirs(LOCK_DIR, mode=0o755, exist_ok=True)
        validate_lock_directory(LOCK_DIR, expected_uid=0)
        new_fd = open_and_lock(NEW_LOCK, create=True)
        lock_fds.append(new_fd)
        try:
            service_gid = grp.getgrnam("s5m-server").gr_gid
        except KeyError:
            # First installation: the service account is created in phase 20.
            os.fchown(new_fd, 0, 0)
            os.fchmod(new_fd, 0o600)
        else:
            os.fchown(new_fd, 0, service_gid)
            os.fchmod(new_fd, 0o660)

        child_env = os.environ.copy()
        child_env["S5M_INSTALL_LOCKS_HELD"] = "1"
        return run_locked_command(sys.argv[2:], lock_fds, env=child_env)
    except BaseException:
        # If child creation fails, close any acquired descriptors. Never
        # unlink a lock path: another process may already have opened its inode.
        for fd in lock_fds:
            try:
                os.close(fd)
            except OSError:
                pass
        raise


if __name__ == "__main__":
    raise SystemExit(main())
