package domain

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// DelegateAttempt identifies one successfully claimed execution cycle.
// It is separate from LeaseGeneration, which remains the fencing token.
type DelegateAttempt struct {
	ID              string
	JobID           string
	LeaseGeneration int64
	ClaimedBy       string
	ClaimedAt       time.Time
}

// NewDelegateAttemptID returns an opaque identifier for a claimed attempt.
func NewDelegateAttemptID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "da_" + hex.EncodeToString(b[:]), nil
}
