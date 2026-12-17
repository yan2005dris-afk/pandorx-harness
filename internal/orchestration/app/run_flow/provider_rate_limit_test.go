package run_flow_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestParseRetryAfterAcceptsSecondsAndDate(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if delay, ok := run_flow.ParseRetryAfter("120", now); !ok || delay != 2*time.Minute {
		t.Fatalf("seconds = %s, %v; want 2m", delay, ok)
	}
	if delay, ok := run_flow.ParseRetryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now); !ok || delay != 90*time.Second {
		t.Fatalf("date = %s, %v; want 90s", delay, ok)
	}
	for _, invalid := range []string{"", "0", "-5", "soon", now.Add(-time.Minute).Format(http.TimeFormat)} {
		if _, ok := run_flow.ParseRetryAfter(invalid, now); ok {
			t.Fatalf("invalid %q parsed as a known wait", invalid)
		}
	}
}
