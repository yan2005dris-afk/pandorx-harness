package domain

import "time"

const (
	// DelegateRecoveryMaxRetries is the retry budget after the initial execution.
	DelegateRecoveryMaxRetries uint = 3
	// DelegateRecoveryDefaultMaxAttempts includes the initial execution.
	DelegateRecoveryDefaultMaxAttempts = DelegateRecoveryMaxRetries + 1
	// DelegateRecoveryBackoffCap bounds the exponential retry delay.
	DelegateRecoveryBackoffCap  = 30 * time.Second
	delegateRecoveryBackoffBase = time.Second
)

// DelegateRecoveryCause is a typed recovery cause. The zero value and unknown
// values are intentionally classified as unknown and are never retryable.
type DelegateRecoveryCause uint8

const (
	DelegateRecoveryCauseUnknown DelegateRecoveryCause = iota
	// DelegateRecoveryCauseTransientBeforeEffect must only be used when the
	// cause is known to have occurred before any external effect was started.
	DelegateRecoveryCauseTransientBeforeEffect
	DelegateRecoveryCauseAuthorization
	DelegateRecoveryCauseAuthentication
	DelegateRecoveryCauseProjectTrust
	DelegateRecoveryCausePermanent
	DelegateRecoveryCauseEffectStarted
	DelegateRecoveryCauseResultIndeterminate
	DelegateRecoveryCauseTimeoutIndeterminate
	DelegateRecoveryCauseCancellationIndeterminate
	DelegateRecoveryCauseLeaseLost
	// DelegateRecoveryCauseTimeoutBeforeEffect must only be used when the
	// execution deadline fired and the provider was provably never invoked.
	DelegateRecoveryCauseTimeoutBeforeEffect
)

// DelegateRecoveryClass describes the retry safety of a recovery cause.
type DelegateRecoveryClass uint8

const (
	DelegateRecoveryClassUnknown DelegateRecoveryClass = iota
	DelegateRecoveryClassRetryableBeforeEffect
	DelegateRecoveryClassPermanent
	DelegateRecoveryClassIndeterminate
)

// DelegateRecoveryDecision is a pure policy result. RetriesUsed is supplied
// separately from DelegateAttempt and lease generation; neither is a retry
// ordinal.
type DelegateRecoveryDecision struct {
	Class            DelegateRecoveryClass
	Retry            bool
	BudgetExhausted  bool
	NextRetryOrdinal uint
	Delay            time.Duration
}

// ClassifyDelegateRecoveryCause maps only explicit typed causes to a class.
// It does not inspect error messages; invalid and unrecognized values fail
// closed as unknown.
func ClassifyDelegateRecoveryCause(cause DelegateRecoveryCause) DelegateRecoveryClass {
	switch cause {
	case DelegateRecoveryCauseTransientBeforeEffect, DelegateRecoveryCauseTimeoutBeforeEffect:
		return DelegateRecoveryClassRetryableBeforeEffect
	case DelegateRecoveryCauseAuthorization,
		DelegateRecoveryCauseAuthentication,
		DelegateRecoveryCauseProjectTrust,
		DelegateRecoveryCausePermanent:
		return DelegateRecoveryClassPermanent
	case DelegateRecoveryCauseEffectStarted,
		DelegateRecoveryCauseResultIndeterminate,
		DelegateRecoveryCauseTimeoutIndeterminate,
		DelegateRecoveryCauseCancellationIndeterminate,
		DelegateRecoveryCauseLeaseLost:
		return DelegateRecoveryClassIndeterminate
	default:
		return DelegateRecoveryClassUnknown
	}
}

// EvaluateDelegateRecovery computes whether the next retry is allowed and its
// delay. retriesUsed counts provider retries already performed, not claims or
// lease generations. No retry is permitted for permanent, indeterminate, or
// unknown causes, or after the retry budget has been consumed.
func EvaluateDelegateRecovery(cause DelegateRecoveryCause, retriesUsed uint) DelegateRecoveryDecision {
	return EvaluateDelegateRecoveryWithPolicy(cause, retriesUsed, DelegateRecoveryDefaultMaxAttempts, nil)
}

// EvaluateDelegateRecoveryWithPolicy evaluates the durable per-job attempt
// budget. maxAttempts includes the first execution; one disables retries. The
// jitter function is injected so scheduling can be deterministic in tests.
func EvaluateDelegateRecoveryWithPolicy(cause DelegateRecoveryCause, retriesUsed, maxAttempts uint, jitter func(time.Duration) time.Duration) DelegateRecoveryDecision {
	class := ClassifyDelegateRecoveryCause(cause)
	if maxAttempts == 0 {
		maxAttempts = DelegateRecoveryDefaultMaxAttempts
	}
	if maxAttempts > DelegateRecoveryDefaultMaxAttempts {
		maxAttempts = DelegateRecoveryDefaultMaxAttempts
	}
	maxRetries := maxAttempts - 1
	decision := DelegateRecoveryDecision{
		Class:           class,
		BudgetExhausted: retriesUsed >= maxRetries,
	}
	if class != DelegateRecoveryClassRetryableBeforeEffect || decision.BudgetExhausted {
		return decision
	}

	decision.Retry = true
	decision.NextRetryOrdinal = retriesUsed + 1
	decision.Delay = delegateRecoveryBackoff(decision.NextRetryOrdinal)
	if jitter != nil {
		delay := jitter(decision.Delay)
		if delay < 0 {
			delay = 0
		} else if delay > decision.Delay {
			delay = decision.Delay
		}
		decision.Delay = delay
	}
	return decision
}

func delegateRecoveryBackoff(retryOrdinal uint) time.Duration {
	if retryOrdinal == 0 {
		return 0
	}

	delay := delegateRecoveryBackoffBase
	for ordinal := uint(1); ordinal < retryOrdinal && delay < DelegateRecoveryBackoffCap; ordinal++ {
		if delay > DelegateRecoveryBackoffCap/2 {
			return DelegateRecoveryBackoffCap
		}
		delay *= 2
	}
	if delay > DelegateRecoveryBackoffCap {
		return DelegateRecoveryBackoffCap
	}
	return delay
}
