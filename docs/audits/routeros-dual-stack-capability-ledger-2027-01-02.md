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


## 2027-01-02 — Shell wrapper recursion repair

### Incident and root cause
- The RouterOS Agent's live `/usr/local/bin/s5m-routeros-network-policy` wrapper defined an `ip()` shell function that invoked `"$IP_BIN"`.
- With the default `S5M_ROUTEROS_IP_BIN` unset, `IP_BIN=ip`; shell command resolution selected the same `ip()` function recursively rather than the external iproute2 executable.
- The recursive call caused the policy process to terminate with a segmentation fault on its first `ip link show` invocation. The failure occurred before policy initialization and was not evidence of missing RouterOS container privileges or unsupported iproute2 syntax.
- Minimal repair: invoke `command "$IP_BIN" "$@"` inside the wrapper, bypassing the same-named shell function while preserving explicit executable injection for tests.

### Live container verification (2027-01-02)
- Backed up the original runtime script as `s5m-routeros-network-policy.bak-20270102` and changed only the wrapper invocation.
- `sh -n` passed; direct wrapper call to `ip link show dev veth-s5m-lan` returned the VETH successfully without a segmentation fault.
- `network-policy.sh init` completed and installed the IPv4 unreachable default in table 2022, IPv4 LAN ingress policy rule priority 10000, fail-safe rule priority 10001, and enabled IPv4 forwarding.
- Read-only inspection confirmed the policy table default was subsequently set to `dev mihomo-tun`, both policy rules were present, and the TUN link was UP.
- A simulated LAN lookup using `ip -4 route get 1.1.1.1 from 192.168.16.10 iif veth-s5m-lan` resolved through `mihomo-tun table 2022`.
- One existing `monitor` process (PID 7405) was observed; no second monitor was started.

### Repository changes
- Fixed `agent/routeros/network-policy.sh` to use POSIX `command` for the external iproute2 invocation.
- Extended `agent/routeros/tests/network-policy.sh` to exercise both the default `IP_BIN=ip` PATH resolution and explicit injected-binary path. The default-path regression would recurse with the old implementation.
- Existing IPv4/IPv6 fail-closed and missing-interface test cases remain in the suite.

### Verification and limits
- Live container: wrapper, initialization, IPv4 policy-rule installation, and simulated LAN-to-TUN route lookup passed.
- Repository shell test and CI have not yet been run for this commit; their results must be recorded after Actions completes.
- This live check proves the IPv4 policy lookup path, not full client-to-internet proxy acceptance. IPv6 end-to-end, NAT, anti-bypass, DNS, and Agent-down behavior remain separate acceptance items.
- No `main` changes, image publication, container restart/recreation, deployment, or `/data` modifications were performed.

## 2027-01-02 — Follow-up CI verification and PostgreSQL recovery test diagnostics

### Repository follow-up
- Commit `0f13c38a83978ff201a0b4ae0df4c676a2808226` contains the RouterOS `ip()` wrapper recursion fix and the default-`IP_BIN` regression test.
- The first full validation exposed a PostgreSQL 17 race-test failure in `TestPostgresRestoreRecoveryReconcilesCrashBoundaryCatalogStates/candidate_promoted`. Recovery correctly failed closed because PostgreSQL reported one active connection to the retained database. The production active-connection guard was not weakened.
- Commit `d15a3123631eea866d772902710230123e102220` adds test-failure-only `pg_stat_activity` diagnostics (PID, backend type, user, application, state, and wait event) for the retained database. It does not change production recovery behavior.
- The follow-up run for that commit completed successfully: PostgreSQL 17 tests including `go test -race -p 1 ./...`, vet/build, Admin Browser Acceptance, RouterOS Installer validation, Agent runtime validation, Mihomo v1.19.35 DNS integration, Agent source/lifecycle/host-isolation checks, and Server multi-architecture image validation all passed.
- Documentation validation and workflow de-duplication guard also passed for the same commit.

