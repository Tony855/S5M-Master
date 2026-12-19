package applyprotocol

import (
	"crypto/sha256"
	"encoding/hex"
)

func Digest(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}
