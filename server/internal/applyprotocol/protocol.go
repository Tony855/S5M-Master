package applyprotocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const (
	LegacyV1 = 1
	MihomoV2 = 2
)

// Version selects the immutable receipt contract for a newly prepared snapshot.
// Any legacy DNS payload or ingress contract remains V1; empty legacy fields use
// the Mihomo-only V2 contract.
func Version(legacyDNSYAML, legacyIngressContractJSON string) int {
	ingress := strings.TrimSpace(legacyIngressContractJSON)
	if ingress == "" { ingress = "{}" }
	if strings.TrimSpace(legacyDNSYAML) != "" || CompactJSON(ingress) != "{}" {
		return LegacyV1
	}
	return MihomoV2
}

func Digest(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func CompactJSON(value string) string {
	var decoded any
	if err := json.Unmarshal([]byte(value), &decoded); err != nil { return value }
	encoded, err := json.Marshal(decoded)
	if err != nil { return value }
	return string(encoded)
}
