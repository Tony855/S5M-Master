#!/usr/bin/env python3
"""Regression tests for standalone interactive-manager helper bootstrap."""
from pathlib import Path
import hashlib
import re
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
source = (ROOT / "scripts/deploy-s5m-agent.sh").read_text(encoding="utf-8")
match = re.search(r"(?ms)^verify_git_blob\(\) \{\n.*?^\}", source)
assert match, "verify_git_blob() definition is missing"
function = match.group(0)

with tempfile.TemporaryDirectory(prefix="s5m-agent-helper-bootstrap-") as tmp:
    missing = Path(tmp) / "not-downloaded-yet.sh"
    result = subprocess.run(
        ["bash", "-c", function + '\nverify_git_blob "$1" deadbeef', "test", str(missing)],
        text=True,
        capture_output=True,
        check=False,
    )
    assert result.returncode == 1, result
    assert "Traceback" not in result.stderr, result.stderr
    assert result.stderr == "", result.stderr

    helper = Path(tmp) / "helper.sh"
    payload = b"#!/usr/bin/env bash\nhelper() { :; }\n"
    helper.write_bytes(payload)
    blob_sha = hashlib.sha1(b"blob " + str(len(payload)).encode() + b"\0" + payload).hexdigest()
    valid = subprocess.run(
        ["bash", "-c", function + '\nverify_git_blob "$1" "$2"', "test", str(helper), blob_sha],
        text=True,
        capture_output=True,
        check=False,
    )
    assert valid.returncode == 0, valid.stderr

print("Interactive Agent helper bootstrap missing-file and Git blob verification tests passed.")
