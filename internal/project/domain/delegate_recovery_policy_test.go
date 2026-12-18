package domain

import (
	"testing"
	"time"
)

func TestClassifyDelegateRecoveryCause(t *testing.T) {
	cases := []struct {
		name  string
		cause DelegateRecoveryCause
		class DelegateRecoveryClass
	}{
		{name: "verified transient before effect", cause: DelegateRecoveryCauseTransientBeforeEffect, class: DelegateRecoveryClassRetryableBeforeEffect},
		{name: "timeout proven before effect", cause: DelegateRecoveryCauseTimeoutBeforeEffect, class: DelegateRecoveryClassRetryableBeforeEffect},
		{name: "authorization failure", cause: DelegateRecoveryCauseAuthorization, class: DelegateRecoveryClassPermanent},
		{name: "authentication failure", cause: DelegateRecoveryCauseAuthentication, class: DelegateRecoveryClassPermanent},
		{name: "project trust failure", cause: DelegateRecoveryCauseProjectTrust, class: DelegateRecoveryClassPermanent},
		{name: "permanent failure", cause: DelegateRecoveryCausePermanent, class: DelegateRecoveryClassPermanent},
		{name: "effect started", cause: DelegateRecoveryCauseEffectStarted, class: DelegateRecoveryClassIndeterminate},
		{name: "uncertain effect result", cause: DelegateRecoveryCauseResultIndeterminate, class: DelegateRecoveryClassIndeterminate},
		{name: "uncertain timeout", cause: DelegateRecoveryCauseTimeoutIndeterminate, class: DelegateRecoveryClassIndeterminate},
		{name: "uncertain cancellation", cause: DelegateRecoveryCauseCancellationIndeterminate, class: DelegateRecoveryClassIndeterminate},
		{name: "lease lost", cause: DelegateRecoveryCauseLeaseLost, class: DelegateRecoveryClassIndeterminate},
		{name: "unknown", cause: DelegateRecoveryCauseUnknown, class: DelegateRecoveryClassUnknown},
		{name: "invalid cause", cause: DelegateRecoveryCause(255), class: DelegateRecoveryClassUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyDelegateRecoveryCause(tc.cause); got != tc.class {
				t.Fatalf("ClassifyDelegateRecoveryCause(%d) = %v, want %v", tc.cause, got, tc.class)
			}
		})
	}
}

func TestEvaluateDelegateRecoveryPolicy(t *testing.T) {
	cases := []struct {
		name            string
		cause           DelegateRecoveryCause
		retriesUsed     uint
		wantClass       DelegateRecoveryClass
		wantRetry       bool
		wantExhausted   bool
		wantNextOrdinal uint
		wantDelay       time.Duration
	}{
		{name: "first retry", cause: DelegateRecoveryCauseTransientBeforeEffect, retriesUsed: 0, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantRetry: true, wantNextOrdinal: 1, wantDelay: time.Second},
		{name: "second retry", cause: DelegateRecoveryCauseTransientBeforeEffect, retriesUsed: 1, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantRetry: true, wantNextOrdinal: 2, wantDelay: 2 * time.Second},
		{name: "third retry", cause: DelegateRecoveryCauseTransientBeforeEffect, retriesUsed: 2, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantRetry: true, wantNextOrdinal: 3, wantDelay: 4 * time.Second},
		{name: "retry budget exhausted", cause: DelegateRecoveryCauseTransientBeforeEffect, retriesUsed: 3, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantExhausted: true},
		{name: "retry budget remains exhausted", cause: DelegateRecoveryCauseTransientBeforeEffect, retriesUsed: 4, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantExhausted: true},
		{name: "timeout before effect is retryable", cause: DelegateRecoveryCauseTimeoutBeforeEffect, retriesUsed: 0, wantClass: DelegateRecoveryClassRetryableBeforeEffect, wantRetry: true, wantNextOrdinal: 1, wantDelay: time.Second},
		{name: "indeterminate timeout is not retryable", cause: DelegateRecoveryCauseTimeoutIndeterminate, retriesUsed: 0, wantClass: DelegateRecoveryClassIndeterminate},
		{name: "permanent cause", cause: DelegateRecoveryCauseAuthentication, retriesUsed: 0, wantClass: DelegateRecoveryClassPermanent},
		{name: "indeterminate cause", cause: DelegateRecoveryCauseEffectStarted, retriesUsed: 0, wantClass: DelegateRecoveryClassIndeterminate},
		{name: "unknown cause", cause: DelegateRecoveryCauseUnknown, retriesUsed: 0, wantClass: DelegateRecoveryClassUnknown},
		{name: "invalid cause", cause: DelegateRecoveryCause(255), retriesUsed: 0, wantClass: DelegateRecoveryClassUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluateDelegateRecovery(tc.cause, tc.retriesUsed)
			if got.Class != tc.wantClass {
				t.Errorf("Class = %v, want %v", got.Class, tc.wantClass)
			}
			if got.Retry != tc.wantRetry {
				t.Errorf("Retry = %v, want %v", got.Retry, tc.wantRetry)
			}
			if got.BudgetExhausted != tc.wantExhausted {
				t.Errorf("BudgetExhausted = %v, want %v", got.BudgetExhausted, tc.wantExhausted)
			}
			if got.NextRetryOrdinal != tc.wantNextOrdinal {
				t.Errorf("NextRetryOrdinal = %d, want %d", got.NextRetryOrdinal, tc.wantNextOrdinal)
			}
			if got.Delay != tc.wantDelay {
				t.Errorf("Delay = %s, want %s", got.Delay, tc.wantDelay)
			}
		})
	}
}

