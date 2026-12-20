package run_flow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The delegated run is the second shape of the same engine: one role does a
// piece of work, another role reviews it, and the corrections are bounded by
// the budget of the work.
//
// It reuses the review and the correction of the flow instead of writing its
// own: the lens pass, the decision of the terminal state, the feedback of the
// review and the correction that answers it are the same machinery, and a
// delegation that corrected itself differently from a flow would be a second
// meaning of the same words.
//
// What the delegation does not have is the orchestrator. The plan of a
// delegated work is the ticket that says what to do, so the work starts at the
// implementation and the review follows it.

// DelegatedRole is one of the two roles of a delegated run.
type DelegatedRole struct {
	// Profile is the role: its runtime, its model and its capabilities.
	Profile governance.AgentProfile

	// Ref is the name the role is known by inside the run. It is the name
	// of the provider reference in the flow spec the run synthesizes.
	Ref string
}

// DelegatedRunRequest is the input of a delegated run.
type DelegatedRunRequest struct {
	// WorkspaceDir is the workspace the agents work in.
	WorkspaceDir string

	// Task is the natural-language description of the work.
	Task string

	// LineageName names the lineage of the run.
	LineageName string

	// BudgetLines is the cap of the correction cycle, in changed lines. Zero
	// means the default of the engine.
	BudgetLines int

	// ExecutionBudget is the durable Job budget: a resume recovers it and
	// never loosens it (ADR 0046 D1).
	ExecutionBudget sdomain.ExecutionBudget

	// ExecutionSeed is what the Job spent before this attempt: the ledger
	// continues from it instead of resetting on every retry (ADR 0046 D2).
	ExecutionSeed []sdomain.ExecutionEntry

	// PDDGatePolicy is the policy of a PDD work item. It is persisted with the
	// lineage so resumed reviews use the original policy. Nil means no PDD gate.
	PDDGatePolicy  *orchestration.PDDGatePolicy
	SQLitePlanSlug string

	// FrozenTask and FrozenConfig are the authorization snapshot persisted
	// with the lineage; nil keeps the pre-freeze behaviour (ADR 0040 D2).
	FrozenTask   *pdddomain.FrozenTask
	FrozenConfig *orchestration.FrozenConfig
	// ExecutionRunID is the opaque run that authorized this execution.
	ExecutionRunID string

	// Worker is the role that does the work.
	Worker DelegatedRole

	// Reviewer is the role that reviews the work. It may not be the worker:
	// a work that reviews itself is not reviewed.
	Reviewer DelegatedRole

	// Lenses are the perspectives of the review. They are the ones the
	// lineage registers, and a lens that is not registered cannot be sealed.
	Lenses []orchestration.Lens

	// WorkPrompt is what the worker receives.
	WorkPrompt string

	// ReviewPromptTemplate is the prompt of every lens of the review. It
	// receives the path of the work in the variable "work".
	ReviewPromptTemplate string

	// CorrectionPromptTemplate is the prompt of a correction. It receives
	// the path of the work it corrects in the variable "work" and the
	// claim of the review in the variable "reviewer_feedback".
	CorrectionPromptTemplate string

	// WorkerProvider is the runtime that does the work.
	WorkerProvider Provider

	// ReviewerProvider is the runtime that reviews the work.
	ReviewerProvider Provider

	// Sink persists the lineage.
	Sink LineageSink

	// StorePath is the file the Sink persists to.
	StorePath string

	// Events is the optional sink that receives step-by-step progress events.
	// When nil, no events are emitted.
	Events EventSink

	// Materializer writes the output of a step where the next agent can
	// read it.
	Materializer OutputMaterializer

	// Capabilities resolves the capabilities of each role, by the ref of the
	// role.
	Capabilities map[string]governance.ResolvedCapabilities

	// CapabilityRecords holds the catalog records of each role, by the
	// identifier of its profile.
	CapabilityRecords map[string]CapabilityRecords

	// Observer, when set together with WorkspaceDir, enables the
	// empty-change guard: a work that left the workspace as it found it is
	// never approved. Nil keeps the verdict of the review alone.
	Observer WorkspaceObserver

	// LearningsSink receives the ## Aprendizajes section of the worker
	// output, when one is present. Nil keeps the old behavior: no
	// persistence, no failure.
	LearningsSink LearningsSink

	// LearningsSlug names the work item the learnings belong to, for the
	// provenance pointer pdd/active/<slug>/apply.md.
	LearningsSlug string

	// RequireReviewApproval, when true, pauses the flow after the implementer
	// finishes and waits for a human review decision before proceeding to reviewer lenses.
	RequireReviewApproval bool

	// ReviewDecision is the human decision when resuming from the checkpoint.
	// One of: "approve", "request_changes", "reject".
	ResumeLineage *orchestration.Lineage
	// ResumeLineageID continues worker execution from a saved lineage.
	ResumeLineageID string
	InputBaseSHA    string `json:"input_base_sha,omitempty"`
	InputBranch     string `json:"input_branch,omitempty"`
	ReviewWorktree  string
	ReviewJobID     string

	ReviewDecision string

	// ReviewFeedback is free-form feedback from the human reviewer.
	ReviewFeedback string

	// LiveWriter receives real-time output streams during worker and correction execution.
	LiveWriter io.Writer

	// RequiredCapabilities must be supported by the worker provider.
	RequiredCapabilities []string

	// WorkerFailover is the fallback strategy of the work step; nil is strict.
	WorkerFailover FailoverStrategy

	FallbackProviders []Provider

	// ModelContextWindows maps a model id to its context window, so the
	// delegated routes bound their replay by the model that runs each step
	// (ADR 0045 D5).
	ModelContextWindows map[string]int
}

