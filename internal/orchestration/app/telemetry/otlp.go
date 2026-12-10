package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// OTLPTracePayload represents the standard OTLP/HTTP JSON trace export payload.
type OTLPTracePayload struct {
	ResourceSpans []OTLPResourceSpan `json:"resourceSpans"`
}

type OTLPResourceSpan struct {
	Resource   OTLPResource    `json:"resource"`
	ScopeSpans []OTLPScopeSpan `json:"scopeSpans"`
}

type OTLPResource struct {
	Attributes []OTLPKeyValue `json:"attributes"`
}

type OTLPScopeSpan struct {
	Scope OTLPScope  `json:"scope"`
	Spans []OTLPSpan `json:"spans"`
}

type OTLPScope struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type OTLPSpan struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              int            `json:"kind"` // 1 = SPAN_KIND_INTERNAL
	StartTimeUnixNano string         `json:"startTimeUnixNano"`
	EndTimeUnixNano   string         `json:"endTimeUnixNano"`
	Attributes        []OTLPKeyValue `json:"attributes,omitempty"`
}

type OTLPKeyValue struct {
	Key   string       `json:"key"`
	Value OTLPAnyValue `json:"value"`
}

type OTLPAnyValue struct {
	StringValue *string  `json:"stringValue,omitempty"`
	IntValue    *string  `json:"intValue,omitempty"`
	DoubleValue *float64 `json:"doubleValue,omitempty"`
}

// ExportLineageOTLPJSON converts a Lineage and its sealed StepRecords into a
// standard OTLP/HTTP JSON trace payload without network dependencies.
func ExportLineageOTLPJSON(lineage *orchestration.Lineage) ([]byte, error) {
	if lineage == nil {
		return nil, fmt.Errorf("telemetry otlp: lineage is required")
	}

	traceID := otlpTraceID(lineage.ID)
	spans := make([]OTLPSpan, 0, len(lineage.Steps))

	for _, step := range lineage.Steps {
		if step == nil {
			continue
		}
		start := step.StartedAt
		if start.IsZero() {
			start = lineage.StartedAt
		}
		end := step.SealedAt
		if end.IsZero() || end.Before(start) {
			end = start.Add(time.Duration(step.DurationMs) * time.Millisecond)
		}

		name := string(step.Kind)
		if step.Lens != "" {
			name = fmt.Sprintf("%s:%s", step.Kind, step.Lens)
		}

		attrs := []OTLPKeyValue{
			otlpStrAttr("pandorx.lineage_id", lineage.ID),
			otlpStrAttr("pandorx.flow_name", lineage.FlowName),
			otlpStrAttr("pandorx.step_id", step.StepID),
			otlpStrAttr("pandorx.kind", string(step.Kind)),
			otlpStrAttr("pandorx.provider", step.Provider),
			otlpStrAttr("pandorx.model", step.Model),
			otlpIntAttr("pandorx.tokens_in", int64(step.TokensIn)),
			otlpIntAttr("pandorx.tokens_out", int64(step.TokensOut)),
			otlpFloatAttr("pandorx.cost_usd", step.CostUSD),
		}
		if step.Lens != "" {
			attrs = append(attrs, otlpStrAttr("pandorx.lens", string(step.Lens)))
		}

		span := OTLPSpan{
			TraceID:           traceID,
			SpanID:            otlpSpanID(lineage.ID, step.StepID),
			Name:              name,
			Kind:              1,
			StartTimeUnixNano: strconv.FormatInt(start.UnixNano(), 10),
			EndTimeUnixNano:   strconv.FormatInt(end.UnixNano(), 10),
			Attributes:        attrs,
		}
		if step.ParentStepID != "" {
			span.ParentSpanID = otlpSpanID(lineage.ID, step.ParentStepID)
		}
		spans = append(spans, span)
	}

	payload := OTLPTracePayload{
		ResourceSpans: []OTLPResourceSpan{
			{
				Resource: OTLPResource{
					Attributes: []OTLPKeyValue{
						otlpStrAttr("service.name", "pandorx"),
					},
				},
				ScopeSpans: []OTLPScopeSpan{
					{
						Scope: OTLPScope{
							Name:    "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/telemetry",
							Version: "v1",
						},
						Spans: spans,
					},
				},
			},
		},
	}

	return json.MarshalIndent(payload, "", "  ")
}

func otlpTraceID(lineageID string) string {
	sum := sha256.Sum256([]byte("trace:" + lineageID))
	return hex.EncodeToString(sum[:16])
}

func otlpSpanID(lineageID, stepID string) string {
	sum := sha256.Sum256([]byte("span:" + lineageID + "|" + stepID))
	return hex.EncodeToString(sum[:8])
}

func otlpStrAttr(key, val string) OTLPKeyValue {
	return OTLPKeyValue{Key: key, Value: OTLPAnyValue{StringValue: &val}}
}

func otlpIntAttr(key string, val int64) OTLPKeyValue {
	s := strconv.FormatInt(val, 10)
	return OTLPKeyValue{Key: key, Value: OTLPAnyValue{IntValue: &s}}
}

func otlpFloatAttr(key string, val float64) OTLPKeyValue {
	return OTLPKeyValue{Key: key, Value: OTLPAnyValue{DoubleValue: &val}}
}
