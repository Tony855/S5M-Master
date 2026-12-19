# Master SmartDNS-Free Protocol Transition

## Scope

This transition removes SmartDNS from the Master product contract and desired-state model. It does not require deleting the Agent's optional SmartDNS runtime in the same release. The Agent repository currently contains both SmartDNS and no-SmartDNS image variants, and its WebSocket client still emits SmartDNS digest fields in Apply ACK and activation receipts.

## Verified compatibility facts

- The Agent's current `config.sync` decoder has optional `smartdns_sha256` and `smartdns_yaml` fields.
- The no-SmartDNS image path normalizes SmartDNS loopback references out of the received Mihomo YAML.
- The Agent's current transaction implementation still creates a joint Mihomo/SmartDNS recovery journal, even when a config sync does not request a SmartDNS config update.
- The Agent stores its last-known-good SmartDNS digest and currently includes it in `config.ack` and `config.activated`.
- Master currently binds the SmartDNS digest into immutable Apply history and validates it during ACK and activation. Simply omitting SmartDNS fields from new Master payloads would therefore cause an ACK/activation compatibility failure for existing SmartDNS-enabled Agents.
- Agent Bootstrap DNS is configured separately in the no-SmartDNS default YAML and is not part of the optional SmartDNS payload pair.

## Transition contract

1. New Master desired state contains only the exact Mihomo YAML bytes and their SHA-256 digest.
2. New Master payloads omit `smartdns_yaml`, `smartdns_sha256`, and `ingress_contract`.
3. Master does not read SmartDNS heartbeat fields, SmartDNS settings, SmartDNS health, or SmartDNS ingress attestations to decide whether a Mihomo configuration can be delivered.
4. The authenticated Agent may continue to send legacy SmartDNS digest fields during the transition. Master must treat these as legacy telemetry only, not as part of the new desired-state identity or a readiness gate.
5. The immutable Apply identity for new transactions is Agent identity + generation + request ID + Mihomo digest. ACK and activation continue to validate that exact tuple.
6. For legacy transactions created before the transition, Master must continue validating their stored SmartDNS digest pair exactly. Do not weaken validation of historical pending transactions.
7. Agent Bootstrap DNS remains independent and must be sufficient to resolve the Master endpoint before a managed Mihomo policy is active.
8. The Mihomo payload must contain no SmartDNS loopback resolver (6053/6054), SmartDNS process routing rule, or SmartDNS-specific policy. Use the approved Mihomo-native DNS and explicit bootstrap resolvers.

## Required implementation order

- First: introduce a version-aware Apply model that distinguishes legacy transactions (with a SmartDNS digest pair) from new Mihomo-only transactions.
- Second: make ACK and activation validation conditional on the immutable transaction's recorded schema/version. Legacy rows retain exact pair validation; new rows ignore legacy Agent SmartDNS telemetry and persist only the Mihomo digest as the Apply identity.
- Third: remove SmartDNS readiness and ingress gates from new config delivery. Do not change how a legacy pending transaction is replayed.
- Fourth: generate and validate native Mihomo DNS configuration and add tests proving no 6053/6054 or SmartDNS process rule is emitted.
- Fifth: remove SmartDNS command/API/settings/UI behavior and add a forward-only migration for obsolete settings. Keep old database columns while legacy history needs them.
- Sixth: remove SmartDNS implementation from Master modules and split remaining code into the documented package boundaries.

## Release gate

Do not deploy a Master build that emits Mihomo-only payloads until the version-aware ACK/activation path and tests are merged. Do not alter Agent runtime behavior or assume that SmartDNS-enabled Agent images have become SmartDNS-free merely because Master stopped configuring the service.
