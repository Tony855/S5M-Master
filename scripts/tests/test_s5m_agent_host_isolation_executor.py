import importlib.util
import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace

MODULE = Path(__file__).parents[1] / "lib" / "s5m-agent-host-isolation-executor.py"
SPEC = importlib.util.spec_from_file_location("host_isolation_executor", MODULE)
executor = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(executor)


class HostIsolationExecutorTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        self.policy_path = root / "etc" / "host-isolation.json"
        self.policy_path.parent.mkdir(parents=True)
        self.state_path = root / "state" / "applied-policy.json"
        self.state_path.parent.mkdir(parents=True)
        self.controller = root / "controller.py"
        self.controller.write_text("# fixed test controller\n")
        self.policy = {
            "version": 1,
            "trusted_sources": {
                "ipv4": ["192.0.2.10", "198.51.100.0/24"],
                "ipv6": ["2001:db8::10/128"],
            },
        }
        _, self.digest = executor._canonical_policy(self.policy)

    def tearDown(self):
        self.tmp.cleanup()

    def request(self, generation=1, policy=None, enabled=True, digest=None):
        value = self.policy if policy is None else policy
        _, computed = executor._canonical_policy(value)
        return {
            "version": 1,
            "operation": "apply_policy",
            "generation": generation,
            "sha256": computed if digest is None else digest,
            "enabled": enabled,
            "policy": value,
        }

    def runner_ok(self, command, **kwargs):
        self.assertIn("--apply", command)
        self.assertIn("--write-evidence", command)
        self.assertIn("--container", command)
        self.assertEqual(command[command.index("--container") + 1], "s5m-agent")
        return SimpleNamespace(returncode=0, stdout=json.dumps({
            "verified": True, "host_evidence_verified": True,
        }), stderr="")

    def apply(self, request, runner=None):
        return executor.apply_request(
            request, runner=runner or self.runner_ok,
            policy_path=self.policy_path, state_path=self.state_path,
            controller=self.controller, require_root=False,
        )

    def test_apply_persists_policy_and_verified_generation(self):
        result = self.apply(self.request())
        self.assertEqual(result["status"], "success")
        self.assertEqual(result["generation"], 1)
        self.assertEqual(result["sha256"], self.digest)
        self.assertEqual(json.loads(self.policy_path.read_text()), executor._canonical_policy(self.policy)[0])
        self.assertEqual(json.loads(self.state_path.read_text()), {
            "version": 1, "generation": 1, "sha256": self.digest,
        })

    def test_identical_generation_replay_is_idempotent(self):
        first = self.apply(self.request())
        second = self.apply(self.request())
        self.assertEqual(first, second)

    def test_stale_generation_is_rejected(self):
        self.apply(self.request(generation=3))
        with self.assertRaisesRegex(executor.ExecutorError, "stale"):
            self.apply(self.request(generation=2))

    def test_enabled_policy_rejects_empty_allowlist_before_writing(self):
        empty = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": []}}
        with self.assertRaisesRegex(executor.ExecutorError, "requires at least one trusted CIDR"):
            self.apply(self.request(policy=empty, enabled=True))
        self.assertFalse(self.policy_path.exists())

    def test_same_generation_different_digest_is_rejected(self):
        self.apply(self.request())
        changed = {
            "version": 1,
            "trusted_sources": {"ipv4": ["203.0.113.10"], "ipv6": []},
        }
        with self.assertRaisesRegex(executor.ExecutorError, "different policy digest"):
            self.apply(self.request(policy=changed))

    def test_digest_mismatch_is_rejected_before_writing(self):
        with self.assertRaisesRegex(executor.ExecutorError, "SHA-256 mismatch"):
            self.apply(self.request(digest="0" * 64))
        self.assertFalse(self.policy_path.exists())

    def test_boolean_protocol_version_is_rejected(self):
        request = self.request()
        request["version"] = True
        with self.assertRaisesRegex(executor.ExecutorError, "unsupported executor protocol"):
            self.apply(request)

    def test_disable_removes_only_s5m_policy_state_after_verified_teardown(self):
        self.apply(self.request(generation=1))
        def disable(command, **kwargs):
            self.assertIn("--disable", command)
            self.assertNotIn("--apply", command)
            return SimpleNamespace(returncode=0, stdout=json.dumps({
                "scope": "linux-docker-host", "verified": True, "disabled": True,
            }), stderr="")
        result = self.apply(self.request(generation=2, enabled=False), runner=disable)
        self.assertTrue(result["verified"])
        self.assertTrue(result["disabled"])
        self.assertEqual(result["generation"], 2)
        self.assertFalse(self.policy_path.exists())
        self.assertEqual(json.loads(self.state_path.read_text()), {
            "version": 1, "generation": 2, "sha256": self.digest,
        })
        with self.assertRaisesRegex(executor.ExecutorError, "stale"):
            self.apply(self.request(generation=1))

    def test_disable_failure_keeps_policy_and_applied_state(self):
        self.apply(self.request(generation=1))
        def failed(command, **kwargs):
            self.assertIn("--disable", command)
            return SimpleNamespace(returncode=1, stdout="", stderr="foreign nftables table")
        with self.assertRaisesRegex(executor.ExecutorError, "failed to disable"):
            self.apply(self.request(generation=2, enabled=False), runner=failed)
        self.assertTrue(self.policy_path.exists())
        self.assertEqual(json.loads(self.state_path.read_text())["generation"], 2)

    def test_ipv4_mapped_ipv6_is_rejected(self):
        invalid = {"version": 1, "trusted_sources": {"ipv4": [], "ipv6": ["::ffff:192.0.2.1/128"]}}
        with self.assertRaisesRegex(executor.ExecutorError, "mapped IPv6"):
            self.apply(self.request(policy=invalid))

    def test_default_route_is_rejected(self):
        invalid = {"version": 1, "trusted_sources": {"ipv4": ["0.0.0.0/0"], "ipv6": []}}
        with self.assertRaisesRegex(executor.ExecutorError, "default route"):
            self.apply(self.request(policy=invalid))

    def test_unverified_controller_result_does_not_advance_journal(self):
        def failed_verification(command, **kwargs):
            return SimpleNamespace(returncode=0, stdout='{"verified":true,"host_evidence_verified":false}', stderr="")
        with self.assertRaisesRegex(executor.ExecutorError, "not verified"):
            self.apply(self.request(), runner=failed_verification)
        self.assertFalse(self.state_path.exists())

    def test_controller_failure_does_not_advance_journal(self):
        def failed_controller(command, **kwargs):
            return SimpleNamespace(returncode=1, stdout="", stderr="nft failure")
        with self.assertRaisesRegex(executor.ExecutorError, "controller failed"):
            self.apply(self.request(), runner=failed_controller)
        self.assertFalse(self.state_path.exists())

    def test_duplicate_json_members_are_rejected(self):
        with self.assertRaisesRegex(executor.ExecutorError, "duplicate"):
            json.loads('{"generation":1,"generation":2}', object_pairs_hook=executor._pairs_no_duplicates)


if __name__ == "__main__":
    unittest.main()
