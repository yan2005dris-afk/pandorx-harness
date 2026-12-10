package trace

import (
	"strings"
	"testing"
)

func TestSanitizeAndTruncate(t *testing.T) {
	t.Run("redacts common secrets and computes sha256", func(t *testing.T) {
		raw := "Authorization: Bearer supersecret123 key=sk-abcdefghijklmno tok=gho_1234567890abcd"
		text, hash, truncated := SanitizeAndTruncate(raw, 4096)
		if truncated {
			t.Fatal("expected not truncated")
		}
		if hash == "" {
			t.Fatal("expected non-empty hash")
		}
		for _, leaked := range []string{"supersecret123", "sk-abcdefghijklmno", "gho_1234567890abcd"} {
			if strings.Contains(text, leaked) {
				t.Errorf("secret %q leaked in sanitized output: %s", leaked, text)
			}
		}
	})

	t.Run("truncates oversized payloads", func(t *testing.T) {
		raw := strings.Repeat("a", 100)
		text, hash, truncated := SanitizeAndTruncate(raw, 32)
		if !truncated || len(text) != 32 || hash == "" {
			t.Fatalf("expected truncated=true len=32 hash!='', got truncated=%v len=%d hash=%q", truncated, len(text), hash)
		}
	})
}

func TestTraceEnv(t *testing.T) {
	env := TraceEnv("tr-1", "sp-1", "task-1", "")
	if len(env) != 3 {
		t.Fatalf("expected 3 env entries, got %v", env)
	}
	if env[0] != "PANDORX_TRACE_ID=tr-1" || env[1] != "PANDORX_PARENT_SPAN_ID=sp-1" || env[2] != "PANDORX_TASK_ID=task-1" {
		t.Fatalf("unexpected env entries: %v", env)
	}
}
