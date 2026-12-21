package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// SpanKind classifies an agent execution span following Arize Phoenix conventions.
type SpanKind string

const (
	SpanKindChain SpanKind = "CHAIN"
	SpanKindAgent SpanKind = "AGENT"
	SpanKindLLM   SpanKind = "LLM"
	SpanKindTool  SpanKind = "TOOL"
)

// SpanStatus reports the terminal status of a span.
type SpanStatus string

const (
	SpanStatusOK    SpanStatus = "OK"
	SpanStatusError SpanStatus = "ERROR"
	SpanStatusUnset SpanStatus = "UNSET"
)

// DefaultMaxSpanPayloadBytes caps persisted input_text/output_text payloads.
const DefaultMaxSpanPayloadBytes = 16 * 1024

// Environment variable names propagated to subprocesses for trace correlation.
const (
	EnvTraceID      = "PANDORX_TRACE_ID"
	EnvParentSpanID = "PANDORX_PARENT_SPAN_ID"
	EnvTaskID       = "PANDORX_TASK_ID"
	EnvSubtaskID    = "PANDORX_SUBTASK_ID"
)

// AgentSpan represents one node in a Phoenix-style execution trace tree.
type AgentSpan struct {
	Seq            int64      `json:"seq"`
	TraceID        string     `json:"trace_id"`
	SpanID         string     `json:"span_id"`
	ParentSpanID   string     `json:"parent_span_id,omitempty"`
	SpanKind       SpanKind   `json:"span_kind"`
	Name           string     `json:"name"`
	Status         SpanStatus `json:"status"`
	Summary        string     `json:"summary,omitempty"`
	InputText      string     `json:"input_text,omitempty"`
	OutputText     string     `json:"output_text,omitempty"`
	InputHash      string     `json:"input_hash,omitempty"`
	OutputHash     string     `json:"output_hash,omitempty"`
	Truncated      bool       `json:"truncated,omitempty"`
	AttributesJSON string     `json:"attributes_json,omitempty"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	DurationMS     int64      `json:"duration_ms"`
}

// SpanStore persists and queries agent execution spans.
type SpanStore interface {
	RecordSpan(ctx context.Context, span AgentSpan) (AgentSpan, error)
	ListSpansByTrace(ctx context.Context, traceID string) ([]AgentSpan, error)
}

// PruneReport counts the spans a prune removed, or would remove in a dry run.
type PruneReport struct {
	Before  time.Time `json:"before"`
	Applied bool      `json:"applied"`
	Spans   int64     `json:"spans"`
}

// SpanPruner deletes recorded span history older than an explicit cutoff. It
// is a separate capability so reading spans does not imply being able to
// delete them.
type SpanPruner interface {
	PruneSpans(ctx context.Context, before time.Time, apply bool) (PruneReport, error)
}

// TraceEnv returns KEY=VALUE environment entries for subprocess trace correlation.
func TraceEnv(traceID, parentSpanID, taskID, subtaskID string) []string {
	out := make([]string, 0, 4)
	if v := strings.TrimSpace(traceID); v != "" {
		out = append(out, EnvTraceID+"="+v)
	}
	if v := strings.TrimSpace(parentSpanID); v != "" {
		out = append(out, EnvParentSpanID+"="+v)
	}
	if v := strings.TrimSpace(taskID); v != "" {
		out = append(out, EnvTaskID+"="+v)
	}
	if v := strings.TrimSpace(subtaskID); v != "" {
		out = append(out, EnvSubtaskID+"="+v)
	}
	return out
}

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-]+`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{12,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
}

// SanitizeAndTruncate redacts common secret tokens, computes the SHA-256 hash of
// the sanitized text, and truncates to maxBytes when exceeded.
func SanitizeAndTruncate(raw string, maxBytes int) (text, hash string, truncated bool) {
	if raw == "" {
		return "", "", false
	}
	sanitized := raw
	for _, re := range secretPatterns {
		sanitized = re.ReplaceAllStringFunc(sanitized, func(match string) string {
			if strings.HasPrefix(strings.ToLower(match), "bearer ") {
				return "Bearer [REDACTED]"
			}
			return "[REDACTED]"
		})
	}
	sum := sha256.Sum256([]byte(sanitized))
	hash = hex.EncodeToString(sum[:])

	if maxBytes <= 0 {
		maxBytes = DefaultMaxSpanPayloadBytes
	}
	if len(sanitized) > maxBytes {
		return sanitized[:maxBytes], hash, true
	}
	return sanitized, hash, false
}

// sanitizeAttributes validates attributes as a JSON object and sanitizes every
// string leaf like input_text/output_text. Keys and non-string values are
// preserved; invalid JSON or a non-object becomes "{}".
func sanitizeAttributes(raw string, maxBytes int) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "{}", false
	}
	if !json.Valid([]byte(raw)) {
		return "{}", false
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber() // keep numbers exactly as written
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil {
		return "{}", false
	}
	truncated := sanitizeAttributeObject(object, maxBytes)
	encoded, err := json.Marshal(object)
	if err != nil {
		return "{}", false
	}
	return string(encoded), truncated
}

func sanitizeAttributeObject(object map[string]any, maxBytes int) bool {
	truncated := false
	for key, value := range object {
		object[key], truncated = sanitizeAttributeValue(value, maxBytes, truncated)
	}
	return truncated
}

func sanitizeAttributeValue(value any, maxBytes int, truncated bool) (any, bool) {
	switch typed := value.(type) {
	case string:
		text, _, cut := SanitizeAndTruncate(typed, maxBytes)
		return text, truncated || cut
	case map[string]any:
		return typed, sanitizeAttributeObject(typed, maxBytes) || truncated
	case []any:
		for index, item := range typed {
			typed[index], truncated = sanitizeAttributeValue(item, maxBytes, truncated)
		}
		return typed, truncated
	default:
		return value, truncated
	}
}

// NormalizeSpan validates required fields, applies defaults, and sanitizes/truncates payloads.
func NormalizeSpan(s AgentSpan) (AgentSpan, error) {
	s.TraceID = strings.TrimSpace(s.TraceID)
	s.SpanID = strings.TrimSpace(s.SpanID)
	s.ParentSpanID = strings.TrimSpace(s.ParentSpanID)
	s.Name = strings.TrimSpace(s.Name)
	if s.TraceID == "" {
		return AgentSpan{}, fmt.Errorf("span: trace_id is required")
	}
	if s.Name == "" {
		return AgentSpan{}, fmt.Errorf("span: name is required")
	}
	if s.SpanID == "" {
		s.SpanID = fmt.Sprintf("span-%d", time.Now().UTC().UnixNano())
	}
	if s.SpanKind == "" {
		s.SpanKind = SpanKindTool
	}
	if s.Status == "" {
		s.Status = SpanStatusUnset
	}
	if s.StartedAt.IsZero() {
		s.StartedAt = time.Now().UTC()
	}
	attributes, attrsTrunc := sanitizeAttributes(s.AttributesJSON, DefaultMaxSpanPayloadBytes)
	s.AttributesJSON = attributes
	inText, inHash, inTrunc := SanitizeAndTruncate(s.InputText, DefaultMaxSpanPayloadBytes)
	outText, outHash, outTrunc := SanitizeAndTruncate(s.OutputText, DefaultMaxSpanPayloadBytes)
	s.InputText = inText
	s.InputHash = inHash
	s.OutputText = outText
	s.OutputHash = outHash
	s.Truncated = s.Truncated || inTrunc || outTrunc || attrsTrunc
	return s, nil
}
