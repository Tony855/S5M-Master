#!/usr/bin/env bash
set -Eeuo pipefail
script="scripts/deploy-agent.sh"
test -f "$script"
bash -n "$script"
! grep -Eiq 'S5M-Agent-SmartDNS|smartdns|no-smartdns|per.client|6053|6055|s5m-agent-ingress|DNS_PORT|ENABLE_PER_CLIENT' "$script"
grep -Fq 'https://github.com/Tony855/S5M-Master' "$script"
grep -Fq 'ghcr.io/tony855/s5m-agent:latest' "$script"
grep -Fq 'ghcr.io/tony855/s5m-agent-routeros:' "$script"
grep -Fq 'prepare_agent_data_dir' "$script"
grep -Fq 'agent_mmdb_readiness' "$script"
echo "Canonical Agent deploy script contract verified."
