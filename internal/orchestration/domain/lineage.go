package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// LineageStatus is the persisted lifecycle marker. Pandorx stores only the
// terminal state of the lineage in durable storage; in-memory, the state
// machine in state.go tracks the richer transitions.
type LineageStatus string

const (
	StatusInProgress  LineageStatus = "in_progress"
	StatusApproved    LineageStatus = "approved"
	StatusEscalated   LineageStatus = "escalated"
	StatusInvalidated LineageStatus = "invalidated"
)

// Lineage is the ordered chain of StepRecords produced by a single flow
// run. Lineage is mutated only through AppendStep, Transition, and
// Finalize; the steps slice is never exposed for direct write.
//
// A Lineage is the v0.1 pandorx-native container for in-flight state. At
// terminal time it produces a Pandorx-native Receipt.
type Lineage struct {
	mu sync.Mutex

	ID       string `json:"id"`
	FlowName string `json:"flow_name"`
	// FlowSchema, FlowVersion and FlowHash pin the exact template this
	// instance started with (ADR 0043 D3). They travel in the JSON payload,
	// so the lineages table keeps its columns (D5). All three empty means a
	// legacy instance persisted before the contract (D4).
	FlowSchema  string        `json:"flow_schema,omitempty"`
	FlowVersion string        `json:"flow_version,omitempty"`
	FlowHash    string        `json:"flow_hash,omitempty"`
	Task        string        `json:"task"`
	State       sdomain.State `json:"state"`
	Status      LineageStatus `json:"status"`
	StartedAt   time.Time     `json:"started_at"`
	CompletedAt time.Time     `json:"completed_at,omitempty"`

	// ChatSessionID is the conversation that produced this lineage. It binds
	// a pending proposal to its chat instead of to the whole workspace
	// (ADR 0039 D6). It stays empty for lineages created before the binding.
	ChatSessionID string `json:"chat_session_id,omitempty"`

	// PlanRevisions make the human approval checkpoint durable and auditable.
	PlanRevisions []PlanRevision `json:"plan_revisions,omitempty"`

	// Steps is the ordered chain of StepRecord. The slice is exported so
	// the JSON encoder can serialize it for persistence, but all mutations
	// MUST go through AppendStep and AppendLensResult; the mu protects
	// concurrent access.
	Steps []*StepRecord `json:"steps"`

	// Counters are updated as steps append; Finalize copies them into
	// the Receipt.
	Counters Counters `json:"counters"`

	// CorrectionChangedLines tracks the running budget for corrections.
	CorrectionChangedLines int `json:"correction_changed_lines"`

	// CorrectionBudgetLines is the cap of the correction cycle of this run,
	// in changed lines. Zero means the default of the engine. It travels with
	// the work: the ticket of a delegated work carries the cap, and the
	// lineage records the one that was in force.
	//
	// The receipt does not carry it: the cap is visible in the lineage.
	CorrectionBudgetLines int `json:"correction_budget_lines,omitempty"`

	// ExecutionBudget is the durable budget in force for this execution.
	// Sealing it with the lineage means a resume neither loses it nor loosens
	// it: the execution owns the budget, not the attempt (ADR 0046 D1).
	ExecutionBudget sdomain.ExecutionBudget `json:"execution_budget,omitempty"`

	// PDDGatePolicy records the policy used to gate a delegated PDD work item.
	// It is nil for ad hoc and work-log-only delegations.
	PDDGatePolicy *PDDGatePolicy `json:"pdd_gate_policy,omitempty"`

	// SQLitePlanSlug lets a resumed review read the plan from the project board.
	SQLitePlanSlug string `json:"sqlite_plan_slug,omitempty"`

	// DesignHeadSHA pins the Markdown revision presented for initial-design approval.
	DesignHeadSHA string `json:"design_head_sha,omitempty"`

	// CorrectionAttempts is the number of correction implementer reruns
	// executed so far.
	CorrectionAttempts int `json:"correction_attempts"`

	// SelectedLenses is the set of lenses configured for review; filled
	// when the first lens step is appended.
	selectedLenses []Lens

	// LensResults accumulates one entry per review pass as lens steps
	// complete. Exported so JSON serialization preserves the list.
	LensResults []LensResult `json:"lens_results"`

	// ResolvedCapabilities records each profile used by the flow in provider
	// declaration order. It is provenance, not a mutable runtime configuration.
	ResolvedCapabilities []governance.ResolvedCapabilities `json:"resolved_capabilities,omitempty"`

	// CurrentStep represents the step currently executing, before being sealed into Steps.
	CurrentStep *CurrentStep `json:"current_step,omitempty"`

	// ReviewPauseReason records why a delegated review needs another attempt.
	ReviewPauseReason string `json:"review_pause_reason,omitempty"`

	// ReviewRevision numbers the review checkpoints of this lineage; one
	// explicit approval decides each one (ADR 0039 D1).
	ReviewRevision int    `json:"review_revision,omitempty"`
	ReviewFeedback string `json:"review_feedback,omitempty"`

	InputBaseSHA   string `json:"input_base_sha,omitempty"`
	InputBranch    string `json:"input_branch,omitempty"`
	ReviewWorktree string `json:"review_worktree,omitempty"`
	ReviewJobID    string `json:"review_job_id,omitempty"`

	// FrozenTask, FrozenConfig and ConfigHash are the authorization snapshot
	// persisted in the lineage payload (ADR 0040 D2).
	FrozenTask     *pdddomain.FrozenTask `json:"frozen_task,omitempty"`
	FrozenConfig   *FrozenConfig         `json:"frozen_config,omitempty"`
	ConfigHash     string                `json:"config_hash,omitempty"`
	ExecutionRunID string                `json:"execution_run_id,omitempty"`

	// PracticeRefs records the practice guidelines referenced during this run.
	PracticeRefs []PracticeRef `json:"practice_refs,omitempty"`

	// MemoryRecallEvents records the approved memories injected into prompts,
	// or a best-effort retrieval failure, as structured lineage provenance.
	MemoryRecallEvents []MemoryRecallEvent `json:"memory_recall_events,omitempty"`

	// ClosedProviderSessions is the bounded ledger of provider sessions this
	// lineage retired, with date and cause (ADR 0048 D5). It is additive and
	// stays outside the seal: the sealed steps are never rewritten.
	ClosedProviderSessions []ProviderSessionTombstone `json:"closed_provider_sessions,omitempty"`
}

