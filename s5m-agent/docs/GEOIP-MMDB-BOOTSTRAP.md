# GeoIP MMDB bootstrap

## Pinned source

The Agent images embed the full MetaCubeX `country.mmdb` artifact from the
MetaCubeX/meta-rules-dat release snapshot published on 2026-12-05:

- Release: `latest` snapshot, GitHub release ID `469995017`
- Asset: `country.mmdb`, GitHub asset ID `835123985`
- SHA-256: `4d6e48b9e08fc4e7c5caa7dcda5f12d56648e515dcfc9303954b27c28963dfd9`
- Download: https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/country.mmdb

The upstream `latest` tag is mutable, so the SHA-256 pin is authoritative.
If upstream publishes different bytes, image builds fail until a reviewed change
updates the digest and this provenance record. Downloads are HTTPS-only, limited
to the GitHub release asset hosts, capped at 16 MiB, and retried at most three
times. The existing verified downloader writes a temporary file, fsyncs it,
checks the digest, and atomically replaces its output.

## Startup contract

The build stage downloads and verifies the database independently of Agent DNS,
SmartDNS, Mihomo routing, or a proxy egress route. Every image variant carries
that verified artifact. During s6 container initialization, the Agent:

1. Verifies the embedded artifact against the same SHA-256 pin.
2. Copies it to the persistent Mihomo home using a unique temporary file.
3. Verifies the staged copy, flushes it, then atomically renames it to
   `Country.mmdb`.
4. Leaves an existing database untouched if staging or verification fails.
5. Keeps rollback copies of the previous database and version marker until the
   candidate passes `mihomo -t`; validation, marker-write, or sync failure restores
   the previous pair before the container exits.
6. Runs `mihomo -t` against the exact persisted config and MMDB before any
   supervised Mihomo or SmartDNS service starts.

This makes first boot independent of runtime DNS and avoids a GeoIP download
recursion through the proxy being initialized. A failed integrity check or
Mihomo validation is a startup failure, not a degraded-success state. No
`fallback-filter.geoip` relaxation or DIRECT fallback is permitted.

## Updating the pin

Review the upstream MetaCubeX release metadata and asset provenance, record the
release/asset IDs and GitHub-provided SHA-256, update the digest in all three
Agent Dockerfiles, `s5m-agent/cont-init.d/18-mmdb-bootstrap`, and this document,
then run the full AMD64, ARM64, RouterOS AMD64/ARM64 and runtime smoke matrix in
both repositories. Do not update the mutable URL without updating the digest.

## Readiness status and diagnostics

The persistent data directory contains `mmdb-bootstrap.status`, an atomically
replaced key/value status record. Its `state` field is one of:

- `missing`: the target database was absent when bootstrap began
- `stale`: the existing database matched its previously recorded digest but not the current pin
- `corrupt`: the database or embedded source did not match a trusted digest, or a protected path was unsafe
- `bootstrap_failed`: staging, hashing, permissions, sync, atomic replacement, or status persistence failed
- `mihomo_validation_failed`: the verified database/config pair was rejected by Mihomo
- `ready`: the persistent database matches the image pin and Mihomo accepted the exact config

A successful bootstrap records the expected and actual SHA-256, upstream release/asset IDs,
a reason code, and `previous_state` (`missing`, `stale`, `corrupt`, or `already_current`)
so a repaired volume retains its recovery origin in the final `ready` record. The adjacent
`Country.mmdb.sha256` marker records the last successfully
installed pin; it allows a later image upgrade to distinguish a known previous version
(`stale`) from an unrecognized or modified file (`corrupt`). All image healthchecks and
the host deployment readiness gate independently require `state=ready` and recompute
the database SHA-256, including while the Agent is still unbound in registration mode.

The network download happens during image build, not container startup. If all bounded
download attempts fail, the build emits `S5M_MMDB_STATE=download_failed` with the asset ID
and fails without producing a runnable image. This is intentionally separate from the
runtime status file: a failed build cannot create or update a running container's volume.
