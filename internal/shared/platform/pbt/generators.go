package pbt

import (
	"math"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"pgregory.net/rapid"
)

// GenValidLineage generates a structurally valid orchestration.Lineage with
// sealed steps, registered lenses, and a terminal state ready to Finalize().
func GenValidLineage(t *rapid.T) *orchestration.Lineage {
	id := rapid.StringMatching(`^[0-9a-f]{16}$`).Draw(t, "id")
	flowName := rapid.StringMatching(`^[a-z0-9_-]{3,24}$`).Draw(t, "flowName")
	task := rapid.StringMatching(`^[a-zA-Z0-9 _.-]{3,64}$`).Draw(t, "task")

	l := orchestration.NewLineage(id, flowName, task)
	lenses := orchestration.SupportedLenses()
	l.RegisterLenses(lenses)

	numSteps := rapid.IntRange(1, 5).Draw(t, "num_steps")
	var parentID string
	for i := 0; i < numSteps; i++ {
		step := genStepRecordForLineage(t, id, parentID, i, lenses)
		if err := l.AppendStep(step); err != nil {
			t.Fatalf("GenValidLineage AppendStep(%d): %v", i, err)
		}
		parentID = step.StepID
	}

	_ = l.Transition(sdomain.StateImplementing)
	_ = l.Transition(sdomain.StateReviewing)
	terminal := rapid.SampledFrom([]sdomain.State{
		sdomain.StateApproved,
		sdomain.StateEscalated,
		sdomain.StateInvalidated,
	}).Draw(t, "terminal_state")
	_ = l.Transition(terminal)

	return l
}

// GenStepRecord generates a sealed and verifiable orchestration.StepRecord.
func GenStepRecord(t *rapid.T) *orchestration.StepRecord {
	lineageID := rapid.StringMatching(`^[0-9a-f]{16}$`).Draw(t, "lineage_id")
	return genStepRecordForLineage(t, lineageID, "", 0, orchestration.SupportedLenses())
}

func genStepRecordForLineage(t *rapid.T, lineageID, parentStepID string, seq int, lenses []orchestration.Lens) *orchestration.StepRecord {
	kind := rapid.SampledFrom([]orchestration.StepKind{
		orchestration.StepKindOrchestrator,
		orchestration.StepKindPlanner,
		orchestration.StepKindImplementer,
		orchestration.StepKindLens,
		orchestration.StepKindCorrection,
	}).Draw(t, "kind")

	lens := orchestration.Lens("")
	if kind == orchestration.StepKindLens {
		lens = rapid.SampledFrom(lenses).Draw(t, "lens")
	}

	changedLines := 0
	if kind == orchestration.StepKindCorrection {
		changedLines = rapid.IntRange(1, sdomain.MaxCorrectionChangedLines).Draw(t, "changed_lines")
	}

	step := &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       rapid.StringMatching(`^s_[0-9a-f]{16}$`).Draw(t, "step_id"),
		LineageID:    lineageID,
		ParentStepID: parentStepID,
		Sequence:     seq,
		Kind:         kind,
		Lens:         lens,
		Provider:     rapid.StringMatching(`^[a-z0-9_-]{3,16}$`).Draw(t, "provider"),
		Model:        rapid.StringMatching(`^[a-z0-9._-]{3,24}$`).Draw(t, "model"),
		PromptHash:   rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "prompt_hash"),
		Output:       rapid.String().Draw(t, "output"),
		TokensIn:     rapid.IntRange(0, 50000).Draw(t, "tokens_in"),
		TokensOut:    rapid.IntRange(0, 50000).Draw(t, "tokens_out"),
		DurationMs:   rapid.Int64Range(1, 60000).Draw(t, "duration_ms"),
		StartedAt:    time.Unix(rapid.Int64Range(1700000000, 2000000000).Draw(t, "started_at"), 0).UTC(),
		ChangedLines: changedLines,
	}
	step.Seal()
	return step
}

// GenMalformedPayload generates adversarial string payloads: empty strings,
// null bytes/control characters, invalid UTF-8 sequences, integer overflow
// literals, and truncated JSON boundary objects.
func GenMalformedPayload(t *rapid.T) string {
	return rapid.OneOf(
		rapid.Just(""),
		rapid.Just("\x00\x01\x02\x7f"),
		rapid.Just(string([]byte{0xff, 0xfe, 0xfd})), // invalid UTF-8
		rapid.Just(`{"incomplete": `),
		rapid.Just(`{"overflow": 999999999999999999999999999999999999999}`),
		rapid.StringOf(rapid.Rune()),
		rapid.Just(string(make([]byte, 64*1024))),
	).Draw(t, "malformed_payload")
}

// GenBudgetRange generates numbers around the boundary of allowed budgets
// (negative, zero, nominal, MaxCorrectionChangedLines, extreme 32-bit values).
func GenBudgetRange(t *rapid.T) int {
	return rapid.OneOf(
		rapid.IntRange(-100, -1),
		rapid.Just(0),
		rapid.IntRange(1, sdomain.MaxCorrectionChangedLines),
		rapid.IntRange(sdomain.MaxCorrectionChangedLines+1, sdomain.MaxCorrectionChangedLines*2),
		rapid.Just(math.MaxInt32),
		rapid.Just(math.MinInt32),
	).Draw(t, "budget")
}

// GenReceipt generates a structurally valid orchestration.Receipt that
// satisfies Receipt.Validate().
func GenReceipt(t *rapid.T) *orchestration.Receipt {
	terminal := rapid.SampledFrom([]sdomain.State{
		sdomain.StateApproved,
		sdomain.StateEscalated,
		sdomain.StateInvalidated,
	}).Draw(t, "terminal_state")

	risk := rapid.SampledFrom([]orchestration.RiskLevel{
		orchestration.RiskLevelLow,
		orchestration.RiskLevelMedium,
		orchestration.RiskLevelHigh,
		orchestration.RiskLevelCritical,
	}).Draw(t, "risk_level")

	receipt := &orchestration.Receipt{
		Schema:         orchestration.SchemaReceipt,
		LineageID:      rapid.StringMatching(`^[0-9a-f]{16}$`).Draw(t, "lineage_id"),
		Generation:     rapid.IntRange(1, 10).Draw(t, "generation"),
		PathsDigest:    rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "paths_digest"),
		FixDeltaHash:   rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "fix_delta_hash"),
		PolicyHash:     rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "policy_hash"),
		LedgerHash:     rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "ledger_hash"),
		EvidenceHash:   rapid.StringMatching(`^sha256:[0-9a-f]{64}$`).Draw(t, "evidence_hash"),
		RiskLevel:      risk,
		SelectedLenses: orchestration.AllLensStrings(),
		TerminalState:  terminal,
	}
	if err := receipt.Seal(); err != nil {
		t.Fatalf("seal generated receipt: %v", err)
	}
	return receipt
}