// MemoryRecall identifies one project memory injected into an agent prompt.
type MemoryRecall struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

// MemoryRecallEvent records either selected memory IDs and scores or a failure.
type MemoryRecallEvent struct {
	Event  string    `json:"event"`
	IDs    []string  `json:"ids,omitempty"`
	Scores []float64 `json:"scores,omitempty"`
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
}

// RecordMemoryRecall appends the selected memory IDs and scores.
func (l *Lineage) RecordMemoryRecall(used []MemoryRecall) {
	if l == nil || len(used) == 0 {
		return
	}
	event := MemoryRecallEvent{Event: "memory_recalled", At: time.Now().UTC()}
	for _, item := range used {
		if item.ID == "" {
			continue
		}
		event.IDs = append(event.IDs, item.ID)
		event.Scores = append(event.Scores, item.Score)
	}
	if len(event.IDs) == 0 {
		return
	}
	l.mu.Lock()
	l.MemoryRecallEvents = append(l.MemoryRecallEvents, event)
	l.mu.Unlock()
}

// RecordMemoryRecallFailure appends a non-fatal retrieval failure reason.
func (l *Lineage) RecordMemoryRecallFailure(reason string) {
	if l == nil || strings.TrimSpace(reason) == "" {
		return
	}
	l.mu.Lock()
	l.MemoryRecallEvents = append(l.MemoryRecallEvents, MemoryRecallEvent{
		Event: "memory_recall_failed", Reason: reason, At: time.Now().UTC(),
	})
	l.mu.Unlock()
}