// DelegatedRunResult is what a delegated run returns.
type DelegatedRunResult struct {
	InputQuestion sdomain.InputQuestion
	// Lineage is the lineage of the run, with every step sealed.
	Lineage *orchestration.Lineage

	// Receipt is the receipt of the run.
	Receipt orchestration.Receipt

	// TerminalState is where the run ended: approved, escalated or
	// invalidated.
	TerminalState sdomain.State

	// Output is what the worker produced, after the corrections.
	Output string

	// WorkStepID is the identifier of the step that did the work.
	WorkStepID string

	// TokensIn, TokensOut and CostUSD are what the whole delegation cost:
	// the work and the review that followed it.
	TokensIn  int
	TokensOut int
	CostUSD   float64

	// BudgetLines is the cap of the correction cycle that was in force.
	BudgetLines int

	// Corrections is the number of corrections the work took.
	Corrections int

	// ChangedLines is what the corrections cost, in changed lines.
	ChangedLines int

	// EscalationReason says why a run was escalated when the cause is not
	// in the findings of the review (EscalationEmptyChange). Empty otherwise.
	EscalationReason string

	// AwaitingReviewApproval indicates the run is paused waiting for human review.
	AwaitingReviewApproval bool
}

func verifyDelegatedPDDGates(ctx context.Context, workspaceDir, baseSHA string, policy *orchestration.PDDGatePolicy) error {
	if policy == nil {
		return nil
	}
	if policy.PlanningOnly {
		if err := verifyPlanningScope(ctx, workspaceDir, baseSHA, policy.DeclaredFiles); err != nil {
			return err
		}
	} else if err := verifyWorkspaceScopeGate(ctx, workspaceDir, policy.DeclaredFiles); err != nil {
		return err
	}
	return verifyWorkspaceDiffBudgetGate(ctx, workspaceDir, policy.StackedStrategy)
}

