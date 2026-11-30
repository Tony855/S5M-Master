#!/usr/bin/env python3
"""Validate GitHub's Mihomo latest-release JSON and select one official asset."""
import json
import re
import sys
from urllib.parse import urlparse


def fail(message):
    print("❌ " + message, file=sys.stderr)
    raise SystemExit(1)


def main():
    if len(sys.argv) != 2 or sys.argv[1] not in {"amd64", "arm64"}:
        fail("用法：parse-mihomo-release.py amd64|arm64")

    try:
        data = json.loads(sys.stdin.read())
    except (json.JSONDecodeError, TypeError, ValueError) as exc:
        fail(f"Mihomo Release 响应不是有效 JSON：{exc}")

    if not isinstance(data, dict):
        fail("Mihomo Release JSON 顶层必须是对象。")

    tag = data.get("tag_name")
    if not isinstance(tag, str) or not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
        fail("Mihomo Release 标签缺失或格式不受支持。")

    assets = data.get("assets")
    if not isinstance(assets, list):
        fail("Mihomo Release assets 字段缺失或不是数组。")

    arch = sys.argv[1]
    expected = (
        f"mihomo-linux-amd64-v1-{tag}.gz"
        if arch == "amd64"
        else f"mihomo-linux-arm64-{tag}.gz"
    )
    matches = []
    linux_assets = []
    for asset in assets:
        if not isinstance(asset, dict):
            continue
        name = asset.get("name")
        if isinstance(name, str) and name.startswith("mihomo-linux-"):
            linux_assets.append(name)
        if name != expected:
            continue
        url = asset.get("browser_download_url")
        if not isinstance(url, str):
            continue
        parsed = urlparse(url)
        if (
            parsed.scheme == "https"
            and parsed.netloc == "github.com"
            and parsed.path.startswith("/MetaCubeX/mihomo/releases/download/")
        ):
            matches.append(url)

    if len(matches) != 1:
        print(f"   发行标签：{tag}", file=sys.stderr)
        print(f"   目标资产：{expected}", file=sys.stderr)
        print("   可用 Linux 资产：", file=sys.stderr)
        for name in linux_assets:
            print(f"    - {name}", file=sys.stderr)
        if len(matches) > 1:
            fail("Release 存在重复匹配资产，拒绝自动选择。")
        fail("Release 中没有唯一匹配的官方 Linux 资产。")

    print(f"{tag}\t{matches[0]}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
