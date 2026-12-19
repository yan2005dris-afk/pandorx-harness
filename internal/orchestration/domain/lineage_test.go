package domain

import (
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func TestLineageNewIsPlanning(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	if l.State != sdomain.StatePlanning {
		t.Fatalf("state = %q", l.State)
	}
	if l.Status != StatusInProgress {
		t.Fatalf("status = %q", l.Status)
	}
	if l.Last() != nil {
		t.Fatal("expected Last() to be nil on empty lineage")
	}
}

func TestLineageAppendStepRequiresParentMatch(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	if err := l.AppendStep(s0); err != nil {
		t.Fatalf("append s0: %v", err)
	}
	bogus := mkStep(t, l.ID, "wrong", 1, StepKindImplementer)
	if err := l.AppendStep(bogus); err == nil ||
		!strings.Contains(err.Error(), "parent mismatch") {
		t.Fatalf("expected parent mismatch, got %v", err)
	}
}

func TestLineageAppendStepRequiresSequenceMatch(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	if err := l.AppendStep(s0); err != nil {
		t.Fatalf("append s0: %v", err)
	}
	bad := mkStep(t, l.ID, s0.StepID, 5, StepKindImplementer)
	if err := l.AppendStep(bad); err == nil ||
		!strings.Contains(err.Error(), "sequence mismatch") {
		t.Fatalf("expected sequence mismatch, got %v", err)
	}
}

func TestLineageTransitionEnforcesStateMachine(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	if err := l.Transition(sdomain.StateReviewing); err == nil {
		t.Fatal("expected Planning->Reviewing to fail")
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatalf("Planning->Implementing: %v", err)
	}
	if err := l.Transition(sdomain.StateApproved); err == nil {
		t.Fatal("expected Implementing->Approved to fail")
	}
}

func TestLineageFinalizeProducesPandorxReceipt(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract, LensSecurityResilience})

	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	if err := l.AppendStep(s0); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	if err := l.AppendStep(s1); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateReviewing); err != nil {
		t.Fatal(err)
	}

	id, _ := NewFindingID()
	lr := LensResult{
		Lens: LensSpecsContract,
		Findings: []Finding{{
			ID: id, Lens: LensSpecsContract, Location: "x.go:1", Severity: SeverityMajor,
		}},
	}
	if err := l.AppendLensResult(lr); err != nil {
		t.Fatal(err)
	}

	if err := l.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}
	r, err := l.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("Receipt.Validate: %v", err)
	}
	if r.Schema != SchemaReceipt {
		t.Fatalf("schema = %q", r.Schema)
	}
	if r.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal_state = %q", r.TerminalState)
	}
	if len(r.LensResults) != 1 || r.LensResults[0].Lens != LensSpecsContract {
		t.Fatalf("lens results wrong: %+v", r.LensResults)
	}
	if r.RiskLevel != RiskLevelHigh {
		t.Fatalf("risk_level = %q want high (1 major finding)", r.RiskLevel)
	}
	if r.Counters.FindingsTotal != 1 {
		t.Fatalf("findings_total = %d", r.Counters.FindingsTotal)
	}
}

func TestDigestStepIdentitiesCoversSealedStepHashes(t *testing.T) {
	steps := []*StepRecord{
		{StepID: "step-1", Identity: "sha256:first"},
		{StepID: "step-2", Identity: "sha256:second"},
	}
	before := digestStepIdentities(steps)
	steps[1].Identity = "sha256:tampered"
	after := digestStepIdentities(steps)
	if before == after {
		t.Fatal("ledger digest did not change when a sealed step identity changed")
	}
}

func TestLineageFinalizeRejectsNonTerminal(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	if _, err := l.Finalize(); err == nil {
		t.Fatal("expected error when state is non-terminal")
	}
}