// RunDelegated runs a piece of delegated work: the worker does it, the
// reviewer reviews it, and the corrections are bounded by the budget.
//
// The run ends in one of three states: approved when the review finds
// nothing to fix, escalated when the review finds a critical problem or when
// the budget is exhausted, and invalidated when the run could not be sealed.
func (s *Service) RunDelegated(ctx context.Context, req DelegatedRunRequest) (*DelegatedRunResult, error) {
	if err := validateDelegatedRequest(req); err != nil {
		return nil, err
	}
	required, err := NormalizeRequiredCapabilities(req.RequiredCapabilities)
	if err != nil {
		return nil, fmt.Errorf("run_flow: %w", err)
	}
	ctx = withDelegatedRole(ctx, req.Worker.Profile.ID)
	lineage := req.ResumeLineage
	var resumeSession *orchestration.ProviderSession
	if lineageID := strings.TrimSpace(req.ResumeLineageID); lineageID != "" {
		var err error
		lineage, err = req.Sink.Load(ctx, lineageID)
		if err != nil {
			return nil, fmt.Errorf("run_flow: load lineage %q: %w", lineageID, err)
		}
		if lineage == nil {
			return nil, fmt.Errorf("run_flow: lineage %q not found", lineageID)
		}
		if lineage.State != sdomain.StateAwaitingReviewApproval && lineage.State != sdomain.StateNeedsInput {
			return nil, fmt.Errorf("run_flow: lineage %q cannot resume from state %q", lineageID, lineage.State)
		}
		resumeSession, err = delegatedWorkerSession(lineage, req.Worker.Profile)
		if err != nil {
			return nil, err
		}
	}

	budget := req.BudgetLines
	if budget == 0 {
		budget = sdomain.MaxCorrectionChangedLines
	}

	// A resume recovers the sealed budget and only tightens it (D1).
	req.ExecutionBudget = req.ExecutionBudget.MostRestrictive(lineage.ExecutionBudgetInForce())

	// The two roles are known by their own name inside the run, so the
	// worker and the reviewer do not share a reference when they happen to
	// run on the same runtime.
	providers := map[string]Provider{
		req.Worker.Ref:   req.WorkerProvider,
		req.Reviewer.Ref: req.ReviewerProvider,
	}

	// A resumed instance knows its own template name; the review resume does
	// not repeat it in the request, and the synthesized spec must still be
	// the one the lineage pinned.
	if lineage != nil && req.LineageName == "" {
		req.LineageName = lineage.FlowName
	}
	spec := delegatedFlowSpec(req)

	// WU7: Si el proyecto tiene guardrails declarados, agregar la lente de
	// invariantes adversariales al reviewer automáticamente, para que el
	// revisor verifique que el código no viola los contratos protegidos.
	if s.projectContext != nil {
		if text, err := s.projectContext.ProjectContext(ctx); err == nil && strings.TrimSpace(text) != "" {
			for i := range spec.Steps {
				if spec.Steps[i].Role == "reviewer" {
					hasInvariants := false
					for _, l := range spec.Steps[i].Lenses {
						if l == string(orchestration.LensAdversarialInvariants) {
							hasInvariants = true
							break
						}
					}
					if !hasInvariants {
						spec.Steps[i].Lenses = append(spec.Steps[i].Lenses, string(orchestration.LensAdversarialInvariants))
					}
				}
			}
		}
	}

	// The delegated identity (schema, name, version) is constant across runs,
	// so the hash of the synthesized content is what tells one template from
	// another (ADR 0043 D3). A legacy instance adopts its pin once here.
	if lineage != nil {
		if err := pinFlow(ctx, req.Sink, lineage, spec); err != nil {
			return nil, fmt.Errorf("run_flow: %w", err)
		}
	}

	flowProviders := append([]Provider{req.WorkerProvider, req.ReviewerProvider}, req.FallbackProviders...)
	runReq := RunFlowRequest{
		FlowSpec:              spec,
		Providers:             flowProviders,
		Sink:                  req.Sink,
		Task:                  req.Task,
		WorkspaceDir:          req.WorkspaceDir,
		StorePath:             req.StorePath,
		CorrectionBudgetLines: budget,
		LearningsSink:         req.LearningsSink,
		LearningsSlug:         req.LearningsSlug,
		capabilityRecords:     req.CapabilityRecords,
		LiveWriter:            req.LiveWriter,
		RequiredCapabilities:  required,
		ModelContextWindows:   req.ModelContextWindows,
		executionSeed:         req.ExecutionSeed,
	}

	runReq.recallTracker = newRecallTracker(s.retriever)
	stopRecallFlush := make(chan struct{})
	flushDone := make(chan struct{})
	if runReq.recallTracker != nil {
		go func() {
			defer close(flushDone)
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-stopRecallFlush:
					return
				case <-ticker.C:
					_ = runReq.recallTracker.flush(ctx)
				}
			}
		}()
	}
	defer func() {
		if runReq.recallTracker == nil {
			return
		}
		close(stopRecallFlush)
		<-flushDone
		if err := runReq.recallTracker.flush(context.WithoutCancel(ctx)); err != nil && req.Events != nil {
			req.Events.Emit(Event{LineageID: lineageIDOf(lineage), Step: "memory_recall_failed", State: lineageStateOf(lineage), Warning: "could not record memory access: " + err.Error(), Phase: EventPhaseEnd})
		}
	}()
	guard := req.Observer != nil && req.WorkspaceDir != ""
	var baseline, workStepID, workOutput string
	var stepsExecuted int
	resumingSession := strings.TrimSpace(req.ResumeLineageID) != ""
	resumingInput := !resumingSession && lineage != nil && lineage.State == sdomain.StateNeedsInput
	if lineage != nil && !resumingInput && !resumingSession {
		work := lineage.Last()
		for _, step := range slices.Backward(lineage.StepsList()) {
			if step.Kind != orchestration.StepKindLens {
				work = step
				break
			}
		}
		if lineage.State != sdomain.StateAwaitingReviewApproval || work == nil ||
			(work.Kind != orchestration.StepKind(req.Worker.Profile.ID) && work.Kind != orchestration.StepKindCorrection) {
			return nil, fmt.Errorf("run_flow: invalid delegated review checkpoint")
		}
		if err := work.Verify(); err != nil {
			return nil, err
		}
		if work.ReviewWorkspace != nil && !guard {
			return nil, fmt.Errorf("run_flow: cannot verify saved workspace without an observer")
		}
		if guard {
			if work.ReviewWorkspace == nil {
				return nil, fmt.Errorf("run_flow: checkpoint has no baseline evidence")
			}
			now, err := req.Observer.Observe(req.WorkspaceDir)
			if err != nil {
				return nil, err
			}
			if governance.HashString(now) != work.ReviewWorkspace.StateHash {
				return nil, fmt.Errorf("run_flow: workspace changed since review checkpoint")
			}
			baseline = work.ReviewWorkspace.Baseline
		}
		workStepID, workOutput = work.StepID, work.Output
		stepsExecuted = len(lineage.StepsList())
		lineage.RestoreReviewLenses(req.Lenses)
		lineage.ReviewPauseReason = ""
	} else {
		var err error
		if resumingInput {
			if req.ReviewJobID == "" || lineage.ReviewJobID != req.ReviewJobID || lineage.ReviewWorktree != req.ReviewWorktree {
				return nil, fmt.Errorf("input checkpoint does not belong to job")
			}
			last := lineage.Last()
			if last == nil || last.Verify() != nil {
				return nil, fmt.Errorf("invalid input checkpoint step")
			}
			if last.ReviewWorkspace != nil {
				if !guard {
					return nil, fmt.Errorf("missing checkpoint observer")
				}
				now, err := req.Observer.Observe(req.WorkspaceDir)
				if err != nil || governance.HashString(now) != last.ReviewWorkspace.StateHash {
					return nil, fmt.Errorf("workspace changed after input checkpoint")
				}
				baseline = last.ReviewWorkspace.Baseline
			}
			stepsExecuted = len(lineage.StepsList())
			lineage.RestoreReviewLenses(req.Lenses)
		} else if resumingSession {
			stepsExecuted = len(lineage.StepsList())
			lineage.RestoreReviewLenses(req.Lenses)
		} else {
			lineageID, err := orchestration.NewLineageID()
			if err != nil {
				return nil, fmt.Errorf("run_flow: generate lineage id: %w", err)
			}
			lineage = orchestration.NewLineage(lineageID, req.LineageName, req.Task)
			if _, err := lineage.PinFlow(*spec); err != nil {
				return nil, fmt.Errorf("run_flow: pin flow template: %w", err)
			}
			lineage.CorrectionBudgetLines = budget
			lineage.ExecutionBudget = req.ExecutionBudget
			lineage.PDDGatePolicy = req.PDDGatePolicy
			lineage.SQLitePlanSlug = req.SQLitePlanSlug
			lineage.InputBranch, lineage.InputBaseSHA = req.InputBranch, req.InputBaseSHA
			lineage.ReviewWorktree = req.ReviewWorktree
			lineage.ExecutionRunID = req.ExecutionRunID
			if req.FrozenTask != nil && req.FrozenConfig != nil {
				if err := lineage.Freeze(*req.FrozenTask, *req.FrozenConfig); err != nil {
					return nil, fmt.Errorf("run_flow: freeze the authorization: %w", err)
				}
			}
			lineage.RegisterLenses(req.Lenses)
			lineage.RegisterResolvedCapabilities(orderedCapabilities(req.Capabilities))
		}
		if err := lineage.Transition(sdomain.StateImplementing); err != nil {
			return nil, fmt.Errorf("run_flow: %w", err)
		}

		if guard && !resumingInput {
			if baseline, err = req.Observer.Observe(req.WorkspaceDir); err != nil {
				return s.failDelegated(ctx, runReq, lineage, 0, err, req.Events)
			}
		}
		workStepID, workOutput, err = s.runDelegatedWork(ctx, runReq, lineage, providers, req, baseline, resumeSession, &stepsExecuted)
		if err != nil {
			return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
		}
		if req.ReviewJobID != "" {
			question, parseErr := sdomain.ParseInputQuestion(workOutput)
			if parseErr != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, parseErr, req.Events)
			}
			if question != nil {
				if lineage.PDDGatePolicy != nil && lineage.PDDGatePolicy.PlanningOnly {
					if err := verifyDelegatedPDDGates(ctx, req.WorkspaceDir, lineage.InputBaseSHA, lineage.PDDGatePolicy); err != nil {
						return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
					}
				}
				lineage.InputBranch, lineage.InputBaseSHA = req.InputBranch, req.InputBaseSHA
				lineage.ReviewWorktree, lineage.ReviewJobID = req.ReviewWorktree, req.ReviewJobID
				if err := lineage.Transition(sdomain.StateNeedsInput); err != nil {
					return nil, err
				}
				if err := req.Sink.Save(ctx, lineage); err != nil {
					return nil, err
				}
				return &DelegatedRunResult{Lineage: lineage, WorkStepID: workStepID, Output: workOutput, TerminalState: lineage.State, InputQuestion: *question}, nil
			}
		}
		persistLearningsBestEffort(ctx, req.LearningsSink, req.LearningsSlug, workOutput, req.Events, lineage.ID, req.Worker.Profile.ID, string(lineage.State))
		emitEvent(req.Events, lineage.ID, req.Worker.Profile.ID, string(lineage.State), EventPhaseEnd)

		if req.RequireReviewApproval {
			if err := verifyDelegatedPDDGates(ctx, req.WorkspaceDir, lineage.InputBaseSHA, lineage.PDDGatePolicy); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			lineage.ReviewWorktree, lineage.ReviewJobID = req.ReviewWorktree, req.ReviewJobID
			lineage.BeginReviewCheckpoint()
			if err := lineage.Transition(sdomain.StateAwaitingReviewApproval); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			if err := req.Sink.Save(ctx, lineage); err != nil {
				return nil, err
			}
			return &DelegatedRunResult{
				Lineage: lineage, WorkStepID: workStepID, Output: workOutput,
				TerminalState: lineage.State, AwaitingReviewApproval: true,
			}, nil
		}
	}

	workPath, err := req.Materializer.Materialize(workStepID, workOutput)
	if err != nil {
		return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
	}

	// The review reads the work from the file when it has workspace reader tools;
	// when it lacks tools (HTTP REST providers), the work is injected inline into {{work}}.
	readsWorkspace := ProviderReadsWorkspace(req.ReviewerProvider)
	workVar := workPath
	if !readsWorkspace {
		workVar = workOutput
	}

	rc := renderContext{
		Task:          req.Task,
		lineage:       lineage,
		recallTracker: runReq.recallTracker,
		Vars: map[string]string{
			"work": workVar,
			"task": req.Task,
		},
	}
	parentStepID := lineage.Last().StepID
	reviewStep := spec.Steps[1]

	correctFirst := req.ReviewDecision == "request_changes"
	for {
		feedback := req.ReviewFeedback
		if feedback == "" {
			feedback = lineage.ReviewFeedback
		}
		if !correctFirst {
			if err := verifyDelegatedPDDGates(ctx, req.WorkspaceDir, lineage.InputBaseSHA, lineage.PDDGatePolicy); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			// The review sees what the worker really did to the workspace, not
			// only what it said it did.
			if guard || !readsWorkspace {
				if err := s.materializeChange(req, baseline, rc.Vars, workStepID, readsWorkspace); err != nil {
					return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
				}
			}
			if err := lineage.Transition(sdomain.StateReviewing); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			reviewerStepID, err := s.runDelegatedReviewer(ctx, runReq, lineage, providers, req.Capabilities,
				reviewStep, rc, parentStepID, &stepsExecuted, req.Events)
			if err != nil {
				var unavailable *reviewProviderUnavailable
				if errors.As(err, &unavailable) {
					// The review could not run: reopen the checkpoint as a
					// new revision so the human decides the retry instead of
					// reusing a spent approval.
					lineage.BeginReviewCheckpoint()
					if pauseErr := lineage.Transition(sdomain.StateAwaitingReviewApproval); pauseErr != nil {
						return s.failDelegated(ctx, runReq, lineage, stepsExecuted, pauseErr, req.Events)
					}
					lineage.ClearCurrentStep()
					lineage.ReviewPauseReason = err.Error()
					if req.ReviewJobID != "" {
						lineage.ReviewWorktree, lineage.ReviewJobID = req.ReviewWorktree, req.ReviewJobID
					}
					if saveErr := req.Sink.Save(ctx, lineage); saveErr != nil {
						return s.failDelegated(ctx, runReq, lineage, stepsExecuted, saveErr, req.Events)
					}
					emitEvent(req.Events, lineage.ID, "review", string(lineage.State), EventPhaseEnd)
					return &DelegatedRunResult{Lineage: lineage, WorkStepID: workStepID, Output: workOutput,
						TerminalState: lineage.State, AwaitingReviewApproval: true}, nil
				}
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			parentStepID = reviewerStepID

			switch decideTerminal(lineage) {
			case sdomain.StateApproved:
				next, reason := sdomain.StateApproved, ""
				if guard && (req.Worker.Profile.ID != "orchestrator" || lineage.PDDGatePolicy != nil) {
					now, oerr := req.Observer.Observe(req.WorkspaceDir)
					if oerr != nil {
						return s.failDelegated(ctx, runReq, lineage, stepsExecuted, oerr, req.Events)
					}
					if now == baseline {
						next, reason = sdomain.StateEscalated, EscalationEmptyChange
					}
				}
				if err := lineage.Transition(next); err != nil {
					return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
				}
				res, err := s.sealDelegated(ctx, runReq, lineage, stepsExecuted, workStepID, workOutput, req.Events)
				if res != nil {
					res.EscalationReason = reason
				}
				return res, err
			case sdomain.StateEscalated:
				if err := lineage.Transition(sdomain.StateEscalated); err != nil {
					return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
				}
				return s.sealDelegated(ctx, runReq, lineage, stepsExecuted, workStepID, workOutput, req.Events)
			}

			if err := lineage.Transition(sdomain.StateCorrectionRequired); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			feedback = aggregateReviewerFeedback(lineage)
		}

		if lineage.CorrectionChangedLines >= budget {
			if err := lineage.Transition(sdomain.StateEscalated); err != nil {
				return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
			}
			return s.sealDelegated(ctx, runReq, lineage, stepsExecuted, workStepID, workOutput, req.Events)
		}
		if err := lineage.Transition(sdomain.StateImplementing); err != nil {
			return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
		}
		emitEvent(req.Events, lineage.ID, string(orchestration.StepKindCorrection), string(lineage.State), EventPhaseStart)
		correctionStepID, err := s.runCorrection(ctx, runReq, lineage, providers, req.Capabilities,
			spec.Steps[0], rc, workOutput, parentStepID, &stepsExecuted, feedback, func() (*orchestration.ReviewWorkspace, error) {
				return observeReviewWorkspace(req.Observer, req.WorkspaceDir, baseline)
			})
		if err != nil {
			return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
		}
		emitEvent(req.Events, lineage.ID, string(orchestration.StepKindCorrection), string(lineage.State), EventPhaseEnd)

		correctFirst = false
		parentStepID = correctionStepID
		workStepID = correctionStepID
		workOutput = lineage.Last().Output
		workPath, err = req.Materializer.Materialize(correctionStepID, workOutput)
		if err != nil {
			return s.failDelegated(ctx, runReq, lineage, stepsExecuted, err, req.Events)
		}
		if readsWorkspace {
			rc.Vars["work"] = workPath
		} else {
			rc.Vars["work"] = workOutput
		}
	}
}

