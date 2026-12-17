package domain_test

import (
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestRetryAfterDelayHonorsHintBackoffAndCap(t *testing.T) {
	noJitter := func(time.Duration) time.Duration { return 0 }
	for _, tc := range []struct {
		name          string
		backoff, hint time.Duration
		known         bool
		want          time.Duration
		capped        bool
	}{
		{"unknown keeps backoff", 2 * time.Second, 0, false, 2 * time.Second, false},
		{"hint above backoff", time.Second, 42 * time.Second, true, 42 * time.Second, false},
		{"backoff above hint", 40 * time.Second, 5 * time.Second, true, 40 * time.Second, false},
		{"huge hint capped", time.Second, time.Hour, true, 15 * time.Minute, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := project.RetryAfterDelay(tc.backoff, tc.hint, tc.known, project.RetryAfterPolicy{}, noJitter)
			if got.Delay != tc.want || got.Capped != tc.capped || got.Known != tc.known {
				t.Fatalf("detail = %+v, want delay %s capped %v", got, tc.want, tc.capped)
			}
		})
	}
}

func TestRetryAfterJitterIsAdditiveAndBounded(t *testing.T) {
	policy := project.RetryAfterPolicy{Jitter: 30 * time.Second}
	exact := func(window time.Duration) time.Duration { return window }
	if got := project.RetryAfterDelay(0, 10*time.Minute, true, policy, exact); got.Jitter != 30*time.Second || got.Delay != 10*time.Minute+30*time.Second {
		t.Fatalf("jittered detail = %+v, want the hint plus the bounded jitter", got)
	}
	if got := project.RetryAfterDelay(0, 4*time.Second, true, policy, exact); got.Delay != 6*time.Second {
		t.Fatalf("short detail = %+v, want a jitter window of half the wait", got)
	}
}
