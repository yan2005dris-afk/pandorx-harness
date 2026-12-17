package domain

import (
	"encoding/json"
	"time"
)

const (
	// DelegateRetryAfterDefaultCap bounds the wait a provider can announce;
	// a longer value is shortened and recorded as capped.
	DelegateRetryAfterDefaultCap = 15 * time.Minute
	// DelegateRetryAfterDefaultJitter is the maximum extra wait added on top
	// of the effective Retry-After so retries of many Jobs spread out.
	DelegateRetryAfterDefaultJitter = 30 * time.Second
)

// RetryAfterPolicy is the shared cap and jitter applied to a provider hint.
type RetryAfterPolicy struct {
	Cap    time.Duration
	Jitter time.Duration
}

// RetryAfterDetail records how a provider hint was applied for the audit events.
type RetryAfterDetail struct {
	Known      bool
	RetryAfter time.Duration
	Delay      time.Duration
	Jitter     time.Duration
	Capped     bool
}

// RetryAfterDelay computes the wait before the next attempt: at least the
// backoff or the announced hint, at most the cap, with additive jitter bounded
// by the configured jitter and half the wait. The jitter is injected for tests.
func RetryAfterDelay(backoff, retryAfter time.Duration, known bool, policy RetryAfterPolicy, jitter func(time.Duration) time.Duration) RetryAfterDetail {
	cap := policy.Cap
	if cap <= 0 {
		cap = DelegateRetryAfterDefaultCap
	}
	jitterMax := policy.Jitter
	if jitterMax < 0 {
		jitterMax = DelegateRetryAfterDefaultJitter
	}
	detail := RetryAfterDetail{Known: known, RetryAfter: retryAfter}
	wait := max(backoff, 0)
	if known {
		wait = max(wait, retryAfter)
	}
	detail.Capped = known && retryAfter > cap
	wait = min(wait, cap)
	window := min(jitterMax, wait/2)
	if window > 0 && jitter != nil {
		detail.Jitter = min(max(jitter(window), 0), window)
	}
	detail.Delay = min(wait+detail.Jitter, cap)
	return detail
}

// EventDetail renders the bounded, sanitized audit payload. source names where
// the hint came from; no provider text is included.
func (d RetryAfterDetail) EventDetail(source string) string {
	out := map[string]any{"delay_ms": d.Delay.Milliseconds(), "capped": d.Capped, "jitter_ms": d.Jitter.Milliseconds(), "source": source}
	if d.Known {
		out["retry_after_ms"] = d.RetryAfter.Milliseconds()
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return string(raw)
}

// DelegateRecoveryBackoff exposes the exponential pre-effect backoff of a
// 1-based retry ordinal for callers that need a wait without a retry decision.
func DelegateRecoveryBackoff(retryOrdinal uint) time.Duration {
	return delegateRecoveryBackoff(retryOrdinal)
}