// runDelegatedWork runs the worker: the role does the work and the step is
// sealed.
func (s *Service) runDelegatedWork(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	delegated DelegatedRunRequest,
	baseline string,
	resumeSession *orchestration.ProviderSession,
	stepsExecuted *int,
) (string, string, error) {
	provider, ok := lookupProvider(providers, delegated.Worker.Ref)
	if !ok {
		return "", "", fmt.Errorf("delegate: provider_ref %q not registered", delegated.Worker.Ref)
	}
	ref := lookupProviderRef(req.FlowSpec, delegated.Worker.Ref)
	if ref == nil {
		return "", "", fmt.Errorf("delegate: provider_ref %q not in flow spec", delegated.Worker.Ref)
	}

	stepID, err := orchestration.NewStepID()
	if err != nil {
		return "", "", err
	}

	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, orchestration.StepKind(delegated.Worker.Profile.ID), "", startedAt)
	emitEvent(delegated.Events, lineage.ID, delegated.Worker.Profile.ID, string(lineage.State), EventPhaseStart)
	_ = req.Sink.Save(ctx, lineage)

	workPrompt := delegated.WorkPrompt
	if delegated.ReviewJobID != "" {
		workPrompt += "\nIf a human decision is required, return only PANDORX_NEEDS_INPUT followed by a JSON object with question, optional options (each with label and optional recommended), and optional multi_select."
	}
	rc := renderContext{Task: delegated.Task, lineage: lineage, recallTracker: req.recallTracker}
	memoryBlock := s.applyMemoryPreHook(ctx, req, &rc)
	if memoryBlock != "" {
		workPrompt = prependMemoryBlock(workPrompt, rc.RetrievedContext, memoryBlock)
	}
	if err := s.checkExecutionBudget(req, lineage, workPrompt); err != nil {
		return "", "", err
	}

	path, err := historyPath(req, provider, lineage, ref, resumeSession, projectHistory(lineage))
	if err != nil {
		return "", "", fmt.Errorf("delegate: resume session: %w", err)
	}
	providerReq := ProviderRequest{
		Provider:          ref.Provider,
		Model:             ref.Model,
		Prompt:            workPrompt,
		WorkspaceDir:      req.WorkspaceDir,
		Capabilities:      delegated.Capabilities[delegated.Worker.Ref],
		CapabilityRecords: capabilityRecords(req.capabilityRecords, delegated.Capabilities[delegated.Worker.Ref]),
		LiveWriter:        delegated.LiveWriter,
		SessionID:         path.SessionID,
		History:           path.History,
		HistoryDegraded:   path.Degraded,
	}
	strategy := delegated.WorkerFailover
	if strategy == nil {
		strategy = StrictFailoverStrategy{}
	}
	var failedAttempts []string
	resp, err := s.invokeProviderWithFailover(ctx, req, provider, ref, nil, providerReq, strategy, 3, &failedAttempts)
	if err != nil {
		return "", "", fmt.Errorf("delegate: the role %q failed: %w", delegated.Worker.Profile.ID, err)
	}
	if resp.StopReason != "" {
		return "", "", fmt.Errorf("delegate: the role %q stopped: %s", delegated.Worker.Profile.ID, resp.StopReason)
	}
	if resp.SessionID == "" && resumeSession != nil {
		resp.SessionID = resumeSession.ID
	}

	s.captureDecisionBestEffort(ctx, req, lineage.ID, string(stepID), resp.Output, false)

	parent := ""
	if last := lineage.Last(); last != nil {
		parent = last.StepID
	}
	sr := BuildStepRecord(lineage.ID, stepID, parent, *stepsExecuted,
		orchestration.StepKind(delegated.Worker.Profile.ID), "", ref,
		HashPrompt(workPrompt), resp, startedAt, nil)
	RecordOwnEstimate(sr, workPrompt, resp.Output)
	sr.FailedAttempts = failedAttempts
	if reporter, ok := strategy.(FailoverReporter); ok {
		sr.FallbackDecisions = reporter.Decisions()
	}
	sr.ReviewWorkspace, err = observeReviewWorkspace(delegated.Observer, delegated.WorkspaceDir, baseline)
	if err != nil {
		return "", "", err
	}

	if err := lineage.AppendStep(sr); err != nil {
		return "", "", fmt.Errorf("delegate: seal the step: %w", err)
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return "", "", fmt.Errorf("delegate: persist the lineage: %w", err)
	}
	return stepID, resp.Output, nil
}