func TestLineageAppendLensResultValidates(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	bad := LensResult{Lens: LensSpecsContract, Findings: []Finding{{
		ID: "wrong", Lens: LensSpecsContract, Location: "x.go:1", Severity: SeverityMajor,
	}}}
	if err := l.AppendLensResult(bad); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestLineageCountersIncrementForCorrection(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	s1.ChangedLines = 0
	_ = l.AppendStep(s0)
	_ = l.AppendStep(s1)
	sc := mkStep(t, l.ID, s1.StepID, 2, StepKindCorrection)
	sc.ChangedLines = 30
	if err := l.AppendStep(sc); err != nil {
		t.Fatal(err)
	}
	if l.CorrectionAttempts != 1 {
		t.Fatalf("CorrectionAttempts = %d", l.CorrectionAttempts)
	}
	if l.CorrectionChangedLines != 30 {
		t.Fatalf("CorrectionChangedLines = %d", l.CorrectionChangedLines)
	}
}

func TestLineageFindingsCountedOnceForLensStepAndLensResult(t *testing.T) {
	// A lens step and its consolidated LensResult carry the SAME findings.
	// Only the LensResult counts them, so a review of two findings reports
	// two, not four.
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract})

	idMajor, err := NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	idMinor, err := NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	findings := []Finding{
		{ID: idMajor, Lens: LensSpecsContract, Location: "x.go:1", Severity: SeverityMajor},
		{ID: idMinor, Lens: LensSpecsContract, Location: "y.go:2", Severity: SeverityMinor},
	}

	stepID, err := NewStepID()
	if err != nil {
		t.Fatalf("NewStepID: %v", err)
	}
	lensStep := &StepRecord{
		Schema:     SchemaStepRecord,
		StepID:     stepID,
		LineageID:  l.ID,
		Sequence:   0,
		Kind:       StepKindLens,
		Lens:       LensSpecsContract,
		Provider:   "claude",
		Model:      "m",
		PromptHash: governance.HashString("prompt"),
		OutputHash: governance.HashString("out"),
		Output:     "[]",
		DurationMs: 10,
		StartedAt:  time.Now().UTC(),
		Findings:   findings,
	}
	if err := l.AppendStep(lensStep); err != nil {
		t.Fatalf("append lens step: %v", err)
	}

	// The lens step alone must not count the findings.
	if l.Counters.FindingsTotal != 0 {
		t.Fatalf("findings_total after lens step = %d, want 0", l.Counters.FindingsTotal)
	}

	if err := l.AppendLensResult(LensResult{Lens: LensSpecsContract, Findings: findings}); err != nil {
		t.Fatalf("append lens result: %v", err)
	}

	if l.Counters.FindingsTotal != 2 {
		t.Fatalf("findings_total = %d, want 2", l.Counters.FindingsTotal)
	}
	if l.Counters.FindingsMajor != 1 {
		t.Fatalf("findings_major = %d, want 1", l.Counters.FindingsMajor)
	}
	if l.Counters.FindingsMinor != 1 {
		t.Fatalf("findings_minor = %d, want 1", l.Counters.FindingsMinor)
	}
	if l.Counters.FindingsCritical != 0 {
		t.Fatalf("findings_critical = %d, want 0", l.Counters.FindingsCritical)
	}
	if l.Counters.FindingsInfo != 0 {
		t.Fatalf("findings_info = %d, want 0", l.Counters.FindingsInfo)
	}
}

func TestLineageRecordPracticeRefs(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")

	refs := []PracticeRef{
		{ID: "practice:backend-go:error-handling", Hash: "abc123"},
		{ID: "practice:backend-go:context-propagation", Hash: "def456"},
	}
	l.RecordPracticeRefs(refs)

	if len(l.PracticeRefs) != 2 {
		t.Fatalf("PracticeRefs length = %d, want 2", len(l.PracticeRefs))
	}
	if l.PracticeRefs[0].ID != "practice:backend-go:error-handling" {
		t.Errorf("PracticeRefs[0].ID = %q", l.PracticeRefs[0].ID)
	}
	if l.PracticeRefs[1].Hash != "def456" {
		t.Errorf("PracticeRefs[1].Hash = %q", l.PracticeRefs[1].Hash)
	}
}

