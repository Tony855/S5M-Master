# Agent Bootstrap Direct and Managed Lifecycle Contract

Status: implementation contract for the coordinated Master + Agent lifecycle refactor.

## Scope
This contract applies to SmartDNS Linux, No-SmartDNS Linux, and RouterOS AMD64/ARM64 images. The lifecycle is shared; the networking adapter is image-specific. Bootstrap Direct is Agent-owned first-install behavior, never a controller-supplied ordinary Mihomo policy.

## State machine
| State | Meaning | Client egress |
|---|---|---|
| bootstrap_direct | Fresh, unbound installation; no Managed policy has ever been activated | Direct through the image's documented native/bootstrap path |
| managed_pending | Bound to Master, but no valid Managed generation has been committed and acknowledged | Preserve Bootstrap only if durable state proves Managed has never been activated |
| managed | A validated generation is committed and active | Explicit per-client policy; forced-proxy clients fail closed |
| managed_recovery | Active Managed policy is being recovered after an update/runtime failure | Restore last-known-good Managed generation; otherwise block forced-proxy traffic |

Transitions:
1. Fresh unbound installation -> bootstrap_direct.
2. Registration/binding -> managed_pending; binding alone never activates Managed.
3. Master applies a monotonically increasing generation -> validate payload and runtime adapter -> stage atomically -> reload/apply -> verify runtime -> persist generation/hash and activation marker -> ACK -> managed.
4. Failed apply before activation leaves prior state and last-known-good config intact.
5. Failure after Managed activation -> managed_recovery; never transition to Bootstrap Direct automatically.
6. Missing, corrupt, rolled-back, or unverifiable lifecycle state must fail closed; it must not grant Bootstrap Direct.

## Durable state requirements
Agent owns a private, atomically-written state record in the persistent data volume. It records schema version, lifecycle mode, whether Managed has ever been activated, last applied generation and exact controller payload SHA-256, last-known-good generation/hash, runtime adapter, and transaction phase.
The record must use restrictive permissions, reject symlinks/non-regular files, use bounded reads, fsync + atomic rename, and be validated on every service start. Master cannot set or clear the Agent-owned managed_ever_activated bit through ordinary YAML. An absent record is Bootstrap-eligible only for a provably clean, unbound first install; legacy or ambiguous volumes are conservatively treated as Managed recovery/pending and never silently granted direct egress.

## Master protocol
Registration is not policy activation. Workflow: register/bind Agent; configure proxy nodes and client policy; save draft; publish immutable generation; explicitly apply to selected Agent(s); Agent validates, applies, verifies and ACKs exact generation/hash; Master exposes desired generation, applied generation, ACK/error, and runtime mode separately.
ACK includes generation and exact payload hash. Stale, duplicate, out-of-order, or hash-mismatched ACKs cannot mark a newer generation active. A successful WebSocket send is not an ACK.

## Image-specific Bootstrap adapters
### SmartDNS Linux
- Start Mihomo and SmartDNS in Bootstrap Direct mode on a fresh, unbound install.
- Bootstrap SmartDNS upstreams must be independently reachable without a proxy; encrypted upstreams must validate TLS peer identity.
- Keep SmartDNS listeners restricted to intended local ingress.
- Bootstrap validation is separate from Managed ingress-proof and proxy-upstream validation.
- After Managed activation, SmartDNS uses Managed route/ingress proofs; loss of proof stops the resolver and never switches it to direct mode.

### No-SmartDNS Linux
- Do not install/start SmartDNS and do not execute SmartDNS-only binding/ingress/upstream gates.
- Use Mihomo DNS and the documented Linux TUN/client routing path for Bootstrap Direct.
- Validate UDP/TCP DNS, IPv4/IPv6, TUN routing and return path independently of SmartDNS tests.
- Managed per-client fail-closed validation remains mandatory.

### RouterOS
- Do not enable TUN, install container routes, or rewrite RouterOS WAN/NAT/firewall/DNS policy as a Bootstrap side effect.
- Bootstrap preserves RouterOS native WAN forwarding and DNS behavior; Agent control-plane resolver remains isolated from client forwarding.
- Managed client routing is applied only through RouterOS-specific integration with rollback/transaction protection.
- Build and test AMD64 and ARM64 separately. Linux TUN and SmartDNS tests do not qualify RouterOS.

## Health and readiness
Container liveness, DNS readiness, registration state, and Managed policy status are distinct. Bootstrap health proves the actual image Bootstrap DNS/client path. Managed health proves runtime services, policy validation, ingress proof, and applied generation. Registration pending is not DNS-ready. Process-only success is not proof of client egress. Master telemetry reports runtime_mode, policy_status, desired/applied generation, config hash, and image adapter.

## Required automated acceptance
1. Fresh unbound volume: Bootstrap Direct works for each image.
2. SmartDNS: real daemon starts and answers UDP/TCP DNS in Bootstrap with no proxy nodes.
3. No-SmartDNS: SmartDNS package/process absent; Mihomo DNS and Linux client egress work.
4. RouterOS AMD64/ARM64: Bootstrap installs no TUN/routes and leaves native WAN forwarding unchanged.
5. Binding alone does not activate Managed.
6. Apply valid generation: validate -> apply -> runtime probe -> durable commit -> ACK.
7. Invalid config, missing proxy group, dead proxy, stale ingress proof, DNS failure, and interrupted transaction never leak forced-proxy traffic.
8. Restart and container recreation preserve lifecycle state.
9. Corrupt/missing state after Managed activation cannot re-enable Bootstrap.
10. Master rejects stale/mismatched ACK and displays desired/applied generation independently.

## Merge gates
Do not merge until both repositories have matching protocol semantics, all relevant unit/integration tests pass, SmartDNS and No-SmartDNS image workflows pass, and RouterOS AMD64 + ARM64 images and runtime smoke tests pass. Production-server acceptance is intentionally not a prerequisite for this CI phase.