// RecordMemoryAccessFailure records a best-effort usage-counter write failure.
func (l *Lineage) RecordMemoryAccessFailure(reason string) {
	if l == nil || strings.TrimSpace(reason) == "" {
		return
	}
	l.mu.Lock()
	l.MemoryRecallEvents = append(l.MemoryRecallEvents, MemoryRecallEvent{
		Event: "memory_access_record_failed", Reason: reason, At: time.Now().UTC(),
	})
	l.mu.Unlock()
}

// Freeze records the task snapshot and resolved configuration of the run.
// It is write-once: an edited task surfaces as drift, never as a silent
// re-freeze (ADR 0040 D2).
func (l *Lineage) Freeze(task pdddomain.FrozenTask, config FrozenConfig) error {
	if strings.TrimSpace(task.Slug) == "" || strings.TrimSpace(task.PlanHash) == "" {
		return fmt.Errorf("lineage: the frozen task needs a slug and a plan hash")
	}
	hash, err := config.Hash()
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.FrozenTask != nil {
		return l.FrozenTask.Drift(task)
	}
	frozen, cfg := task, config
	l.FrozenTask, l.FrozenConfig, l.ConfigHash = &frozen, &cfg, hash
	return nil
}

// CurrentStep represents an unsealed step currently in-flight.
type CurrentStep struct {
	StepID    string    `json:"step_id"`
	Kind      StepKind  `json:"kind"`
	Lens      Lens      `json:"lens,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

// PlanRevision records one immutable Planner output and its human decision.
type PlanRevision struct {
	Revision          int       `json:"revision"`
	StepID            string    `json:"step_id"`
	OutputHash        string    `json:"output_hash"`
	ProviderSessionID string    `json:"provider_session_id,omitempty"`
	Decision          string    `json:"decision,omitempty"`
	Feedback          string    `json:"feedback,omitempty"`
	DecidedAt         time.Time `json:"decided_at,omitempty"`

	// Early review fields (S3).
	// PlanReviewStepID is the step ID of the early plan review, when one ran.
	PlanReviewStepID string `json:"plan_review_step_id,omitempty"`
	// PlanReview holds the structured findings from the early review.
	// Nil when review_plan is disabled or the review hasn't run yet.
	PlanReview *PlanReviewResult `json:"plan_review,omitempty"`

	// ProviderSession is the durable identity of the session that produced
	// this revision: owner, provider, model and opening date (ADR 0048 D1).
	// It is nil for a revision written before identity existed; the legacy
	// string above keeps being read.
	ProviderSession *ProviderSession `json:"provider_session,omitempty"`
}

// RecordPlanRevision appends a Planner result to the lineage. The revision
// inherits the typed identity already recorded for the step's session, so it
// never opens a second identity for the same handle (ADR 0048 D1-D2).
func (l *Lineage) RecordPlanRevision(stepID, outputHash, providerSessionID string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	revision := len(l.PlanRevisions) + 1
	l.PlanRevisions = append(l.PlanRevisions, PlanRevision{
		Revision:          revision,
		StepID:            stepID,
		OutputHash:        outputHash,
		ProviderSessionID: providerSessionID,
		ProviderSession:   l.providerSessionByIDLocked(providerSessionID),
	})
	return revision
}

// RecordPlanReview attaches the early review result to the current plan revision.
func (l *Lineage) RecordPlanReview(revision int, reviewStepID string, result PlanReviewResult) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.PlanRevisions) == 0 || revision != len(l.PlanRevisions) {
		return fmt.Errorf("lineage: plan revision %d is not current", revision)
	}
	if err := result.Validate(); err != nil {
		return fmt.Errorf("lineage: plan review result invalid: %w", err)
	}
	checkpoint := &l.PlanRevisions[len(l.PlanRevisions)-1]
	checkpoint.PlanReviewStepID = reviewStepID
	checkpoint.PlanReview = &result
	return nil
}

// DecidePlan records a human decision against the current plan revision.
func (l *Lineage) DecidePlan(revision int, decision, feedback string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.PlanRevisions) == 0 || revision != len(l.PlanRevisions) {
		return fmt.Errorf("lineage: plan revision %d is not current", revision)
	}
	if decision != "approve" && decision != "request_changes" && decision != "reject" {
		return fmt.Errorf("lineage: invalid plan decision %q", decision)
	}
	checkpoint := &l.PlanRevisions[len(l.PlanRevisions)-1]
	if checkpoint.Decision != "" {
		return fmt.Errorf("lineage: plan revision %d already has decision %q", revision, checkpoint.Decision)
	}
	checkpoint.Decision = decision
	checkpoint.Feedback = feedback
	checkpoint.DecidedAt = time.Now().UTC()
	return nil
}

// BeginReviewCheckpoint opens the next review revision and returns it.
func (l *Lineage) BeginReviewCheckpoint() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ReviewRevision++
	if l.ReviewRevision < 1 {
		l.ReviewRevision = 1
	}
	l.ReviewFeedback = ""
	return l.ReviewRevision
}

// EnsureReviewRevision returns the current review revision, numbering a
// legacy lineage as revision 1.
func (l *Lineage) EnsureReviewRevision() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ReviewRevision < 1 {
		l.ReviewRevision = 1
	}
	return l.ReviewRevision
}

// RecordReviewFeedback persists the human feedback of the current review
// decision for a resumed correction.
func (l *Lineage) RecordReviewFeedback(feedback string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ReviewRevision < 1 {
		l.ReviewRevision = 1
	}
	l.ReviewFeedback = strings.TrimSpace(feedback)
}

// NewLineage constructs an empty Lineage in sdomain.StatePlanning. The caller
// must assign ID before publishing.
func NewLineage(id, flowName, task string) *Lineage {
	return &Lineage{
		ID:        id,
		FlowName:  flowName,
		Task:      task,
		State:     sdomain.StatePlanning,
		Status:    StatusInProgress,
		StartedAt: time.Now().UTC(),
	}
}

// FlowPin is the exact identity and canonical content hash of one flow
// template: (schema, name, version) plus the hash of the executable content
// (ADR 0043 D1).
type FlowPin struct {
	Schema  string `json:"schema"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Hash    string `json:"hash"`
}

