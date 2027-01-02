#!/usr/bin/env python3
"""Regression tests for the PostgreSQL runner's external-database safety gate."""
import importlib.util
import os
import pathlib
import subprocess
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock

ROOT = pathlib.Path(__file__).resolve().parents[2]
RUNNER = ROOT / "scripts/lib/run-postgres-tests.sh"
CAPACITY_GUARD = ROOT / "scripts/lib/postgres-test-capacity.py"
SPEC = importlib.util.spec_from_file_location("postgres_test_capacity", CAPACITY_GUARD)
CAPACITY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CAPACITY)


class FilesystemCapacityGuardTests(unittest.TestCase):
    @staticmethod
    def stat(bytes_free=2 * 1024**3, inodes_free=100_000):
        return SimpleNamespace(f_bavail=bytes_free, f_frsize=1, f_favail=inodes_free)

    def test_capacity_above_both_limits_passes(self):
        result = CAPACITY.check_capacity("/test", 1024, 100, lambda _path: self.stat())
        self.assertEqual(result, (2 * 1024**3, 100_000))

    def test_insufficient_bytes_fail(self):
        with self.assertRaisesRegex(RuntimeError, "可用空间不足"):
            CAPACITY.check_capacity("/test", 3 * 1024**3, 100, lambda _path: self.stat())

    def test_insufficient_inodes_fail(self):
        with self.assertRaisesRegex(RuntimeError, "可用 inode 不足"):
            CAPACITY.check_capacity("/test", 1024, 100_001, lambda _path: self.stat())

    def test_statvfs_error_fails_closed(self):
        def fail(_path):
            raise OSError("statvfs unavailable")
        with self.assertRaisesRegex(OSError, "statvfs unavailable"):
            CAPACITY.check_capacity("/test", 1, 1, fail)

    def test_unknown_inode_capacity_fails_closed(self):
        with self.assertRaisesRegex(RuntimeError, "does not report available inode"):
            CAPACITY.check_capacity("/test", 1, 1, lambda _path: self.stat(inodes_free=-1))

    def test_non_positive_threshold_is_rejected(self):
        with mock.patch.dict(os.environ, {"S5M_TEST_MIN_FREE_BYTES": "0"}):
            with self.assertRaisesRegex(ValueError, "positive integer"):
                CAPACITY.positive_limit("S5M_TEST_MIN_FREE_BYTES", 1)


class ExternalDatabaseGuardTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = pathlib.Path(self.tmp.name)
        self.build = self.root / "build"
        self.build.mkdir()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.marker = self.root / "go-invoked"
        go = self.bin / "go"
        go.write_text(
            "#!/usr/bin/env bash\nprintf '%s\\n' \"$*\" > \"$GO_MARKER\"\n",
            encoding="utf-8",
        )
        go.chmod(0o755)
        self.env = os.environ.copy()
        self.env.update({
            "PATH": str(self.bin) + os.pathsep + self.env.get("PATH", ""),
            "LANG": "C.UTF-8",
            "LC_ALL": "C.UTF-8",
            "GO_MARKER": str(self.marker),
            "S5M_INSTALL_TEST_USE_EXTERNAL_DATABASE": "1",
            "S5M_TEST_RACE": "0",
            "S5M_TEST_DATABASE_IS_DISPOSABLE": "1",
            "S5M_TEST_DATABASE_URL": "postgres://postgres:pw@localhost:5432/s5m_test?sslmode=disable",
            "S5M_TEST_APP_DATABASE_URL": "postgres://app:pw@127.0.0.1:5432/s5m_test?sslmode=disable",
        })
        self.env.pop("BASH_ENV", None)

    def run_runner(self):
        return subprocess.run(
            ["bash", str(RUNNER), str(self.build), "1", "1", "50"],
            env=self.env, text=True, encoding="utf-8", errors="replace",
            capture_output=True, check=False,
        )


    def test_local_runner_reports_filesystem_capacity_before_cluster_creation(self):
        source = RUNNER.read_text(encoding="utf-8")
        guard = source.index('postgres-test-capacity.py" /var/lib/postgresql')
        create = source.index('TEST_ROOT="$(mktemp -d /var/lib/postgresql/s5m-installer-test.XXXXXX)"')
        cleanup_function = source.index("cleanup_test_cluster() {")
        cleanup_report = source.index('cat "$CAPACITY_REPORT"', cleanup_function)
        monitor = source.index("CAPACITY_MONITOR_PID=$!")
        initdb = source.index('runuser -u postgres -- "$PG_BIN/initdb"', monitor)
        self.assertLess(guard, create)
        self.assertIn("S5M_TEST_MIN_FREE_BYTES", CAPACITY_GUARD.read_text(encoding="utf-8"))
        self.assertIn("S5M_TEST_MIN_FREE_INODES", CAPACITY_GUARD.read_text(encoding="utf-8"))
        self.assertLess(cleanup_function, cleanup_report)
        self.assertLess(create, monitor)
        self.assertLess(monitor, initdb)
        self.assertIn("os.statvfs(path)", source)
        self.assertIn("minimum_available_bytes", source)
        self.assertIn("minimum_available_inodes", source)
        self.assertIn('dirname -- "${BASH_SOURCE[0]}"', source)
        self.assertNotIn('dirname -- "\\${BASH_SOURCE[0]}"', source)

    def test_port_start_log_uses_braced_printf_expansion(self):
        source = RUNNER.read_text(encoding="utf-8")
        self.assertIn("127.0.0.1:%s，尝试 %s/5", source)
        self.assertIn('"\u0024{TEST_PORT}" "\u0024{attempt}"', source)
        # Keep argv ASCII-only: some minimal Debian locales cannot encode
        # Chinese/emoji when Python launches a subprocess. The source assertions
        # above verify the real log format; this checks nounset-safe expansion.
        command = (
            "set -Eeuo pipefail; TEST_PORT=54321; attempt=1; "
            "printf 'port=%s attempt=%s\\n' "
            '"\u0024{TEST_PORT}" "\u0024{attempt}"'
        )
        result = subprocess.run(
            ["bash", "-c", command], text=True, encoding="utf-8",
            errors="replace", capture_output=True, check=False,
            env={**os.environ, "LANG": "C.UTF-8", "LC_ALL": "C.UTF-8"},
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("port=54321", result.stdout)
        self.assertIn("attempt=1", result.stdout)

    def test_allows_disposable_localhost_database(self):
        result = self.run_runner()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(self.marker.exists())
        self.assertEqual(self.marker.read_text().strip(), "test -p 1 ./...")

    def test_external_runner_combines_complete_suite_with_race_detector(self):
        self.env["S5M_TEST_RACE"] = "1"
        self.env["CGO_ENABLED"] = "1"
        result = self.run_runner()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.marker.read_text().strip(), "test -race -p 1 ./...")

    def test_race_mode_requires_cgo(self):
        self.env["S5M_TEST_RACE"] = "1"
        self.env["CGO_ENABLED"] = "0"
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("CGO_ENABLED=1", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_race_mode_rejects_unknown_values(self):
        self.env["S5M_TEST_RACE"] = "yes"
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("只能设置为 0 或 1", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_requires_explicit_disposable_confirmation(self):
        self.env.pop("S5M_TEST_DATABASE_IS_DISPOSABLE")
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("必须显式确认", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_rejects_remote_database_host(self):
        self.env["S5M_TEST_DATABASE_URL"] = (
            "postgres://postgres:pw@production.example:5432/s5m_test"
        )
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("拒绝不安全", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_rejects_non_test_database_name(self):
        self.env["S5M_TEST_APP_DATABASE_URL"] = (
            "postgres://app:pw@localhost:5432/production"
        )
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("拒绝不安全", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_rejects_non_postgres_scheme(self):
        self.env["S5M_TEST_DATABASE_URL"] = "https://localhost/s5m_test"
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(self.marker.exists())

    def test_rejects_query_parameter_host_override(self):
        self.env["S5M_TEST_DATABASE_URL"] = (
            "postgres://postgres:pw@localhost:5432/s5m_test?host=production.example"
        )
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("host or database", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_rejects_query_parameter_database_override(self):
        self.env["S5M_TEST_APP_DATABASE_URL"] = (
            "postgres://app:pw@localhost:5432/s5m_test?dbname=production"
        )
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("host or database", result.stderr)
        self.assertFalse(self.marker.exists())

    def test_rejects_encoded_query_parameter_host_override(self):
        self.env["S5M_TEST_DATABASE_URL"] = (
            "postgres://postgres:pw@localhost:5432/s5m_test?%68ost=production.example"
        )
        result = self.run_runner()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("host or database", result.stderr)
        self.assertFalse(self.marker.exists())


if __name__ == "__main__":
    unittest.main()