func TestLineageReceiptIncludesPracticeRefs(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract})

	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	if err := l.AppendStep(s0); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	if err := l.AppendStep(s1); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateReviewing); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}

	refs := []PracticeRef{
		{ID: "practice:backend-go:error-handling", Hash: "abc123"},
	}
	l.RecordPracticeRefs(refs)

	r, err := l.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if err := r.Validate(); err != nil {
		t.Fatalf("Receipt.Validate: %v", err)
	}
	if len(r.PracticeRefs) != 1 {
		t.Fatalf("receipt PracticeRefs length = %d, want 1", len(r.PracticeRefs))
	}
	if r.PracticeRefs[0].ID != "practice:backend-go:error-handling" {
		t.Errorf("PracticeRefs[0].ID = %q", r.PracticeRefs[0].ID)
	}
	if r.PracticesDigest == "" {
		t.Error("PracticesDigest should not be empty")
	}
	if !strings.HasPrefix(r.PracticesDigest, "sha256:") {
		t.Errorf("PracticesDigest = %q, should start with 'sha256:'", r.PracticesDigest)
	}
}

func TestLineageReceiptEmptyPracticeRefs(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract})

	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	if err := l.AppendStep(s0); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	if err := l.AppendStep(s1); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateReviewing); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}

	r, err := l.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	// Empty practice refs should still produce a valid digest (empty hash)
	if !strings.HasPrefix(r.PracticesDigest, "sha256:") {
		t.Errorf("PracticesDigest = %q, should start with 'sha256:'", r.PracticesDigest)
	}
}

func TestLineageCurrentStepLifecycle(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	if l.CurrentStepInfo() != nil {
		t.Fatalf("expected CurrentStepInfo to be nil initially, got %+v", l.CurrentStepInfo())
	}

	started := time.Now().UTC()
	l.SetCurrentStep("s_123", StepKindImplementer, "", started)

	curr := l.CurrentStepInfo()
	if curr == nil {
		t.Fatal("expected CurrentStepInfo to be non-nil after SetCurrentStep")
	}
	if curr.StepID != "s_123" || curr.Kind != StepKindImplementer || curr.Lens != "" || !curr.StartedAt.Equal(started) {
		t.Fatalf("unexpected CurrentStepInfo: %+v", curr)
	}

	// AppendStep clears the in-progress step
	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	s0.StepID = "s_123"
	if err := l.AppendStep(s0); err != nil {
		t.Fatalf("append step: %v", err)
	}
	if l.CurrentStepInfo() != nil {
		t.Fatalf("expected CurrentStepInfo to be nil after AppendStep, got %+v", l.CurrentStepInfo())
	}

	// Test ClearCurrentStep explicitly
	l.SetCurrentStep("s_456", StepKindLens, LensSpecsContract, started)
	if l.CurrentStepInfo() == nil {
		t.Fatal("expected current step set")
	}
	l.ClearCurrentStep()
	if l.CurrentStepInfo() != nil {
		t.Fatal("expected current step cleared")
	}
}

func TestLineageCountersAccumulateOrchestratorCost(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract})

	// First orchestrator step with tokens and cost
	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	s0.TokensIn = 100
	s0.TokensOut = 50
	s0.CostUSD = 0.01
	s0.Seal()
	if err := l.AppendStep(s0); err != nil {
		t.Fatal(err)
	}
	if l.Counters.OrchestratorTokensIn != 100 {
		t.Errorf("OrchestratorTokensIn = %d, want 100", l.Counters.OrchestratorTokensIn)
	}
	if l.Counters.OrchestratorTokensOut != 50 {
		t.Errorf("OrchestratorTokensOut = %d, want 50", l.Counters.OrchestratorTokensOut)
	}
	if l.Counters.OrchestratorCostUSD != 0.01 {
		t.Errorf("OrchestratorCostUSD = %f, want 0.01", l.Counters.OrchestratorCostUSD)
	}

	// Non-orchestrator step should NOT accumulate
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	s1.TokensIn = 200
	s1.TokensOut = 100
	s1.CostUSD = 0.02
	s1.Seal()
	if err := l.AppendStep(s1); err != nil {
		t.Fatal(err)
	}
	if l.Counters.OrchestratorTokensIn != 100 {
		t.Errorf("OrchestratorTokensIn should stay 100, got %d", l.Counters.OrchestratorTokensIn)
	}

	// Second orchestrator step should accumulate
	if err := l.Transition(sdomain.StateReviewing); err != nil {
		t.Fatal(err)
	}
	// Re-open for another orchestrator turn (simulate correction cycle)
	l.ReopenForReview()
	s2 := mkStep(t, l.ID, s1.StepID, 2, StepKindOrchestrator)
	s2.TokensIn = 80
	s2.TokensOut = 30
	s2.CostUSD = 0.005
	s2.Seal()
	if err := l.AppendStep(s2); err != nil {
		t.Fatal(err)
	}
	if l.Counters.OrchestratorTokensIn != 180 {
		t.Errorf("OrchestratorTokensIn = %d, want 180", l.Counters.OrchestratorTokensIn)
	}
	if l.Counters.OrchestratorTokensOut != 80 {
		t.Errorf("OrchestratorTokensOut = %d, want 80", l.Counters.OrchestratorTokensOut)
	}
	if l.Counters.OrchestratorCostUSD != 0.015 {
		t.Errorf("OrchestratorCostUSD = %f, want 0.015", l.Counters.OrchestratorCostUSD)
	}
}