// sealDelegated closes the lineage of a delegated run and seals its receipt.
func (s *Service) sealDelegated(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	stepsExecuted int,
	workStepID, output string,
	events EventSink,
) (*DelegatedRunResult, error) {
	// The cost of a delegation is the work and the review that followed it:
	// the review is part of what the delegation cost.
	var tokensIn, tokensOut int
	var costUSD float64
	for _, step := range lineage.StepsList() {
		tokensIn += step.TokensIn
		tokensOut += step.TokensOut
		costUSD += step.CostUSD
	}
	lineage.ClearCurrentStep()
	receipt, err := lineage.Finalize()
	if err != nil {
		return &DelegatedRunResult{
			Lineage:       lineage,
			TerminalState: lineage.State,
		}, err
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return &DelegatedRunResult{
			Lineage:       lineage,
			Receipt:       receipt,
			TerminalState: lineage.State,
		}, fmt.Errorf("run_flow: persist lineage: %w", err)
	}
	emitEvent(events, lineage.ID, "terminal", string(lineage.State), EventPhaseEnd)
	return &DelegatedRunResult{
		Lineage:       lineage,
		Receipt:       receipt,
		TerminalState: lineage.State,
		Output:        output,
		WorkStepID:    workStepID,
		Corrections:   lineage.CorrectionAttempts,
		ChangedLines:  lineage.CorrectionChangedLines,
		BudgetLines:   lineage.CorrectionBudgetLines,
		TokensIn:      tokensIn,
		TokensOut:     tokensOut,
		CostUSD:       costUSD,
	}, nil
}