// Pin returns the identity and canonical hash of the template.
func (f FlowSpec) Pin() (FlowPin, error) {
	hash, err := f.CanonicalHash()
	if err != nil {
		return FlowPin{}, err
	}
	id := f.Identity()
	return FlowPin{Schema: id.Schema, Name: id.Name, Version: id.Version, Hash: hash}, nil
}

// String renders the pin as a human-readable identity. A legacy template has
// no schema or version but still has a content hash.
func (p FlowPin) String() string {
	schema, version := p.Schema, p.Version
	if schema == "" {
		schema = "legacy"
	}
	if version == "" {
		version = "unversioned"
	}
	out := fmt.Sprintf("%s:%s@%s", schema, p.Name, version)
	if p.Hash != "" {
		out += " (" + p.Hash + ")"
	}
	return out
}

// FlowDriftError reports that the template offered to resume an instance is
// not the one the instance pinned. An in-flight instance never switches, so
// the caller restores the pinned template or starts a new lineage (ADR 0043
// D3).
type FlowDriftError struct {
	Pinned  FlowPin
	Current FlowPin
}

func (e *FlowDriftError) Error() string {
	return fmt.Sprintf(
		"flow template drift: the lineage pinned %s but the loaded template is %s; an in-flight instance never switches version: restore the pinned template or start a new lineage",
		e.Pinned, e.Current)
}

// PinnedTemplate returns the template identity fixed on this instance. ok is
// false for a legacy lineage that has not adopted a pin yet (ADR 0043 D4).
func (l *Lineage) PinnedTemplate() (pin FlowPin, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.pinnedTemplateLocked()
}

func (l *Lineage) pinnedTemplateLocked() (FlowPin, bool) {
	if l.FlowHash == "" {
		return FlowPin{}, false
	}
	return FlowPin{Schema: l.FlowSchema, Name: l.FlowName, Version: l.FlowVersion, Hash: l.FlowHash}, true
}

