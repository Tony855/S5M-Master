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
        self.request = _request
        self.timeout = timeout
        return self.response


class DownloadPolicyTests(unittest.TestCase):
    hosts = {"github.com", "api.github.com", "raw.githubusercontent.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}

    def test_accepts_only_allowlisted_https_urls(self):
        for url in (
            "https://github.com/MetaCubeX/mihomo/releases/download/v1.2.3/asset.gz",
            "https://release-assets.githubusercontent.com/asset",
            "https://objects.githubusercontent.com/asset",
            "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/f378ba89c314450fab523fbe913850b54902d8ab/country.mmdb",
        ):
            downloader._validate_url(url, self.hosts)
        for url in (
            "http://github.com/asset",
            "https://evil.example/asset",
            "https://raw.githubusercontent.com.evil.example/asset",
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

    def test_redirect_preserves_binary_accept_header(self):
        handler = downloader.AllowlistedRedirectHandler(self.hosts)
        request = downloader.urllib.request.Request(
            "https://api.github.com/start",
            headers={"Accept": "application/octet-stream"},
        )
        redirected = handler.redirect_request(
            request, None, 302, "Found", {},
            "https://release-assets.githubusercontent.com/asset",
        )
        self.assertEqual(redirected.get_header("Accept"), "application/octet-stream")

    def test_redirect_handler_rejects_untrusted_destination(self):
        handler = downloader.AllowlistedRedirectHandler(self.hosts)
        request = downloader.urllib.request.Request("https://github.com/start")
        with self.assertRaises(downloader.DownloadError):
            handler.redirect_request(request, None, 302, "Found", {}, "https://evil.example/asset")

    def test_github_asset_api_request_uses_binary_accept_header(self):
        data = b"immutable github release asset"
        digest = hashlib.sha256(data).hexdigest()
        response = Response(data, "https://release-assets.githubusercontent.com/asset")
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "country.mmdb"
            opener = Opener(response)
            with patch.object(downloader.urllib.request, "build_opener", return_value=opener):
                downloader.download(
                    "https://api.github.com/repos/example/meta-rules-dat/releases/assets/123",
                    output, digest, self.hosts, 16 * 1024 * 1024,
                    accept="application/octet-stream",
                )
            self.assertEqual(opener.request.get_header("Accept"), "application/octet-stream")
            self.assertEqual(output.read_bytes(), data)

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

    def test_digest_mismatch_and_size_overflow_preserve_previous_file(self):
        data = b"untrusted"
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "asset"
            output.write_bytes(b"previous-valid")
            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                with self.assertRaises(downloader.DownloadError):
                    downloader.download("https://github.com/start", output, "0" * 64, self.hosts, 1024, max_attempts=1)
            self.assertEqual(output.read_bytes(), b"previous-valid")

            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                with self.assertRaises(downloader.DownloadError):
                    downloader.download("https://github.com/start", output, hashlib.sha256(data).hexdigest(), self.hosts, 2)
            self.assertEqual(output.read_bytes(), b"previous-valid")

    def test_truncated_eof_preserves_previous_file(self):
        complete = b"complete artifact payload"
        truncated = complete[:7]
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            output.write_bytes(b"previous-valid-mmdb")
            response = Response(truncated, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)):
                with self.assertRaises(downloader.DownloadError):
                    downloader.download("https://github.com/start", output, hashlib.sha256(complete).hexdigest(), self.hosts, 1024)
            self.assertEqual(output.read_bytes(), b"previous-valid-mmdb")

    def test_timeout_preserves_previous_file(self):
        class TimeoutOpener:
            def open(self, _request, timeout):
                self.assert_timeout = timeout
                raise downloader.urllib.error.URLError("timed out")

        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            output.write_bytes(b"previous-valid-mmdb")
            with patch.object(downloader.urllib.request, "build_opener", return_value=TimeoutOpener()):
                with self.assertRaises(downloader.urllib.error.URLError):
                    downloader.download("https://github.com/start", output, "0" * 64, self.hosts, 1024, max_attempts=1)
            self.assertEqual(output.read_bytes(), b"previous-valid-mmdb")

    def test_disk_fsync_failure_preserves_previous_file(self):
        data = b"candidate database"
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            output.write_bytes(b"previous-valid-mmdb")
            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)), \
                 patch.object(downloader.os, "fsync", side_effect=OSError("simulated disk failure")):
                with self.assertRaises(OSError):
                    downloader.download("https://github.com/start", output, hashlib.sha256(data).hexdigest(), self.hosts, 1024)
            self.assertEqual(output.read_bytes(), b"previous-valid-mmdb")

    def test_atomic_replace_failure_preserves_previous_file(self):
        data = b"candidate database"
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            output.write_bytes(b"previous-valid-mmdb")
            response = Response(data, "https://release-assets.githubusercontent.com/asset")
            with patch.object(downloader.urllib.request, "build_opener", return_value=Opener(response)), \
                 patch.object(downloader.os, "replace", side_effect=OSError("simulated rename failure")):
                with self.assertRaises(OSError):
                    downloader.download("https://github.com/start", output, hashlib.sha256(data).hexdigest(), self.hosts, 1024)
            self.assertEqual(output.read_bytes(), b"previous-valid-mmdb")

    def test_concurrent_cold_start_downloads_publish_only_complete_file(self):
        from concurrent.futures import ThreadPoolExecutor

        data = b"pinned cold-start database"
        digest = hashlib.sha256(data).hexdigest()

        def build_opener(*_args, **_kwargs):
            return Opener(Response(data, "https://release-assets.githubusercontent.com/asset"))

        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            with patch.object(downloader.urllib.request, "build_opener", side_effect=build_opener):
                with ThreadPoolExecutor(max_workers=2) as pool:
                    futures = [
                        pool.submit(downloader.download, "https://github.com/start", output, digest, self.hosts, 1024)
                        for _ in range(2)
                    ]
                    for future in futures:
                        future.result()
            self.assertEqual(output.read_bytes(), data)
            self.assertEqual(list(Path(directory).glob(".Country.mmdb.*")), [])


    def test_retries_rate_limit_and_honors_retry_after(self):
        from email.message import Message

        data = b"retried pinned artifact"
        digest = hashlib.sha256(data).hexdigest()
        headers = Message()
        headers["Retry-After"] = "7"
        rate_limited = downloader.urllib.error.HTTPError(
            "https://raw.githubusercontent.com/file", 429, "Too Many Requests", headers, None
        )

        class SequenceOpener:
            def __init__(self):
                self.calls = 0

            def open(self, _request, timeout):
                self.calls += 1
                if self.calls == 1:
                    raise rate_limited
                return Response(data, "https://raw.githubusercontent.com/file")

        delays = []
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            opener = SequenceOpener()
            with patch.object(downloader.urllib.request, "build_opener", return_value=opener):
                downloader.download(
                    "https://raw.githubusercontent.com/file", output, digest, self.hosts, 1024,
                    max_attempts=3, sleep=delays.append,
                )
            self.assertEqual(opener.calls, 2)
            self.assertEqual(delays, [7.0])
            self.assertEqual(output.read_bytes(), data)

    def test_retries_transient_server_error_with_bounded_backoff(self):
        from email.message import Message

        data = b"temporary server error recovered"
        digest = hashlib.sha256(data).hexdigest()
        unavailable = downloader.urllib.error.HTTPError(
            "https://raw.githubusercontent.com/file", 503, "Service Unavailable", Message(), None
        )

        class SequenceOpener:
            def __init__(self):
                self.calls = 0

            def open(self, _request, timeout):
                self.calls += 1
                if self.calls < 3:
                    raise unavailable
                return Response(data, "https://raw.githubusercontent.com/file")

        delays = []
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            opener = SequenceOpener()
            with patch.object(downloader.urllib.request, "build_opener", return_value=opener):
                with patch.object(downloader.random, "uniform", side_effect=lambda low, high: high):
                    downloader.download(
                        "https://raw.githubusercontent.com/file", output, digest, self.hosts, 1024,
                        max_attempts=3, retry_base_seconds=2, retry_max_seconds=3,
                        sleep=delays.append,
                    )
                downloader.download(
                    "https://raw.githubusercontent.com/file", output, digest, self.hosts, 1024,
                    max_attempts=3, retry_base_seconds=2, retry_max_seconds=3,
                    sleep=delays.append,
                )
            self.assertEqual(opener.calls, 3)
            self.assertEqual(delays, [2, 3])
            self.assertEqual(output.read_bytes(), data)

    def test_does_not_retry_permanent_http_errors(self):
        from email.message import Message

        not_found = downloader.urllib.error.HTTPError(
            "https://raw.githubusercontent.com/file", 404, "Not Found", Message(), None
        )

        class FailingOpener:
            def __init__(self):
                self.calls = 0

            def open(self, _request, timeout):
                self.calls += 1
                raise not_found

        opener = FailingOpener()
        delays = []
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "Country.mmdb"
            with patch.object(downloader.urllib.request, "build_opener", return_value=opener):
                with self.assertRaises(downloader.urllib.error.HTTPError):
                    downloader.download(
                        "https://raw.githubusercontent.com/file", output, "0" * 64,
                        self.hosts, 1024, max_attempts=4, sleep=delays.append,
                    )
        self.assertEqual(opener.calls, 1)
        self.assertEqual(delays, [])


if __name__ == "__main__":
    unittest.main()
