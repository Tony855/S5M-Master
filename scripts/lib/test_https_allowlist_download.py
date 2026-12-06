import hashlib
import importlib.util
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

MODULE = Path(__file__).parents[1] / "lib" / "https-allowlist-download.py"
spec = importlib.util.spec_from_file_location("https_allowlist_download", MODULE)
downloader = importlib.util.module_from_spec(spec)
spec.loader.exec_module(downloader)


class Response:
    def __init__(self, data, url):
        self.data = data
        self.offset = 0
        self.url = url

    def __enter__(self):
        return self

    def __exit__(self, *_args):
        return False

    def geturl(self):
        return self.url

    def read(self, size):
        chunk = self.data[self.offset:self.offset + size]
        self.offset += len(chunk)
        return chunk


class Opener:
    def __init__(self, response):
        self.response = response

    def open(self, _request, timeout):
        self.timeout = timeout
        return self.response


class DownloadPolicyTests(unittest.TestCase):
    hosts = {"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}

    def test_all_agent_dockerfiles_use_pinned_mmdb_bootstrap(self):
        root = Path(__file__).resolve().parents[2]
        expected = "4d6e48b9e08fc4e7c5caa7dcda5f12d56648e515dcfc9303954b27c28963dfd9"
        for name in ("Dockerfile", "Dockerfile.smartdns", "Dockerfile.routeros"):
            with self.subTest(dockerfile=name):
                content = (root / "s5m-agent" / name).read_text(encoding="utf-8")
                self.assertIn("AS mmdb-fetch", content)
                self.assertIn("COPY scripts/lib/https-allowlist-download.py", content)
                self.assertIn("python3 /usr/local/bin/https-allowlist-download.py", content)
                self.assertIn("https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/country.mmdb", content)
                self.assertIn(f'--sha256 "{expected}"', content)
                self.assertIn("--max-bytes 16777216", content)
                self.assertIn("--allowed-host release-assets.githubusercontent.com", content)
                self.assertIn("COPY --from=mmdb-fetch /out/Country.mmdb /app/Country.mmdb", content)
                self.assertIn("18-mmdb-bootstrap", content)

    def test_accepts_only_allowlisted_https_urls(self):
        for url in (
            "https://github.com/MetaCubeX/mihomo/releases/download/v1.2.3/asset.gz",
            "https://release-assets.githubusercontent.com/asset",
            "https://objects.githubusercontent.com/asset",
        ):
            downloader._validate_url(url, self.hosts)
        for url in (
            "http://github.com/asset",
            "https://evil.example/asset",
            "https://user@github.com/asset",
            "https://github.com:444/asset",
            "https://github.com/asset#fragment",
            "https://github.com:notaport/asset",
        ):
            with self.subTest(url=url), self.assertRaises(downloader.DownloadError):
                downloader._validate_url(url, self.hosts)

    def test_redirect_handler_bounds_chain_length(self):
        handler = downloader.AllowlistedRedirectHandler(self.hosts, max_redirects=2)
        request = downloader.urllib.request.Request("https://github.com/start")
        for target in (
            "https://release-assets.githubusercontent.com/one",
            "https://objects.githubusercontent.com/two",
        ):
            request = handler.redirect_request(request, None, 302, "Found", {}, target)
        with self.assertRaises(downloader.DownloadError):
            handler.redirect_request(
                request, None, 302, "Found", {}, "https://github.com/three"
            )

    def test_redirect_handler_rejects_untrusted_destination(self):
        handler = downloader.AllowlistedRedirectHandler(self.hosts)
        request = downloader.urllib.request.Request("https://github.com/start")
        with self.assertRaises(downloader.DownloadError):
            handler.redirect_request(request, None, 302, "Found", {}, "https://evil.example/asset")

    def test_download_verifies_digest_and_atomically_writes_output(self):
        data = b"pinned artifact bytes"
        digest = hashlib.sha256(data).hexdigest()
        response = Response(data, "https://release-assets.githubusercontent.com/asset")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "asset.gz"
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                downloader.download(
                    "https://github.com/start", output, digest, self.hosts, 1024
                )
            self.assertEqual(output.read_bytes(), data)
            self.assertEqual(output.stat().st_mode & 0o777, 0o600)

    def test_digest_mismatch_and_size_overflow_do_not_publish_output(self):
        data = b"untrusted"
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "asset"
            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                with self.assertRaises(downloader.DownloadError):
                    downloader.download("https://github.com/start", output, "0" * 64, self.hosts, 1024)
            self.assertFalse(output.exists())

            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                with self.assertRaises(downloader.DownloadError):
                    downloader.download("https://github.com/start", output, hashlib.sha256(data).hexdigest(), self.hosts, 2)
            self.assertFalse(output.exists())


if __name__ == "__main__":
    unittest.main()
