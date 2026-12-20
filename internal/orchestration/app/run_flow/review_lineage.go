package run_flow

import (
	"context"
	"fmt"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The re-review is the third shape of the engine: the work of an implementer
// is already in a lineage, and only the review has to run again.
//
// It exists because a reviewer that fails —a rate limit, a timeout, an answer
// the engine could not read— leaves a lineage with the work done and the
// review missing. Re-running the whole flow to fix that wastes the quota of
// the orchestrator and the implementer, and the implementer may even find
// nothing left to change. The re-review runs the lenses alone, appends what
// they find to the lineage that already exists, and decides the terminal
// state with the same machinery every other review uses.

// DefaultReviewPromptTemplate is the prompt every lens of a re-review
// receives when the caller brings none.
//
// The work travels by reference: the reviewer reads the output of the
// implementer from the store instead of receiving it in the prompt, so the
// context of a review does not grow with the size of the work. A reviewer
// that cannot read the store receives the work inline instead.
const DefaultReviewPromptTemplate = `You are running the "{{lens}}" lens over the work of a coding task.

Task:
{{task}}

The work under review:
{{work}}

Emit your findings as a JSON array of objects with shape:

[
  {
    "id": "f_<16 hex chars>",
    "location": "<path>:<line>",
    "severity": "info|minor|major|critical",
    "claim": "<one sentence>",
    "proof_refs": ["<path>:<line>", ...],
    "evidence": "<concrete evidence>",
    "evidence_class": "direct|indirect|heuristic",
    "causal_disposition": "introduced|behavior_activated|worsened|pre_existing"
  }
]

If you find no issues, return [].`

// ReviewLineageRequest is the input of a review-only run.
type ReviewLineageRequest struct {
	// Lineage is the lineage under review. It is the one the caller loaded
	// from the store: the re-review appends to it instead of creating a new
	// lineage, so the trace of the work stays in one place.
	Lineage *orchestration.Lineage

	// Sink persists the lineage while the review runs and when it ends.
	Sink LineageSink

	// Provider runs the lenses.
	Provider Provider

	// ProviderRef is the (provider, model) pair the lens steps record.
	ProviderRef orchestration.ProviderRef

	// Lenses are the lenses to run. Empty means: the lenses the lineage
	// declared in a previous review, or the standard five when it declared
	// none.
	Lenses []orchestration.Lens

	// PromptTemplate is the prompt every lens receives. Empty means
	// DefaultReviewPromptTemplate.
	PromptTemplate string

	// WorkspaceDir is the workspace the reviewer works in.
	WorkspaceDir string

	// StorePath is the file the lineage is persisted to, when the caller
	// knows it. The prompt of the review points at it.
	StorePath string

	// Events receives the progress of the review. Nil emits nothing.
	Events EventSink
}

// ReviewLineageResult is what a re-review returns.
type ReviewLineageResult struct {
	// Lineage is the reviewed lineage, with the lens steps and the
	// consolidated lens result appended.
	Lineage *orchestration.Lineage

	// Receipt is the receipt the lineage carries after the review.
	Receipt orchestration.Receipt

	// TerminalState is where the review ended: approved or escalated.
	TerminalState sdomain.State

	// StepsExecuted is the number of lens steps this review ran.
	StepsExecuted int

	// Lenses is the summary of every lens that ran.
	Lenses []LensReview

	// WorkStepID is the step that carried the work under review.
	WorkStepID string

	// WorkOutput is what the implementer produced.
	WorkOutput string

	// NeedsCorrection reports that the review found something a correction
	// cycle would fix. The re-review does not correct: it reports, and the
	// work waits for a human.
	NeedsCorrection bool
}

// LensReview is the summary of one lens of a re-review.
type LensReview struct {
	Lens     orchestration.Lens
	Findings int
	Critical int
	Major    int
	Minor    int
	Info     int
}

// ReviewLineage runs the review lenses over the work a lineage already
// carries, without running the orchestrator and without running the
// implementer again.
//
// The lenses are the ones the lineage declared in a previous review, or the
// standard five when it declared none. The findings they produce are
// appended to the lineage as one step per lens and one consolidated lens
// result, and the terminal state is the one decideTerminal takes: approved
// when the review found nothing to fix, escalated when it found something
// this command cannot fix.
//
// The re-review ends in one of those two states on purpose. A review that
// asks for a correction cannot be corrected here: the implementer is out of
// scope, and a lineage that waits for a correction nobody runs would stay
// open forever. The findings stay in the record, and the work waits for a
// human.
func (s *Service) ReviewLineage(ctx context.Context, req ReviewLineageRequest) (*ReviewLineageResult, error) {
	if err := validateReviewRequest(req); err != nil {
		return nil, err
	}
	lineage := req.Lineage

	work := lastWorkStep(lineage)
	if work == nil {
		return nil, fmt.Errorf("lineage %s has no implementer step to review", lineage.ID)
	}

	lenses := reviewLenses(lineage, req.Lenses)
	if len(lenses) == 0 {
		return nil, fmt.Errorf("lineage %s has no lens to run", lineage.ID)
	}
	// A lens step can only be sealed by a lineage that registered the lens.
	// A lineage loaded from the store declares none, because the registered
	// set is not part of the persisted snapshot.
	if len(lineage.SelectedLenses()) == 0 {
		lineage.RegisterLenses(lenses)
	}

	// The state machine is closed: a lineage that reached a terminal state
	// cannot transition anymore. An explicit re-review is the one case where
	// a sealed lineage opens again, and it opens loudly.
	lineage.ReopenForReview()

	template := req.PromptTemplate
	if template == "" {
		template = DefaultReviewPromptTemplate
	}

	// The reviewer that can read the workspace reads the work from the
	// store; the one that cannot receives it inline.
	readsWorkspace := ProviderReadsWorkspace(req.Provider)
	reference := PreviousOutputRef{StepID: work.StepID, LineageID: lineage.ID, StorePath: req.StorePath}
	workText := reference.Render()
	if !readsWorkspace {
		workText = work.Output
	}
	rc := renderContext{
		Task:           lineage.Task,
		PreviousOutput: reference,
		Vars:           map[string]string{"task": lineage.Task, "work": workText},
	}

	// The sequence of a step is the sequence of the lineage, not the count of
	// this review: the lens steps continue the chain the implementer opened.
	sequence := len(lineage.StepsList())
	parentStepID := lineage.Last().StepID

	passResults := make([]orchestration.LensResult, 0, len(lenses))
	summaries := make([]LensReview, 0, len(lenses))
	stepsExecuted := 0
	match := stepKind(orchestration.StepKindLens)
	path, err := lineageSessionPath(req.Provider, lineage, req.ProviderRef, lastProviderSession(lineage, match), DefaultHistoryBudgetTokens, projectHistory(lineage))
	if err != nil {
		return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer: resume session: %w", err))
	}

	for _, lens := range lenses {
		stepID, err := orchestration.NewStepID()
		if err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, err)
		}
		startedAt := time.Now().UTC()
		lineage.SetCurrentStep(stepID, orchestration.StepKindLens, lens, startedAt)
		emitEvent(req.Events, lineage.ID, string(lens), string(lineage.State), EventPhaseStart)
		_ = req.Sink.Save(ctx, lineage)

		lensRC := rc
		lensRC.Lens = lens
		lensRC.LensMandate = lens.Mandate()
		prompt, err := renderReviewPrompt(template, lensRC)
		if err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer lens %s: %w", lens, err))
		}
		if lens == orchestration.LensSpecsContract {
			prompt += reviewPlanReference(lineage, req.StorePath)
		}

		resp, err := req.Provider.Complete(ctx, ProviderRequest{
			Provider:        req.ProviderRef.Provider,
			Model:           req.ProviderRef.Model,
			Prompt:          prompt,
			WorkspaceDir:    req.WorkspaceDir,
			Lens:            lens,
			Vars:            lensRC.toMap(),
			SessionID:       path.SessionID,
			History:         path.History,
			HistoryDegraded: path.Degraded,
		})
		if err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer lens %s: %w", lens, err))
		}
		if resp.StopReason != "" {
			return s.failReview(ctx, req, lineage, stepsExecuted,
				fmt.Errorf("reviewer lens %s: provider stop_reason=%q", lens, resp.StopReason))
		}

		findings, err := s.lensFindings(lens, resp)
		if err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer lens %s: %w", lens, err))
		}

		sr := BuildStepRecord(lineage.ID, stepID, parentStepID, sequence,
			orchestration.StepKindLens, lens, &req.ProviderRef, HashPrompt(prompt), resp, startedAt, findings)
		if err := lineage.AppendStep(sr); err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer lens %s: append: %w", lens, err))
		}
		sequence++
		stepsExecuted++
		parentStepID = stepID
		passResults = append(passResults, orchestration.LensResult{Lens: lens, Findings: findings})
		summaries = append(summaries, summarizeLens(lens, findings))
		emitEvent(req.Events, lineage.ID, string(lens), string(lineage.State), EventPhaseEnd)
	}

	// One review pass is one consolidated lens result, the same convention
	// the flow and the delegated run follow.
	combined := combineLensResults(passResults)
	if err := lineage.AppendLensResult(combined); err != nil {
		return s.failReview(ctx, req, lineage, stepsExecuted,
			fmt.Errorf("reviewer: append combined lens result: %w", err))
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return s.failReview(ctx, req, lineage, stepsExecuted, fmt.Errorf("reviewer: persist: %w", err))
	}

	// The decision is the one the engine takes after every review.
	terminal := decideTerminal(lineage)
	needsCorrection := terminal == sdomain.StateCorrectionRequired
	if terminal == sdomain.StateApproved {
		if err := lineage.Transition(sdomain.StateApproved); err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, err)
		}
	} else {
		if err := lineage.Transition(sdomain.StateEscalated); err != nil {
			return s.failReview(ctx, req, lineage, stepsExecuted, err)
		}
	}

	lineage.ClearCurrentStep()
	receipt, err := lineage.Finalize()
	if err != nil {
		return s.failReview(ctx, req, lineage, stepsExecuted, err)
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return nil, fmt.Errorf("reviewer: persist the terminal lineage: %w", err)
	}
	emitEvent(req.Events, lineage.ID, "terminal", string(lineage.State), EventPhaseEnd)

	return &ReviewLineageResult{
		Lineage:         lineage,
		Receipt:         receipt,
		TerminalState:   lineage.State,
		StepsExecuted:   stepsExecuted,
		Lenses:          summaries,
		WorkStepID:      work.StepID,
		WorkOutput:      work.Output,
		NeedsCorrection: needsCorrection,
	}, nil
}

