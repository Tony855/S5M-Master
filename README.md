# S5M-Master

Canonical source repository for the S5M control plane.

- **Controller:** Go service, Web/API, authorization, Agent identity and lifecycle orchestration.
- **Database:** PostgreSQL 17 only.
- **Runtime:** native Linux/systemd service; install with `sudo bash scripts/install.sh`.
- **Agent execution plane:** maintained independently in [Tony855/S5M-Agent-SmartDNS](https://github.com/Tony855/S5M-Agent-SmartDNS). This repository does not build or own Agent runtime images.

The Controller and Agent coordinate through the versioned HTTP/WebSocket protocol and compatibility fixtures under `server/internal/app/testdata/`. Do not copy Agent runtime source, Dockerfiles, health checks, SmartDNS services or deployment implementation into this repository.

See the [documentation index](docs/README.md), [installation and operations runbook](docs/INSTALL_DEPLOY_RUNBOOK_CN.md), and [Agent canonical deployment documentation](https://github.com/Tony855/S5M-Agent-SmartDNS/tree/main/docs).
