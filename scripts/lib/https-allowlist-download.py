#!/usr/bin/env python3
"""Download a SHA-256-pinned HTTPS artifact with a strict redirect host allowlist."""
from __future__ import annotations

import argparse
import email.utils
import hashlib
import os
import random
import re
import tempfile
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlparse


class DownloadError(ValueError):
    pass


class AllowlistedRedirectHandler(urllib.request.HTTPRedirectHandler):
    def __init__(self, allowed_hosts: set[str], max_redirects: int = 5):
        super().__init__()
        self.allowed_hosts = allowed_hosts
        self.max_redirects = max_redirects

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        _validate_url(newurl, self.allowed_hosts)
        if len(getattr(req, "_redirect_chain", ())) >= self.max_redirects:
            raise DownloadError("artifact redirect chain exceeds configured limit")
        redirected = super().redirect_request(req, fp, code, msg, headers, newurl)
        if redirected is not None:
            redirected._redirect_chain = (*getattr(req, "_redirect_chain", ()), req.full_url)
        return redirected


def _validate_url(url: str, allowed_hosts: set[str]):
    try:
        parsed = urlparse(url)
        allowed = (
            parsed.scheme == "https"
            and parsed.hostname is not None
            and parsed.hostname.lower() in allowed_hosts
            and parsed.username is None
            and parsed.password is None
            and parsed.port in (None, 443)
            and not parsed.fragment
        )
    except ValueError:
        allowed = False
    if not allowed:
        raise DownloadError("artifact URL is outside the HTTPS host allowlist")


def _retry_delay(error: BaseException, attempt: int, base_seconds: float, max_seconds: float) -> float:
    """Honor Retry-After when valid; otherwise use capped exponential backoff with jitter."""
    retry_after = None
    if isinstance(error, urllib.error.HTTPError):
        value = error.headers.get("Retry-After") if error.headers else None
        if value:
            try:
                retry_after = max(0.0, float(value))
            except ValueError:
                try:
                    retry_date = email.utils.parsedate_to_datetime(value)
                    if retry_date.tzinfo is None:
                        retry_date = retry_date.replace(tzinfo=timezone.utc)
                    retry_after = max(0.0, (retry_date - datetime.now(timezone.utc)).total_seconds())
                except (TypeError, ValueError, OverflowError):
                    retry_after = None
    if retry_after is not None:
        return min(max_seconds, retry_after)
    ceiling = min(max_seconds, base_seconds * (2 ** (attempt - 1)))
    return random.uniform(ceiling * 0.5, ceiling)


def _is_retryable(error: BaseException) -> bool:
    if isinstance(error, urllib.error.HTTPError):
        return error.code in {408, 425, 429, 500, 502, 503, 504}
    if isinstance(error, urllib.error.URLError):
        return True
    return isinstance(error, (TimeoutError, ConnectionError))


def _open_with_retries(opener, request, timeout: int, max_attempts: int,
                       retry_base_seconds: float, retry_max_seconds: float,
                       sleep=time.sleep):
    for attempt in range(1, max_attempts + 1):
        try:
            return opener.open(request, timeout=timeout)
        except (urllib.error.HTTPError, urllib.error.URLError, TimeoutError, ConnectionError) as exc:
            if attempt >= max_attempts or not _is_retryable(exc):
                raise
            delay = _retry_delay(exc, attempt, retry_base_seconds, retry_max_seconds)
            if isinstance(exc, urllib.error.HTTPError):
                exc.close()
            sleep(delay)


def download(url: str, output: Path, digest: str, allowed_hosts: set[str], max_bytes: int,
             accept: str | None = None, max_attempts: int = 4,
             retry_base_seconds: float = 2.0, retry_max_seconds: float = 30.0, sleep=None):
    if not re.fullmatch(r"[0-9a-f]{64}", digest):
        raise DownloadError("expected SHA-256 must be 64 lowercase hexadecimal characters")
    if not allowed_hosts or any(not re.fullmatch(r"[a-z0-9.-]+", host) for host in allowed_hosts):
        raise DownloadError("invalid or empty redirect host allowlist")
    if max_attempts < 1 or retry_base_seconds < 0 or retry_max_seconds < 0:
        raise DownloadError("invalid retry policy")
    _validate_url(url, allowed_hosts)
    output = Path(output)
    output.parent.mkdir(parents=True, exist_ok=True)
    opener = urllib.request.build_opener(AllowlistedRedirectHandler(allowed_hosts))
    headers = {"User-Agent": "S5M-pinned-artifact-fetch/1"}
    if accept:
        headers["Accept"] = accept
    request = urllib.request.Request(url, headers=headers)
    if sleep is None:
        sleep = time.sleep
    fd, temp_name = tempfile.mkstemp(prefix="." + output.name + ".", dir=output.parent)
    hasher = hashlib.sha256()
    total = 0
    try:
        response = _open_with_retries(
            opener, request, 60, max_attempts, retry_base_seconds, retry_max_seconds, sleep=sleep
        )
        target_file = os.fdopen(fd, "wb")
        fd = -1  # Ownership transferred; another thread may reuse the descriptor after close.
        with target_file as target, response:
            _validate_url(response.geturl(), allowed_hosts)
            while True:
                chunk = response.read(1024 * 1024)
                if not chunk:
                    break
                total += len(chunk)
                if total > max_bytes:
                    raise DownloadError("artifact exceeds configured size limit")
                hasher.update(chunk)
                target.write(chunk)
            target.flush()
            os.fsync(target.fileno())
        if total == 0 or hasher.hexdigest() != digest:
            raise DownloadError("artifact is empty or SHA-256 does not match the pinned digest")
        os.replace(temp_name, output)
        dir_fd = os.open(output.parent, os.O_RDONLY | getattr(os, "O_DIRECTORY", 0))
        try:
            os.fsync(dir_fd)
        finally:
            os.close(dir_fd)
    finally:
        if fd >= 0:
            try:
                os.close(fd)
            except OSError:
                pass
        try:
            os.unlink(temp_name)
        except FileNotFoundError:
            pass


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--sha256", required=True)
    parser.add_argument("--allowed-host", action="append", required=True)
    parser.add_argument("--max-bytes", type=int, default=128 * 1024 * 1024)
    parser.add_argument("--max-attempts", type=int, default=4)
    parser.add_argument("--retry-base-seconds", type=float, default=2.0)
    parser.add_argument("--retry-max-seconds", type=float, default=30.0)
    parser.add_argument("--accept", help="optional HTTP Accept header for API-hosted release assets")
    args = parser.parse_args(argv)
    try:
        download(
            args.url, args.output, args.sha256, {h.lower() for h in args.allowed_host},
            args.max_bytes, accept=args.accept, max_attempts=args.max_attempts,
            retry_base_seconds=args.retry_base_seconds,
            retry_max_seconds=args.retry_max_seconds,
        )
        return 0
    except (OSError, ValueError, urllib.error.URLError) as exc:
        parser.exit(1, f"ERROR: {exc}\n")


if __name__ == "__main__":
    raise SystemExit(main())