// failReview closes a lineage whose review could not be sealed.
//
// A review that did not finish approved nothing, so the lineage is
// invalidated and the failure is returned to the caller.
func (s *Service) failReview(
	ctx context.Context,
	req ReviewLineageRequest,
	lineage *orchestration.Lineage,
	stepsExecuted int,
	cause error,
) (*ReviewLineageResult, error) {
	lineage.ClearCurrentStep()
	if lineage.State != sdomain.StateInvalidated {
		_ = lineage.Transition(sdomain.StateInvalidated)
	}
	receipt, _ := lineage.Finalize()
	_ = req.Sink.Save(ctx, lineage)
	emitEvent(req.Events, lineage.ID, "terminal", string(lineage.State), EventPhaseEnd)
	return &ReviewLineageResult{
		Lineage:       lineage,
		Receipt:       receipt,
		TerminalState: lineage.State,
		StepsExecuted: stepsExecuted,
	}, cause
}

// validateReviewRequest runs the pre-flight checks of a re-review.
func validateReviewRequest(req ReviewLineageRequest) error {
	if req.Lineage == nil {
		return fmt.Errorf("run_flow: Lineage is required")
	}
	if req.Lineage.ID == "" {
		return fmt.Errorf("run_flow: the lineage needs an id")
	}
	if req.Sink == nil {
		return fmt.Errorf("run_flow: Sink is required")
	}
	if req.Provider == nil {
		return fmt.Errorf("run_flow: the review needs a provider")
	}
	if req.ProviderRef.Provider == "" {
		return fmt.Errorf("run_flow: the review needs the name of the provider that runs it")
	}
	return nil
}