func observeReviewWorkspace(observer WorkspaceObserver, dir, baseline string) (*orchestration.ReviewWorkspace, error) {
	if observer == nil || dir == "" {
		return nil, nil
	}
	state, err := observer.Observe(dir)
	if err != nil {
		return nil, err
	}
	return &orchestration.ReviewWorkspace{Baseline: baseline, StateHash: governance.HashString(state)}, nil
}

type reviewProviderUnavailable struct{ cause error }

func (e *reviewProviderUnavailable) Error() string { return e.cause.Error() }
func (e *reviewProviderUnavailable) Unwrap() error { return e.cause }

var providerHTTPUnavailable = regexp.MustCompile(`(?i)\bHTTP (?:500|502|503|504)\b`)

func reviewProviderFailure(err error, resp ProviderResponse) error {
	var networkError net.Error
	var status interface{ StatusCode() int }
	isTransientHTTP := errors.As(err, &status) &&
		(status.StatusCode() == http.StatusTooManyRequests || status.StatusCode() >= 500)
	if (&CascadeFailoverStrategy{}).IsQuotaExhausted(err, resp) ||
		isTransientHTTP || errors.Is(err, syscall.ECONNREFUSED) ||
		(errors.As(err, &networkError) && networkError.Timeout()) ||
		(err != nil && providerHTTPUnavailable.MatchString(err.Error())) ||
		providerHTTPUnavailable.MatchString(resp.StopReason) {
		if err == nil {
			err = fmt.Errorf("provider stop_reason=%q", resp.StopReason)
		}
		return &reviewProviderUnavailable{cause: err}
	}
	return err
}