// PinFlow fixes the template of the instance. On a new or legacy instance it
// writes the pin once and reports adopted=true, so the caller persists it
// before running anything. On a pinned instance it only verifies: a different
// template returns a *FlowDriftError and is never written (ADR 0043 D3/D4).
//
// The pin is write-once on purpose: an in-flight instance keeps the version it
// started with, and a version bump is a new lineage, never a re-pin.
func (l *Lineage) PinFlow(spec FlowSpec) (adopted bool, err error) {
	current, err := spec.Pin()
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if pinned, ok := l.pinnedTemplateLocked(); ok {
		if pinned != current {
			return false, &FlowDriftError{Pinned: pinned, Current: current}
		}
		return false, nil
	}
	if l.FlowName != current.Name {
		return false, &FlowDriftError{Pinned: FlowPin{Name: l.FlowName}, Current: current}
	}
	l.FlowSchema, l.FlowVersion, l.FlowHash = current.Schema, current.Version, current.Hash
	return true, nil
}

// RegisterResolvedCapabilities records the profiles selected for this run.
// The caller supplies them in stable flow declaration order.
func (l *Lineage) RegisterResolvedCapabilities(capabilities []governance.ResolvedCapabilities) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.ResolvedCapabilities) != 0 {
		panic("lineage: RegisterResolvedCapabilities called twice")
	}
	l.ResolvedCapabilities = append([]governance.ResolvedCapabilities(nil), capabilities...)
}

// RecordPracticeRefs records the practices used in this run.
func (l *Lineage) RecordPracticeRefs(refs []PracticeRef) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.PracticeRefs = append([]PracticeRef(nil), refs...)
}

// SetCurrentStep records an in-flight step that is currently running.
func (l *Lineage) SetCurrentStep(stepID string, kind StepKind, lens Lens, startedAt time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	l.CurrentStep = &CurrentStep{
		StepID:    stepID,
		Kind:      kind,
		Lens:      lens,
		StartedAt: startedAt,
	}
}

// ClearCurrentStep removes the in-flight step record.
func (l *Lineage) ClearCurrentStep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.CurrentStep = nil
}

// CurrentStepInfo returns a defensive copy of the in-flight step, or nil if none.
func (l *Lineage) CurrentStepInfo() *CurrentStep {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.CurrentStep == nil {
		return nil
	}
	cp := *l.CurrentStep
	return &cp
}

// AppendStep seals s and inserts it as the next step in the lineage.
// AppendStep enforces:
//
//   - s.LineageID must equal lineage.ID
//   - s.ParentStepID must equal the StepID of the previous step, or be
//     empty for the first step
//   - s.Sequence must equal len(steps)
//   - the StepRecord must Verify() after Seal()
//   - lens steps must reference a Lens already in SelectedLenses (callers
//     populate SelectedLenses via RegisterLenses before any lens step)
func (l *Lineage) AppendStep(s *StepRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if s.LineageID != l.ID {
		return fmt.Errorf("step lineage %q does not match %q", s.LineageID, l.ID)
	}

	expectedParent := ""
	expectedSeq := 0
	if n := len(l.Steps); n > 0 {
		last := l.Steps[n-1]
		expectedParent = last.StepID
		expectedSeq = last.Sequence + 1
	}

	if s.ParentStepID != expectedParent {
		return fmt.Errorf("step parent mismatch: got %q want %q",
			s.ParentStepID, expectedParent)
	}
	if s.Sequence != expectedSeq {
		return fmt.Errorf("step sequence mismatch: got %d want %d",
			s.Sequence, expectedSeq)
	}
	if s.Kind == StepKindLens && !lensIn(l.selectedLenses, s.Lens) {
		return fmt.Errorf("step lens %q not registered in lineage", s.Lens)
	}

	if err := l.adoptProviderSessionLocked(s); err != nil {
		return fmt.Errorf("step %q: %w", s.StepID, err)
	}
	s.Seal()
	if err := s.Verify(); err != nil {
		return fmt.Errorf("sealed step failed verify: %w", err)
	}

	l.Steps = append(l.Steps, s)
	l.CurrentStep = nil
	l.updateCountersLocked(s)
	return nil
}

// RestoreReviewLenses reconstructs the in-memory lens set after loading a checkpoint.
func (l *Lineage) RestoreReviewLenses(lenses []Lens) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.selectedLenses) == 0 {
		l.selectedLenses = append([]Lens(nil), lenses...)
	}
}

