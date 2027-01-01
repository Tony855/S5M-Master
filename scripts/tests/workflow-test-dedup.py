#!/usr/bin/env python3
"""Detect repeated test/build invocations in GitHub Actions workflow run blocks.

The guard understands YAML literal/folded run blocks without requiring PyYAML.
It rejects duplicate invocations inside one workflow. Repeated invocations
across different workflows are reported as an inventory because event/path
filters and distinct execution environments can make those checks intentional.
"""
from __future__ import annotations

import posixpath
import re
import textwrap
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / ".github" / "workflows"

RUN_KEY = re.compile(r"^(?P<indent> *)(?P<key>run):(?:[ \t]+(?P<value>.*))?$")
STEP_START = re.compile(r"^\s{6}- (?:name:|uses:)")
WORKING_DIRECTORY = re.compile(r"^\s{8}working-directory:\s*(.+?)\s*$")
SCRIPT_CALL = re.compile(
    r"(?<![A-Za-z0-9_./-])(?:node|python3?|bash|sh)\s+"
    r"(?P<path>(?:\.\./)*scripts/tests/[A-Za-z0-9_./-]+"
    r"(?:\.test\.js|\.py|\.sh))\b"
)
UNITTEST = re.compile(
    r"\bpython3\s+-m\s+unittest\s+"
    r"(?:discover\s+-s\s+(?P<directory>\S+)\s+-p\s+['\"](?P<pattern>[^'\"]+)['\"]|"
    r"(?P<file>(?:\.\./)*scripts/tests/[A-Za-z0-9_./-]+\.py))"
)
GO_COMMAND = re.compile(r"\bgo\s+(?P<verb>test|vet|build)\s+(?P<args>[^;&|\n]+)")


def _canonical_script(path: str) -> str:
    while path.startswith("../"):
        path = path[3:]
    return path


def extract_run_blocks(source: str):
    """Yield (line number, working directory, shell source) for each run step."""
    lines = source.splitlines()
    for index, line in enumerate(lines):
        match = RUN_KEY.match(line)
        if not match:
            continue

        step_start = index
        while step_start > 0 and not STEP_START.match(lines[step_start]):
            step_start -= 1
        working_directory = "."
        for candidate in lines[step_start:index]:
            cwd = WORKING_DIRECTORY.match(candidate)
            if cwd:
                working_directory = cwd.group(1).strip().strip("'\"")

        value = (match.group("value") or "").strip()
        if value in {"|", "|-", "|+", ">", ">-", ">+"}:
            parent_indent = len(match.group("indent"))
            block = []
            end = index + 1
            while end < len(lines):
                candidate = lines[end]
                if candidate.strip() and len(candidate) - len(candidate.lstrip(" ")) <= parent_indent:
                    break
                block.append(candidate)
                end += 1
            nonblank = [len(item) - len(item.lstrip(" ")) for item in block if item.strip()]
            content_indent = min(nonblank) if nonblank else parent_indent + 2
            shell = "\n".join(item[content_indent:] if item.strip() else "" for item in block)
            yield index + 1, working_directory, shell
        elif value:
            yield index + 1, working_directory, value


def _resolve_working_directory(base: str, target: str) -> str:
    target = target.strip().strip("'\\\"")
    if target.startswith("/"):
        return target
    return posixpath.normpath(posixpath.join(base, target))


def invocations(shell: str, working_directory: str):
    found = []
    current_directory = working_directory
    for offset, line in enumerate(shell.splitlines(), 1):
        # Track both a persistent cd and a scoped (cd DIR && command) subshell.
        scoped_cd = re.search(r"\\(\\s*cd\\s+([^\\s;&|)]+)\\s*&&", line)
        persistent_cd = re.match(r"^\\s*cd\\s+([^\\s;&|]+)", line)
        line_directory = current_directory
        if scoped_cd:
            line_directory = _resolve_working_directory(current_directory, scoped_cd.group(1))
        elif persistent_cd:
            current_directory = _resolve_working_directory(current_directory, persistent_cd.group(1))
            line_directory = current_directory

        unit = UNITTEST.search(line)
        if unit:
            if unit.group("file"):
                key = "unittest-file:" + _canonical_script(unit.group("file"))
            else:
                key = f"unittest-discover:{unit.group('directory')}:{unit.group('pattern')}"
            found.append((key, offset))
        for call in SCRIPT_CALL.finditer(line):
            found.append(("script:" + _canonical_script(call.group("path")), offset))
        for command in GO_COMMAND.finditer(line):
            args = " ".join(command.group("args").split())
            found.append((f"go-{command.group('verb')}:{line_directory}:{args}", offset))
    return found


def self_test() -> None:
    fixture = textwrap.dedent("""\
        jobs:
          check:
            steps:
              - name: First
                working-directory: agent
                run: |
                  set -e
                  go test ./...
                  python3 scripts/tests/sample.py
              - name: Second
                run: >
                  go test ./...
    """)
    blocks = list(extract_run_blocks(fixture))
    assert len(blocks) == 2, blocks
    first = invocations(blocks[0][2], blocks[0][1])
    second = invocations(blocks[1][2], blocks[1][1])
    assert ("go-test:agent:./...", 2) in first, first
    assert any(key == "script:scripts/tests/sample.py" for key, _ in first), first
    assert any(key == "go-test:.:./..." for key, _ in second), second
    # Syntax-only checks are not executions and must not be counted as calls.
    assert not invocations("bash -n scripts/tests/sample.sh", "."), "bash -n was counted as execution"
    assert any(
        key == "script:scripts/tests/sample.sh"
        for key, _ in invocations("bash scripts/tests/sample.sh", ".")
    )
    scoped = invocations("(cd agent && go test ./... && go vet ./...)", ".")
    assert ("go-test:agent:./...", 1) in scoped, scoped
    archive = invocations("cd /tmp/source\\ngo test ./...", ".")
    assert ("go-test:/tmp/source:./...", 2) in archive, archive


def main() -> int:
    self_test()
    failures: list[str] = []
    cross_workflow: dict[str, list[str]] = defaultdict(list)
    workflows = sorted(WORKFLOWS.glob("*.yml")) + sorted(WORKFLOWS.glob("*.yaml"))

    for workflow in workflows:
        seen: dict[str, int] = {}
        for block_line, cwd, shell in extract_run_blocks(
            workflow.read_text(encoding="utf-8")
        ):
            for key, offset in invocations(shell, cwd):
                line_number = block_line + offset
                cross_workflow[key].append(f"{workflow.name}:{line_number}")
                if key in seen:
                    failures.append(
                        f"{workflow.relative_to(ROOT)}:{line_number}: duplicate {key} "
                        f"(first invocation at line {seen[key]})"
                    )
                else:
                    seen[key] = line_number

    repeated_cross = {
        key: locations for key, locations in cross_workflow.items()
        if len({location.split(":", 1)[0] for location in locations}) > 1
    }
    if repeated_cross:
        print("Cross-workflow repeated invocations (review against trigger/path overlap):")
        for key, locations in sorted(repeated_cross.items()):
            print(f"  {key}: {', '.join(sorted(set(locations)))}")

    if failures:
        print("\n".join(failures))
        return 1
    print(
        f"Scanned {len(workflows)} workflows: no duplicate direct test/build "
        "invocations within an individual workflow."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
