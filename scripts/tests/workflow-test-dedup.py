#!/usr/bin/env python3
"""Audit duplicate Go test functions and repeated workflow test-suite execution."""
from __future__ import annotations

import posixpath
import re
import shlex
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
    r"(?P<path>(?:\.\./)*(?:scripts/tests/[A-Za-z0-9_./-]+"
    r"(?:\.test\.js|\.py|\.sh)|scripts/lib/run-postgres-tests\.sh))\b"
)
UNITTEST = re.compile(
    r"\bpython3\s+-m\s+unittest\s+"
    r"(?:discover\s+-s\s+(?P<directory>\S+)\s+-p\s+['\"](?P<pattern>[^'\"]+)['\"]|"
    r"(?P<file>(?:\.\./)*scripts/tests/[A-Za-z0-9_./-]+\.py))"
)
GO_COMMAND = re.compile(r"\bgo\s+(?P<verb>test|vet|build)\s+(?P<args>[^;&|\n]+)")
TEST_FLAGS_WITH_VALUES = {"-run", "-bench", "-fuzz", "-list", "-coverpkg", "-timeout", "-parallel"}


def _canonical_script(path: str) -> str:
    while path.startswith("../"):
        path = path[3:]
    return path


def extract_run_blocks(source: str):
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
    target = target.strip().strip("'\"")
    if target.startswith("/"):
        return target
    return posixpath.normpath(posixpath.join(base, target))


def canonical_go_key(verb: str, args: str, directory: str) -> str:
    try:
        tokens = shlex.split(args)
    except ValueError:
        tokens = args.split()
    if verb == "test":
        normalized = []
        index = 0
        while index < len(tokens):
            token = tokens[index]
            if token in {"-race", "-p"}:
                index += 2 if token == "-p" and index + 1 < len(tokens) else 1
                continue
            if token == "-count":
                index += 2 if index + 1 < len(tokens) else 1
                continue
            if token in TEST_FLAGS_WITH_VALUES:
                if index + 1 < len(tokens):
                    normalized.extend((token, tokens[index + 1]))
                index += 2
                continue
            normalized.append(token)
            index += 1
        return f"go-test:{directory}:{' '.join(normalized) or '<default>'}"
    return f"go-{verb}:{directory}:{' '.join(tokens)}"


def invocations(shell: str, working_directory: str):
    found = []
    current_directory = working_directory
    for offset, line in enumerate(shell.splitlines(), 1):
        scoped_cd = re.search(r"\(\s*cd\s+([^\s;&|)]+)\s*&&", line)
        persistent_cd = re.match(r"^\s*cd\s+([^\s;&|]+)", line)
        line_directory = current_directory
        if scoped_cd:
            line_directory = _resolve_working_directory(current_directory, scoped_cd.group(1))
        elif persistent_cd:
            current_directory = _resolve_working_directory(current_directory, persistent_cd.group(1))
            line_directory = current_directory
        unit = UNITTEST.search(line)
        if unit:
            key = ("unittest-file:" + _canonical_script(unit.group("file"))
                   if unit.group("file") else
                   f"unittest-discover:{unit.group('directory')}:{unit.group('pattern')}")
            found.append((key, offset))
        for call in SCRIPT_CALL.finditer(line):
            path = _canonical_script(call.group("path"))
            found.append(("script:" + path, offset))
            if path == "scripts/lib/run-postgres-tests.sh":
                # Both external and local runner modes execute the complete Server package suite.
                found.append(("go-test:server:./...", offset))
        for command in GO_COMMAND.finditer(line):
            found.append((canonical_go_key(command.group("verb"), command.group("args"), line_directory), offset))
    return found


def audit_go_test_functions() -> list[str]:
    failures = []
    declarations = defaultdict(list)
    pattern = re.compile(r"^\s*func\s+((?:Test|Benchmark|Fuzz|Example)[A-Za-z0-9_]*)\s*\(", re.MULTILINE)
    package_pattern = re.compile(r"^\s*package\s+([A-Za-z0-9_]+)", re.MULTILINE)
    for root_name in ("agent", "server"):
        for path in (ROOT / root_name).rglob("*_test.go"):
            source = path.read_text(encoding="utf-8")
            package = package_pattern.search(source)
            if not package:
                continue
            for match in pattern.finditer(source):
                key = (str(path.parent.relative_to(ROOT)), package.group(1), match.group(1))
                declarations[key].append(str(path.relative_to(ROOT)))
    for (directory, package, name), locations in sorted(declarations.items()):
        if len(locations) > 1:
            failures.append(
                f"duplicate Go test symbol {directory} package {package} {name}: {', '.join(locations)}"
            )
    return failures


def self_test() -> None:
    fixture = textwrap.dedent("""\
        jobs:
          check:
            steps:
              - name: First
                working-directory: server
                run: |
                  go test ./...
                  python3 scripts/tests/sample.py
              - name: Second
                working-directory: server
                run: >
                  go test -race -p 1 ./...
    """)
    blocks = list(extract_run_blocks(fixture))
    assert len(blocks) == 2, blocks
    first = invocations(blocks[0][2], blocks[0][1])
    second = invocations(blocks[1][2], blocks[1][1])
    first_test = next(key for key, _ in first if key.startswith("go-test:"))
    second_test = next(key for key, _ in second if key.startswith("go-test:"))
    assert first_test == second_test == "go-test:server:./...", (first, second)
    assert any(key == "script:scripts/tests/sample.py" for key, _ in first), first
    assert not invocations("bash -n scripts/tests/sample.sh", "."), "syntax-only check counted as execution"
    nested = invocations('bash scripts/lib/run-postgres-tests.sh "$GITHUB_WORKSPACE/server" 1 1 50', ".")
    assert ("go-test:server:./...", 1) in nested, nested
    assert canonical_go_key("test", "-race -p 1 ./...", "server") == canonical_go_key("test", "-p 1 ./...", "server")


def main() -> int:
    self_test()
    failures = audit_go_test_functions()
    cross_workflow = defaultdict(list)
    workflows = sorted(WORKFLOWS.glob("*.yml")) + sorted(WORKFLOWS.glob("*.yaml"))
    for workflow in workflows:
        seen = {}
        for block_line, cwd, shell in extract_run_blocks(workflow.read_text(encoding="utf-8")):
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
        print("Cross-workflow repeated test/build invocations (review event/path overlap):")
        for key, locations in sorted(repeated_cross.items()):
            print(f"  {key}: {', '.join(sorted(set(locations)))}")
    if failures:
        print("\n".join(failures))
        return 1
    print(
        f"Scanned {len(workflows)} workflows and Agent/Server Go test declarations: "
        "no duplicate Go test symbols or repeated direct/nested invocations within one workflow."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