// RegisterLenses sets the lens set the lineage will run. Must be called
// before any lens step is appended; subsequent calls panic to make a
// duplicate registration impossible to miss.
func (l *Lineage) RegisterLenses(lenses []Lens) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.selectedLenses) > 0 {
		panic("lineage: RegisterLenses called twice")
	}
	clone := make([]Lens, len(lenses))
	copy(clone, lenses)
	l.selectedLenses = clone
	l.Counters.LensesSelected = len(clone)
}

// SelectedLenses returns a defensive copy of the registered lens set.
func (l *Lineage) SelectedLenses() []Lens {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Lens, len(l.selectedLenses))
	copy(out, l.selectedLenses)
	return out
}

// LensResultsList returns a defensive copy of the accumulated lens
// results. The exported field LensResults is the canonical storage;
// callers that want to iterate without taking a copy should use
// LensResults directly.
func (l *Lineage) LensResultsList() []LensResult {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LensResult, len(l.LensResults))
	copy(out, l.LensResults)
	return out
}

// StepsList returns a defensive copy of the Steps slice. The exported
// field Steps is the canonical storage; callers that want to iterate
// without taking a copy should use Steps directly.
func (l *Lineage) StepsList() []*StepRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]*StepRecord, len(l.Steps))
	copy(out, l.Steps)
	return out
}

// Last returns the most recent step, or nil if the lineage is empty.
func (l *Lineage) Last() *StepRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.Steps) == 0 {
		return nil
	}
	return l.Steps[len(l.Steps)-1]
}

// ExecutionBudgetInForce is the tightest budget sealed in the lineage: its
// field plus the frozen config of older instances (ADR 0046 D1).
func (l *Lineage) ExecutionBudgetInForce() sdomain.ExecutionBudget {
	if l == nil {
		return sdomain.ExecutionBudget{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.executionBudgetInForceLocked()
}

func (l *Lineage) executionBudgetInForceLocked() sdomain.ExecutionBudget {
	budget := l.ExecutionBudget
	if l.FrozenConfig != nil {
		budget = budget.MostRestrictive(l.FrozenConfig.ExecutionBudget)
	}
	return budget
}

// ExecutionUsage aggregates the sealed steps into the ledger view (D2/D7).
func (l *Lineage) ExecutionUsage() sdomain.ExecutionUsage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return executionUsageOfLocked(l.Steps)
}

func executionUsageOfLocked(steps []*StepRecord) sdomain.ExecutionUsage {
	entries := make([]sdomain.ExecutionEntry, 0, len(steps))
	for _, step := range steps {
		if step != nil {
			entries = append(entries, ExecutionEntryOfStep(step))
		}
	}
	return sdomain.AggregateExecution(entries)
}

// AppendLensResult records a completed lens step's findings and updates the
// cumulative Counters from the severity breakdown. Callers pass the
// LensResult that matches the lens step just appended.
//
// This is the single owner of the findings counters: there is one LensResult
// per review pass, so each finding is counted exactly once. The lens step
// itself carries the same findings and does not count them again.
func (l *Lineage) AppendLensResult(lr LensResult) error {
	if err := lr.Validate(); err != nil {
		return fmt.Errorf("lineage: append lens result: %w", err)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.LensResults = append(l.LensResults, lr)
	for _, f := range lr.Findings {
		l.Counters.FindingsTotal++
		switch f.Severity {
		case SeverityCritical:
			l.Counters.FindingsCritical++
		case SeverityMajor:
			l.Counters.FindingsMajor++
		case SeverityMinor:
			l.Counters.FindingsMinor++
		case SeverityInfo:
			l.Counters.FindingsInfo++
		}
	}
	return nil
}

// Transition validates and applies a state transition. Returns the new
// state on success or an error if the transition is not permitted.
func (l *Lineage) Transition(to sdomain.State) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.State == sdomain.StateAwaitingPlanApproval && to == sdomain.StateApproved &&
		l.DesignHeadSHA != "" && l.PDDGatePolicy != nil && l.PDDGatePolicy.PlanningOnly &&
		len(l.PlanRevisions) > 0 && l.PlanRevisions[len(l.PlanRevisions)-1].Decision == "approve" {
		l.State = to
		return nil
	}
	if err := sdomain.AllowedTransition(l.State, to); err != nil {
		return err
	}
	l.State = to
	return nil
}

// ReopenForReview returns the lineage to the reviewing state so that a
// review can run again over work that already reached a terminal state.
//
// The state machine is closed: a terminal lineage cannot transition, and
// that is what keeps a sealed lineage read-only. An explicit re-review is
// the one case where the harness opens a sealed lineage again, and it opens
// it loudly: the status returns to in_progress and the completion timestamp
// is cleared, so the audit shows the lineage is open until the new review
// seals it.
func (l *Lineage) ReopenForReview() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.State = sdomain.StateReviewing
	l.Status = StatusInProgress
	l.CompletedAt = time.Time{}
	l.CurrentStep = nil
}

