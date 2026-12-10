package telemetry

import (
	"encoding/json"
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestExportLineageOTLPJSON(t *testing.T) {
	lin := orchestration.NewLineage("lin-otlp-1", "hybrid-flow", "export trace")
	lin.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})

	t0 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	s1 := &orchestration.StepRecord{
		Schema:    orchestration.SchemaStepRecord,
		StepID:    "step-1",
		LineageID: lin.ID,
		Sequence:  0,
		Kind:      orchestration.StepKindImplementer,
		Provider:  "claude",
		Model:     "claude-opus-4-8",
		TokensIn:  1000,
		TokensOut: 250,
		CostUSD:   0.012,
		StartedAt: t0,
	}
	if err := lin.AppendStep(s1); err != nil {
		t.Fatalf("AppendStep s1: %v", err)
	}

	s2 := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "step-2",
		ParentStepID: "step-1",
		LineageID:    lin.ID,
		Sequence:     1,
		Kind:         orchestration.StepKindLens,
		Lens:         orchestration.LensSpecsContract,
		Provider:     "antigravity",
		Model:        "gemini-4-argon-medium",
		TokensIn:     400,
		TokensOut:    100,
		CostUSD:      0.002,
		StartedAt:    t0.Add(2 * time.Second),
	}
	if err := lin.AppendStep(s2); err != nil {
		t.Fatalf("AppendStep s2: %v", err)
	}

	raw, err := ExportLineageOTLPJSON(lin)
	if err != nil {
		t.Fatalf("ExportLineageOTLPJSON: %v", err)
	}

	var decoded OTLPTracePayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal OTLP JSON: %v", err)
	}
	if len(decoded.ResourceSpans) != 1 || len(decoded.ResourceSpans[0].ScopeSpans) != 1 {
		t.Fatalf("unexpected OTLP envelope: %+v", decoded)
	}
	spans := decoded.ResourceSpans[0].ScopeSpans[0].Spans
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans, got %d", len(spans))
	}
	if len(spans[0].TraceID) != 32 || len(spans[0].SpanID) != 16 {
		t.Fatalf("invalid OTLP IDs: trace=%q span=%q", spans[0].TraceID, spans[0].SpanID)
	}
	if spans[1].ParentSpanID != spans[0].SpanID {
		t.Fatalf("span[1].ParentSpanID = %q, want %q", spans[1].ParentSpanID, spans[0].SpanID)
	}
	if spans[1].TraceID != spans[0].TraceID {
		t.Fatalf("trace ID mismatch between spans: %q vs %q", spans[0].TraceID, spans[1].TraceID)
	}
	if _, err := ExportLineageOTLPJSON(nil); err == nil {
		t.Fatal("expected error for nil lineage")
	}
}
