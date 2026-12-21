# S5M-Server Docker deployment

The `s5m-server` service image is built only from `Tony855/S5M-Master/server/Dockerfile` and published as `ghcr.io/tony855/s5m-server`. It is the control-plane Server image, not an Agent image. The manual workflow is **Actions → Build and publish S5M-Server image**; provide an `X.Y.Z` version. Leave `publish` unchecked for a build-only run, or explicitly enable it to publish the version and `latest` tags to GHCR.

To deploy a specific published version, set `S5M_SERVER_IMAGE=ghcr.io/tony855/s5m-server:X.Y.Z` in `.env` before running Compose. The default is `ghcr.io/tony855/s5m-server:latest`.

## Files and persistence

- `postgres-data` stores the PostgreSQL 17 database. `s5m-data` stores application backup files under `/data/s5m-master-server`.
- Compose runs only the Master control plane and PostgreSQL. Mihomo runs with each Agent on its managed node; this Compose project does not define a local Mihomo service or runtime volume.
- The management service runs as an unprivileged user, drops Linux capabilities and uses a read-only root filesystem.
- The management UI is exposed on host port `18081` by default. This is separate from the legacy S5M service.

## Start

Set `S5M_DATABASE_PASSWORD`, `S5M_DATABASE_ADMIN_PASSWORD`, and `S5M_DATABASE_BOOTSTRAP_PASSWORD` in `.env` to three independent 64-character hexadecimal secrets (generate each with `openssl rand -hex 32`). Compose uses the bootstrap credential only for PostgreSQL first-time initialization; the management server receives only the non-superuser maintenance credential and its application credential. Only the S5M-Master control plane connects to this PostgreSQL database. Agent containers communicate with the control plane over authenticated WebSocket and do not own a database or database role.

```sh
cp .env.example .env
# Edit .env and replace all placeholder secrets. Do not commit .env.
docker compose config
docker compose -p s5m-master pull s5m-server
docker compose -p s5m-master up -d
docker compose ps
curl -fsS http://127.0.0.1:18081/api/v1/health
```

## Logs / stop / update

```sh
docker compose logs --tail=200 -f s5m-server
docker compose pull s5m-server
docker compose -p s5m-master up -d
docker compose -p s5m-master down
```

`docker compose -p s5m-master down -v` deletes persistent data volumes and must not be used for routine updates.

## Important limitations

This Compose file provides the Master control plane and PostgreSQL only. Agent/Mihomo data-plane services are deployed separately on managed nodes. Configure any host routing or transparent-proxying capabilities on those Agent deployments, not on the Master Compose project. On a low-memory production host, build the image elsewhere and deploy the resulting image to avoid exhausting disk/RAM.
