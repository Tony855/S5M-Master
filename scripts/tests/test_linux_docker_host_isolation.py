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
            with patch.object(Path, "lstat", return_value=self.trusted_root_file(mode=0o666)):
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

    def test_nft_renderer_covers_input_and_dnat_forward_for_both_families(self):
        policy = {"version": 1, "trusted_sources": {
            "ipv4": ["192.0.2.0/24"], "ipv6": ["2001:db8:1::/48"]}}
        mappings = [{
            "host_ip": "0.0.0.0", "host_port": 8080, "container_port": 80,
            "protocol": "tcp", "container_addresses": ["172.18.0.4", "2001:db8::4"]},
            {
            "host_ip": "::", "host_port": 8080, "container_port": 80,
            "protocol": "tcp", "container_addresses": ["172.18.0.4", "2001:db8::4"]}]
        script, digest = host.render_nftables(policy, mappings)
        self.assertEqual(len(digest), 64)
        self.assertTrue(script.endswith("\n"))
        self.assertIn("\nadd set inet", script)
        self.assertNotIn("\\n", script)
        self.assertIn("hook input priority -10", script)
        self.assertIn("trusted4 { type ipv4_addr; flags interval; }", script)
        self.assertIn("trusted6 { type ipv6_addr; flags interval; }", script)
        self.assertIn("hook forward priority -10", script)
        self.assertIn("ip saddr @trusted4", script)
        self.assertIn("ip6 saddr @trusted6", script)
        self.assertIn("ct status dnat ip daddr 172.18.0.4 tcp dport 80", script)
        self.assertIn("ct status dnat ip6 daddr 2001:db8::4 tcp dport 80", script)
        self.assertIn("tcp dport 8080 drop", script)
        self.assertNotIn("flush ruleset", script)
        self.assertNotIn("DOCKER-USER", script)

    def test_loopback_publications_remain_local_without_trusted_cidrs(self):
        policy = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": []}}
        mappings = [
            {"host_ip": "127.0.0.1", "host_port": 8080, "container_port": 80,
             "protocol": "tcp", "container_addresses": ["172.18.0.4"]},
            {"host_ip": "::1", "host_port": 8081, "container_port": 80,
             "protocol": "tcp", "container_addresses": ["2001:db8::4"]},
        ]
        script, _ = host.render_nftables(policy, mappings)
        self.assertIn('iifname "lo" ip daddr 127.0.0.1 tcp dport 8080 accept', script)
        self.assertIn('ip daddr 127.0.0.1 tcp dport 8080 drop', script)
        self.assertIn('iifname "lo" ip6 daddr ::1 tcp dport 8081 accept', script)
        self.assertIn('ip6 daddr ::1 tcp dport 8081 drop', script)
        self.assertNotIn("s5m-host-input-allow", script)
        self.assertNotIn("s5m-host-forward-allow", script)
        self.assertNotIn("ct status dnat", script)

    def test_empty_trusted_sources_disable_remote_inbound_rules_by_default(self):
        policy = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": []}}
        mappings = [{
            "host_ip": "0.0.0.0", "host_port": 8080, "container_port": 80,
            "protocol": "tcp", "container_addresses": ["172.18.0.4"]}]
        script, _ = host.render_nftables(policy, mappings)
        self.assertNotIn("add element", script)
        self.assertNotIn("s5m-host-input-allow", script)
        self.assertNotIn("s5m-host-input-deny", script)
        self.assertNotIn("s5m-host-forward-allow", script)
        self.assertNotIn("s5m-host-forward-deny", script)
        coverage = host.binding_rule_coverage(mappings[0], "", policy)
        self.assertFalse(coverage["isolation_enabled"])
        self.assertTrue(coverage["verified"])

    def test_prestart_guard_does_not_block_remote_registration_when_default_off(self):
        policy = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": []}}
        bindings = [
            {"host_ip": "0.0.0.0", "host_port": 80, "protocol": "tcp"},
            {"host_ip": "127.0.0.1", "host_port": 7890, "protocol": "tcp"},
        ]
        script, _ = host.render_prestart_nftables(policy, bindings)
        self.assertNotIn("s5m-host-prestart-input-deny", script)
        self.assertNotIn("s5m-host-prestart-forward-deny", script)
        self.assertIn('iifname "lo" ip daddr 127.0.0.1 tcp dport 7890 accept', script)
        self.assertIn("s5m-host-prestart-loopback-deny", script)


    def test_prestart_guard_matches_original_dnat_tuple_without_container_ip(self):
        policy = {"version": 1, "trusted_sources": {
            "ipv4": ["192.0.2.0/24"], "ipv6": ["2001:db8:1::/48"]}}
        bindings = [
            {"host_ip": "198.51.100.10", "host_port": 8443, "protocol": "tcp"},
            {"host_ip": "::", "host_port": 9443, "protocol": "tcp"},
            {"host_ip": "127.0.0.1", "host_port": 8080, "protocol": "tcp"},
        ]
        script, digest = host.render_prestart_nftables(policy, bindings)
        self.assertEqual(len(digest), 64)
        self.assertIn("trusted4 { type ipv4_addr; flags interval; }", script)
        self.assertIn("trusted6 { type ipv6_addr; flags interval; }", script)
        self.assertIn("ct status dnat ct original protocol tcp ct original proto-dst 8443", script)
        self.assertIn("ct original ip daddr 198.51.100.10", script)
        self.assertIn("meta nfproto ipv6 ct status dnat ct original protocol tcp ct original proto-dst 9443", script)
        self.assertIn("ip6 saddr @trusted6 accept", script)
        self.assertIn("s5m-host-prestart-forward-deny", script)
        self.assertIn('iifname "lo" ip daddr 127.0.0.1 tcp dport 8080 accept', script)
        self.assertNotIn("container_addresses", script)
        self.assertNotIn("flush ruleset", script)

    def test_prestart_binding_schema_rejects_invalid_or_empty_bindings(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "bindings.json"
            path.write_text(json.dumps({"version": 1, "bindings": []}), encoding="utf-8")
            path.chmod(0o600)
            with patch.object(Path, "lstat", return_value=self.trusted_root_file()):
                with self.assertRaises(host.PolicyError):
                    host.load_prestart_bindings(path)
            path.write_text(json.dumps({"version": 1, "bindings": [
                {"host_ip": "192.0.2.1", "host_port": 65536, "protocol": "tcp"}]}), encoding="utf-8")
            with patch.object(Path, "lstat", return_value=self.trusted_root_file()):
                with self.assertRaises(host.PolicyError):
                    host.load_prestart_bindings(path)

    def test_nft_table_ownership_requires_exact_s5m_marker(self):
        owned = json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host","comment":"s5m-agent-host-isolation-owned-v1"}}]})
        foreign = json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host","comment":"another-service"}}]})
        legacy = json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host"}},{"chain":{"family":"inet","table":"s5m_agent_host","name":"input_guard","comment":"s5m-agent-host-isolation-owned-v1"}}]})
        self.assertTrue(host.nft_table_has_s5m_ownership(owned))
        self.assertFalse(host.nft_table_has_s5m_ownership(foreign))
        self.assertFalse(host.nft_table_has_s5m_ownership(legacy))
        self.assertFalse(host.nft_table_has_s5m_ownership("not-json"))

    def test_legacy_table_ownership_requires_complete_s5m_only_structure(self):
        entries = [
            {"table": {"family": "inet", "name": "s5m_agent_host"}},
            {"chain": {"family": "inet", "table": "s5m_agent_host", "name": "input_guard",
                       "type": "filter", "hook": "input", "prio": -10, "policy": "accept"}},
            {"chain": {"family": "inet", "table": "s5m_agent_host", "name": "forward_guard",
                       "type": "filter", "hook": "forward", "prio": -10, "policy": "accept"}},
            {"set": {"family": "inet", "table": "s5m_agent_host", "name": "trusted4",
                     "type": "ipv4_addr", "flags": ["interval"]}},
            {"set": {"family": "inet", "table": "s5m_agent_host", "name": "trusted6",
                     "type": "ipv6_addr", "flags": ["interval"]}},
        ]
        for chain, comment in (
            ("input_guard", "s5m-host-input-allow"),
            ("input_guard", "s5m-host-input-deny"),
            ("input_guard", "s5m-host-loopback-allow"),
            ("input_guard", "s5m-host-loopback-deny"),
            ("forward_guard", "s5m-host-forward-allow"),
            ("forward_guard", "s5m-host-forward-deny"),
        ):
            entries.append({"rule": {"family": "inet", "table": "s5m_agent_host",
                                     "chain": chain, "comment": comment, "expr": []}})
        legacy = json.dumps({"nftables": entries})
        self.assertTrue(host.nft_table_is_legacy_s5m_owned(legacy))

        foreign_rule = json.loads(legacy)
        foreign_rule["nftables"].append({"rule": {
            "family": "inet", "table": "s5m_agent_host", "chain": "input_guard",
            "comment": "administrator-custom-rule", "expr": []}})
        self.assertFalse(host.nft_table_is_legacy_s5m_owned(json.dumps(foreign_rule)))

        incomplete = json.loads(legacy)
        incomplete["nftables"] = incomplete["nftables"][:-1]
        self.assertFalse(host.nft_table_is_legacy_s5m_owned(json.dumps(incomplete)))

        marked_foreign = json.loads(legacy)
        marked_foreign["nftables"][0]["table"]["comment"] = "another-service"
        self.assertFalse(host.nft_table_is_legacy_s5m_owned(json.dumps(marked_foreign)))

    def test_disable_stops_only_s5m_units_and_deletes_only_owned_table(self):
        calls = []
        present = [True]
        owned = json.dumps({"nftables":[{"table":{
            "family":"inet","name":"s5m_agent_host",
            "comment":"s5m-agent-host-isolation-owned-v1"}}]})
        def runner(command, **kwargs):
            calls.append(command)
            if command[:3] == ["nft", "list", "table"]:
                if present[0]:
                    return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host {}", stderr="")
                return SimpleNamespace(returncode=1, stdout="", stderr="Error: No such file or directory")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=owned, stderr="")
            if command[:2] == ["systemctl", "disable"]:
                self.assertEqual(command[2], "--now")
                self.assertTrue(command[3].startswith("s5m-agent-host-isolation-"))
                self.assertNotEqual(command[3], "s5m-agent-host-isolation-reconcile.service")
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:2] == ["systemctl", "stop"]:
                self.assertEqual(command[2], "s5m-agent-host-isolation-reconcile.service")
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:3] == ["nft", "delete", "table"]:
                present[0] = False
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            result = host.disable_host_isolation(runner=runner)
        self.assertTrue(result["verified"])
        self.assertTrue(result["disabled"])
        self.assertEqual(calls.count(["nft", "delete", "table", "inet", "s5m_agent_host"]), 1)
        self.assertEqual(sum(command[:3] == ["nft", "list", "table"] for command in calls), 3)
        self.assertFalse(any("flush" in command for command in calls))

    def test_disable_removes_verified_legacy_s5m_table(self):
        calls = []
        present = [True]
        entries = [
            {"table": {"family": "inet", "name": "s5m_agent_host"}},
            {"chain": {"family": "inet", "table": "s5m_agent_host", "name": "input_guard",
                       "type": "filter", "hook": "input", "prio": -10, "policy": "accept"}},
            {"chain": {"family": "inet", "table": "s5m_agent_host", "name": "forward_guard",
                       "type": "filter", "hook": "forward", "prio": -10, "policy": "accept"}},
            {"set": {"family": "inet", "table": "s5m_agent_host", "name": "trusted4",
                     "type": "ipv4_addr", "flags": ["interval"]}},
            {"set": {"family": "inet", "table": "s5m_agent_host", "name": "trusted6",
                     "type": "ipv6_addr", "flags": ["interval"]}},
        ]
        for chain, comment in (
            ("input_guard", "s5m-host-input-allow"),
            ("input_guard", "s5m-host-input-deny"),
            ("input_guard", "s5m-host-loopback-allow"),
            ("input_guard", "s5m-host-loopback-deny"),
            ("forward_guard", "s5m-host-forward-allow"),
            ("forward_guard", "s5m-host-forward-deny"),
        ):
            entries.append({"rule": {"family": "inet", "table": "s5m_agent_host",
                                     "chain": chain, "comment": comment, "expr": []}})
        legacy = json.dumps({"nftables": entries})
        def runner(command, **kwargs):
            calls.append(command)
            if command[:3] == ["nft", "list", "table"]:
                if present[0]:
                    return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host {}", stderr="")
                return SimpleNamespace(returncode=1, stdout="", stderr="Error: No such file or directory")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=legacy, stderr="")
            if command[:2] == ["systemctl", "disable"] or command[:2] == ["systemctl", "stop"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:3] == ["nft", "delete", "table"]:
                present[0] = False
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            result = host.disable_host_isolation(runner=runner)
        self.assertTrue(result["verified"])
        self.assertTrue(result["disabled"])
        self.assertEqual(calls.count(["nft", "delete", "table", "inet", "s5m_agent_host"]), 1)

    def test_disable_refuses_foreign_table_before_stopping_services(self):
        foreign = json.dumps({"nftables":[{"table":{
            "family":"inet","name":"s5m_agent_host","comment":"another-service"}}]})
        calls = []
        def runner(command, **kwargs):
            calls.append(command)
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host {}", stderr="")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=foreign, stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            with self.assertRaisesRegex(host.PolicyError, "verified S5M ownership"):
                host.disable_host_isolation(runner=runner)
        self.assertFalse(any(command[:2] == ["systemctl", "disable"] for command in calls))
        self.assertFalse(any(command[:2] == ["nft", "delete"] for command in calls))

    def test_disable_is_idempotent_when_owned_table_is_absent(self):
        calls = []
        def runner(command, **kwargs):
            calls.append(command)
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=1, stdout="", stderr="Error: No such file or directory")
            if command[:2] == ["systemctl", "disable"] or command[:2] == ["systemctl", "stop"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            result = host.disable_host_isolation(runner=runner)
        self.assertTrue(result["verified"])
        self.assertEqual(sum(command[:3] == ["nft", "list", "table"] for command in calls), 2)
        self.assertFalse(any(command[:2] == ["nft", "delete"] for command in calls))

    def test_apply_uses_check_then_single_batch_and_verifies_owned_table(self):
        calls = []
        def fake_runner(command, **kwargs):
            calls.append((command, kwargs))
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=1, stdout="", stderr="missing")
            if command[:3] == ["nft", "-c", "-f"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:2] == ["nft", "-f"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host","comment":"s5m-agent-host-isolation-owned-v1"}}]}), stderr="")
            if command[:3] == ["nft", "-a", "list"]:
                return SimpleNamespace(returncode=0, stdout='table inet s5m_agent_host { set trusted4 { type ipv4_addr; } set trusted6 { type ipv6_addr; } chain input_guard { } chain forward_guard { } }', stderr="")
            raise AssertionError(command)
        script = 'add table inet s5m_agent_host { comment "s5m-agent-host-isolation-owned-v1"; }' + chr(10)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            host.apply_nftables(script, runner=fake_runner)
        self.assertNotIn(chr(92) + "n", calls[1][1]["input"])
        self.assertEqual([c[0][:2] for c in calls],
                         [["nft", "list"], ["nft", "-c"], ["nft", "-f"], ["nft", "-a"], ["nft", "-j"]])
        self.assertIn("s5m-agent-host-isolation-owned-v1", calls[2][1]["input"])
        self.assertNotIn("flush ruleset", calls[2][1]["input"])

    def test_apply_refuses_existing_table_without_s5m_ownership_marker(self):
        calls = []
        legacy = 'table inet s5m_agent_host { chain input_guard { } chain forward_guard { } }'
        def fake_runner(command, **kwargs):
            calls.append((command, kwargs))
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=legacy, stderr="")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host"}}]}), stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            with self.assertRaisesRegex(host.PolicyError, "ownership could not be established safely"):
                host.apply_nftables("add table inet s5m_agent_host\\n", runner=fake_runner)
        self.assertEqual(len(calls), 2)
        self.assertFalse(any(item[0][:2] == ["nft", "-f"] for item in calls))

    def test_post_apply_verification_failure_restores_previous_prestart_guard(self):
        calls = []
        previous = 'table inet s5m_agent_host { comment "s5m-agent-host-isolation-owned-v1"; chain input_guard { type filter hook input priority -10; } comment "prestart-guard" }'
        def fake_runner(command, **kwargs):
            calls.append((command, kwargs))
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=previous, stderr="")
            if command[:4] == ["nft", "-j", "list", "table"]:
                reads = sum(1 for item in calls if item[0][:4] == ["nft", "-j", "list", "table"])
                comment = "s5m-agent-host-isolation-owned-v1" if reads == 1 else None
                table = {"family": "inet", "name": "s5m_agent_host"}
                if comment:
                    table["comment"] = comment
                return SimpleNamespace(returncode=0, stdout=json.dumps({"nftables":[{"table":table}]}), stderr="")
            if command[:3] == ["nft", "-c", "-f"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:3] == ["nft", "-a", "list"]:
                return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host { }", stderr="")
            if command[:2] == ["nft", "-f"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            with self.assertRaisesRegex(host.PolicyError, "previous S5M guard restored"):
                host.apply_nftables("add table inet s5m_agent_host" + chr(10), runner=fake_runner)
        restore_calls = [item for item in calls if item[0][:2] == ["nft", "-f"]]
        self.assertEqual(len(restore_calls), 2)
        self.assertIn("prestart-guard", restore_calls[1][1]["input"])
        self.assertIn("delete table inet s5m_agent_host" + chr(10), restore_calls[1][1]["input"])
        self.assertNotIn(chr(92) + "n", restore_calls[1][1]["input"])

    def test_apply_failure_does_not_attempt_destructive_followup_or_claim_success(self):
        calls = []
        previous = 'table inet s5m_agent_host { chain input_guard { type filter hook input priority -10; } comment "previous-guard" }'
        def fake_runner(command, **kwargs):
            calls.append((command, kwargs))
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=previous, stderr="")
            if command[:4] == ["nft", "-j", "list", "table"]:
                return SimpleNamespace(returncode=0, stdout=json.dumps({"nftables":[{"table":{"family":"inet","name":"s5m_agent_host","comment":"s5m-agent-host-isolation-owned-v1"}}]}), stderr="")
            if command[:3] == ["nft", "-c", "-f"]:
                return SimpleNamespace(returncode=0, stdout="", stderr="")
            if command[:2] == ["nft", "-f"]:
                return SimpleNamespace(returncode=1, stdout="", stderr="batch rejected")
            raise AssertionError(command)
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            with self.assertRaisesRegex(host.PolicyError, "atomic apply failed"):
                host.apply_nftables("add table inet s5m_agent_host\n", runner=fake_runner)
        self.assertEqual([item[0][:2] for item in calls],
                         [["nft", "list"], ["nft", "-j"], ["nft", "-c"], ["nft", "-f"]])
        self.assertEqual(calls[2][1]["input"], calls[3][1]["input"])
        self.assertFalse(any(item[0][:3] == ["nft", "-a", "list"] for item in calls))

    def test_apply_refuses_when_candidate_check_fails_without_applying(self):
        calls = []
        def fake_runner(command, **kwargs):
            calls.append(command)
            if command[:3] == ["nft", "list", "table"]:
                return SimpleNamespace(returncode=1, stdout="", stderr="missing")
            return SimpleNamespace(returncode=1, stdout="", stderr="syntax error")
        with tempfile.TemporaryDirectory() as root, patch.object(host, "LOCK_FILE", str(Path(root) / "lock")):
            with self.assertRaises(host.PolicyError):
                host.apply_nftables("add table inet s5m_agent_host\n", runner=fake_runner)
        self.assertFalse(any(c[:2] == ["nft", "-f"] for c in calls))

    def test_event_watcher_filters_exact_agent_container_lifecycle_events(self):
        watcher_path = Path(__file__).parents[1] / "lib" / "s5m-agent-host-isolation-events.py"
        watcher_spec = importlib.util.spec_from_file_location("host_events", watcher_path)
        watcher = importlib.util.module_from_spec(watcher_spec)
        watcher_spec.loader.exec_module(watcher)
        event = {"Type": "container", "Action": "start", "Actor": {"Attributes": {"name": "s5m-agent"}}}
        self.assertTrue(watcher.is_agent_event(event, "s5m-agent"))
        self.assertFalse(watcher.is_agent_event(event, "other-agent"))
        self.assertTrue(watcher.is_agent_event({"Type": "container", "Action": "start", "Actor": {"ID": "a" * 64, "Attributes": {"name": "renamed"}}}, "s5m-agent", "a" * 64))
        self.assertFalse(watcher.is_agent_event({"Type": "container", "Action": "connect", "Actor": {"Attributes": {"name": "s5m-agent"}}}, "s5m-agent"))
        self.assertTrue(watcher.is_agent_event({"Type": "container", "Action": "die", "Actor": {"Attributes": {"name": "/s5m-agent"}}}, "s5m-agent"))
        container_id = "a" * 64
        self.assertTrue(watcher.is_agent_event({"Type": "network", "Action": "connect",
            "Actor": {"Attributes": {"name": "bridge", "container": container_id}}}, "s5m-agent", container_id))
        self.assertTrue(watcher.is_agent_event({"Type": "network", "Action": "disconnect",
            "Actor": {"Attributes": {"name": "bridge", "container": container_id}}}, "s5m-agent", container_id))
        self.assertFalse(watcher.is_agent_event({"Type": "network", "Action": "connect",
            "Actor": {"Attributes": {"name": "bridge", "container": "b" * 64}}}, "s5m-agent", container_id))
        self.assertFalse(watcher.is_agent_event({"Type": "network", "Action": "create",
            "Actor": {"Attributes": {"name": "bridge"}}}, "s5m-agent"))

    def test_live_trusted_sets_must_match_policy_exactly(self):
        script = ("add table inet s5m_agent_host\n"
                  "add set inet s5m_agent_host trusted4 { type ipv4_addr; }\n"
                  "add set inet s5m_agent_host trusted6 { type ipv6_addr; }\n"
                  "add element inet s5m_agent_host trusted4 { 192.0.2.0/24 }\n")
        output = """table inet s5m_agent_host {
 set trusted4 {
  type ipv4_addr
  flags interval
  elements = { 192.0.2.0/24 }
 }
 set trusted6 {
  type ipv6_addr
 }
 chain input_guard { }
 chain forward_guard { }
}"""
        self.assertTrue(host._rules_are_verified(script, output))
        drifted = output.replace("192.0.2.0/24", "192.0.2.0/24, 198.51.100.0/24")
        self.assertFalse(host._rules_are_verified(script, drifted))

    def test_binding_coverage_requires_each_published_port_rule(self):
        mapping = {"host_ip": "192.0.2.10", "host_port": 8443, "container_port": 443,
                   "protocol": "tcp", "container_addresses": ["172.18.0.4", "2001:db8::4"]}
        output = "\n".join([
            'ip daddr 192.0.2.10 tcp dport 8443 ip saddr @trusted4 accept comment "s5m-host-input-allow"',
            'ip daddr 192.0.2.10 tcp dport 8443 drop comment "s5m-host-input-deny"',
            'ct status dnat ip daddr 172.18.0.4 tcp dport 443 accept comment "s5m-host-forward-allow"',
            'ct status dnat ip daddr 172.18.0.4 tcp dport 443 drop comment "s5m-host-forward-deny"',
            'ct status dnat ip6 daddr 2001:db8::4 tcp dport 443 accept comment "s5m-host-forward-allow"',
            'ct status dnat ip6 daddr 2001:db8::4 tcp dport 443 drop comment "s5m-host-forward-deny"',
        ])
        self.assertTrue(host.binding_rule_coverage(mapping, output)["verified"])
        self.assertFalse(host.binding_rule_coverage(mapping, output.replace("172.18.0.4", "172.18.0.5"))["verified"])

    def test_wildcard_binding_coverage_requires_both_ip_families(self):
        mapping = {"host_ip": "", "host_port": 8080, "container_port": 80,
                   "protocol": "tcp", "container_addresses": ["172.18.0.4", "2001:db8::4"]}
        lines = [
            'tcp dport 8080 ip saddr @trusted4 accept comment "s5m-host-input-allow"',
            'tcp dport 8080 ip6 saddr @trusted6 accept comment "s5m-host-input-allow"',
            'tcp dport 8080 ip saddr @trusted4 drop comment "s5m-host-input-deny"',
            'tcp dport 8080 ip6 saddr @trusted6 drop comment "s5m-host-input-deny"',
            'ip daddr 172.18.0.4 tcp dport 80 accept comment "s5m-host-forward-allow"',
            'ip6 daddr 2001:db8::4 tcp dport 80 accept comment "s5m-host-forward-allow"',
            'ip daddr 172.18.0.4 tcp dport 80 drop comment "s5m-host-forward-deny"',
            'ip6 daddr 2001:db8::4 tcp dport 80 drop comment "s5m-host-forward-deny"',
        ]
        self.assertTrue(host.binding_rule_coverage(mapping, "\n".join(lines))["verified"])
        self.assertFalse(host.binding_rule_coverage(mapping, "\n".join(lines[:1] + lines[2:]))["verified"])

    def test_reconcile_state_is_timestamped_and_stale_state_fails(self):
        from datetime import datetime, timezone, timedelta
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "state" / "last-reconcile.json"
            now = datetime(2026, 12, 22, tzinfo=timezone.utc)
            host.record_reconcile("custom-agent", path, now=now)
            state, fresh = host._read_reconcile_state(path, now + timedelta(seconds=30))
            self.assertTrue(fresh)
            self.assertEqual(state["container"], "custom-agent")
            _, stale = host._read_reconcile_state(path, now + timedelta(seconds=host.RECONCILE_MAX_AGE_SECONDS + 1))
            self.assertFalse(stale)

    def test_boot_guard_is_required_before_docker(self):
        root = Path(__file__).parents[2]
        unit = root / "scripts/systemd/s5m-agent-host-isolation-boot-guard.service"
        content = unit.read_text(encoding="utf-8")
        self.assertIn("DefaultDependencies=no", content)
        self.assertIn("Before=docker.service", content)
        self.assertIn("RequiredBy=docker.service", content)
        self.assertIn("--apply-prestart", content)
        self.assertIn("/var/lib/s5m-agent-host-isolation/published-bindings.json", content)


    def test_host_evidence_does_not_require_boot_guard_without_publications(self):
        observed = {"id": "a" * 64, "name": "s5m-agent",
                    "image_id": "sha256:" + "b" * 64, "state": "running"}
        policy = self.valid()
        with tempfile.TemporaryDirectory() as root:
            policy_path = Path(root) / "host-policy.json"
            policy_path.write_text(json.dumps(policy), encoding="utf-8")
            unit_states = {
                "s5m-agent-host-isolation-events.service": {"active": True, "enabled": True},
                "s5m-agent-host-isolation-reconcile.timer": {"active": True, "enabled": True},
                "s5m-agent-host-isolation-boot-guard.service": {"active": False, "enabled": False},
            }
            with patch.object(host, "inspect_container_snapshot", return_value=(observed, [])), \
                 patch.object(host, "render_nftables", return_value=("empty-table-script", "a" * 64)), \
                 patch.object(host, "_rules_are_verified", return_value=True), \
                 patch.object(host, "_read_reconcile_state", return_value=(
                     {"container": "s5m-agent", "reconciled_at": "2026-12-22T00:00:00Z"}, True)), \
                 patch.object(host, "_systemd_unit_state", side_effect=lambda unit, runner: unit_states[unit]):
                def runner(command, **kwargs):
                    return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host {}", stderr="")
                evidence = host.build_host_evidence(
                    "s5m-agent", policy, runner=runner, policy_path=str(policy_path))
            self.assertFalse(evidence["boot_guard_required"])
            self.assertFalse(evidence["systemd"]["boot_guard"]["active"])
            self.assertTrue(evidence["health"]["verified"])
            self.assertNotIn("boot_guard_not_active_and_enabled", evidence["health"]["failure_reasons"])

    def test_host_evidence_requires_boot_guard_when_publications_exist(self):
        observed = {"id": "a" * 64, "name": "s5m-agent",
                    "image_id": "sha256:" + "b" * 64, "state": "running"}
        policy = self.valid()
        mapping = {"host_ip": "192.0.2.10", "host_port": 8443, "container_port": 443,
                   "protocol": "tcp", "container_addresses": ["172.18.0.4"]}
        with tempfile.TemporaryDirectory() as root:
            policy_path = Path(root) / "host-policy.json"
            policy_path.write_text(json.dumps(policy), encoding="utf-8")
            unit_states = {
                "s5m-agent-host-isolation-events.service": {"active": True, "enabled": True},
                "s5m-agent-host-isolation-reconcile.timer": {"active": True, "enabled": True},
                "s5m-agent-host-isolation-boot-guard.service": {"active": False, "enabled": False},
            }
            with patch.object(host, "inspect_container_snapshot", return_value=(observed, [mapping])), \
                 patch.object(host, "render_nftables", return_value=("published-table-script", "a" * 64)), \
                 patch.object(host, "_rules_are_verified", return_value=True), \
                 patch.object(host, "binding_rule_coverage", return_value={"verified": True}), \
                 patch.object(host, "_read_reconcile_state", return_value=(
                     {"container": "s5m-agent", "reconciled_at": "2026-12-22T00:00:00Z"}, True)), \
                 patch.object(host, "_systemd_unit_state", side_effect=lambda unit, runner: unit_states[unit]):
                def runner(command, **kwargs):
                    return SimpleNamespace(returncode=0, stdout="table inet s5m_agent_host {}", stderr="")
                evidence = host.build_host_evidence(
                    "s5m-agent", policy, runner=runner, policy_path=str(policy_path))
            self.assertTrue(evidence["boot_guard_required"])
            self.assertFalse(evidence["health"]["verified"])
            self.assertIn("boot_guard_not_active_and_enabled", evidence["health"]["failure_reasons"])

    def test_systemd_units_allow_netlink_for_nftables_controller(self):
        root = Path(__file__).parents[2]
        for unit in (
            "scripts/systemd/s5m-agent-host-isolation-events.service",
            "scripts/systemd/s5m-agent-host-isolation-reconcile.service",
            "scripts/systemd/s5m-agent-host-isolation-boot-guard.service",
        ):
            with self.subTest(unit=unit):
                content = (root / unit).read_text(encoding="utf-8")
                self.assertIn("RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK", content)
                self.assertIn("User=root", content)
                self.assertIn("ProtectSystem=strict", content)


if __name__ == "__main__":
    unittest.main()
