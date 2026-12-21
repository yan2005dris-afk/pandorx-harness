package telemetry

import (
	"encoding/json"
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

func TestNormalizeSpanSanitizesAttributes(t *testing.T) {
	long := strings.Repeat("a", DefaultMaxSpanPayloadBytes+10)
	span, err := NormalizeSpan(AgentSpan{
		TraceID: "tr-1", Name: "tool:bash",
		AttributesJSON: `{"api_key":"sk-abcdefghijklmno","auth":"Bearer supersecret123",` +
			`"gh":"ghp_1234567890abcd","aws":"AKIAABCDEFGHIJKLMNOP","count":3,` +
			`"nested":{"token":"ghp_1234567890abcd"},"list":["sk-abcdefghijklmno",7],"long":"` + long + `"}`,
	})
	if err != nil {
		t.Fatalf("NormalizeSpan: %v", err)
	}
	for _, leaked := range []string{"sk-abcdefghijklmno", "supersecret123", "ghp_1234567890abcd", "AKIAABCDEFGHIJKLMNOP"} {
		if strings.Contains(span.AttributesJSON, leaked) {
			t.Errorf("attribute secret %q leaked: %s", leaked, span.AttributesJSON)
		}
	}
	if !span.Truncated {
		t.Error("expected the oversized attribute to mark the span truncated")
	}
	var attrs map[string]any
	if err := json.Unmarshal([]byte(span.AttributesJSON), &attrs); err != nil {
		t.Fatalf("attributes are not a JSON object: %v (%s)", err, span.AttributesJSON)
	}
	if _, ok := attrs["api_key"]; !ok {
		t.Errorf("attribute key was dropped: %s", span.AttributesJSON)
	}
	if attrs["count"] != float64(3) {
		t.Errorf("number changed: %v", attrs["count"])
	}
	if token := attrs["nested"].(map[string]any)["token"]; token != "[REDACTED]" {
		t.Errorf("nested string = %v, want redacted", token)
	}
	if text := attrs["long"].(string); len(text) != DefaultMaxSpanPayloadBytes {
		t.Errorf("long attribute length = %d, want %d", len(text), DefaultMaxSpanPayloadBytes)
	}
	for _, raw := range []string{"not-json", "[1,2]", "null", "42"} {
		invalid, err := NormalizeSpan(AgentSpan{TraceID: "tr-1", Name: "n", AttributesJSON: raw})
		if err != nil || invalid.AttributesJSON != "{}" {
			t.Errorf("attributes %q normalized to %q/%v, want {}", raw, invalid.AttributesJSON, err)
		}
	}
}
