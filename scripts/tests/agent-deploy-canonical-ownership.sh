#!/usr/bin/env bash
set -Eeuo pipefail
for script in scripts/deploy-agent.sh scripts/deploy-s5m-agent.sh; do
  test -f "$script"
  bash -n "$script"
  ! grep -Eiq 'S5M-Agent-SmartDNS|smartdns|no-smartdns|per.client|6053|6055|s5m-agent-ingress|DNS_PORT|ENABLE_PER_CLIENT' "$script"
  grep -Fq 'https://github.com/Tony855/S5M-Master' "$script"
done
bash -n scripts/lib/agent-image-export.sh
! grep -Eiq 'S5M-Agent-SmartDNS|smartdns|no-smartdns' scripts/lib/agent-image-export.sh
grep -Fq 'ghcr.io/tony855/s5m-agent:latest' scripts/deploy-agent.sh
grep -Fq 'ghcr.io/tony855/s5m-agent-routeros:' scripts/deploy-agent.sh
grep -Fq 'prepare_agent_data_dir' scripts/deploy-agent.sh
grep -Fq 's5m_export_agent_image' scripts/deploy-s5m-agent.sh
echo "Canonical Agent deployment and image export contracts verified."