// lastWorkStep returns the step that carries the work under review: the last
// implementer or correction step of the lineage.
func lastWorkStep(lineage *orchestration.Lineage) *orchestration.StepRecord {
	var found *orchestration.StepRecord
	for _, step := range lineage.StepsList() {
		if step == nil {
			continue
		}
		switch step.Kind {
		case orchestration.StepKindImplementer, orchestration.StepKindCorrection:
			found = step
		}
	}
	return found
}

// reviewLenses decides the lenses a re-review runs.
//
// The explicit request wins. Then the lenses the lineage declared in a
// previous review: the re-review of a lineage is the review it already had.
// And the native five when the lineage never declared any.
func reviewLenses(lineage *orchestration.Lineage, requested []orchestration.Lens) []orchestration.Lens {
	if len(requested) > 0 {
		return registeredLenses(lineage, requested)
	}
	if declared := lensesFromSteps(lineage); len(declared) > 0 {
		return registeredLenses(lineage, declared)
	}
	return registeredLenses(lineage, orchestration.NativeLenses())
}

// lensesFromSteps lists the lenses the lineage already ran, in the order
// they ran.
func lensesFromSteps(lineage *orchestration.Lineage) []orchestration.Lens {
	var out []orchestration.Lens
	seen := make(map[orchestration.Lens]bool)
	for _, step := range lineage.StepsList() {
		if step == nil || step.Kind != orchestration.StepKindLens || step.Lens == "" {
			continue
		}
		if seen[step.Lens] {
			continue
		}
		seen[step.Lens] = true
		out = append(out, step.Lens)
	}
	return out
}

// registeredLenses keeps the lenses the lineage registered.
//
// A lineage that registered its lens set can only seal the steps of those
// lenses, so a lens it does not know is not run: the review would fail at
// the seal instead of at the decision.
func registeredLenses(lineage *orchestration.Lineage, lenses []orchestration.Lens) []orchestration.Lens {
	registered := lineage.SelectedLenses()
	if len(registered) == 0 {
		return lenses
	}
	out := make([]orchestration.Lens, 0, len(lenses))
	for _, lens := range lenses {
		for _, known := range registered {
			if known == lens {
				out = append(out, lens)
				break
			}
		}
	}
	return out
}

// summarizeLens counts the findings of one lens by severity.
func summarizeLens(lens orchestration.Lens, findings []orchestration.Finding) LensReview {
	summary := LensReview{Lens: lens}
	for _, finding := range findings {
		summary.Findings++
		switch finding.Severity {
		case orchestration.SeverityCritical:
			summary.Critical++
		case orchestration.SeverityMajor:
			summary.Major++
		case orchestration.SeverityMinor:
			summary.Minor++
		case orchestration.SeverityInfo:
			summary.Info++
		}
	}
	return summary
}
