package domain

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// DelegateAttemptState describes the lifecycle of a single accepted Job claim.
type DelegateAttemptState string

const (
	DelegateAttemptLegacyUnknown DelegateAttemptState = "legacy_unknown"
	DelegateAttemptClaimed       DelegateAttemptState = "claimed"
	DelegateAttemptRunning       DelegateAttemptState = "running"
	DelegateAttemptPaused        DelegateAttemptState = "paused"
	DelegateAttemptSucceeded     DelegateAttemptState = "succeeded"
	DelegateAttemptFailed        DelegateAttemptState = "failed"
	DelegateAttemptCancelled     DelegateAttemptState = "cancelled"
	DelegateAttemptExpired       DelegateAttemptState = "expired"
	DelegateAttemptSkipped       DelegateAttemptState = "skipped"
	DelegateAttemptLeaseLost     DelegateAttemptState = "lease_lost"
)

// DelegateAttempt identifies one successfully claimed execution cycle.
// It is separate from LeaseGeneration, which remains the fencing token.
type DelegateAttempt struct {
	ID              string
	JobID           string
	Number          int64
	LeaseGeneration int64
	ClaimedBy       string
	ClaimedAt       time.Time
	Provider        string
	Model           string
	State           DelegateAttemptState
	StartedAt       *time.Time
	FinishedAt      *time.Time
	ResultCode      string
	ErrorCode       string
	LineageID       string
	StepID          string
}

// NewDelegateAttemptID returns an opaque identifier for a claimed attempt.
func NewDelegateAttemptID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "da_" + hex.EncodeToString(b[:]), nil
}
