# Unified Agent Runtime Lifecycle

The Agent image contains the Go Agent control plane and Mihomo dataplane. The RouterOS image
uses the same Agent policy lifecycle with its platform-specific Mihomo setup.

## Security invariants

1. A clean first install may enter `bootstrap_direct` using an Agent-generated
   bootstrap policy.
2. Binding establishes identity only; it does not activate policy.
3. Every managed policy requires a non-zero, monotonically increasing V2
   generation and an immutable request ID and policy digest.
4. Once `policy_activated=true`, ordinary commands, errors, restarts, or
   missing files cannot return the Agent to Bootstrap Direct.
5. Failed Apply is terminal and fail-closed. The Agent records the failure,
   enters Locked, and requires an explicit higher-generation repair.
6. Unknown, corrupt, missing, or downgraded lifecycle state never grants direct
   egress. A bound volume without trustworthy state remains Locked.
7. State and configuration changes are durable and atomic. Interrupted Apply
   recovery preserves candidate/partial state and diagnostics; it never restores
   an older active policy as a fallback.

## Process supervision

s6 is the sole process supervisor for both the Agent control plane and Mihomo.
The Agent service starts independently and is ordered before the Mihomo service.
The Mihomo service checks the durable startup authorization gate while Pending
or Locked; after authorization it uses `exec` to replace the gate process with
the Mihomo binary. Therefore the PID supervised by `s6-supervise` is Mihomo
itself, not a shell-owned child process.

Apply and authorization-revocation paths stop Mihomo through `s6-svc` while
leaving the Agent control channel running. The exact same service topology and
lifecycle contract are used by the standard and RouterOS images. There is no
second child-process supervisor or periodic process-kill loop inside the
Mihomo service script.

## Lifecycle states

- `bootstrap_direct`: clean, never-managed installation.
- `managed_pending`: a V2 policy generation is reserved but not fully activated.
- `managed`: a validated, acknowledged and activated generation is active.
- `managed_recovery`: reserved for explicit operator-directed recovery.
- `locked`: policy integrity or Apply outcome cannot be established; user
  traffic remains fail-closed.

Allowed transitions:

```text
clean install -> bootstrap_direct
bootstrap_direct -> managed_pending -> managed
managed -> locked
locked -> managed_pending (trusted higher-generation repair only)
```

There is no transition from Managed, Managed Recovery, or Locked to Bootstrap.

## Durable lifecycle state

The Agent persists a protected, versioned record containing the lifecycle
mode, immutable activation latch, highest-seen generation, pending request
identity, applied/acknowledged/activated generations, policy digests, failure
receipt, lock reason, and current image capability.

The record is written atomically. Duplicate JSON keys, unknown fields,
symlinks, malformed digests, unsupported schema versions, and invalid
generation ordering are rejected. Unsupported older state schemas fail closed;
there is no old-volume migration path.

## V2 Apply and acknowledgement ordering

1. Reserve a non-zero generation, request ID, and canonical Mihomo policy
   digest in durable lifecycle state.
2. Apply Mihomo YAML and managed routes through the durable configuration
   transaction. The transaction also records the controller policy identity.
3. Report Applied only after the candidate configuration passes runtime
   validation and reload.
4. Accept the Master acknowledgement only for the exact Agent, request ID,
   generation, and digest.
5. Activate Managed and persist the activation receipt only after the
   corresponding safety checks succeed.

A failed generation remains consumed. A correction uses a higher generation.
The Agent never restores a last-known-good policy automatically. The
last-known-good digest is diagnostic evidence only.

## Configuration transaction and crash recovery

The transaction owns only:
- Mihomo configuration;
- managed-route CIDR state;
- controller policy identity/hash.

A durable journal is written before mutation. V2 Apply follows a strict
fail-stop order:

1. Persist the exact Pending generation/request/digest, stop the Mihomo s6
   service, and wait until the process is down.
2. Stage candidate files and run Mihomo's offline `-t` validation. Never reload
   a candidate while the lifecycle is Pending.
3. Persist Applied and send the existing Applied ACK.
4. Persist the exact Master ACK, then persist Activation authorization.
5. Start Mihomo through s6, verify its live rules API against the staged
   configuration and digest, then send the Activated receipt.
6. On any activation failure, stop Mihomo, persist Locked plus the exact
   failure receipt, and keep the journal until Master acknowledges it.

The journal and transaction sidecars are removed only after the matching
success or failure terminal receipt is durably acknowledged. Startup recovery
preserves candidate/partial files, reconciles interrupted Pending state into a
Locked failure receipt, and never restores an older active policy. Journal
records with unknown or retired fields are rejected and retained for operator
recovery.

## Runtime and readiness

- Agent API and Mihomo are the only managed runtime services.
- DNS service and DNS readiness are provided by Mihomo.
- Bootstrap and Managed readiness use Mihomo DNS probes and the applicable
  policy, route, and fail-closed checks.
- Registration pending is not equivalent to policy readiness.
- RouterOS host routing remains owned by RouterOS; do not install Linux host routes or Linux host firewall rules on RouterOS. The RouterOS Agent container may use its own Linux network namespace and managed Mihomo gVisor TUN when `/dev/net/tun` and TUNSETIFF are available. Bootstrap must not redirect RouterOS host traffic or change the WAN/NAT/DNS path.

## RouterOS F-scheme LAN forwarding

The RouterOS image keeps the RouterOS host network stack separate from the
Agent container's Alpine/Linux network namespace. The RouterOS installer
attaches the management VETH and the dedicated `veth-s5m-lan` interface to
the container. Inside the container, `network-policy.sh` owns only the
LAN-ingress policy rules:

- `iif veth-s5m-lan` selects routing table 2022 for IPv4 only.
- The IPv4 table starts with an `unreachable default`; a lower-priority
  `unreachable` rule prevents fallback to the management VETH main route.
- The supervised s6 service replaces those defaults with
  `default dev mihomo-tun` only while the managed TUN device exists.
- Stopping the service restores unreachable routes and disables container
  IPv4 forwarding only. If the TUN disappears, the policy table remains
  fail-closed; no source NAT is applied, preserving LAN source addresses.
- Agent control-plane sockets use the ordinary main route through the
  management VETH because the policy rule matches only packets arriving on
  the LAN VETH.

The container init hook does not stop the Agent control plane if the LAN VETH
has not yet been attached. The policy service waits for it; Mihomo startup is
ordered after the policy service. This is container-internal Linux routing,
not Linux commands on the RouterOS host.

## Current LAN addressing and RouterOS handoff boundary

The current IPv4 plan is fixed as follows:

- LAN subnet: `192.168.16.0/24`.
- RouterOS LAN bridge/gateway: `192.168.16.1/24`.
- Agent LAN VETH: `192.168.16.254/24`, with no default gateway.
- DHCPv4 default gateway: `192.168.16.1` (RouterOS).
- DHCPv4 DNS server and Mihomo DNS listener: `192.168.16.254:53` (Agent).

The DHCP gateway and DNS settings do not themselves hand client packets to
the Agent. The RouterOS installer now creates an IPv4 policy-routing handoff:

- A dedicated RouterOS v7 FIB table named `s5m-agent-lan`.
- A default route via `192.168.16.254@main`, with `check-gateway=arp`, so
  the Agent LAN VETH is the only normal next hop.
- A higher-distance blackhole default in the same table. If the Agent next hop
  is unresolved, the marked lookup is discarded instead of falling through to
  the RouterOS main/WAN table.
- A prerouting mangle rule marks IPv4 unicast packets entering
  `s5m-agent-Lan` from `192.168.16.0/24`, excluding the LAN subnet and local,
  broadcast, and multicast destination classes.
- A forward-chain invalid-packet drop and a narrowly scoped accept for marked
  packets routed from `s5m-agent-Lan` back out `s5m-agent-Lan`. These rules are
  positioned before FastTrack and generic forward drops; FastTrack must not
  capture this non-main-table traffic.
- Preflight rejects overlapping administrator prerouting `mark-routing`
  rules on the LAN bridge or global rules, and validates exact S5M ownership
  markers before reusing existing routes and firewall rules.

The Agent VETH is a same-bridge next hop: RouterOS performs the client gateway
handoff to `192.168.16.254`; the Agent container then forwards the packet from
its LAN VETH into Mihomo's managed TUN. The Agent control-plane sockets remain
on the management VETH/main route because the container policy rule matches
only packets arriving on `veth-s5m-lan`. No RouterOS source NAT is added to
the client-to-Agent path.

The installer/uninstaller pair now owns and removes the PBR routes, mangle
rule, forward filters, and reserved table by exact comments/name. The table is
removed only when both S5M route ownership markers were present and no other
routes remain in it; ambiguous or user-populated tables are retained and
reported rather than deleted.

This implementation is code-complete for routed LAN external IPv4 unicast,
but is not yet proven on the RouterOS 7.25.3 production device. In particular,
same-bridge routed hairpin forwarding to the Agent VETH, ARP gateway-check
failover to blackhole, filter ordering, and real TCP/UDP/QUIC/DNS packet paths
still require controlled hardware acceptance. Static CI contracts do not
substitute for that packet-level verification.

The scope deliberately excludes same-LAN east-west traffic (normally switched
at Layer 2 without entering RouterOS IP prerouting), IPv4 broadcast/multicast,
and all IPv6 transparent proxying. These traffic classes are not claimed as
Mihomo-covered by this phase.
IPv6 data-plane routing, RA/PD, and IPv6 DNS are explicitly out of scope for
this phase; the RouterOS IPv6 LAN-to-WAN drop remains only as a leak-prevention
guard.

## Verification

CI covers V2 generation replay/downgrade, exact request identity, separate
Applied/Activated receipts, fail-closed Locked behavior, durable Mihomo
transaction rollback/recovery, unsupported schema rejection, and RouterOS runtime
contracts. Production-device acceptance and image publication are outside
this PR's validation scope.


## RouterOS full IPv4 traffic handoff design (not yet implemented)

The intended RouterOS-side handoff is a dedicated FIB table (proposed name
`s5m-agent-lan`) with a default next hop of Agent `192.168.16.254@main`.
The gateway route should use ARP reachability checking and have a higher-distance
blackhole default as the fail-closed fallback. A prerouting mangle rule should
select only unicast IPv4 packets entering from `s5m-agent-Lan`, sourced from the
LAN subnet, and destined outside that same LAN subnet; it then marks them for
the Agent table. RouterOS-local destinations, same-LAN traffic, broadcast, and
multicast are not policy-routed.

The forward filter needs an explicit invalid-packet drop for the Agent routing
mark followed by an allow rule restricted to packets entering and leaving
`s5m-agent-Lan` with that routing mark. Those rules must precede FastTrack and
generic forward drops. This makes the Agent handoff explicit and prevents
FastTrack from taking the marked packet before it reaches the Agent. It does
not require rewriting an operator's FastTrack rule, but it does intentionally
allow only the policy-routed client packets to the Agent handoff path.

This is a design target, not an installed configuration. Before coding it into
the installer, preflight must reject conflicting existing prerouting
`mark-routing` rules, validate ownership of all S5M route/mangle/filter
resources, and prove that route lookup cannot fall back to the main WAN route.
The installer and uninstaller must be idempotent and must not rewrite unrelated
operator firewall or routing rules.
