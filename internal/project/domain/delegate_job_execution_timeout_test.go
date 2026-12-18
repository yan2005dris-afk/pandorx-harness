package domain

import (
	"testing"
	"time"
)

func TestValidateExecutionTimeoutBounds(t *testing.T) {
	for _, ms := range []int64{0, int64(time.Minute / time.Millisecond), int64(DefaultExecutionTimeout / time.Millisecond), int64(MaxExecutionTimeout / time.Millisecond)} {
		if err := ValidateExecutionTimeout(ms); err != nil {
			t.Errorf("ValidateExecutionTimeout(%d) = %v, want valid", ms, err)
		}
	}
	for _, ms := range []int64{-1, int64(MaxExecutionTimeout/time.Millisecond) + 1} {
		if err := ValidateExecutionTimeout(ms); err == nil {
			t.Errorf("ValidateExecutionTimeout(%d) = nil, want an out-of-range error", ms)
		}
	}
}

func TestExecutionTimeoutDuration(t *testing.T) {
	if got := (DelegateJob{ExecutionTimeoutMS: 90_000}).ExecutionTimeout(); got != 90*time.Second {
		t.Fatalf("ExecutionTimeout() = %s, want 90s", got)
	}
	if got := (DelegateJob{}).ExecutionTimeout(); got != 0 {
		t.Fatalf("zero job timeout = %s, want disabled", got)
	}
	if DefaultExecutionTimeout != 60*time.Minute {
		t.Fatalf("default execution timeout = %s, want the conservative 60m", DefaultExecutionTimeout)
	}
}
