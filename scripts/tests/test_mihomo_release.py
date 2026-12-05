from __future__ import annotations

import gzip
import hashlib
import importlib.util
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch


MODULE_PATH = Path(__file__).resolve().parents[1] / "lib" / "mihomo-release.py"
SPEC = importlib.util.spec_from_file_location("mihomo_release", MODULE_PATH)
assert SPEC and SPEC.loader
mihomo_release = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(mihomo_release)


class MihomoReleaseTests(unittest.TestCase):
    def release(self, *, arch="amd64", url_host="github.com", digest=None):
        tag = "v1.19.20"
        name = mihomo_release.expected_asset_name(arch, tag)
        payload = gzip.compress(b"mihomo-test-binary")
        checksum = digest or hashlib.sha256(payload).hexdigest()
        return (
            {"tag_name": tag, "assets": [{
                "name": name,
                "browser_download_url": (
                    f"https://{url_host}/MetaCubeX/mihomo/releases/download/{tag}/{name}"
                ),
                "digest": f"sha256:{checksum}",
            }]},
            payload,
        )

    def test_resolves_exact_amd64_asset(self):
        document, _ = self.release()
        tag, url, digest = mihomo_release.resolve_asset(document, "amd64")
        self.assertEqual(tag, "v1.19.20")
        self.assertIn("mihomo-linux-amd64-", url)
        self.assertEqual(len(digest), 64)

    def test_resolves_arm64_asset(self):
        document, _ = self.release(arch="arm64")
        self.assertIn("mihomo-linux-arm64-", mihomo_release.resolve_asset(document, "arm64")[1])

    def test_rejects_missing_digest(self):
        document, _ = self.release()
        document["assets"][0]["digest"] = None
        with self.assertRaises(mihomo_release.ReleaseError):
            mihomo_release.resolve_asset(document, "amd64")

    def test_rejects_untrusted_download_host(self):
        document, _ = self.release(url_host="example.com")
        with self.assertRaises(mihomo_release.ReleaseError):
            mihomo_release.resolve_asset(document, "amd64")

    def test_rejects_untrusted_download_redirect(self):
        handler = mihomo_release.RestrictedRedirectHandler()
        request = mihomo_release.urllib.request.Request(
            "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.20/asset.gz")
        for target in (
            "http://release-assets.githubusercontent.com/asset",
            "https://evil.example/asset",
            "https://user@release-assets.githubusercontent.com/asset",
"https://release-assets.githubusercontent.com:444/asset",
            "https://release-assets.githubusercontent.com:notaport/asset",
        ):
            with self.subTest(target=target), self.assertRaises(mihomo_release.ReleaseError):
                handler.redirect_request(request, None, 302, "Found", {}, target)

    def test_allows_official_github_release_asset_redirect(self):
        handler = mihomo_release.RestrictedRedirectHandler()
        request = mihomo_release.urllib.request.Request(
            "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.20/asset.gz")
        redirected = handler.redirect_request(
            request, None, 302, "Found", {}, "https://release-assets.githubusercontent.com/asset")
        self.assertEqual(redirected.full_url, "https://release-assets.githubusercontent.com/asset")

    def test_rejects_missing_or_duplicate_assets(self):
        document, _ = self.release()
        with self.assertRaises(mihomo_release.ReleaseError):
            mihomo_release.resolve_asset({"tag_name": "v1.19.20", "assets": []}, "amd64")
        document["assets"].append(dict(document["assets"][0]))
        with self.assertRaises(mihomo_release.ReleaseError):
            mihomo_release.resolve_asset(document, "amd64")

    def test_download_verifies_digest_and_atomically_writes_binary(self):
        document, payload = self.release()
        asset = mihomo_release.resolve_asset(document, "amd64")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "mihomo"
            with patch.object(mihomo_release, "_open_verified_url", return_value=io.BytesIO(payload)):
                tag = mihomo_release.download_verified(asset, output)
            self.assertEqual(tag, "v1.19.20")
            self.assertEqual(output.read_bytes(), b"mihomo-test-binary")
            self.assertEqual(output.stat().st_mode & 0o777, 0o755)

    def test_download_rejects_checksum_mismatch_without_output(self):
        document, payload = self.release(digest="0" * 64)
        asset = mihomo_release.resolve_asset(document, "amd64")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "mihomo"
            with patch.object(mihomo_release, "_open_verified_url", return_value=io.BytesIO(payload)):
                with self.assertRaises(mihomo_release.ReleaseError):
                    mihomo_release.download_verified(asset, output)
            self.assertFalse(output.exists())

    def test_download_enforces_archive_size_limit_and_cleans_temporary_files(self):
        document, payload = self.release()
        asset = mihomo_release.resolve_asset(document, "amd64")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "mihomo"
            output.write_bytes(b"old-binary")
            with patch.object(mihomo_release, "MAX_ARCHIVE_BYTES", 1), \
                 patch.object(mihomo_release, "_open_verified_url", return_value=io.BytesIO(payload)):
                with self.assertRaises(mihomo_release.ReleaseError):
                    mihomo_release.download_verified(asset, output)
            self.assertEqual(output.read_bytes(), b"old-binary")
            self.assertEqual(sorted(p.name for p in Path(directory).iterdir()), ["mihomo"])

    def test_download_enforces_decompressed_size_limit_and_preserves_old_binary(self):
        document, payload = self.release()
        asset = mihomo_release.resolve_asset(document, "amd64")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "mihomo"
            output.write_bytes(b"old-binary")
            with patch.object(mihomo_release, "MAX_BINARY_BYTES", 5), \
                 patch.object(mihomo_release, "_open_verified_url", return_value=io.BytesIO(payload)):
                with self.assertRaises(mihomo_release.ReleaseError):
                    mihomo_release.download_verified(asset, output)
            self.assertEqual(output.read_bytes(), b"old-binary")
            self.assertEqual(sorted(p.name for p in Path(directory).iterdir()), ["mihomo"])

    def test_download_rejects_invalid_gzip(self):
        bad_payload = b"not-a-gzip-stream"
        tag = "v1.19.20"
        name = mihomo_release.expected_asset_name("amd64", tag)
        asset = (tag, f"https://github.com/MetaCubeX/mihomo/releases/download/{tag}/{name}",
                 hashlib.sha256(bad_payload).hexdigest())
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "mihomo"
            with patch.object(mihomo_release, "_open_verified_url", return_value=io.BytesIO(bad_payload)):
                with self.assertRaises(mihomo_release.ReleaseError):
                    mihomo_release.download_verified(asset, output)
            self.assertFalse(output.exists())


if __name__ == "__main__":
    unittest.main()
