package domain

import (
	"crypto/sha256"
	"encoding/hex"
)

// HashBytes returns the hex-encoded SHA-256 digest of b. Centralized so
// every pandorx-internal hash uses the same algorithm.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// HashString is the string convenience wrapper around HashBytes.
func HashString(s string) string { return HashBytes([]byte(s)) }

// EmptyHash is the SHA-256 digest of zero bytes, returned by hashes that
// have no inputs. Centralized so callers and validators agree on the value.
const EmptyHash = "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