// Finalize marks the lineage as terminal and builds the Receipt. The
// returned Receipt uses the Pandorx-native receipt schema.
//
// After Finalize, the lineage is read-only; further AppendStep or
// Transition calls fail with an error.
func (l *Lineage) Finalize() (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch l.State {
	case sdomain.StateApproved, sdomain.StateEscalated, sdomain.StateInvalidated:
		// ok
	default:
		return Receipt{}, fmt.Errorf("lineage: cannot finalize non-terminal state %q", l.State)
	}
	l.Status = stateToStatus(l.State)
	l.CompletedAt = time.Now().UTC()
	l.CurrentStep = nil
	receipt := l.buildReceiptLocked()
	if err := receipt.Seal(); err != nil {
		return Receipt{}, fmt.Errorf("lineage: seal receipt: %w", err)
	}
	return receipt, nil
}

// buildReceiptLocked composes the Pandorx-native Receipt. Caller
// must hold l.mu.
func (l *Lineage) buildReceiptLocked() Receipt {
	lensStrings := make([]string, len(l.selectedLenses))
	for i, ln := range l.selectedLenses {
		lensStrings[i] = string(ln)
	}
	var execution *sdomain.ExecutionReport
	if len(l.Steps) > 0 {
		report := sdomain.NewExecutionReport(l.executionBudgetInForceLocked(), executionUsageOfLocked(l.Steps))
		execution = &report
	}
	return Receipt{
		Schema:                SchemaReceipt,
		LineageID:             l.ID,
		Generation:            1,
		PathsDigest:           digestStrings(collectPaths(l.Steps)),
		FixDeltaHash:          digestStepOutputs(l.Steps, StepKindCorrection),
		PolicyHash:            l.policyHashLocked(),
		LedgerHash:            digestStepIdentities(l.Steps),
		EvidenceHash:          digestLensResults(l.LensResults),
		Counters:              l.Counters,
		RiskLevel:             deriveRiskLevel(l.Counters),
		SelectedLenses:        lensStrings,
		LensResults:           append([]LensResult(nil), l.LensResults...),
		ResolvedCapabilities:  append([]governance.ResolvedCapabilities(nil), l.ResolvedCapabilities...),
		TerminalState:         l.State,
		CorrectionAttempts:    l.CorrectionAttempts,
		ChangedLines:          l.CorrectionChangedLines,
		PracticeRefs:          append([]PracticeRef(nil), l.PracticeRefs...),
		PracticesDigest:       digestPracticeRefs(l.PracticeRefs),
		OrchestratorCostUSD:   l.Counters.OrchestratorCostUSD,
		OrchestratorTokensIn:  l.Counters.OrchestratorTokensIn,
		OrchestratorTokensOut: l.Counters.OrchestratorTokensOut,
		Execution:             execution,
	}
}