// failDelegated closes the lineage of a delegated run that could not be
// sealed. An exhausted budget is escalated in every route, never done, and
// its event carries the result code the worker persists (D5).
func (s *Service) failDelegated(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	stepsExecuted int,
	cause error,
	events EventSink,
) (*DelegatedRunResult, error) {
	lineage.ClearCurrentStep()
	switch {
	case isBudgetExceeded(cause):
		sealBudgetExceeded(lineage)
	case lineage.State != sdomain.StateInvalidated:
		_ = lineage.Transition(sdomain.StateInvalidated)
	}
	receipt, _ := lineage.Finalize()
	_ = req.Sink.Save(ctx, lineage)
	event := Event{LineageID: lineage.ID, Step: "terminal", State: string(lineage.State), Phase: EventPhaseEnd}
	if isBudgetExceeded(cause) {
		event.ResultCode = sdomain.ExecutionBudgetExceededResultCode
	}
	if events != nil {
		events.Emit(event)
	}
	return &DelegatedRunResult{
		Lineage:       lineage,
		Receipt:       receipt,
		TerminalState: lineage.State,
	}, cause
}

// runDelegatedReviewer executes reviewer lenses for a delegated run, emitting
// an event after each lens step is sealed.
//
// The delegated path uses a direct provider call (no failover) and emits
// events through the provided EventSink.
func (s *Service) runDelegatedReviewer(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
	events EventSink,
) (string, error) {
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	provider, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		resp, err := provider.Complete(withDelegatedRole(ctx, "reviewer"), pr)
		return resp, nil, reviewProviderFailure(err, resp)
	}

	emitter := func(lineageID, lensName, state string, phase EventPhase) {
		emitEvent(events, lineageID, lensName, state, phase)
	}

	return s.runReviewerLenses(ctx, req, lineage, providers, capabilities, step, rc,
		parentStepID, stepsExecuted, invoker, emitter)
}

func emitEvent(sink EventSink, lineageID, step, state string, phase EventPhase) {
	if sink == nil {
		return
	}
	sink.Emit(Event{
		LineageID: lineageID,
		Step:      step,
		State:     state,
		Phase:     phase,
	})
}

func lineageIDOf(lineage *orchestration.Lineage) string {
	if lineage == nil {
		return ""
	}
	return lineage.ID
}

func lineageStateOf(lineage *orchestration.Lineage) string {
	if lineage == nil {
		return ""
	}
	return string(lineage.State)
}

// delegatedFlowVersion is the version of the synthesized delegated flow
// template. A change to its shape must publish a new version (ADR 0043 D2).
// v2 declares the execution budget the run is gated by (ADR 0046 D4).
const delegatedFlowVersion = "2"

// delegatedFlowSpec synthesizes the flow spec of a delegated run: the work
// and the review, with the two roles as their provider references.
//
// The spec is rebuilt from the request on every run because the lineage stores
// only the pin, never the template text (ADR 0043 D1/D3). A resumed instance
// therefore requires the caller to preserve the original request fields: a
// changed template is rejected as drift, never silently upgraded, and cannot
// be restored from the lineage.
func delegatedFlowSpec(req DelegatedRunRequest) *orchestration.FlowSpec {
	return &orchestration.FlowSpec{
		Schema:     orchestration.FlowSchemaV1,
		Version:    delegatedFlowVersion,
		Name:       req.LineageName,
		MaxTokens:  req.ExecutionBudget.MaxTokens,
		MaxCostUSD: req.ExecutionBudget.MaxCostUSD,
		MaxTurns:   req.ExecutionBudget.MaxTurns,
		Providers: []orchestration.ProviderRef{
			{Name: req.Worker.Ref, Provider: req.Worker.Profile.Provider, Model: req.Worker.Profile.Model},
			{Name: req.Reviewer.Ref, Provider: req.Reviewer.Profile.Provider, Model: req.Reviewer.Profile.Model},
		},
		Steps: []orchestration.StepSpec{
			{
				Name:           "work",
				Role:           "implementer",
				ProviderRef:    req.Worker.Ref,
				PromptTemplate: req.CorrectionPromptTemplate,
			},
			{
				Name:           "review",
				Role:           "reviewer",
				ProviderRef:    req.Reviewer.Ref,
				PromptTemplate: req.ReviewPromptTemplate,
				Lenses:         lensNames(req.Lenses),
			},
		},
	}
}

