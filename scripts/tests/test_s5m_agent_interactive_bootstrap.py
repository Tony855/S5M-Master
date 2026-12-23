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


# Both standalone entry points pin branch/tag refs to one immutable commit and
# verify every downloaded helper against the GitHub Contents API blob identity.
for entry in ("deploy-agent.sh", "deploy-s5m-agent.sh"):
    entry_source = (ROOT / "scripts" / entry).read_text(encoding="utf-8")
    assert "s5m_fetch_verified_asset()" in entry_source
    assert "verify_git_blob()" in entry_source
    assert "/contents/${relative}?ref=${S5M_SCRIPT_REF}" in entry_source
    assert 'http_code="$(curl --location --silent --show-error -o "$metadata_tmp" -w \'%{http_code}\'' in entry_source
    assert 'if [[ "$http_code" == "403" ]]' in entry_source
    assert 'immutable commit SHA' in entry_source
    assert "commits/${SCRIPT_REF}" in entry_source
    assert "raw.githubusercontent.com/Tony855/S5M-Master/${S5M_SCRIPT_REF}/${relative}" in entry_source

runtime = (ROOT / "scripts/lib/s5m-agent-host-isolation-runtime.sh").read_text(encoding="utf-8")
assert 's5m_fetch_verified_asset "$relative" "$tmp"' in runtime
assert "expected_git_blob()" not in runtime

# The latest-release path must not depend on a mutable global written by a helper.
# Derive the version in do_pull's own scope and persist only after tag creation.
assert 'LATEST_RELEASE_VERSION' not in source, "stale global latest-version state remains"
do_pull_block = source[source.index("do_pull() {"):source.index("do_pull_custom_version()")]
assert 'resolved_version="$(s5m_image_version "$latest")" || return 1' in do_pull_block, (
    "do_pull must resolve the OCI version in its own function scope"
)
assert 'docker tag "$latest" "${repository}:$resolved_version"' in do_pull_block
assert 'IMAGE="${repository}:$resolved_version"' in do_pull_block
assert 'save_config || return 1' in source[source.index("do_pull() {"):source.index("do_pull_custom_version()")]

# The published image currently emits a literal backslash-n suffix for the
# registration-pending health message. Normalize it before the exact state match.
manager = source
normalizer = re.search(r"(?ms)^s5m_registration_health_last_line\(\) \{\n.*?^\}", manager)
assert normalizer, "registration health output normalizer is missing"
assert manager.count('health_last_line="$(s5m_registration_health_last_line "${health_log}")"') == 2
normalized = subprocess.run(
    ["bash", "-c", normalizer.group(0) + '\ns5m_registration_health_last_line "$1"', "test",
     "Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready\\n"],
    text=True, capture_output=True, check=False,
)
assert normalized.returncode == 0, normalized.stderr
assert normalized.stdout.strip() == (
    "Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready"
), repr(normalized.stdout)

# Matching must tolerate Docker's escaped newline plus surrounding health-log entries.
for health_log in (
    "Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready\\\\n",
    "older probe\\nRegistration pending: Agent is not bound; registration page remains available but DNS is NOT ready\\\\n",
):
    result = subprocess.run(
        ["bash", "-c", '[[ "$1" == *"Registration pending: Agent is not bound; registration page remains available but DNS is NOT ready"* ]]', "test", health_log],
        check=False,
    )
    assert result.returncode == 0, repr(health_log)

print("Interactive Agent helper bootstrap, registration-pending matching, and latest-release version scope tests passed.")
