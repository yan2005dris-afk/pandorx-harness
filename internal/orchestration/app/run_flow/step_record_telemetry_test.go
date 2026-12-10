package run_flow

import (
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestBuildStepRecordPreservesMeasurementProvenance(t *testing.T) {
	measured, absent := true, false
	resp := ProviderResponse{
		Output: "ok", TokensIn: 0, TokensOut: 3, CostUSD: 0,
		TokensInMeasured: &measured, TokensOutMeasured: &measured, CostMeasured: &absent,
	}
	ref := &orchestration.ProviderRef{Provider: "codex", Model: "gpt"}
	got := BuildStepRecord("lin", "step", "", 0, orchestration.StepKindImplementer, "", ref, "hash", resp, time.Now(), nil)
	if got.TokensInMeasured == nil || !*got.TokensInMeasured || got.TokensOutMeasured == nil || !*got.TokensOutMeasured {
		t.Fatalf("token measurement provenance lost: %+v", got)
	}
	if got.CostMeasured == nil || *got.CostMeasured {
		t.Fatalf("cost measurement provenance lost: %+v", got)
	}
}
