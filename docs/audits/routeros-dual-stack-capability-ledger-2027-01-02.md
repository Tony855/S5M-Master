# RouterOS Agent TUN capability and Dual-stack Apply ledger

Date: 2027-01-02
Repository: `Tony855/S5M-Master`
Development branch: `dev`
Status: implementation and CI verification in progress

## Original failure

Master rejected Apply snapshot creation with:

`RouterOS Agent reported TUN support inconsistently`

The old capability path mixed a transient TUN-device probe with the actual Mihomo gVisor TUN runtime. A temporary kernel TUN probe is not evidence that the managed `mihomo-tun` interface is running. Master also needed a stricter, versioned contract for RouterOS runtime evidence.

## Implemented changes

### Agent runtime capability reporting

- Capability schema v2 reports RouterOS platform, `gvisor` backend, active/inactive managed TUN state, IPv6 support, and IPv6 TUN-address presence.
- IPv4 TUN support is based on the actual `mihomo-tun` link being UP with `198.18.0.1/30`.
- IPv6 readiness requires the generated RFC4193 ULA /64 on `veth-s5m-lan`, exactly one main IPv6 default route through that VETH, the LAN-ingress policy lookup and unreachable fallback rules, exactly one active policy-table default through `mihomo-tun`, the managed TUN IPv6 address, and IPv6 forwarding.
- No temporary kernel TUN interface is created to infer gVisor capability.
- RouterOS image sets `SKIP_SYSTEM_IPV6_CHECK=1` so Mihomo can initialize its managed IPv6 TUN independently of host-wide IPv6 detection.

### Master Apply validation

- Schema v2 consistency is checked before accepting RouterOS capability evidence.
- IPv6 Apply requires schema v2, `gvisor`, active TUN, `tun_supported=true`, `ipv6_supported=true`, and `ipv6_tun_address_present=true`.
- Legacy capability snapshots cannot authorize IPv6.
- An operator's explicit IPv4-only setting is preserved; the runtime projection does not enable IPv6 merely because the Agent is capable.
- Explicit IPv6 policy is rejected when the full runtime capability is absent. No silent downgrade to IPv4-only is allowed.

### RouterOS F Dual-stack installer and policy

- Fresh-install script detects a unique active IPv6 main-table default route and fails closed on ambiguity.
- Generates a random RFC4193 ULA /64 and reuses it on reruns or after an interrupted VETH creation.
- Configures RouterOS bridge ULA, Agent VETH ULA and IPv6 gateway, RA prefix advertisement, and RDNSS pointing to Agent DNS.
- Installs IPv6 LAN PBR, a health-checked Agent next hop, a same-table blackhole fallback, invalid-packet drop before handoff accept, Agent egress allow, NAT66, and LAN anti-bypass.
- Builds `s5m-agent-lan-v6-local` from advertised bridge ULA/GUA prefixes so local east-west traffic is excluded from PBR.
- Keeps the Agent IPv6 source excluded from LAN PBR and anti-bypass so the Agent can reach its IPv6 WAN gateway.
- The read-only RouterOS preflight now reports IPv6 WAN, VETH, RA/RDNSS, PBR, NAT66, local-prefix list, and bounded Agent IPv6 reachability.
- The owned-resource uninstaller removes only S5M-marked IPv6 routes, filters, mangle, NAT66, address-list entries, bridge ULA, and RDNSS. It does not remove unowned physical LAN ports or the persistent Agent data volume.

### Agent policy routing and tests

- Container policy manager maintains IPv4 and IPv6 unreachable defaults until the managed TUN is ready.
- IPv6 forwarding is disabled when the LAN VETH is absent or the ULA is not ready.
- If Mihomo TUN disappears, IPv6 policy returns to unreachable rather than falling back to the container main route.
- Added tests for dynamic ULA detection, ambiguous/missing IPv6 defaults, mixed unreachable routes, and fail-closed behavior when TUN is absent.
- RouterOS TUN smoke configuration now requests both IPv4 and IPv6 addresses.

### Documentation

- Updated Agent API capability contract.
- Expanded RouterOS F acceptance matrix to include Dual IPv4/IPv6 end-to-end checks.
- Updated installer/preflight/uninstaller contracts.

## Verification status

- Agent `go test ./...`: passed on PR validation run for commit `73c3485`.
- Agent `go vet ./...`: passed on the same run.
- RouterOS network-policy shell tests: passed on the same run, including IPv6 fail-closed behavior.
- RouterOS installer workflow: passed on commit `e4c28a4`.
- Documentation validation: passed on commit `e4c28a4`.
- Mihomo DNS Core integration validation: passed on commit `e4c28a4`.
- Image workflow contract exposed an over-broad preflight test that treated RouterOS local-variable `:set` as a resource mutation. The contract was corrected in commit `b4dcc98`; rerun is pending.
- Server CI, installer validation, multi-architecture validation, and Admin Browser Acceptance are pending for the latest branch head.
- No real RouterOS installation or packet-path acceptance has been performed.

## Deployment and compatibility constraints

- All changes are on `dev`; `main` has not been changed or merged.
- No RouterOS command has been executed on the user's device as part of this work.
- No container has been stopped, recreated, or redeployed; `/s5m-agent/data` has not been touched.
- No image release or production deployment has been performed.
- The user's existing RouterOS installation still has the prior IPv4-only VETH/firewall state. The fresh-install script intentionally refuses to silently mutate that existing state. A separately reviewed, explicitly authorized in-place migration is required before the current device can report full Dual capability and pass Apply.
- CI success is not equivalent to live RouterOS validation. End-to-end IPv4/IPv6 DIRECT/PROXY/REJECT, DNS, NAT66, anti-bypass, and Agent-down fail-closed tests remain required.
