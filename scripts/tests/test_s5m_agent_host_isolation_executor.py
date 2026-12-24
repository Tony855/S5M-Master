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

    def test_disable_is_rejected(self):
        with self.assertRaisesRegex(executor.ExecutorError, "disable is not supported"):
            self.apply(self.request(enabled=False))
        self.assertFalse(self.policy_path.exists())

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

    def test_prepare_disable_persists_single_use_challenge_without_host_mutation(self):
        challenge_path = self.state_path.parent / "disable-challenge.json"
        inspection = {
            "version": 1, "scope": "linux-docker-host", "mutated_host_state": False,
            "container": {"id": "a" * 64, "name": "s5m-agent"},
            "published_bindings": [{"host_ip": "192.168.1.2", "host_port": 8080,
                                    "container_port": 80, "protocol": "tcp"}],
            "snapshot_sha256": "b" * 64, "requires_confirmation": True,
        }
        def inspect(command, **kwargs):
            self.assertIn("--inspect-disable", command)
            self.assertIn("--container", command)
            return SimpleNamespace(returncode=0, stdout=json.dumps(inspection), stderr="")
        result = executor.prepare_disable_request(
            {"version": 1, "operation": "prepare_disable"}, runner=inspect,
            controller=self.controller, challenge_path=challenge_path,
            require_root=False, now=1000,
        )
        stored = json.loads(challenge_path.read_text())
        self.assertEqual(result["status"], "prepared")
        self.assertEqual(result["expires_at"], 1120)
        self.assertEqual(result["snapshot_sha256"], "b" * 64)
        self.assertTrue(result["requires_confirmation"])
        self.assertFalse(result["mutated_host_state"])
        self.assertEqual(stored["challenge_id"], result["challenge_id"])
        self.assertEqual(stored["token_sha256"],
                         __import__("hashlib").sha256(result["challenge_token"].encode()).hexdigest())
        self.assertNotIn("challenge_token", stored)
        self.assertFalse(stored["used"])

    def test_prepare_disable_rejects_unverified_or_mutating_inspection(self):
        for inspection in (
            {"version": 1, "scope": "linux-docker-host", "mutated_host_state": True},
            {"version": 1, "scope": "linux-docker-host", "mutated_host_state": False,
             "container": {"id": "x"}, "published_bindings": [],
             "snapshot_sha256": "b" * 64, "requires_confirmation": False},
        ):
            with self.subTest(inspection=inspection):
                def inspect(command, **kwargs):
                    return SimpleNamespace(returncode=0, stdout=json.dumps(inspection), stderr="")
                with self.assertRaises(executor.ExecutorError):
                    executor.prepare_disable_request(
                        {"version": 1, "operation": "prepare_disable"}, runner=inspect,
                        controller=self.controller,
                        challenge_path=self.state_path.parent / "challenge.json",
                        require_root=False, now=1000,
                    )

    def test_prepare_disable_rejects_arbitrary_request_fields(self):
        with self.assertRaisesRegex(executor.ExecutorError, "invalid disable preflight"):
            executor.prepare_disable_request(
                {"version": 1, "operation": "prepare_disable", "container": "other"},
                controller=self.controller, challenge_path=self.state_path.parent / "challenge.json",
                require_root=False, now=1000,
            )

    def test_duplicate_json_members_are_rejected(self):
        with self.assertRaisesRegex(executor.ExecutorError, "duplicate"):
            json.loads('{"generation":1,"generation":2}', object_pairs_hook=executor._pairs_no_duplicates)


if __name__ == "__main__":
    unittest.main()
