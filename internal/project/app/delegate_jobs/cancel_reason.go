package delegate_jobs

import (
	"regexp"
	"strings"
	"unicode"
)

const (
	// cancelReasonCodeHuman is the fixed code stored with a human request.
	cancelReasonCodeHuman = "human_requested"
	// maxCancelReasonRunes bounds the persisted motive, fixed code included.
	maxCancelReasonRunes = 280
)

// cancelReasonRedactions run over the motive before it is stored: credentials
// must never reach the Job row that status and wait expose.
var cancelReasonRedactions = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-]+`), "Bearer [REDACTED]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}\b`), "[REDACTED]"},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{12,}\b`), "[REDACTED]"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/\s@]+@`), "$1[REDACTED]@"},
	{regexp.MustCompile(`(?i)\b(password|passwd|token|secret|api[_-]?key|authorization)\s*[:=]\s*("[^"]*"|'[^']*'|\S+)`), "$1=[REDACTED]"},
}

// formatHumanCancelReason turns optional free text into the bounded motive
// stored on a Job: a fixed categorical code plus the sanitized text. The
// durable event feed keeps only the code, never this text.
func formatHumanCancelReason(text string) string {
	text = sanitizeCancelReason(text)
	reason := cancelReasonCodeHuman
	if text != "" {
		reason += ": " + text
	}
	return truncateRunes(reason, maxCancelReasonRunes)
}

// sanitizeCancelReason removes control characters, collapses whitespace,
// redacts common credentials and keeps the text readable on one line.
func sanitizeCancelReason(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	text := b.String()
	for _, redaction := range cancelReasonRedactions {
		text = redaction.pattern.ReplaceAllString(text, redaction.replacement)
	}
	return strings.Join(strings.Fields(text), " ")
}

// truncateRunes bounds s by runes so a multibyte character is never cut.
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return string(runes[:1])
	}
	return string(runes[:max-1]) + "…"
}
