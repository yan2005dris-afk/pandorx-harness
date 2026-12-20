package provider

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ProviderRateLimit is the typed rate-limit signal a provider adapter raises
// from an HTTP header or documented output; the scheduler and worker consume
// it and never match provider strings. RetryAfter is meaningful only when
// RetryAfterKnown, and BeforeEffect only when no provider work started.
type ProviderRateLimit struct {
	Provider        string
	Model           string
	RetryAfter      time.Duration
	RetryAfterKnown bool
	BeforeEffect    bool
	Err             error
}

// Error keeps the cause's message but never adds provider output.
func (e *ProviderRateLimit) Error() string {
	if e == nil {
		return "<nil>"
	}
	message := "provider rate limited"
	if e.RetryAfterKnown {
		message += " (retry after " + e.RetryAfter.String() + ")"
	}
	if e.Err != nil {
		message += ": " + e.Err.Error()
	}
	return message
}

func (e *ProviderRateLimit) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// RateLimitOf extracts the typed rate-limit signal from an error chain.
func RateLimitOf(err error) (*ProviderRateLimit, bool) {
	var limit *ProviderRateLimit
	if !errors.As(err, &limit) || limit == nil {
		return nil, false
	}
	return limit, true
}

// RateLimitBeforeEffect reports whether err carries a rate limit proven to
// have happened before any provider work started.
func RateLimitBeforeEffect(err error) bool {
	limit, ok := RateLimitOf(err)
	return ok && limit.BeforeEffect
}

// ParseRetryAfter parses an HTTP Retry-After value (delay seconds or a date);
// an absent, invalid or past value is unknown, never guessed.
func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 {
			return 0, false
		}
		return time.Duration(seconds) * time.Second, true
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now), true
	}
	return 0, false
}
