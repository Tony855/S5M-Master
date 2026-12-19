-- V1 Apply transactions were terminalized by 00011. The controller now
-- persists and reads only the Mihomo policy snapshot and its receipts.
-- Drop the legacy protocol discriminator and SmartDNS/ingress payload digests.
ALTER TABLE agent_apply_transactions
    DROP COLUMN protocol_version,
    DROP COLUMN smartdns_yaml,
    DROP COLUMN smartdns_sha256,
    DROP COLUMN ingress_contract,
    DROP COLUMN applied_smartdns_sha256,
    DROP COLUMN activation_smartdns_sha256;
