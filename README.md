# S5M-Master

Canonical source repository for the S5M control plane.

- **Controller:** Go service, Web/API, authorization, Agent identity and lifecycle orchestration.
- **Database:** PostgreSQL 17 only.
- **Runtime:** native Linux/systemd service; install with `sudo bash scripts/install.sh`.
- **Agent execution plane:** maintained in this repository under `agent/`, with independent runtime, deployment scripts, CI, and image workflow.

The Controller and Agent coordinate through the authenticated WebSocket protocol. Agent Apply uses the Mihomo-only V2 contract; V1 Apply and SmartDNS runtime capabilities are retired. Bootstrap DNS and Mihomo-native DNS remain supported.

See the [documentation index](docs/README.md), [installation and operations runbook](docs/INSTALL_DEPLOY_RUNBOOK_CN.md), and [Agent deployment documentation](docs/AGENT-DEPLOYMENT.md) and [Agent image/release policy](docs/S5M_AGENT_RELEASES.md).
