package delegate_jobs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatHumanCancelReasonSanitizes(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"empty keeps the fixed code", "", "human_requested"},
		{"whitespace collapses", "  deploy \n\t freeze  ", "human_requested: deploy freeze"},
		{"controls are removed", "line\x00one\x07two", "human_requested: line one two"},
		{"bearer token", "Authorization: Bearer abc.def_123", "human_requested: Authorization=[REDACTED] [REDACTED]"},
		{"openai key", "rotate sk-abcdefghijklmnop now", "human_requested: rotate [REDACTED] now"},
		{"github token", "uses ghp_abcdefghijklmnop", "human_requested: uses [REDACTED]"},
		{"aws key", "key AKIAABCDEFGHIJKLMNOP", "human_requested: key [REDACTED]"},
		{"assignment", "password=hunter2", "human_requested: password=[REDACTED]"},
		{"quoted assignment", `token="two words"`, "human_requested: token=[REDACTED]"},
		{"url credentials", "postgres://user:pass@db.local/x", "human_requested: postgres://[REDACTED]@db.local/x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatHumanCancelReason(tc.raw); got != tc.want {
				t.Fatalf("formatHumanCancelReason(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestFormatHumanCancelReasonIsBoundedAndValidUTF8(t *testing.T) {
	for _, raw := range []string{
		strings.Repeat("x", maxCancelReasonRunes*3),
		strings.Repeat("ñ", maxCancelReasonRunes*3),
	} {
		got := formatHumanCancelReason(raw)
		if !utf8.ValidString(got) {
			t.Fatalf("truncation produced invalid UTF-8: %q", got)
		}
		if count := utf8.RuneCountInString(got); count != maxCancelReasonRunes {
			t.Fatalf("rune count = %d, want %d", count, maxCancelReasonRunes)
		}
		if !strings.HasSuffix(got, "…") {
			t.Fatalf("truncated reason does not signal the cut: %q", got)
		}
	}
}
