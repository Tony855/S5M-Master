import importlib.util
import json
import stat
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

MODULE = Path(__file__).parents[1] / "lib" / "linux-docker-host-isolation.py"
SPEC = importlib.util.spec_from_file_location("host_isolation", MODULE)
host = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(host)


class PolicyTests(unittest.TestCase):
    def write_policy(self, root, payload, mode=0o600):
        path = Path(root) / "policy.json"
        path.write_text(json.dumps(payload), encoding="utf-8")
        path.chmod(mode)
        return path

    def trusted_root_file(self, mode=0o600):
        return SimpleNamespace(st_mode=stat.S_IFREG | mode, st_uid=0)

    def valid(self):
        return {"version": 1, "trusted_sources": {
            "ipv4": ["192.0.2.0/24"], "ipv6": ["2001:db8:1::/48"]}}

    def load_as_root_owned(self, path):
        with patch.object(Path, "lstat", return_value=self.trusted_root_file()):
            return host.load_policy(path)

    def test_accepts_canonical_dual_stack_policy(self):
        with tempfile.TemporaryDirectory() as root:
            path = self.write_policy(root, self.valid())
            self.assertEqual(self.load_as_root_owned(path), self.valid())

    def test_rejects_default_route(self):
        with tempfile.TemporaryDirectory() as root:
            value = self.valid()
            value["trusted_sources"]["ipv4"] = ["0.0.0.0/0"]
            path = self.write_policy(root, value)
            with self.assertRaises(host.PolicyError):
                self.load_as_root_owned(path)

    def test_rejects_family_mismatch_and_host_bits(self):
        for cidr in ("2001:db8::/32", "192.0.2.7/24"):
            with self.subTest(cidr=cidr), tempfile.TemporaryDirectory() as root:
                value = self.valid()
                value["trusted_sources"]["ipv4"] = [cidr]
                path = self.write_policy(root, value)
                with self.assertRaises(host.PolicyError):
                    self.load_as_root_owned(path)

    def test_rejects_writable_policy(self):
        with tempfile.TemporaryDirectory() as root:
            path = self.write_policy(root, self.valid(), 0o666)
            with patch.object(Path, "lstat", return_value=self.trusted_root_file(0o666)):
                with self.assertRaises(host.PolicyError):
                    host.load_policy(path)

    def test_rejects_non_root_owner_and_symlink(self):
        with tempfile.TemporaryDirectory() as root:
            path = self.write_policy(root, self.valid())
            with patch.object(Path, "lstat", return_value=SimpleNamespace(
                    st_mode=stat.S_IFREG | 0o600, st_uid=1000)):
                with self.assertRaises(host.PolicyError):
                    host.load_policy(path)
            link = Path(root) / "link.json"
            link.symlink_to(path)
            with self.assertRaises(host.PolicyError):
                host.load_policy(link)

    def test_discovers_both_host_binding_families_without_static_container_ip(self):
        document = [{
            "State": {"Running": True},
            "NetworkSettings": {
                "Networks": {"bridge": {"IPAddress": "172.18.0.4", "GlobalIPv6Address": "2001:db8::4"}},
                "Ports": {"80/tcp": [
                    {"HostIp": "0.0.0.0", "HostPort": "8080"},
                    {"HostIp": "::", "HostPort": "8080"}],
                    "7890/udp": None}
            }
        }]
        result = host.normalize_docker_inspect(document)
        self.assertEqual(len(result), 2)
        self.assertEqual(result[0]["container_addresses"], ["172.18.0.4", "2001:db8::4"])
        self.assertEqual({x["host_ip"] for x in result}, {"0.0.0.0", "::"})

    def test_rejects_unclassifiable_topology(self):
        with self.assertRaises(host.PolicyError):
            host.normalize_docker_inspect([{"State": {"Running": True}, "NetworkSettings": {}}])


if __name__ == "__main__":
    unittest.main()