func TestDelegateRecoveryBackoffIsCapped(t *testing.T) {
	cases := []struct {
		ordinal uint
		want    time.Duration
	}{
		{ordinal: 0, want: 0},
		{ordinal: 1, want: time.Second},
		{ordinal: 2, want: 2 * time.Second},
		{ordinal: 3, want: 4 * time.Second},
		{ordinal: 4, want: 8 * time.Second},
		{ordinal: 5, want: 16 * time.Second},
		{ordinal: 6, want: 30 * time.Second},
		{ordinal: ^uint(0), want: 30 * time.Second},
	}
	for _, tc := range cases {
		if got := delegateRecoveryBackoff(tc.ordinal); got != tc.want {
			t.Errorf("delegateRecoveryBackoff(%d) = %s, want %s", tc.ordinal, got, tc.want)
		}
	}
}

func TestEvaluateDelegateRecoveryPolicyIsDeterministic(t *testing.T) {
	first := EvaluateDelegateRecovery(DelegateRecoveryCauseTransientBeforeEffect, 1)
	second := EvaluateDelegateRecovery(DelegateRecoveryCauseTransientBeforeEffect, 1)
	if first != second {
		t.Fatalf("repeated evaluations differ: first=%+v second=%+v", first, second)
	}
}

func TestEvaluateDelegateRecoveryWithPolicy(t *testing.T) {
	cases := []struct {
		name        string
		retriesUsed uint
		maxAttempts uint
		wantRetry   bool
		wantExhaust bool
	}{
		{name: "disabled", maxAttempts: 1, wantExhaust: true},
		{name: "one retry available", maxAttempts: 2, wantRetry: true},
		{name: "attempt budget exhausted", retriesUsed: 1, maxAttempts: 2, wantExhaust: true},
		{name: "A14 maximum", maxAttempts: 4, wantRetry: true},
		{name: "larger budget remains capped", maxAttempts: 10, wantRetry: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decision := EvaluateDelegateRecoveryWithPolicy(DelegateRecoveryCauseTransientBeforeEffect, tc.retriesUsed, tc.maxAttempts, nil)
			if decision.Retry != tc.wantRetry || decision.BudgetExhausted != tc.wantExhaust {
				t.Fatalf("decision=%+v, want retry=%v exhausted=%v", decision, tc.wantRetry, tc.wantExhaust)
			}
		})
	}

	decision := EvaluateDelegateRecoveryWithPolicy(DelegateRecoveryCauseTransientBeforeEffect, 0, 4, func(delay time.Duration) time.Duration {
		return delay / 2
	})
	if decision.Delay != 500*time.Millisecond {
		t.Fatalf("injected jitter delay=%s, want 500ms", decision.Delay)
	}
	decision = EvaluateDelegateRecoveryWithPolicy(DelegateRecoveryCauseTransientBeforeEffect, 0, 4, func(time.Duration) time.Duration {
		return time.Minute
	})
	if decision.Delay != time.Second {
		t.Fatalf("jitter exceeded original delay: %s", decision.Delay)
	}
}