### Actions evidence
- [S5M-Server CI #1268](https://github.com/Tony855/S5M-Master/actions/runs/53234829241)
- [Admin Browser Acceptance #1062](https://github.com/Tony855/S5M-Master/actions/runs/53234829220)
- [RouterOS Installer #690](https://github.com/Tony855/S5M-Master/actions/runs/53234829463)
- [Mihomo DNS #1025](https://github.com/Tony855/S5M-Master/actions/runs/53234829227)
- [Agent image workflow #1455](https://github.com/Tony855/S5M-Master/actions/runs/53234829239) — validation passed; release/publish steps were skipped by workflow conditions.
- [Server multi-architecture validation #985](https://github.com/Tony855/S5M-Master/actions/runs/53234829212)
- [Documentation validation #2327](https://github.com/Tony855/S5M-Master/actions/runs/53234829183)
- [Workflow test de-duplication guard #487](https://github.com/Tony855/S5M-Master/actions/runs/53234829221)

### Interpretation and remaining acceptance
- The initial PostgreSQL race failure did not recur on the diagnostic follow-up run. The transient session's origin is therefore not established; do not label it a confirmed fixture leak or production defect.
- The active-connection safety guard remains intact. If the failure recurs, use the new session diagnostics before changing either test setup or production recovery.
- CI success is not live RouterOS end-to-end proof. The existing container's runtime wrapper was hot-fixed and its IPv4 policy lookup was checked, but the repository fix has not been published into an image or redeployed to the device.
- No image was published, no deployment or container restart/recreation was performed, no `/data` content was changed, and `main` was not modified.

## 2027-01-02 — Dual installer variable-reference correction

### Audit finding
- A follow-up review of `scripts/install-s5m-agent-routeros-dev.rsc` found two references to the undeclared local `lanAgentIPv4Address`; the declared variable is `lanAgentIPv4`.
- The references were in the existing-ULA reuse branch (rebuilding the VETH address string) and the Agent IPv4 address-conflict preflight.
- These paths could fail or evaluate incorrectly when reusing an existing ULA and during address-conflict validation. This is a static source finding; it was not executed against the live RouterOS device.

### Repository correction
- Commit `82bae2bba8eac1201aaa140bda95cd5ee50e5e13` replaces both misspelled references with the declared `lanAgentIPv4`.
- Commit `52b58209f4d93341438ff693a850720421741d33` adds installer-contract assertions that prohibit the undeclared name and require the correct ULA-reuse and address-conflict expressions.
- Both changes are on `dev` only.

### Safety and verification boundary
- The current live RouterOS installation remains the existing IPv4 topology. The fresh Dual installer requires a stopped container and an exact Dual-stack VETH match; it is not an in-place live migration and must not be rerun against the active container.
- No RouterOS resources, firewall rules, VETH, bridge, routes, DHCP settings, container lifecycle, or persistent data were changed by this source audit.
- The correction requires exact-head Installer Validation and RouterOS Installer CI before any operator use. No image publication, deployment, container restart/recreation, or `main` change was performed.

## 2027-01-02 — Existing IPv4 deployment migration preflight (read-only)

### Scope delivered
- Added `scripts/routeros-agent-dual-stack-migration-preflight.rsc`.
- The script is intentionally read-only. It checks the exact existing container, `root-dir`, `/data` mount, S5M bridge/VETH/bridge-port ownership, IPv4 baseline, IPv4 PBR rule ownership, and independently detected IPv4/IPv6 main-table default routes.
- It requires the Agent to already be in the explicit stopped state. It never stops or starts the container itself.
- It does not create a ULA, change VETH addresses/gateways, add IPv6 ND/RDNSS, routes, firewall rules, DHCP configuration, or touch persistent data.
- Added `scripts/tests/routeros-agent-dual-stack-migration-preflight.py`, a static safety contract that rejects mutation commands in this preflight artifact.
- Updated `.github/workflows/s5m-routeros-installer.yml` to validate and package the read-only preflight.

### Why this is not yet an apply/migration script
- The live device has not supplied a fresh, complete RouterOS resource snapshot for the existing IPv4 topology and IPv6 WAN. The currently known Agent is running, so this preflight is expected to stop immediately at the lifecycle guard until a separately approved maintenance window.
- The Dual installer is not an in-place migration mechanism: it requires exact Dual-stack VETH properties and a stopped container. Re-importing it against the active IPv4 deployment is unsafe.
- A mutating migration must be a separate artifact, based on the read-only preflight output, with explicit checks for every existing S5M and administrator-owned IPv6 object. No apply path is included in this change.

### Safety boundary
- No RouterOS command was run on the live device.
- No container, VETH, bridge, route, firewall, DHCP, DNS, or persistent data was changed.
- No image was published, no deployment/restart was performed, and `main` was not modified.

### CI correction note
- The first RouterOS installer workflow run exposed one over-specific expected-text assertion in the new Python contract; the RouterOS script itself passed the pre-existing installer contract checks.
- Corrected the assertion to match the exact fail-closed IPv6-WAN diagnostic. The follow-up workflow is the authoritative result; the initial run is recorded as failed, not passed.

### Follow-up correction detail
- The first attempted test-string edit did not match the single-quoted Python literal, so the next workflow attempt still failed on that stale assertion. This was a test-edit mismatch, not a RouterOS script failure.
- The assertion is now corrected in `fcd6931b491692b449c7a37a1e05906307a55baa`; the next run triggered by `a6267e5c3d2b4ae44a41f4a828ea20de0ea17c8a` is the authoritative validation.
- A subsequent CI attempt then caught an over-broad test assertion that prohibited even documenting the protected `/s5m-agent/data` path. Removed that assertion; the script itself contains no persistent-data mutation commands. The next run is authoritative.

### Final validation for read-only preflight
- [S5M-Agent RouterOS installers #713](https://github.com/Tony855/S5M-Master/actions/runs/53236293400) — success. The installer contract, migration-preflight safety contract, and downloadable-script packaging step all passed.
- [Workflow test de-duplication guard #506](https://github.com/Tony855/S5M-Master/actions/runs/53236293402) — success.
- Branch Validation was cancelled by the repository's concurrency policy while newer pushes superseded it; it is not counted as a pass. The directly relevant RouterOS installer workflow completed successfully on the final preflight content.
- Static source checks were also repeated against the latest `dev` files: all required assertions present and no forbidden mutation command detected in the read-only preflight.
- These checks do not execute RouterOS syntax on a live RouterOS interpreter and do not prove end-to-end IPv6 routing. The preflight has not been run on the device.
