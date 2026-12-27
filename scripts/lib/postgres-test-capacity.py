#!/usr/bin/env python3
"""Fail-fast filesystem capacity guard for disposable PostgreSQL test clusters."""
import os
import sys

DEFAULT_MIN_FREE_BYTES = 1024 * 1024 * 1024
DEFAULT_MIN_FREE_INODES = 25_000


def positive_limit(name, default):
    raw = os.environ.get(name)
    if raw is None or raw == "":
        return default
    try:
        value = int(raw, 10)
    except ValueError as exc:
        raise ValueError(f"{name} must be a positive integer") from exc
    if value <= 0:
        raise ValueError(f"{name} must be a positive integer")
    return value


def inspect_capacity(path, statvfs=os.statvfs):
    stat = statvfs(path)
    available_bytes = stat.f_bavail * stat.f_frsize
    available_inodes = stat.f_favail
    if available_bytes < 0:
        raise RuntimeError("filesystem returned an invalid available-byte count")
    if available_inodes < 0:
        raise RuntimeError("filesystem does not report available inode capacity")
    return available_bytes, available_inodes


def check_capacity(path, required_bytes, required_inodes, statvfs=os.statvfs):
    available_bytes, available_inodes = inspect_capacity(path, statvfs)
    print(
        f"ℹ️ PostgreSQL 测试目录文件系统容量：path={path} "
        f"available_bytes={available_bytes} required_bytes={required_bytes} "
        f"available_inodes={available_inodes} required_inodes={required_inodes}"
    )
    failures = []
    if available_bytes < required_bytes:
        failures.append(
            f"可用空间不足：{available_bytes} bytes，至少需要 {required_bytes} bytes"
        )
    if available_inodes < required_inodes:
        failures.append(
            f"可用 inode 不足：{available_inodes}，至少需要 {required_inodes}"
        )
    if failures:
        raise RuntimeError("；".join(failures))
    return available_bytes, available_inodes


def main():
    path = sys.argv[1] if len(sys.argv) > 1 else "/var/lib/postgresql"
    required_bytes = positive_limit(
        "S5M_TEST_MIN_FREE_BYTES", DEFAULT_MIN_FREE_BYTES
    )
    required_inodes = positive_limit(
        "S5M_TEST_MIN_FREE_INODES", DEFAULT_MIN_FREE_INODES
    )
    try:
        check_capacity(path, required_bytes, required_inodes)
    except (OSError, RuntimeError, ValueError) as exc:
        print(f"❌ PostgreSQL 测试容量预检失败：{exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
