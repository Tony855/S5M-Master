# Agent source-of-truth migration

This migration moves the Agent runtime into `Tony855/S5M-Master` so that the
Master repository becomes the only development, CI, and release source for
both S5M components.

## Repository layout after migration

- `server/`: S5M-Server control-plane source and image.
- `agent/`: S5M-Agent execution-plane source and image.
- Server and Agent remain separate processes, deployment units, and container
  images. The Agent image must never be published as the Server image.

## Ownership and release policy

- `Tony855/S5M-Master` is the canonical source after the migration is merged.
- Agent runtime tests and image workflows are maintained in this repository.
- Agent images retain their own GHCR package identity; they do not use
  `ghcr.io/tony855/s5m-server`.
- The Agent image workflow publishes the Mihomo-only execution image; RouterOS
  remains a separate target image. There is no SmartDNS runtime image variant.
- No image build or publication is performed as part of the source migration.
- `Tony855/S5M-Agent-SmartDNS` is not deleted or archived by this change.
  After cutover it is retained as a historical repository and must no longer
  receive independent development or canonical releases.

## Retired protocol and legacy-volume compatibility

The imported runtime is a migration baseline, not permission to restore retired
features. The Agent runtime, transaction/recovery model, lifecycle state,
authorization isolation, healthchecks, image definitions and dedicated tests
have been converted to Mihomo-only. V1 generation-zero Apply is rejected; V2
generation, Applied/ACK/Activation receipts, failure receipts, Locked state and
authorization revocation fencing remain mandatory.

Only one-time upgrade compatibility is retained: old schema-v2 lifecycle
records are migrated to schema v3, legacy transaction journals are read while
their SmartDNS snapshot is ignored, and persisted Mihomo YAML is normalized to
remove retired local DNS listeners/rules. These paths do not start or manage a
SmartDNS service and must not delete legacy data-volume files.

The source migration was merged into `main` in PR #440. The merge commit passed Agent Runtime, Native Server Installer, PostgreSQL 17, and documentation validation. No production deployment, image build, GHCR push, or GitHub Release was performed as part of the migration.
