#!/usr/bin/env python3
"""Regression tests for Mihomo Release response parsing."""
import json
import subprocess
import sys
import unittest
from pathlib import Path

PARSER = Path(__file__).with_name("parse-mihomo-release.py")
TAG = "v1.19.34"


def asset(name, url=None):
    return {
        "name": name,
        "browser_download_url": url or (
            f"https://github.com/MetaCubeX/mihomo/releases/download/{TAG}/{name}"
        ),
    }


class ReleaseParserTests(unittest.TestCase):
    def run_parser(self, raw, arch="amd64"):
        return subprocess.run(
            [sys.executable, str(PARSER), arch],
            input=raw,
            text=True,
            capture_output=True,
            check=False,
        )

    def valid_release(self, arch="amd64"):
        name = (
            f"mihomo-linux-amd64-v1-{TAG}.gz"
            if arch == "amd64"
            else f"mihomo-linux-arm64-{TAG}.gz"
        )
        return json.dumps({"tag_name": TAG, "assets": [asset(name)]})

    def test_valid_amd64_and_arm64(self):
        for arch in ("amd64", "arm64"):
            with self.subTest(arch=arch):
                result = self.run_parser(self.valid_release(arch), arch)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue(result.stdout.startswith(TAG + "\t"))

    def test_truncated_or_non_json_response_is_clean_error(self):
        for raw in ("{", "<html>rate limited</html>", ""):
            with self.subTest(raw=raw):
                result = self.run_parser(raw)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("不是有效 JSON", result.stderr)
                self.assertNotIn("Traceback", result.stderr)

    def test_wrong_top_level_shape_is_clean_error(self):
        result = self.run_parser("[]")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("顶层必须是对象", result.stderr)
        self.assertNotIn("Traceback", result.stderr)

    def test_missing_or_malformed_assets_is_clean_error(self):
        for raw in (
            json.dumps({"tag_name": TAG}),
            json.dumps({"tag_name": TAG, "assets": {}}),
            json.dumps({"tag_name": TAG, "assets": [None]}),
        ):
            with self.subTest(raw=raw):
                result = self.run_parser(raw)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("Traceback", result.stderr)

    def test_duplicate_matching_assets_are_rejected(self):
        name = f"mihomo-linux-amd64-v1-{TAG}.gz"
        raw = json.dumps({"tag_name": TAG, "assets": [asset(name), asset(name)]})
        result = self.run_parser(raw)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("重复匹配", result.stderr)

    def test_untrusted_asset_url_is_rejected(self):
        name = f"mihomo-linux-amd64-v1-{TAG}.gz"
        raw = json.dumps({
            "tag_name": TAG,
            "assets": [asset(name, "https://evil.example/file.gz")],
        })
        result = self.run_parser(raw)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("没有唯一匹配", result.stderr)

    def test_invalid_architecture_is_rejected(self):
        result = self.run_parser(self.valid_release(), "mips")
        self.assertNotEqual(result.returncode, 0)


if __name__ == "__main__":
    unittest.main(verbosity=2)
