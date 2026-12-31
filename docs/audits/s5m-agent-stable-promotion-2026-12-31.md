# S5M-Agent Stable Promotion #3 — Failure Audit and Bootstrap Fix

Date: 2026-12-31  
Repository: `Tony855/S5M-Master`  
Affected workflow: `.github/workflows/s5m-agent-stable.yml`

## Failure evidence

Run: [Promote S5M-Agent stable images #3](https://github.com/Tony855/S5M-Master/actions/runs/52954567640)  
Run ID: `52954567640`  
Commit: `f5dd097bd17b670588937cf57632728e07b074d6`  
Manual version input: `2.4.3`

The version syntax check and GitHub Release checks passed. All four Release archives were downloaded and passed `sha256sum --check SHA256SUMS`. Both immutable GHCR version manifests passed the linux/amd64 + linux/arm64 checks.

The job failed before any stable alias was changed:

```text
Existing stable alias is required for safe rollback: ghcr.io/tony855/s5m-agent:stable
```

The workflow required both old stable aliases to exist before promotion. That protects rollback for an established stable channel, but made the first stable bootstrap impossible. The failure was therefore a workflow design gap, not a bad version, Release archive, checksum, or candidate image.

## Fix implemented on dev

- Keep stable promotion manual and version-selected; it remains restricted to `main`.
- Validate both immutable version manifests and all Release assets before touching stable aliases.
- Inspect both stable aliases before any mutation.
- Treat only explicit OCI `not found` / `manifest unknown` responses as absent. Authentication, network, malformed manifest, and other errors fail closed.
- Support first-time bootstrap when one or both stable aliases are absent.
- For a partially completed bootstrap, permit retry only when every already-existing stable alias exactly matches the selected immutable version. Never overwrite an unrelated existing alias during bootstrap.
- For normal promotion when both aliases exist, retain the old-digest rollback path.
- Verify both final stable digests and both architectures after either bootstrap or normal promotion.
- Do not move `:latest`, create a Release, or build new images.

A bootstrap interrupted between the two registry writes can temporarily leave only one alias initialized; rerunning the same manually selected version safely completes the missing alias. A different pre-existing digest in this mixed state is rejected.

## Safety / publication status

The failed run stopped before stable writes. No log evidence shows either `:stable` alias was changed by run #3. This repair changes workflow code and its contract tests only; it does not itself publish or move stable tags. A fresh manual dispatch is still required after the fix is merged and validated.

## Verification

Pending PR CI on the final dev HEAD. No claim of successful stable publication is made by this audit.
