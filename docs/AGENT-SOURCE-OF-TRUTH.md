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
- The Agent image workflow will publish only the supported no-SmartDNS Agent
  variant. A SmartDNS image workflow is not part of the target architecture.
- No image build or publication is performed as part of the source migration.
- `Tony855/S5M-Agent-SmartDNS` is not deleted or archived by this change.
  After cutover it is retained as a historical repository and must no longer
  receive independent development or canonical releases.

## Required cleanup before cutover

The imported runtime is a migration baseline, not permission to restore retired
features. Before this branch is eligible to merge, remove the retired SmartDNS
runtime, configuration, service definitions, tests, image variants, and
workflow references; remove the V1 Apply compatibility/migration code and
fields; and keep the current V2 Agent protocol and fail-closed authorization
behavior. Validate the resulting Agent runtime and deployment contracts before
enabling the manual Agent image build/release workflow.