// updateCountersLocked refreshes Counters from the just-appended step.
// Caller must hold l.mu.
//
// The findings counters are NOT touched here. They belong to
// AppendLensResult, which records one LensResult per review pass, so each
// finding is counted exactly once. A lens step carries the same findings as
// the LensResult that follows it, so counting them here too would double
// count every finding of the review.
//
// What remains here is the correction bookkeeping: a kind=correction step
// adds one correction attempt and its changed lines.
func (l *Lineage) updateCountersLocked(s *StepRecord) {
	if s.Kind == StepKindCorrection {
		l.CorrectionAttempts++
		l.CorrectionChangedLines += s.ChangedLines
		l.Counters.CorrectionAttempts = l.CorrectionAttempts
		l.Counters.CorrectionChangedLines = l.CorrectionChangedLines
	}
	if s.Kind == StepKindOrchestrator {
		l.Counters.OrchestratorTokensIn += s.TokensIn
		l.Counters.OrchestratorTokensOut += s.TokensOut
		l.Counters.OrchestratorCostUSD += s.CostUSD
	}
}

// helpers

func stateToStatus(s sdomain.State) LineageStatus {
	switch s {
	case sdomain.StateApproved:
		return StatusApproved
	case sdomain.StateEscalated:
		return StatusEscalated
	case sdomain.StateInvalidated:
		return StatusInvalidated
	}
	return StatusInProgress
}

func lensIn(set []Lens, target Lens) bool {
	for _, l := range set {
		if l == target {
			return true
		}
	}
	return false
}

func collectPaths(steps []*StepRecord) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, s := range steps {
		if s.Kind != StepKindLens {
			continue
		}
		for _, f := range s.Findings {
			loc := f.Location
			if idx := strings.IndexByte(loc, ':'); idx > 0 {
				loc = loc[:idx]
			}
			if _, dup := seen[loc]; dup {
				continue
			}
			seen[loc] = struct{}{}
			out = append(out, loc)
		}
	}
	return out
}

func digestStrings(parts []string) string {
	if len(parts) == 0 {
		sum := sha256Empty()
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	sum := h.Sum(nil)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func digestStepOutputs(steps []*StepRecord, kind StepKind) string {
	h := sha256.New()
	for _, s := range steps {
		if s.Kind != kind {
			continue
		}
		h.Write([]byte(s.OutputHash))
	}
	sum := h.Sum(nil)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func digestFlowName(name string) string {
	sum := sha256.Sum256([]byte(name))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// policyHashLocked attests the pinned template when the instance has one and
// keeps the historical name hash for a legacy instance that never adopted a
// pin (ADR 0043 D6). Caller must hold l.mu.
func (l *Lineage) policyHashLocked() string {
	if l.FlowHash != "" {
		return l.FlowHash
	}
	return digestFlowName(l.FlowName)
}

func digestStepIdentities(steps []*StepRecord) string {
	h := sha256.New()
	for _, s := range steps {
		h.Write([]byte(s.StepID))
		h.Write([]byte{0})
		h.Write([]byte(s.Identity))
		h.Write([]byte{0})
	}
	sum := h.Sum(nil)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func digestLensResults(results []LensResult) string {
	if len(results) == 0 {
		sum := sha256Empty()
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	h := sha256.New()
	for _, lr := range results {
		h.Write([]byte(lr.Lens))
		for _, f := range lr.Findings {
			h.Write([]byte(f.ID))
		}
	}
	sum := h.Sum(nil)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func sha256Empty() [32]byte {
	return sha256.Sum256(nil)
}

func digestPracticeRefs(refs []PracticeRef) string {
	if len(refs) == 0 {
		sum := sha256Empty()
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	h := sha256.New()
	for _, r := range refs {
		h.Write([]byte(r.ID))
		h.Write([]byte(r.Hash))
	}
	sum := h.Sum(nil)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func deriveRiskLevel(c Counters) RiskLevel {
	if c.FindingsCritical > 0 {
		return RiskLevelCritical
	}
	if c.FindingsMajor > 0 {
		return RiskLevelHigh
	}
	if c.FindingsMinor > 0 {
		return RiskLevelMedium
	}
	return RiskLevelLow
}

// NewLineageID returns 16 random hex chars.
func NewLineageID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// NewStepID returns a unique step identifier with the "s_" prefix
// convention (matching gentle-ai's "f_" prefix for findings).
func NewStepID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "s_" + hex.EncodeToString(b[:]), nil
}