// validateDelegatedRequest runs the pre-flight checks of a delegated run.
func validateDelegatedRequest(req DelegatedRunRequest) error {
	if req.ResumeLineageID != "" && strings.TrimSpace(req.ResumeLineageID) == "" {
		return fmt.Errorf("run_flow: ResumeLineageID must not be empty")
	}
	if strings.TrimSpace(req.ResumeLineageID) != "" && (req.ResumeLineage != nil || req.ReviewDecision != "") {
		return fmt.Errorf("run_flow: ResumeLineageID cannot be combined with a review checkpoint")
	}
	if req.ResumeLineage == nil && req.ReviewDecision != "" {
		return fmt.Errorf("run_flow: ReviewDecision requires a review checkpoint")
	}
	if req.ResumeLineage != nil && req.ResumeLineage.State != sdomain.StateNeedsInput && req.ReviewDecision == "" {
		return fmt.Errorf("run_flow: resuming a review checkpoint requires ReviewDecision")
	}
	if req.ReviewDecision != "" && req.ReviewDecision != "approve" && req.ReviewDecision != "request_changes" && req.ReviewDecision != "reject" {
		return fmt.Errorf("run_flow: unsupported review decision %q", req.ReviewDecision)
	}
	if strings.TrimSpace(req.Task) == "" {
		return fmt.Errorf("run_flow: Task is required")
	}
	if req.Worker.Profile.ID == "" {
		return fmt.Errorf("run_flow: the worker role is required")
	}
	if req.Reviewer.Profile.ID == "" {
		return fmt.Errorf("run_flow: the reviewer role is required")
	}
	if req.Worker.Profile.ID == req.Reviewer.Profile.ID {
		return fmt.Errorf("run_flow: the role %q cannot review its own work", req.Worker.Profile.ID)
	}
	if len(req.Lenses) == 0 {
		return fmt.Errorf("run_flow: the review needs at least one lens")
	}
	if req.WorkerProvider == nil {
		return fmt.Errorf("run_flow: the worker needs a provider")
	}
	if req.ReviewerProvider == nil {
		return fmt.Errorf("run_flow: the reviewer needs a provider")
	}
	if err := ValidateRequiredCapabilities(req.WorkerProvider, req.RequiredCapabilities); err != nil {
		return fmt.Errorf("run_flow: %w", err)
	}
	if req.Sink == nil {
		return fmt.Errorf("run_flow: Sink is required")
	}
	if req.Materializer == nil {
		return fmt.Errorf("run_flow: Materializer is required")
	}
	return nil
}

// delegatedWorkerSession returns the verified session of the latest worker
// step. The owner is the lineage, and the provider/model pair is the worker
// role: a changed model is a typed error, never a resume by resemblance
// (ADR 0048 D4).
func delegatedWorkerSession(lineage *orchestration.Lineage, worker governance.AgentProfile) (*orchestration.ProviderSession, error) {
	steps := lineage.StepsList()
	for i := len(steps) - 1; i >= 0; i-- {
		step := steps[i]
		if step.Kind != orchestration.StepKind(worker.ID) && step.Kind != orchestration.StepKindCorrection {
			continue
		}
		stored := readProviderSession(step.ProviderSessionID, step.ProviderSession)
		if stored == nil {
			return nil, fmt.Errorf("run_flow: latest worker step in lineage %q has no provider session ID", lineage.ID)
		}
		if !stored.HasOwner() && stored.Provider == "" {
			// A step sealed before identity existed still names who ran it.
			stored = &orchestration.ProviderSession{ID: stored.ID, Provider: step.Provider, Model: step.Model}
		}
		if _, err := orchestration.ResolveProviderSession(
			orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: lineage.ID},
			orchestration.ProviderRef{Provider: worker.Provider, Model: worker.Model},
			stored, !lineage.State.Terminal() && !lineage.ProviderSessionClosed(stored.ID)); err != nil {
			return nil, err
		}
		return stored, nil
	}
	return nil, fmt.Errorf("run_flow: lineage %q has no prior step for worker role %q", lineage.ID, worker.ID)
}

// lensNames renders the lenses of the review as the flow spec carries them.
func lensNames(lenses []orchestration.Lens) []string {
	names := make([]string, 0, len(lenses))
	for _, lens := range lenses {
		names = append(names, string(lens))
	}
	return names
}

// orderedCapabilities lists the capabilities of the roles in a stable order,
// so the lineage records them the same way every time.
func orderedCapabilities(capabilities map[string]governance.ResolvedCapabilities) []governance.ResolvedCapabilities {
	refs := make([]string, 0, len(capabilities))
	for ref := range capabilities {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	ordered := make([]governance.ResolvedCapabilities, 0, len(refs))
	for _, ref := range refs {
		ordered = append(ordered, capabilities[ref])
	}
	return ordered
}

// materializeChange writes the list of files the work changed where the
// lenses can read it, and points the variable "change" at it (or inlines it).
func (s *Service) materializeChange(req DelegatedRunRequest, baseline string, vars map[string]string, stepID string, readsWorkspace bool) error {
	listing := "(no file changed in the workspace)"
	if req.Observer != nil && req.WorkspaceDir != "" {
		now, err := req.Observer.Observe(req.WorkspaceDir)
		if err != nil {
			return err
		}
		change := DescribeChange(baseline, now)
		if change != "" {
			listing = change
		}
	}

	if !readsWorkspace {
		vars["change"] = listing
		return nil
	}

	path, err := req.Materializer.Materialize("change-"+stepID, listing+"\n")
	if err != nil {
		return err
	}
	vars["change"] = path
	return nil
}