func TestLineageReceiptIncludesOrchestratorCost(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	l.RegisterLenses([]Lens{LensSpecsContract})

	s0 := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	s0.TokensIn = 100
	s0.TokensOut = 50
	s0.CostUSD = 0.01
	s0.Seal()
	if err := l.AppendStep(s0); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateImplementing); err != nil {
		t.Fatal(err)
	}
	s1 := mkStep(t, l.ID, s0.StepID, 1, StepKindImplementer)
	if err := l.AppendStep(s1); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateReviewing); err != nil {
		t.Fatal(err)
	}
	if err := l.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}

	r, err := l.Finalize()
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if r.OrchestratorTokensIn != 100 {
		t.Errorf("Receipt.OrchestratorTokensIn = %d, want 100", r.OrchestratorTokensIn)
	}
	if r.OrchestratorTokensOut != 50 {
		t.Errorf("Receipt.OrchestratorTokensOut = %d, want 50", r.OrchestratorTokensOut)
	}
	if r.OrchestratorCostUSD != 0.01 {
		t.Errorf("Receipt.OrchestratorCostUSD = %f, want 0.01", r.OrchestratorCostUSD)
	}
	// Counters should mirror the same values
	if r.Counters.OrchestratorTokensIn != 100 {
		t.Errorf("Counters.OrchestratorTokensIn = %d, want 100", r.Counters.OrchestratorTokensIn)
	}
}

// TestLineageReceiptAggregatesExecutionOnce pins ADR 0046 D7: the aggregate
// counts each step once, keeps unknown steps unknown and leaves orchestrator
// fields untouched.
func TestLineageReceiptAggregatesExecutionOnce(t *testing.T) {
	l := NewLineage("lin-exec", "f", "task")
	l.ExecutionBudget = sdomain.ExecutionBudget{MaxTokens: 100, MaxTurns: 5}
	measured := true
	l.Steps = []*StepRecord{
		{StepID: "s1", EstimatedTokens: 60, CostUSD: 0.2, CostMeasured: &measured},
		{StepID: "s2"}, // legacy: no estimate, no cost
	}
	if err := l.Transition(sdomain.StateApproved); err != nil {
		t.Fatal(err)
	}
	r, err := l.Finalize()
	if err != nil || r.Validate() != nil {
		t.Fatalf("finalize/validate: %v", err)
	}
	used := r.Execution.Used
	if used.Turns != 2 || used.Tokens != 60 || used.Unverified != 1 || used.CostMeasured != 1 {
		t.Fatalf("used = %+v, want two steps counted once with one unknown", used)
	}
	if r.Execution.Remaining.MaxTokens != 40 || r.Execution.Remaining.MaxTurns != 3 || !strings.Contains(r.Execution.Text(), "unverified=1") {
		t.Fatalf("remaining = %+v text = %q", r.Execution, r.Execution.Text())
	}
	if r.OrchestratorTokensIn != 0 || r.OrchestratorCostUSD != 0 {
		t.Fatalf("orchestrator fields changed: %+v", r)
	}
}
