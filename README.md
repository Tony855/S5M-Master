# S5M Server + Agent + SmartDNS

Unified source repository for both the S5M-Server controller and the S5M Agent. The two components are built and deployed independently from this repository:

- **Controller (S5M-Server):** native Linux service, installed with `sudo bash scripts/install.sh`; systemd service `s5m-server`.
- **Agent with SmartDNS:** `ghcr.io/tony855/s5m-master-agent-smartdns:dev`.
- **Agent without SmartDNS:** `ghcr.io/tony855/s5m-master-agent-no-smartdns:dev` (separate GHCR package to prevent collisions with legacy images from other repositories).
- **Architectures:** Linux AMD64 and ARM64 for both Agent image variants.
- **SmartDNS listener (SmartDNS image only):** container loopback `127.0.0.1:6053` (UDP/TCP).
- **Persistent Agent data:** `/data`.

Use the controller and Agent sources from the same repository revision/release to keep their WebSocket protocol, capability telemetry, and command handling compatible. The no-SmartDNS Agent image remains a supported independent variant; it reports that SmartDNS is not included and must not receive SmartDNS-only commands.

## Build

```sh
docker build --platform linux/amd64 --build-arg SMARTDNS_COMMIT=21c940edc65520849ba03544c5cf8d9cf326e680 -f s5m-agent/Dockerfile.smartdns -t s5m-agent-smartdns:local .
```

See [SmartDNS guide](s5m-agent/smartdns/README.md), [文档索引](docs/README.md), [安装与部署运行手册](docs/INSTALL_DEPLOY_RUNBOOK_CN.md), [部署入口](docs/DEPLOYMENT_GUIDE_CN.md), and [Agent API contract](docs/AGENT_API_CONTRACT.md).

This repository is the canonical source for the controller and Agent deployment pair. Do not use the legacy `Tony855/S5M-Agent-SmartDNS` repository as the controller installer source.

## Compose image references

Compose examples accept explicit image overrides: `S5M_AGENT_IMAGE`, `SMARTDNS_IMAGE`, and `MIHOMO_IMAGE`. Set them in a local, uncommitted `.env` file to a verified release tag or content-addressed reference such as `ghcr.io/tony855/s5m-master-agent-smartdns@sha256:<multi-arch-index-digest>`. Defaults remain unchanged. For production, pin the multi-architecture index digest, verify image platforms with `docker buildx imagetools inspect`, and record the selected digest in the deployment audit trail; failed deployments remain stopped and are never automatically switched back to an earlier image. See [deployment guidance](docs/AGENT-DEPLOYMENT.md#compose-镜像版本固定与覆盖).
