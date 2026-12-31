#!/usr/bin/env python3
"""Reject duplicate direct test-script invocations within one workflow file.

The same test may intentionally run in separate workflows for PR and branch
validation. This guard only rejects duplicate invocations inside a single
workflow, where repeated calls add cost without additional coverage.
"""
from __future__ import annotations

import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / ".github" / "workflows"
DIRECT = re.compile(
    r"^\s*(?:run:\s*)?(?:node|python3|bash|sh)\s+"
    r"(scripts/tests/[A-Za-z0-9_./-]+(?:\.test\.js|\.py|\.sh))\b"
)
UNITTEST = re.compile(
    r"""^\s*(?:run:\s*)?python3\s+-m\s+unittest\s+
    (?:discover\s+-s\s+(\S+)\s+-p\s+['"]([^'"]+)['"]|
       (scripts/tests/[A-Za-z0-9_./-]+\.py))""",
    re.VERBOSE,
)

def main() -> int:
    failures: list[str] = []
    workflows = sorted(WORKFLOWS.glob("*.yml")) + sorted(WORKFLOWS.glob("*.yaml"))
    for workflow in workflows:
        seen: dict[str, int] = {}
        for number, line in enumerate(workflow.read_text(encoding="utf-8").splitlines(), 1):
            match = DIRECT.match(line)
            key = match.group(1) if match else None
            unit = UNITTEST.match(line)
            if unit:
                key = (
                    f"unittest-discover:{unit.group(1)}:{unit.group(2)}"
                    if unit.group(3) is None
                    else f"unittest-file:{unit.group(3)}"
                )
            if not key:
                continue
            if key in seen:
                failures.append(
                    f"{workflow.relative_to(ROOT)}:{number}: duplicate {key} "
                    f"(first invocation at line {seen[key]})"
                )
            else:
                seen[key] = number
    if failures:
        print("\n".join(failures))
        return 1
    print("No duplicate direct test-script invocations within individual workflows.")
    return 0

if __name__ == "__main__":
    raise SystemExit(main())
