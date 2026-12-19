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

 // Version is retained temporarily as a source-level migration shim; all new
// transactions use the single Mihomo-only V2 contract.
func Version(_ string, _ string) int { return MihomoV2 }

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
