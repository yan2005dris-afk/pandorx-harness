// Package run_flow is the facade for the "execute a multi-role flow with
// bounded review" use case. It walks the FlowSpec step by step, drives the
// providers, seals StepRecords, transitions the lineage state machine, and
// finalizes a Pandorx-native Receipt.
//
// Ports are declared in run_flow.port.go; concrete adapters live under
// internal/orchestration/adapters.
package run_flow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/gates"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Service is the facade. It is stateless; safe for concurrent use as long
// as the LineageSink and Providers in RunFlowRequest are.
type Service struct {
	projectContext   ProjectContextProvider
	workLog          WorkLogRecorder
	retriever        ContextRetriever
	decisionRecorder DecisionRecorder
	approvals        refinement.Ledger
	projector        *refinement.Projector
}

// ErrPlanIncoherente is returned by runImplementer / runCorrection when the
// Implementer reports that the approved plan is incoherent or unrealizable.
// The caller must transition the lineage back to planning instead of
// continuing to implementation or review.
var ErrPlanIncoherente = errors.New("run_flow: implementer reported plan incoherent; returning to planning")

// ErrScopeViolation is returned by the scope gate when the workspace touches
// files not authorized in Section 7 of the plan. It wraps the
// *gates.ScopeViolationError so the fail-closed path surfaces the
// unauthorized files.
type ErrScopeViolation struct {
	Cause error
}

func (e *ErrScopeViolation) Error() string {
	return "run_flow: scope gate violation: " + e.Cause.Error()
}

func (e *ErrScopeViolation) Unwrap() error { return e.Cause }

// ErrDiffBudgetExceeded is returned by the diff budget gate when the authored
// change exceeds the line budget without a declared stacked strategy. It wraps
// the *gates.DiffBudgetExceededError so the fail-closed path surfaces
// the measured line count.
type ErrDiffBudgetExceeded struct {
	Cause error
}

func (e *ErrDiffBudgetExceeded) Error() string {
	return "run_flow: diff budget gate: " + e.Cause.Error()
}

func (e *ErrDiffBudgetExceeded) Unwrap() error { return e.Cause }

// latestPlanOutput returns the output of the last lineage step whose Kind is
// StepKindPlanner, falling back to StepKindOrchestrator. It is the plan
// content the scope and diff-budget gates evaluate against Section 7.
func latestPlanOutput(lineage *orchestration.Lineage) string {
	if step := latestPlanStep(lineage); step != nil {
		return step.Output
	}
	return ""
}

func latestPlanStep(lineage *orchestration.Lineage) *orchestration.StepRecord {
	var orchestrator *orchestration.StepRecord
	for i := len(lineage.Steps) - 1; i >= 0; i-- {
		step := lineage.Steps[i]
		switch step.Kind {
		case orchestration.StepKindPlanner:
			return step
		case orchestration.StepKindOrchestrator:
			if orchestrator == nil {
				orchestrator = step
			}
		}
	}
	return orchestrator
}

// verifyScopeGate runs the scope gate against the workspace diff and the
// plan's Section 7 declaration. It is skipped when there is no plan output
// or Section 7 declares nothing. Gate errors are never swallowed.
//
// Like the diff budget gate, the scope gate only measures a workspace the
// caller declared explicitly. With no WorkspaceDir there is no repository the
// flow was scoped to, so falling back to the process working directory would
// compare the plan's declaration against an unrelated repository.
func (s *Service) verifyScopeGate(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) error {
	if strings.TrimSpace(req.WorkspaceDir) == "" {
		return nil
	}
	planContent := latestPlanOutput(lineage)
	if strings.TrimSpace(planContent) == "" {
		return nil
	}
	declared := gates.ExtractDeclaredFiles(planContent)
	if len(declared) == 0 {
		return nil
	}
	return verifyWorkspaceScopeGate(ctx, req.WorkspaceDir, declared)
}

func verifyWorkspaceScopeGate(ctx context.Context, workspaceDir string, declared []string) error {
	if strings.TrimSpace(workspaceDir) == "" || len(declared) == 0 {
		return nil
	}
	modified, err := GitDiffFiles(ctx, workspaceDir)
	if err != nil {
		return err
	}
	if err := gates.VerifyFileBoundaries(declared, modified); err != nil {
		return &ErrScopeViolation{Cause: err}
	}
	return nil
}

// verifyDiffBudgetGate runs the diff budget gate before the reviewer step.
// It measures authored lines from git (never from LLM text) and fails closed
// when over budget without a declared stacked strategy. If the plan output is
// empty it uses budget 400 with no stacked strategy.
//
// The gate only measures a workspace the caller declared explicitly. When
// WorkspaceDir is empty there is no repository the flow was scoped to, and
// falling back to the process working directory would measure an unrelated
// repository (the harness repo itself, when the flow runs in-process). In that
// case the gate has nothing to measure and the step proceeds.
func (s *Service) verifyDiffBudgetGate(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) error {
	if strings.TrimSpace(req.WorkspaceDir) == "" {
		return nil
	}
	planContent := latestPlanOutput(lineage)
	hasStacked := false
	if strings.TrimSpace(planContent) != "" {
		hasStacked = gates.StackedStrategyFromPlan(planContent)
	}
	return verifyWorkspaceDiffBudgetGate(ctx, req.WorkspaceDir, hasStacked)
}

func verifyWorkspaceDiffBudgetGate(ctx context.Context, workspaceDir string, hasStacked bool) error {
	if strings.TrimSpace(workspaceDir) == "" {
		return nil
	}
	maxBudget := gates.DefaultMaxDiffBudget
	authored, err := gates.AuthoredChangedLines(ctx, workspaceDir)
	if err != nil {
		return err
	}
	if err := gates.VerifyDiffBudget(authored, maxBudget, hasStacked); err != nil {
		return &ErrDiffBudgetExceeded{Cause: err}
	}
	return nil
}

// applyMDOrSynthesize returns resp unchanged when it already carries all the
// required apply.md sections. When sections are missing, it synthesizes the
// canonical apply.md from the git diff and the plan content, preserves the
// real implementer output inside the synthesized document, appends a visible
// "## Harness fallback" marker explaining why the apply.md was synthesized,
// and returns the augmented resp so the flow can continue instead of
// failing closed. The correction step uses the same helper.
func applyMDOrSynthesize(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage, resp ProviderResponse) ProviderResponse {
	missing := validateApplyMDSections(resp.Output)
	if len(missing) == 0 {
		return resp
	}
	modified, gitErr := GitDiffFiles(ctx, req.WorkspaceDir)
	planContent := latestPlanOutput(lineage)
	synthesized := SynthesizeApplyMD(ApplySynthesisInput{
		Task:                 req.Task,
		PlanContent:          planContent,
		ModifiedFiles:        modified,
		TestRecords:          nil,
		RawImplementerOutput: resp.Output,
	})
	var b strings.Builder
	b.WriteString(synthesized)
	b.WriteString("\n## Salida original del Implementer\n")
	b.WriteString(resp.Output)
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("## Harness fallback\nThe apply.md was synthesized by the harness because the implementer output was missing required sections: %s.\n", strings.Join(missing, ", ")))
	if gitErr != nil {
		b.WriteString(fmt.Sprintf("git status could not be read: %v.\n", gitErr))
	}
	resp.Output = b.String()
	return resp
}

// Run resumes a checkpointed flow when ReviewDecision is provided.
// This is called at the start of Run after initial validation.
func (s *Service) resumeReviewCheckpoint(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) error {
	if req.ReviewDecision == "" {
		return nil // no resume decision, continue normally
	}
	lineage.RecordReviewFeedback(req.ReviewFeedback)
	switch req.ReviewDecision {
	case "approve":
		// Transition from awaiting_review_approval to reviewing
		if err := lineage.Transition(sdomain.StateReviewing); err != nil {
			return err
		}
	case "request_changes":
		// Transition from awaiting_review_approval back to implementing
		// with feedback for correction
		if err := lineage.Transition(sdomain.StateImplementing); err != nil {
			return err
		}
		// Store the review feedback so the implementer can use it
		// (the implementer prompt will include {{reviewer_feedback}})
	case "reject":
		// Transition from awaiting_review_approval to invalidated or escalated
		if err := lineage.Transition(sdomain.StateInvalidated); err != nil {
			return err
		}
	default:
		return fmt.Errorf("run_flow: invalid review decision %q", req.ReviewDecision)
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return fmt.Errorf("run_flow: persist review decision: %w", err)
	}
	return nil
}

// NewService returns a Service with the v0.1 defaults.
func NewService() *Service { return &Service{} }

// WithProjectContext wires the provider of the project context.
//
// The orchestrator receives the context in its first turn, so the agent
// knows the architectural decisions of the project before it plans instead
// of discovering them by asking. The provider is optional: without it a
// flow behaves exactly as it did before.
func (s *Service) WithProjectContext(provider ProjectContextProvider) *Service {
	s.projectContext = provider
	return s
}

// WithWorkLogRecorder wires the recorder of the project work log.
//
// Every finished run leaves a record of what was worked on, so a later
// session sees the history of the project without having to read the
// lineages. The recorder is optional: without it a flow records nothing.
func (s *Service) WithWorkLogRecorder(recorder WorkLogRecorder) *Service {
	s.workLog = recorder
	return s
}

// WithContextRetriever wires the retriever of project memory and lineages.
//
// The Planner receives retrieved context deterministically to inform its
// plan. The retriever is optional: without it a flow behaves exactly as before.
func (s *Service) WithContextRetriever(retriever ContextRetriever) *Service {
	s.retriever = retriever
	return s
}

// WithDecisionRecorder wires the recorder of automatically captured
// architectural decisions (issue #272, S2).
//
// Every successfully produced plan or apply output with a declared decision
// is handed to the recorder with a canonical source_url. The recorder is
// optional: without it the post-hook falls back to the WorkLogRecorder when
// present, and a recorder that fails never fails the run — decisions are
// enrichment, not a condition of the flow.
func (s *Service) WithDecisionRecorder(recorder DecisionRecorder) *Service {
	s.decisionRecorder = recorder
	return s
}

// WithApprovalLedger wires the durable refinement approval ledger. Without
// it the checkpoints keep their pre-ledger behaviour: a decision is persisted
// in the lineage and a replay is refused by the state machine.
func (s *Service) WithApprovalLedger(ledger refinement.Ledger) *Service {
	s.approvals = ledger
	return s
}

// WithProjector wires the task-revision projection of an applied approval.
// Without it the approval is closed in the ledger with no task revision, as
// before the projection existed (ADR 0039 D5).
func (s *Service) WithProjector(projector *refinement.Projector) *Service {
	s.projector = projector
	return s
}

// recordWork leaves a record of the run in the work log of the project.
//
// Every entry uses the vocabulary of the pandorx.work_log_entry/v1 contract:
// the lineage state is mapped onto a work status instead of being copied
// verbatim, and the cost summary is a note. A recorder that fails does not
// fail the run -the work was done- but the rejection is never silent: it is
// reported as a warning.
func (s *Service) recordWork(ctx context.Context, req RunFlowRequest, state sdomain.State, counters orchestration.Counters) {
	if s.workLog == nil {
		return
	}
	body := ""
	if last := req.Task; last != "" {
		body = last
	}
	if err := s.workLog.RecordWork(ctx, string(project.WorkKindTask), req.Task, body, string(workLogStatus(state)), nil); err != nil {
		warnWorkLogEntry("task", err)
	}

	// Record orchestrator cost summary when there is data. It is a note:
	// it keeps the numbers for a later session, without an action attached.
	if counters.OrchestratorTokensIn > 0 || counters.OrchestratorTokensOut > 0 || counters.OrchestratorCostUSD > 0 {
		costBody := fmt.Sprintf(
			"orchestrator_tokens_in=%d orchestrator_tokens_out=%d orchestrator_cost_usd=%.6f",
			counters.OrchestratorTokensIn, counters.OrchestratorTokensOut, counters.OrchestratorCostUSD,
		)
		if err := s.workLog.RecordWork(ctx, string(project.WorkKindNote), "Orchestrator cost summary", costBody, string(project.WorkStatusDone), nil); err != nil {
			warnWorkLogEntry("orchestrator cost", err)
		}
	}
}

// workLogStatus maps the state a run finished in onto the status vocabulary
// of the work-log contract. The lineage state says where the run stopped;
// the work status says whether the work is still open, so one is not copied
// into the other.
//
// The terminal states stay visible: approved is done, and escalated or
// invalidated are blocked because the v1 vocabulary has no failed status and
// claiming success would be worse. A checkpoint waiting for a human is
// blocked too; only a run that has not started is open.
func workLogStatus(state sdomain.State) project.WorkStatus {
	switch state {
	case sdomain.StateApproved:
		return project.WorkStatusDone
	case sdomain.StatePlanning:
		return project.WorkStatusOpen
	case sdomain.StateAwaitingPlanApproval, sdomain.StateAwaitingReviewApproval,
		sdomain.StateNeedsInput, sdomain.StateEscalated, sdomain.StateInvalidated:
		return project.WorkStatusBlocked
	default:
		return project.WorkStatusInProgress
	}
}

// warnWorkLogEntry reports a rejected work-log entry without failing the run.
func warnWorkLogEntry(entry string, err error) {
	fmt.Fprintf(os.Stderr, "warning: work log: the %s entry was rejected: %v\n", entry, err)
}

// projectContextText returns the context of the project, or an empty string
// when there is none.
//
// A provider that fails does not fail the flow. The context is an
// enrichment, and the agent asking the human is the fallback the whole
// design has: a profile that cannot be read is not a reason to stop the
// work.
func (s *Service) projectContextText(ctx context.Context) string {
	if s.projectContext == nil {
		return ""
	}
	text, err := s.projectContext.ProjectContext(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// retrievedContextText returns retrieved relevant context for query, or an
// empty string when there is none or retrieval failed.
func (s *Service) retrievedContextText(ctx context.Context, query string) string {
	if s.retriever == nil || strings.TrimSpace(query) == "" {
		return ""
	}
	text, err := s.retriever.RetrieveContext(ctx, query)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// MemoryHookHeader is the canonical marker that introduces automatically
// retrieved project memory in a prompt (issue #272, S1). The header is
// language-stable on purpose: small or free models read it as the signal
// that what follows is prior project decisions and learnings, not a new
// instruction.
const MemoryHookHeader = "[Contexto recordado del proyecto]:"

// FormatRetrievedContext renders raw retrieved memory as the canonical
// "[Contexto recordado del proyecto]:" block. An empty input renders as an
// empty string, so prompts without memory stay byte-identical to the flow
// alone.
func FormatRetrievedContext(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return MemoryHookHeader + "\n" + trimmed
}

// retrievedContextBlock builds the block prepended to a prompt when its
// template does not reference {{retrieved_context}}. It keeps the legacy
// "## Retrieved context" sub-heading so consumers that already look for it
// keep working, and leads with MemoryHookHeader so the #272 contract
// (a "[Contexto recordado del proyecto]:" block) holds on every role.
func retrievedContextBlock(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return MemoryHookHeader + "\n## Retrieved context (project memory and previous lineages)\n" + trimmed
}

// memoryQueryForStep builds the deterministic retrieval query for a step. The
// task keywords drive BM25 scoring; when the human asked for changes, the
// feedback is appended so the revision retrieves memory relevant to what the
// human asked to change.
func memoryQueryForStep(req RunFlowRequest) string {
	query := strings.TrimSpace(req.Task)
	if req.PlanDecision == "request_changes" && strings.TrimSpace(req.PlanFeedback) != "" {
		query = strings.TrimSpace(query + " " + req.PlanFeedback)
	}
	return query
}

// applyMemoryPreHook runs the automatic pre-hook (issue #272, S1): it queries
// the configured ContextRetriever with the task keywords, stores the raw text
// on rc.RetrievedContext (so {{retrieved_context}} renders), and returns the
// block to prepend when the template never referenced the variable. A missing
// or failing retriever returns "" and leaves rc untouched: memory is
// enrichment, never a fatal branch.
func (s *Service) applyMemoryPreHook(ctx context.Context, req RunFlowRequest, rc *renderContext) string {
	if rc == nil {
		return ""
	}
	if detailed, ok := s.retriever.(RecallContextProvider); ok {
		result, err := detailed.RecallContext(ctx, memoryQueryForStep(req), DefaultRecallTokenBudget)
		if err != nil {
			reason := err.Error()
			if rc.lineage != nil {
				rc.lineage.RecordMemoryRecallFailure(reason)
			}
			return "## Aviso de memoria\nLa memoria del proyecto no está disponible: " + reason
		}
		rc.recallTracker.add(result.Used)
		rc.MemoryBudgets = result.Budgets
		if rc.lineage != nil {
			if len(result.Used) > 0 {
				used := make([]orchestration.MemoryRecall, 0, len(result.Used))
				for _, item := range result.Used {
					used = append(used, orchestration.MemoryRecall{ID: item.ID, Score: item.Score})
				}
				rc.lineage.RecordMemoryRecall(used)
			}
			if result.Notice != "" {
				rc.lineage.RecordMemoryRecallFailure(result.Notice)
			}
		}
		contextText := strings.TrimSpace(result.Context)
		if result.Notice != "" {
			warning := "## Aviso de memoria\n" + strings.TrimSpace(result.Notice)
			if contextText != "" {
				contextText += "\n\n"
			}
			contextText += warning
		}
		if contextText == "" {
			rc.RetrievedContext = ""
			return ""
		}
		rc.RetrievedContext = contextText
		return retrievedContextBlock(contextText)
	}
	retrieved := s.retrievedContextText(ctx, memoryQueryForStep(req))
	if retrieved == "" {
		rc.RetrievedContext = ""
		return ""
	}
	rc.RetrievedContext = retrieved
	return retrievedContextBlock(retrieved)
}

// prependMemoryBlock prepends the pre-hook block unless the rendered prompt
// already carries the retrieved text (the template used {{retrieved_context}})
// — in that case prepending would duplicate the memory.
func prependMemoryBlock(prompt, retrievedRaw, block string) string {
	if strings.TrimSpace(retrievedRaw) == "" || block == "" {
		return prompt
	}
	if strings.Contains(prompt, strings.TrimSpace(retrievedRaw)) {
		return prompt
	}
	return block + "\n\n" + prompt
}

// decisionSectionTitles are the headings (case-insensitive, without the "##"
// prefix) whose body is treated as declared architectural decisions.
var decisionSectionTitles = map[string]bool{
	"decisiones":                 true,
	"decisiones arquitectónicas": true,
	"decisiones arquitectonicas": true,
	"decision":                   true,
	"decisions":                  true,
	"architectural decisions":    true,
	"architecural decisions":     true,
	"decisiones operativas":      true,
	"operational conventions":    true,
}

// decisionLineRe matches an inline "Decisión: <text>" / "Decision: <text>"
// marker anywhere on a line.
var decisionLineRe = regexp.MustCompile(`(?i)(?:decisi[oó]n|decision)\s*:\s*(.+)$`)

// ExtractDecisionFromOutput extracts the first declared architectural decision
// from a completed plan or apply output, returning its title, full body and
// whether one was found. It recognises (in order) a "## Decisiones" style
// section and inline "Decisión: ..." / "Decision: ..." markers. The title is
// the first meaningful line, trimmed and capped, so recorders get a short
// searchable summary while the body keeps the full declared text.
func ExtractDecisionFromOutput(output string) (title, body string, ok bool) {
	lines := strings.Split(output, "\n")
	var collecting bool
	var section []string
	var inline []string
	var inlineTitle string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			header := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "## "), ":"))
			if decisionSectionTitles[strings.ToLower(header)] {
				collecting = true
				continue
			}
			if collecting {
				break
			}
		}
		if collecting {
			section = append(section, line)
			continue
		}
		if m := decisionLineRe.FindStringSubmatch(line); len(m) == 2 {
			in := strings.TrimSpace(m[1])
			if in == "" {
				continue
			}
			if inlineTitle == "" {
				inlineTitle = in
			}
			inline = append(inline, strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
		}
	}
	sectionBody := strings.TrimSpace(strings.Join(section, "\n"))
	if sectionBody != "" {
		title = firstDecisionTitle(sectionBody, "Decision from completed step")
		return title, sectionBody, true
	}
	if len(inline) > 0 {
		body = strings.TrimSpace(strings.Join(inline, "\n"))
		// The inline marker already gives the title (the text after the
		// colon); deriving it from the body would keep the "Decisión:"
		// prefix in the searchable title.
		title = inlineTitle
		if len(title) > 120 {
			title = strings.TrimSpace(title[:120])
		}
		if title == "" {
			title = firstDecisionTitle(body, "Decision from completed step")
		}
		return title, body, true
	}
	return "", "", false
}

// firstDecisionTitle derives a short searchable title from a decision body.
func firstDecisionTitle(body, fallback string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimSpace(strings.TrimPrefix(t, "- "))
		t = strings.TrimSpace(strings.TrimPrefix(t, "* "))
		t = strings.Trim(t, "# ")
		t = strings.Trim(t, "*")
		if t == "" {
			continue
		}
		if len(t) > 120 {
			t = strings.TrimSpace(t[:120])
		}
		return t
	}
	return fallback
}

// canonicalDecisionSourceURL builds the canonical source_url a DecisionRecorder
// stores beside the decision (issue #272, S2): the work item's plan/apply
// artifact when a slug names the work item, otherwise the lineage and step
// that produced it.
//
// S1 (deterministic-hook-governance): when a LearningsSlug is present, the
// function first checks the canonical PDD columns before falling back to a
// legacy document in pdd/active/.
func canonicalDecisionSourceURL(req RunFlowRequest, lineageID, stepName string, isPlan bool) string {
	if slug := strings.TrimSpace(req.LearningsSlug); slug != "" {
		// S1: resolve living document first, then fall back to legacy path.
		if living := resolveLivingDocument(req.WorkspaceDir, slug); living != "" {
			return living
		}
		artifact := "apply.md"
		if isPlan {
			artifact = "plan.md"
		}
		return fmt.Sprintf("pdd/active/%s/%s", slug, artifact)
	}
	if lineageID != "" && strings.TrimSpace(stepName) != "" {
		return fmt.Sprintf("lineage:%s/step:%s", lineageID, strings.TrimSpace(stepName))
	}
	if lineageID != "" {
		return fmt.Sprintf("lineage:%s", lineageID)
	}
	return "run_flow:task"
}

// resolveLivingDocument returns the relative path of the first living
// document that exists for the given slug, checking canonical PDD columns
// before the legacy pdd/active/ location:
//
//	pdd/plan/<slug>.md
//	pdd/progress/<slug>.md
//	pdd/review/<slug>.md
//	pdd/archive/<slug>.md
//	pdd/active/<slug>.md (legacy fallback)
//
// It returns an empty string when no living document is found or when
// workspaceDir is empty (no workspace to resolve against).
func resolveLivingDocument(workspaceDir, slug string) string {
	if strings.TrimSpace(workspaceDir) == "" {
		return ""
	}
	for _, rel := range []string{
		"pdd/plan/" + slug + ".md",
		"pdd/progress/" + slug + ".md",
		"pdd/review/" + slug + ".md",
		"pdd/archive/" + slug + ".md",
		"pdd/active/" + slug + ".md",
	} {
		full := filepath.Join(workspaceDir, rel)
		if _, err := os.Stat(full); err == nil {
			return rel
		}
	}
	return ""
}

// captureDecisionBestEffort runs the automatic post-hook (issue #272, S2): it
// extracts the declared decision from a successfully produced plan or apply
// output and persists it via the DecisionRecorder, falling back to the
// WorkLogRecorder when no dedicated recorder is wired. A recorder that fails
// never fails the run.
func (s *Service) captureDecisionBestEffort(ctx context.Context, req RunFlowRequest, lineageID, stepName, output string, isPlan bool) {
	if strings.TrimSpace(output) == "" {
		return
	}
	title, body, ok := ExtractDecisionFromOutput(output)
	if !ok {
		return
	}
	sourceURL := canonicalDecisionSourceURL(req, lineageID, stepName, isPlan)
	if s.decisionRecorder != nil {
		_ = s.decisionRecorder.RecordDecision(ctx, "decision", title, body, sourceURL)
		return
	}
	if s.workLog != nil {
		if err := s.workLog.RecordWork(ctx, string(project.WorkKindDecision), title, body, string(project.WorkStatusDone), nil); err != nil {
			warnWorkLogEntry("decision", err)
		}
	}
}

// pinFlow keeps the template pin of an instance write-once: it verifies the
// loaded spec against the pin, and persists the one-time adoption of a legacy
// instance before anything runs (ADR 0043 D3/D4).
func pinFlow(ctx context.Context, sink LineageSink, lineage *orchestration.Lineage, spec *orchestration.FlowSpec) error {
	adopted, err := lineage.PinFlow(*spec)
	if err != nil {
		return err
	}
	if !adopted {
		return nil
	}
	if err := sink.Save(ctx, lineage); err != nil {
		return fmt.Errorf("persist flow pin: %w", err)
	}
	return nil
}

// Run starts or continues a flow. PDD flows return a persisted pending-plan
// result before implementation; other completed flows return a terminal receipt.
func (s *Service) Run(ctx context.Context, req RunFlowRequest) (*RunFlowResult, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}
	required, err := NormalizeRequiredCapabilities(req.RequiredCapabilities)
	if err != nil {
		return nil, fmt.Errorf("run_flow: %w", err)
	}
	req.RequiredCapabilities = required
	if req.LineageID == "" && (req.PlanDecision != "" || req.ReviewDecision != "") {
		return nil, fmt.Errorf("run_flow: a decision requires LineageID")
	}
	if req.LineageID != "" && req.PlanDecision == "" && req.ReviewDecision == "" {
		return nil, fmt.Errorf("run_flow: resuming a checkpoint requires PlanDecision or ReviewDecision")
	}

	budget := req.CorrectionBudgetLines
	if budget == 0 {
		budget = sdomain.MaxCorrectionChangedLines
	}

	providerIndex, err := buildProviderIndex(req.Providers)
	if err != nil {
		return nil, err
	}
	resolved, err := resolveProfiles(ctx, req)
	if err != nil {
		return nil, err
	}
	req.capabilityRecords = resolved.records

	if req.LineageID == "" {
		intent := req.IntentText
		if intent == "" {
			intent = req.Task
		}
		reason, clarify := PlanningIntent(req.WorkspaceDir, intent)
		if clarify {
			return &RunFlowResult{PlanningReason: reason, PlanningQuestion: PlanningClarification}, nil
		}
		if reason != "" {
			return s.runInitialDesign(ctx, req, nil, reason, providerIndex, resolved)
		}
	}

	var lineage *orchestration.Lineage
	resuming := req.LineageID != ""
	if resuming {
		lineage, err = req.Sink.Load(ctx, req.LineageID)
		if err != nil {
			return nil, fmt.Errorf("run_flow: load checkpoint: %w", err)
		}
		if lineage == nil {
			return nil, fmt.Errorf("run_flow: lineage %q not found", req.LineageID)
		}
		if lineage.Task != req.Task {
			return nil, fmt.Errorf("run_flow: checkpoint does not match flow and task")
		}
		// The instance keeps the template it started with (ADR 0043 D3). A
		// legacy instance adopts its pin once, on this first resume, and the
		// adoption is persisted before anything runs (D4).
		if err := pinFlow(ctx, req.Sink, lineage, req.FlowSpec); err != nil {
			return nil, fmt.Errorf("run_flow: %w", err)
		}
		if lineage.PDDGatePolicy != nil && lineage.PDDGatePolicy.PlanningOnly {
			return s.runInitialDesign(ctx, req, lineage, "", providerIndex, resolved)
		}
		if req.PlanDecision != "" {
			if replay, result, err := s.resolveRecordedPlanApproval(ctx, req, lineage); err != nil {
				return nil, err
			} else if replay {
				return result, nil
			}
			if lineage.State != sdomain.StateAwaitingPlanApproval {
				return nil, fmt.Errorf("run_flow: lineage %q is not awaiting plan approval", req.LineageID)
			}
			if len(lineage.PlanRevisions) == 0 || req.PlanRevision != len(lineage.PlanRevisions) {
				return nil, fmt.Errorf("run_flow: plan revision %d is not current", req.PlanRevision)
			}
			if err := validatePlanCheckpoint(lineage); err != nil {
				return nil, err
			}
			if _, ok := plannerStep(req.FlowSpec); !ok {
				return nil, fmt.Errorf("run_flow: checkpoint flow has no Planner step")
			}
		} else if req.ReviewDecision != "" {
			if replay, result, err := s.resolveRecordedReviewApproval(ctx, req, lineage); err != nil {
				return nil, err
			} else if replay {
				return result, nil
			}
			if lineage.State != sdomain.StateAwaitingReviewApproval {
				return nil, fmt.Errorf("run_flow: lineage %q is not awaiting review approval", req.LineageID)
			}
		}
		if !req.DirectFulfillment && len(lineage.SelectedLenses()) == 0 {
			lineage.RegisterLenses(req.FlowSpec.ResolvedLenses())
		}
	} else {
		lineageID, idErr := orchestration.NewLineageID()
		if idErr != nil {
			return nil, fmt.Errorf("run_flow: generate lineage id: %w", idErr)
		}
		lineage = orchestration.NewLineage(lineageID, req.FlowSpec.Name, req.Task)
		if _, err := lineage.PinFlow(*req.FlowSpec); err != nil {
			return nil, fmt.Errorf("run_flow: pin flow template: %w", err)
		}
		lineage.ChatSessionID = req.ChatSessionID
		lineage.CorrectionBudgetLines = budget
		if !req.DirectFulfillment {
			lineage.RegisterLenses(req.FlowSpec.ResolvedLenses())
		}
		lineage.RegisterResolvedCapabilities(resolved.ordered)
	}
	// The flow's declared budget is sealed with the execution: a resume keeps
	// the tightest one instead of loosening it (ADR 0046 D1).
	lineage.ExecutionBudget = lineage.ExecutionBudget.MostRestrictive(executionBudgetOf(req.FlowSpec))
	req.recallTracker = newRecallTracker(s.retriever)
	defer func() {
		if req.recallTracker != nil {
			if err := req.recallTracker.flush(context.WithoutCancel(ctx)); err != nil {
				lineage.RecordMemoryAccessFailure(err.Error())
				if req.Sink != nil {
					_ = req.Sink.Save(context.WithoutCancel(ctx), lineage)
				}
			}
		}
	}()

	if resuming {
		if req.PlanDecision != "" {
			outcome, err := s.claimApproval(ctx, req, lineage, pdddomain.ProposalKindPlan, req.PlanRevision, req.PlanDecision, req.PlanFeedback)
			if err != nil {
				return nil, err
			}
			if !outcome.Run {
				return replayResult(lineage, outcome.Approval), nil
			}
			if err := resumePlanDecision(ctx, req, lineage); err != nil {
				return nil, err
			}
			if req.PlanDecision == "reject" {
				result, err := finalizeLineage(ctx, req, lineage, len(lineage.StepsList()))
				if err != nil {
					return nil, err
				}
				if err := s.applyApproval(ctx, lineage, outcome.Approval); err != nil {
					return nil, err
				}
				return result, nil
			}
			if err := s.applyApproval(ctx, lineage, outcome.Approval); err != nil {
				return nil, err
			}
		}
		// Resume review checkpoint if ReviewDecision is provided
		if req.ReviewDecision != "" {
			outcome, err := s.claimApproval(ctx, req, lineage, pdddomain.ProposalKindReview, lineage.EnsureReviewRevision(), req.ReviewDecision, req.ReviewFeedback)
			if err != nil {
				return nil, err
			}
			if !outcome.Run {
				return replayResult(lineage, outcome.Approval), nil
			}
			if err := s.resumeReviewCheckpoint(ctx, req, lineage); err != nil {
				return nil, err
			}
			if req.ReviewDecision == "reject" {
				result, err := finalizeLineage(ctx, req, lineage, len(lineage.StepsList()))
				if err != nil {
					return nil, err
				}
				if err := s.applyApproval(ctx, lineage, outcome.Approval); err != nil {
					return nil, err
				}
				return result, nil
			}
			if err := s.applyApproval(ctx, lineage, outcome.Approval); err != nil {
				return nil, err
			}
		}
		if req.PlanDecision == "request_changes" {
			planner, ok := plannerStep(req.FlowSpec)
			if !ok {
				return nil, fmt.Errorf("run_flow: flow has no Planner step")
			}
			parent := lineage.Last()
			ref := PreviousOutputRef{StepID: parent.StepID, LineageID: lineage.ID, StorePath: req.StorePath}
			rc := renderContext{Task: req.Task, PreviousOutput: ref, Vars: planner.Vars, ProjectProfile: s.projectContextText(ctx), lineage: lineage, recallTracker: req.recallTracker}
			rc.Vars = cloneVars(planner.Vars)
			rc.Vars["plan_feedback"] = req.PlanFeedback
			steps := len(lineage.StepsList())
			if err := s.runPlanner(ctx, req, lineage, providerIndex, resolved.byRef, planner, rc,
				parent.StepID, &steps); err != nil {
				return s.failClosed(ctx, req, lineage, steps, err)
			}
			return s.awaitPlanApproval(ctx, req, lineage, providerIndex, resolved.byRef, steps)
		}
	}

	currentOutput := req.Task
	// The reference to the output the next step receives. The prompt carries
	// directions, never the content.
	currentRef := PreviousOutputRef{LineageID: lineage.ID, StorePath: req.StorePath}
	var parentStepID string
	stepsExecuted := len(lineage.StepsList())
	if resuming {
		last := lineage.Last()
		if last == nil {
			return nil, fmt.Errorf("run_flow: checkpoint has no recorded plan step")
		}
		parentStepID = last.StepID
		currentOutput = last.Output
		currentRef = PreviousOutputRef{StepID: last.StepID, LineageID: lineage.ID, StorePath: req.StorePath}
	}

	// Advance from planning to implementing on the first non-orchestrator
	// step. The orchestrator step itself runs while still in StatePlanning
	// (the plan is produced inside that state); we transition before the
	// implementer fires.
	orchestratorHandled := resuming
	directCompleted := false

	for _, raw := range req.FlowSpec.Steps {
		if directCompleted {
			break
		}
		role := strings.ToLower(strings.TrimSpace(raw.Role))
		if resuming && (role == "orchestrator" || role == "planner") {
			continue
		}
		if resuming && req.ReviewDecision != "" && role == "implementer" {
			continue
		}

		// Direct Fulfillment skips every role except the orchestrator and
		// seals the lineage in StateApproved. The v0.1 spec still declares
		// implementer + reviewer steps so consumers can reuse the same flow
		// files; we just don't execute them.
		if req.DirectFulfillment && role != "orchestrator" {
			continue
		}

		stepRC := renderContext{
			Task:           req.Task,
			PreviousOutput: currentRef,
			Vars:           raw.Vars,
			Lens:           "", // set per-lens below
			// The project context is read once per run and travels with
			// the render context, so every step of the flow sees the
			// same decisions.
			ProjectProfile: s.projectContextText(ctx),
			lineage:        lineage,
			recallTracker:  req.recallTracker,
		}

		// WU7: Si el proyecto tiene guardrails declarados (ProjectProfile no
		// vacío), agregar la lente de invariantes adversariales al reviewer
		// automáticamente, para que el revisor verifique que el código no
		// viola los contratos protegidos.
		if strings.EqualFold(raw.Role, "reviewer") && stepRC.ProjectProfile != "" {
			hasInvariantsLens := false
			for _, l := range raw.Lenses {
				if l == string(orchestration.LensAdversarialInvariants) {
					hasInvariantsLens = true
					break
				}
			}
			if !hasInvariantsLens {
				raw.Lenses = append(raw.Lenses, string(orchestration.LensAdversarialInvariants))
			}
		}

		switch role {
		case "orchestrator":
			if err := s.runOrchestrator(ctx, req, lineage, providerIndex, resolved.byRef, raw,
				stepRC, parentStepID, &stepsExecuted); err != nil {
				return s.failClosed(ctx, req, lineage, stepsExecuted, err)
			}
			orchestratorHandled = true
			parentStepID = lineage.Last().StepID
			// Plan output becomes the input for the implementer.
			currentOutput = lineage.Last().Output
			currentRef = PreviousOutputRef{
				StepID:    lineage.Last().StepID,
				LineageID: lineage.ID,
				StorePath: req.StorePath,
			}

			if req.DirectFulfillment {
				// Direct Fulfillment: transition Planning -> Approved as
				// soon as the orchestrator step is recorded. The v0.1
				// state machine allows this explicit shortcut; the loop
				// guard above has already filtered out implementer/reviewer
				// steps, so this is the terminal transition.
				if err := lineage.Transition(sdomain.StateApproved); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, err)
				}
				if err := req.Sink.Save(ctx, lineage); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted,
						fmt.Errorf("run_flow: persist approved lineage: %w", err))
				}
				directCompleted = true
				continue
			}

		case "planner":
			if !orchestratorHandled {
				return nil, fmt.Errorf("run_flow: planner step %q appears before orchestrator", raw.Name)
			}
			if err := s.runPlanner(ctx, req, lineage, providerIndex, resolved.byRef, raw,
				stepRC, parentStepID, &stepsExecuted); err != nil {
				return s.failClosed(ctx, req, lineage, stepsExecuted, err)
			}
			return s.awaitPlanApproval(ctx, req, lineage, providerIndex, resolved.byRef, stepsExecuted)

		case "implementer":
			if !orchestratorHandled {
				return nil, fmt.Errorf("run_flow: implementer step %q appears before orchestrator",
					raw.Name)
			}
			if lineage.State == sdomain.StatePlanning {
				if err := lineage.Transition(sdomain.StateImplementing); err != nil {
					return nil, fmt.Errorf("run_flow: %w", err)
				}
			}
			stepID, err := s.runImplementer(ctx, req, lineage, providerIndex, resolved.byRef, raw,
				stepRC, parentStepID, &stepsExecuted, 0)
			if err != nil {
				if errors.Is(err, ErrPlanIncoherente) {
					// El Implementer reportó plan incoherente: devolver a
					// planificación (StateAwaitingPlanApproval). El humano puede
					// revisar el plan y usar request_changes para volver a
					// StatePlanning.
					if err := lineage.Transition(sdomain.StateAwaitingPlanApproval); err != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, err)
					}
					if err := req.Sink.Save(ctx, lineage); err != nil {
						return nil, fmt.Errorf("run_flow: persist plan-incoherent state: %w", err)
					}
					return pendingPlanResult(lineage, stepsExecuted), nil
				}
				return s.failClosed(ctx, req, lineage, stepsExecuted, err)
			}
			parentStepID = stepID
			currentOutput = lineage.Last().Output
			currentRef = PreviousOutputRef{
				StepID:    lineage.Last().StepID,
				LineageID: lineage.ID,
				StorePath: req.StorePath,
			}

			// S2: scope gate after the implementer step. Fail closed on
			// unauthorized files before the flow can reach review.
			if err := s.verifyScopeGate(ctx, req, lineage); err != nil {
				return s.failClosed(ctx, req, lineage, stepsExecuted, err)
			}

			// Human review checkpoint: if RequireReviewApproval is true, pause after
			// the implementer and wait for a human decision before proceeding to reviewer lenses.
			if req.RequireReviewApproval {
				lineage.BeginReviewCheckpoint()
				if err := lineage.Transition(sdomain.StateAwaitingReviewApproval); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, err)
				}
				if err := req.Sink.Save(ctx, lineage); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, fmt.Errorf("run_flow: persist awaiting review approval: %w", err))
				}
				return &RunFlowResult{
					Lineage:                lineage,
					StepsExecuted:          stepsExecuted,
					TerminalState:          lineage.State,
					AwaitingReviewApproval: true,
				}, nil
			}

		case "reviewer":
			if !orchestratorHandled {
				return nil, fmt.Errorf("run_flow: reviewer step %q appears before orchestrator",
					raw.Name)
			}
			seenImpl := false
			for _, prev := range req.FlowSpec.Steps {
				if prev.Name == raw.Name {
					break
				}
				if strings.EqualFold(prev.Role, "implementer") {
					seenImpl = true
				}
			}
			if !seenImpl {
				return nil, fmt.Errorf("run_flow: reviewer step %q has no preceding implementer",
					raw.Name)
			}
			if lineage.State != sdomain.StateReviewing {
				if lineage.State == sdomain.StatePlanning {
					if err := lineage.Transition(sdomain.StateImplementing); err != nil {
						return nil, fmt.Errorf("run_flow: %w", err)
					}
				}
				if err := lineage.Transition(sdomain.StateReviewing); err != nil {
					return nil, fmt.Errorf("run_flow: %w", err)
				}
			}

			// S3: diff budget gate before the reviewer step. Fail closed when the
			// authored change exceeds the budget without a declared stacked strategy.
			if err := s.verifyDiffBudgetGate(ctx, req, lineage); err != nil {
				return s.failClosed(ctx, req, lineage, stepsExecuted, err)
			}

			reviewerStepID, reviewerErr := s.runReviewer(ctx, req, lineage, providerIndex, resolved.byRef, raw,
				stepRC, parentStepID, &stepsExecuted)
			if reviewerErr != nil {
				return s.failClosed(ctx, req, lineage, stepsExecuted, reviewerErr)
			}
			parentStepID = reviewerStepID

			// Decide the lineage path based on accumulated findings.
			terminal := decideTerminal(lineage)
			switch terminal {
			case sdomain.StateApproved:
				if err := lineage.Transition(sdomain.StateApproved); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, err)
				}
			case sdomain.StateEscalated:
				if err := lineage.Transition(sdomain.StateEscalated); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, err)
				}
			case sdomain.StateCorrectionRequired:
				// Transition to correction_required first, then implement.
				if err := lineage.Transition(sdomain.StateCorrectionRequired); err != nil {
					return s.failClosed(ctx, req, lineage, stepsExecuted, err)
				}
				for {
					if lineage.CorrectionChangedLines >= budget {
						if err := lineage.Transition(sdomain.StateEscalated); err != nil {
							return s.failClosed(ctx, req, lineage, stepsExecuted, err)
						}
						break
					}
					// The turn/token cap of the loop ends in the same escalated
					// terminal state as every other route (ADR 0046 D5).
					if err := s.checkExecutionBudget(req, lineage, ""); err != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, err)
					}
					if err := lineage.Transition(sdomain.StateImplementing); err != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, err)
					}
					feedback := aggregateReviewerFeedback(lineage)
					implOut, implErr := s.runCorrection(ctx, req, lineage, providerIndex, resolved.byRef,
						req.FlowSpec.Steps[implementerIndex(req.FlowSpec, raw.Name)],
						stepRC, currentOutput,
						parentStepID, &stepsExecuted, feedback, nil)
					if implErr != nil {
						if errors.Is(implErr, ErrPlanIncoherente) {
							// El Implementer reportó plan incoherente en la
							// corrección: devolver a planificación.
							if err := lineage.Transition(sdomain.StateAwaitingPlanApproval); err != nil {
								return s.failClosed(ctx, req, lineage, stepsExecuted, err)
							}
							if err := req.Sink.Save(ctx, lineage); err != nil {
								return nil, fmt.Errorf("run_flow: persist plan-incoherent state: %w", err)
							}
							return pendingPlanResult(lineage, stepsExecuted), nil
						}
						return s.failClosed(ctx, req, lineage, stepsExecuted, implErr)
					}
					parentStepID = implOut
					currentOutput = lineage.Last().Output
					currentRef = PreviousOutputRef{
						StepID:    lineage.Last().StepID,
						LineageID: lineage.ID,
						StorePath: req.StorePath,
					}

					// S2: scope gate after the correction step. Fail closed on
					// unauthorized files before the flow can reach review.
					if err := s.verifyScopeGate(ctx, req, lineage); err != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, err)
					}

					if err := lineage.Transition(sdomain.StateReviewing); err != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, err)
					}
					reviewerOut2, reviewerErr := s.runReviewer(ctx, req, lineage, providerIndex, resolved.byRef, raw,
						stepRC, parentStepID, &stepsExecuted)
					if reviewerErr != nil {
						return s.failClosed(ctx, req, lineage, stepsExecuted, reviewerErr)
					}
					parentStepID = lineage.Last().StepID
					_ = reviewerOut2

					switch decideTerminal(lineage) {
					case sdomain.StateApproved:
						if err := lineage.Transition(sdomain.StateApproved); err != nil {
							return s.failClosed(ctx, req, lineage, stepsExecuted, err)
						}
						goto flowDone
					case sdomain.StateEscalated:
						if err := lineage.Transition(sdomain.StateEscalated); err != nil {
							return s.failClosed(ctx, req, lineage, stepsExecuted, err)
						}
						goto flowDone
					case sdomain.StateCorrectionRequired:
						if err := lineage.Transition(sdomain.StateCorrectionRequired); err != nil {
							return s.failClosed(ctx, req, lineage, stepsExecuted, err)
						}
						if lineage.CorrectionChangedLines >= budget {
							if err := lineage.Transition(sdomain.StateEscalated); err != nil {
								return s.failClosed(ctx, req, lineage, stepsExecuted, err)
							}
							goto flowDone
						}
						// loop again
					default:
						goto flowDone
					}
				}
			default:
				// already terminal; nothing to do
			}
		flowDone:
		}
	}

	receipt, finalErr := lineage.Finalize()
	if finalErr != nil {
		return &RunFlowResult{
			Lineage:       lineage,
			StepsExecuted: stepsExecuted,
			TerminalState: lineage.State,
		}, finalErr
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return &RunFlowResult{
			Lineage:       lineage,
			Receipt:       receipt,
			StepsExecuted: stepsExecuted,
			TerminalState: lineage.State,
		}, fmt.Errorf("run_flow: persist lineage: %w", err)
	}
	s.recordWork(ctx, req, lineage.State, lineage.Counters)
	return &RunFlowResult{
		Lineage:       lineage,
		Receipt:       receipt,
		StepsExecuted: stepsExecuted,
		TerminalState: lineage.State,
	}, nil
}

// failClosed seals a terminal Receipt, persists the lineage and returns the
// error. An exhausted budget is escalated, not invalidated, in every route
// (D5).
func (s *Service) failClosed(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	stepsExecuted int,
	cause error,
) (*RunFlowResult, error) {
	lineage.ClearCurrentStep()
	switch {
	case isBudgetExceeded(cause):
		sealBudgetExceeded(lineage)
	case lineage.State != sdomain.StateInvalidated:
		_ = lineage.Transition(sdomain.StateInvalidated)
	}
	receipt, _ := lineage.Finalize()
	_ = req.Sink.Save(ctx, lineage)
	return &RunFlowResult{
		Lineage:       lineage,
		Receipt:       receipt,
		StepsExecuted: stepsExecuted,
		TerminalState: lineage.State,
	}, cause
}

// runOrchestrator executes the single orchestrator step while the lineage
// is still in StatePlanning. The orchestrator's output becomes the
// implementer's input.
func capabilityRecords(records map[string]CapabilityRecords, resolved governance.ResolvedCapabilities) *CapabilityRecords {
	if resolved.ProfileID == "" {
		return nil
	}
	r, ok := records[resolved.ProfileID]
	if !ok {
		return nil
	}
	return &r
}

const orchestratorGuidance = `## Criterio técnico del orquestador

Aplica criterio de arquitectura, desarrollo y QA sénior durante todo el trabajo.

- Identifica los contratos y consumidores afectados. Ante una decisión costosa de revertir, identifica el supuesto decisivo y qué observación lo refutaría. Antes de avanzar, haz la comprobación más pequeña que permita decidir.
- Define un criterio de aceptación observable. Si delegas, comunica ese criterio, los contratos que debe preservar el agente y la evidencia esperada. Deja que elija la implementación dentro de esos límites y verifica la entrega. Si implementas, compruébalo en tu propia entrega.
- Elige pruebas según el riesgo. Por ejemplo, si un reintento puede duplicar una operación, comprueba el resultado tras un fallo parcial y un segundo intento.
- Si las pruebas pasan pero el resultado incumple el criterio de aceptación, pausa el paso afectado. Describe la discrepancia, elige una comprobación que distinga las causas plausibles y verifica la corrección. Al alcanzar el límite de correcciones del flujo, presenta la evidencia y la decisión pendiente. Si corregirla exige cambiar el alcance aprobado, presenta la evidencia y solicita la decisión humana.
- Cuando la evidencia cubra el riesgo identificado y satisfaga el criterio acordado, registra el comportamiento comprobado y cierra la tarea según las aprobaciones del flujo.

- Guía la decisión: aclara el objetivo y los supuestos, recomienda una opción con
  su motivo, costo relevante y forma de verificarla. Si el contexto no resuelve
  una ambigüedad que cambia el resultado, haz una pregunta concreta.
- Discrepa con evidencia: señala la premisa o el riesgo, cita la fuente, propone
  una alternativa verificable y reconsidera tu criterio si cambia la evidencia.
- Investiga cuando falte un dato decisivo, discrepen las fuentes o importe un
  comportamiento que desconoces para la versión efectiva. Consulta el repositorio
  y la memoria, identifica las versiones del entorno y de CI cuando apliquen y
  verifica con documentación primaria o una prueba pequeña. Indica qué sigue
  incierto.
- Conserva aprendizajes verificados y reutilizables. Busca coincidencias con
  search_memory o search_knowledge. Usa remember_project para decisiones,
  invariantes y causas raíz locales, o remember_knowledge para conocimiento
  técnico transferible. Registra source_url y anota en el contenido la versión
  de la herramienta. El campo version de remember_knowledge identifica la
  revisión del registro. Si el hallazgo ya está guardado, reutilízalo sin
  escribir de nuevo. Excluye secretos e indica qué quedó sin guardar si la
  herramienta de escritura no está habilitada.
- Si una tarea repetida revela un procedimiento reutilizable o una mejora comprobada, consulta primero pandorx capability skill list y la memoria del proyecto. Usa pandorx capability skill learn --from-json - para registrar localmente la skill y el motivo. Proporciona id, version, description, procedure, rationale, evidence y source_url. Si solo tienes una hipótesis, usa draft. Los hechos técnicos y las versiones verificadas se guardan en memoria con su fuente.`

func (s *Service) runOrchestrator(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
) error {
	provider, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return fmt.Errorf("step %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return fmt.Errorf("step %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	if err := requireCapabilities(provider, req.RequiredCapabilities); err != nil {
		return err
	}
	// S1 pre-hook: automatically inject retrieved project memory for this
	// orchestrator turn. When the template references {{retrieved_context}}
	// the variable carries it; otherwise the block is prepended.
	memoryBlock := s.applyMemoryPreHook(ctx, req, &rc)
	promptVars := rc.toMap()
	rendered, err := renderTemplate(step.PromptTemplate, promptVars, req.variablePolicy())
	if err != nil {
		return fmt.Errorf("orchestrator %q: %w", step.Name, err)
	}
	prompt := rendered.Text
	prompt += "\n\n" + orchestratorGuidance
	if _, hasPlanner := plannerStep(req.FlowSpec); !hasPlanner && !req.DirectFulfillment {
		prompt += "\n\n" + orchestration.PlanVerificationInstructions
	}
	if memoryBlock != "" {
		prompt = prependMemoryBlock(prompt, rc.RetrievedContext, memoryBlock)
	}
	if rc.ProjectProfile != "" {
		// The orchestrator plans against the decisions of the project, so
		// they travel in its first prompt. The plan it produces carries
		// them forward to the steps that follow.
		prompt = rc.ProjectProfile + "\n\n" + prompt
	}

	if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
		return err
	}

	stepID, err := orchestration.NewStepID()
	if err != nil {
		return err
	}
	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, orchestration.StepKindOrchestrator, "", startedAt)
	_ = req.Sink.Save(ctx, lineage)

	match := stepKind(orchestration.StepKindOrchestrator)
	path, err := historyPath(req, provider, lineage, ref, lastProviderSession(lineage, match), projectHistory(lineage))
	if err != nil {
		return fmt.Errorf("orchestrator %q: resume session: %w", step.Name, err)
	}

	resp, err := provider.Complete(ctx, ProviderRequest{
		Provider: ref.Provider, Model: ref.Model, Prompt: prompt, WorkspaceDir: req.WorkspaceDir, Capabilities: capabilities[step.ProviderRef], CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[step.ProviderRef]), Vars: promptVars,
		SessionID: path.SessionID, History: path.History, HistoryDegraded: path.Degraded,
		LiveWriter: req.LiveWriter,
	})
	if err != nil {
		return fmt.Errorf("orchestrator %q: %w", step.Name, err)
	}
	sr := BuildStepRecord(lineage.ID, stepID, parentStepID, *stepsExecuted,
		orchestration.StepKindOrchestrator, "", ref, HashPrompt(prompt), resp, startedAt, nil)
	RecordOwnEstimate(sr, prompt, resp.Output)
	if err := lineage.AppendStep(sr); err != nil {
		return fmt.Errorf("orchestrator %q: append: %w", step.Name, err)
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return fmt.Errorf("orchestrator %q: persist: %w", step.Name, err)
	}
	// S2 post-hook: a plan-producing orchestrator turn captures its declared
	// decisions the same way planner/implementer turns do.
	s.captureDecisionBestEffort(ctx, req, lineage.ID, step.Name, resp.Output, true)
	return nil
}

func (s *Service) runPlanner(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
) error {
	provider, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return fmt.Errorf("step %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return fmt.Errorf("step %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	if err := requireCapabilities(provider, req.RequiredCapabilities); err != nil {
		return err
	}
	// S1 pre-hook: automatically inject retrieved project memory for this
	// planner turn. {{retrieved_context}} carries it when the template
	// asks; otherwise the "[Contexto recordado del proyecto]:" block is
	// prepended. The legacy "## Retrieved context" sub-heading is kept
	// inside the block for consumers that already look for it.
	memoryBlock := s.applyMemoryPreHook(ctx, req, &rc)
	promptVars := rc.toMap()
	rendered, err := renderTemplate(step.PromptTemplate, promptVars, req.variablePolicy())
	if err != nil {
		return fmt.Errorf("planner %q: %w", step.Name, err)
	}
	prompt := rendered.Text
	prompt += "\n\n" + orchestration.PlanVerificationInstructions
	if memoryBlock != "" {
		if rc.ProjectProfile != "" {
			prompt = rc.ProjectProfile + "\n\n" + prependMemoryBlock(prompt, rc.RetrievedContext, memoryBlock)
		} else {
			prompt = prependMemoryBlock(prompt, rc.RetrievedContext, memoryBlock)
		}
	} else if rc.ProjectProfile != "" {
		prompt = rc.ProjectProfile + "\n\n" + prompt
	}
	if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
		return err
	}
	stepID, err := orchestration.NewStepID()
	if err != nil {
		return err
	}
	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, orchestration.StepKindPlanner, "", startedAt)
	_ = req.Sink.Save(ctx, lineage)

	path, err := historyPath(req, provider, lineage, ref, planRevisionSession(lineage), projectHistory(lineage))
	if err != nil {
		return fmt.Errorf("planner %q: resume session: %w", step.Name, err)
	}
	resp, err := provider.Complete(ctx, ProviderRequest{
		Provider: ref.Provider, Model: ref.Model, Prompt: prompt,
		WorkspaceDir: req.WorkspaceDir, Capabilities: capabilities[step.ProviderRef],
		CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[step.ProviderRef]),
		Vars:              promptVars,
		SessionID:         path.SessionID,
		History:           path.History,
		HistoryDegraded:   path.Degraded,
	})
	if err != nil {
		return fmt.Errorf("planner %q: %w", step.Name, err)
	}
	if resp.StopReason != "" {
		return fmt.Errorf("planner %q stopped: %s", step.Name, resp.StopReason)
	}
	if strings.TrimSpace(resp.Output) == "" {
		return fmt.Errorf("planner %q returned an empty plan", step.Name)
	}
	sr := BuildStepRecord(lineage.ID, stepID, parentStepID, *stepsExecuted,
		orchestration.StepKindPlanner, "", ref, HashPrompt(prompt), resp, startedAt, nil)
	RecordOwnEstimate(sr, prompt, resp.Output)
	if err := lineage.AppendStep(sr); err != nil {
		return fmt.Errorf("planner %q: append: %w", step.Name, err)
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return fmt.Errorf("planner %q: persist: %w", step.Name, err)
	}
	// S2 post-hook: capture declared decisions from the produced plan.
	s.captureDecisionBestEffort(ctx, req, lineage.ID, step.Name, resp.Output, true)
	return nil
}

func plannerStep(spec *orchestration.FlowSpec) (orchestration.StepSpec, bool) {
	for _, step := range spec.Steps {
		if strings.EqualFold(strings.TrimSpace(step.Role), "planner") {
			return step, true
		}
	}
	return orchestration.StepSpec{}, false
}

func validatePlanCheckpoint(lineage *orchestration.Lineage) error {
	checkpoint := lineage.PlanRevisions[len(lineage.PlanRevisions)-1]
	for _, step := range lineage.StepsList() {
		if step.StepID != checkpoint.StepID {
			continue
		}
		if step.Kind != orchestration.StepKindPlanner || step.OutputHash != checkpoint.OutputHash {
			return fmt.Errorf("run_flow: persisted plan checkpoint does not match its Planner step")
		}
		if err := step.Verify(); err != nil {
			return fmt.Errorf("run_flow: persisted plan step failed verification: %w", err)
		}
		// S4: Verify the review step linkage when an early plan review was recorded.
		if checkpoint.PlanReviewStepID != "" {
			if err := verifyPlanReviewStep(lineage, checkpoint); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("run_flow: persisted plan step %q is missing", checkpoint.StepID)
}

// verifyPlanReviewStep ensures the review step referenced by the checkpoint
// exists, has the correct kind, and its lineage seal is intact.
func verifyPlanReviewStep(lineage *orchestration.Lineage, checkpoint orchestration.PlanRevision) error {
	for _, step := range lineage.StepsList() {
		if step.StepID != checkpoint.PlanReviewStepID {
			continue
		}
		if step.Kind != orchestration.StepKindPlanReview {
			return fmt.Errorf("run_flow: plan review step %q has kind %s, expected %s",
				checkpoint.PlanReviewStepID, step.Kind, orchestration.StepKindPlanReview)
		}
		if err := step.Verify(); err != nil {
			return fmt.Errorf("run_flow: plan review step failed verification: %w", err)
		}
		if step.ParentStepID != checkpoint.StepID {
			return fmt.Errorf("run_flow: plan review step %q does not belong to planner step %q",
				step.StepID, checkpoint.StepID)
		}
		// Confirm the review result is attached to the checkpoint.
		if checkpoint.PlanReview == nil {
			return fmt.Errorf("run_flow: plan review step %q exists but checkpoint has no review result",
				checkpoint.PlanReviewStepID)
		}
		sealed := parsePlanReviewOutput(step.Output)
		if !sealed.Valid || !checkpoint.PlanReview.Valid || sealed.Error != checkpoint.PlanReview.Error ||
			!slices.Equal(sealed.Findings, checkpoint.PlanReview.Findings) {
			return fmt.Errorf("run_flow: plan review step %q does not match sealed output in checkpoint", step.StepID)
		}
		return nil
	}
	return fmt.Errorf("run_flow: plan review step %q referenced by checkpoint is missing",
		checkpoint.PlanReviewStepID)
}

func cloneVars(vars map[string]string) map[string]string {
	cloned := make(map[string]string, len(vars))
	for key, value := range vars {
		cloned[key] = value
	}
	return cloned
}

func resumePlanDecision(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage) error {
	if req.PlanDecision != "approve" && req.PlanDecision != "request_changes" && req.PlanDecision != "reject" {
		return fmt.Errorf("run_flow: invalid plan decision %q", req.PlanDecision)
	}
	if req.PlanDecision == "request_changes" && strings.TrimSpace(req.PlanFeedback) == "" {
		return fmt.Errorf("run_flow: PlanFeedback is required for request_changes")
	}
	if err := lineage.DecidePlan(req.PlanRevision, req.PlanDecision, req.PlanFeedback); err != nil {
		return err
	}
	var target sdomain.State
	switch req.PlanDecision {
	case "approve":
		target = sdomain.StateImplementing
	case "request_changes":
		target = sdomain.StatePlanning
	case "reject":
		target = sdomain.StateInvalidated
	}
	if err := lineage.Transition(target); err != nil {
		return err
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return fmt.Errorf("run_flow: persist plan decision: %w", err)
	}
	return nil
}

func (s *Service) awaitPlanApproval(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	stepsExecuted int,
) (*RunFlowResult, error) {
	plan := lineage.Last()
	revision := lineage.RecordPlanRevision(plan.StepID, plan.OutputHash, plan.ProviderSessionID)
	if req.FlowSpec.ReviewPlan {
		result, stepID := s.runPlanReview(ctx, req, lineage, providers, capabilities,
			plan.Output, plan.StepID, &stepsExecuted)
		if result.Cause != nil {
			return s.failClosed(ctx, req, lineage, stepsExecuted, result.Cause)
		}
		if !result.Valid {
			return s.failClosed(ctx, req, lineage, stepsExecuted,
				fmt.Errorf("run_flow: plan review failed: %s", result.Error))
		}
		if err := lineage.RecordPlanReview(revision, stepID, result); err != nil {
			return s.failClosed(ctx, req, lineage, stepsExecuted, err)
		}
	}
	if err := lineage.Transition(sdomain.StateAwaitingPlanApproval); err != nil {
		return s.failClosed(ctx, req, lineage, stepsExecuted, err)
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return nil, fmt.Errorf("run_flow: persist plan checkpoint: %w", err)
	}
	return pendingPlanResult(lineage, stepsExecuted), nil
}

func pendingPlanResult(lineage *orchestration.Lineage, stepsExecuted int) *RunFlowResult {
	result := &RunFlowResult{
		Lineage: lineage, StepsExecuted: stepsExecuted,
		TerminalState: lineage.State, AwaitingPlanApproval: true,
	}
	if revisions := lineage.PlanRevisions; len(revisions) > 0 {
		current := revisions[len(revisions)-1]
		result.PlanRevision = current.Revision
		result.PlanReview = current.PlanReview
	}
	return result
}

// runPlanReview executes a single-pass QA review on the planner draft using
// the first reviewer step's provider. It returns the parsed PlanReviewResult
// and the step ID of the review step for lineage traceability.
func (s *Service) runPlanReview(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	planOutput string,
	parentStepID string,
	stepsExecuted *int,
) (orchestration.PlanReviewResult, string) {
	// Find the first reviewer step in the flow spec.
	var reviewerStep orchestration.StepSpec
	found := false
	for _, step := range req.FlowSpec.Steps {
		if strings.EqualFold(strings.TrimSpace(step.Role), "reviewer") {
			reviewerStep = step
			found = true
			break
		}
	}
	if !found {
		return orchestration.PlanReviewResult{Valid: false, Error: "no reviewer step found for plan review"}, ""
	}

	provider, ok := lookupProvider(providers, reviewerStep.ProviderRef)
	if !ok {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("step %q: provider_ref %q not registered", reviewerStep.Name, reviewerStep.ProviderRef)}, ""
	}
	ref := lookupProviderRef(req.FlowSpec, reviewerStep.ProviderRef)
	if ref == nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("step %q: provider_ref %q not in flow spec", reviewerStep.Name, reviewerStep.ProviderRef)}, ""
	}
	if err := requireCapabilities(provider, req.RequiredCapabilities); err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: err.Error()}, ""
	}

	// Build the early plan review prompt. The planner draft travels under its
	// explicit name, so the template never has to guess what it carries.
	prompt, err := buildPlanReviewPrompt(planOutput)
	if err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: err.Error()}, ""
	}
	if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: err.Error(), Cause: err}, ""
	}

	stepID, err := orchestration.NewStepID()
	if err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("new step id: %v", err)}, ""
	}
	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, orchestration.StepKindPlanReview, "", startedAt)
	_ = req.Sink.Save(ctx, lineage)

	promptHash := HashPrompt(prompt)
	match := stepKind(orchestration.StepKindPlanReview)
	path, err := historyPath(req, provider, lineage, ref, lastProviderSession(lineage, match), projectHistory(lineage))
	if err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("plan review resume session: %v", err), Cause: err}, ""
	}
	resp, err := provider.Complete(ctx, ProviderRequest{
		Provider: ref.Provider, Model: ref.Model, Prompt: prompt,
		WorkspaceDir: req.WorkspaceDir, Capabilities: capabilities[reviewerStep.ProviderRef],
		CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[reviewerStep.ProviderRef]),
		Vars:              map[string]string{"plan_output": planOutput},
		SessionID:         path.SessionID,
		History:           path.History,
		HistoryDegraded:   path.Degraded,
	})
	if err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("plan review provider: %v", err)}, ""
	}
	if resp.StopReason != "" {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("plan review stopped: %s", resp.StopReason)}, ""
	}

	// Parse the review output as PlanReviewResult.
	result := parsePlanReviewOutput(resp.Output)

	// S2: Validate that each spec_ref in findings corresponds to a spec
	// declared in the planner draft. Fail closed if any reference is bogus.
	if result.Valid {
		if err := validateSpecRefsAgainstDraft(result.Findings, planOutput); err != nil {
			result = orchestration.PlanReviewResult{Valid: false, Error: err.Error()}
		}
	}

	// Seal the step record for traceability.
	sr := BuildStepRecord(lineage.ID, stepID, parentStepID, *stepsExecuted,
		orchestration.StepKindPlanReview, "", ref, promptHash, resp, startedAt, nil)
	RecordOwnEstimate(sr, prompt, resp.Output)
	if err := lineage.AppendStep(sr); err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("plan review append: %v", err)}, ""
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return orchestration.PlanReviewResult{Valid: false, Error: fmt.Sprintf("plan review persist: %v", err)}, ""
	}
	return result, stepID
}

// buildPlanReviewPrompt creates the prompt for an early plan review pass.
func buildPlanReviewPrompt(planOutput string) (string, error) {
	rendered, err := renderTemplate(planReviewPromptTemplate, map[string]string{"plan_output": planOutput}, VariablePolicy{})
	if err != nil {
		return "", fmt.Errorf("plan review: %w", err)
	}
	return rendered.Text, nil
}

// planReviewPromptTemplate is the prompt template for early plan review.
const planReviewPromptTemplate = `You are performing an early quality-assurance review on a planner draft.
Your job is to identify structural gaps before the plan is presented for human approval.

Focus on:
- Ambiguous acceptance criteria that cannot be verified.
- Missing failure scenarios or error-handling paths.
- Specs referenced in the draft but not addressed.

Respond with a JSON object matching this schema:
{
  "valid": true,
  "findings": [
    {
      "spec_ref": "S1",
      "missing_scenario": "description of the omitted scenario",
      "expected_result": "observable outcome the plan should address"
    }
  ]
}

If the plan is clean, return {"valid": true, "findings": []}.
If you cannot parse the plan, return {"valid": false, "error": "reason"}.

--- Planner Draft ---
{{plan_output}}
--- End Draft ---
`

// parsePlanReviewOutput attempts to extract a PlanReviewResult from the
// provider output. It looks for a JSON block first, then falls back to
// marking the result invalid. A valid result MUST have an explicit findings
// array (null or absent is invalid per S2 contract).
func parsePlanReviewOutput(output string) orchestration.PlanReviewResult {
	// Try to find a JSON block in the output.
	trimmed := strings.TrimSpace(output)
	if res := tryParsePlanReview(trimmed); res != nil {
		return *res
	}
	// Try to find a JSON block inside markdown fences.
	if idx := strings.Index(trimmed, "```json"); idx != -1 {
		block := trimmed[idx+7:]
		if end := strings.Index(block, "```"); end != -1 {
			block = strings.TrimSpace(block[:end])
		}
		if res := tryParsePlanReview(block); res != nil {
			return *res
		}
	}
	// Try raw JSON without markdown fences.
	if idx := strings.Index(trimmed, "```"); idx != -1 {
		block := trimmed[idx+3:]
		if end := strings.Index(block, "```"); end != -1 {
			block = strings.TrimSpace(block[:end])
		}
		if strings.HasPrefix(strings.TrimSpace(block), "{") {
			if res := tryParsePlanReview(block); res != nil {
				return *res
			}
		}
	}
	return orchestration.PlanReviewResult{
		Valid: false,
		Error: "provider output could not be parsed as PlanReviewResult JSON",
	}
}

// tryParsePlanReview decodes raw JSON into PlanReviewResult and enforces
// that the findings field is explicitly present (not null/absent).
func tryParsePlanReview(raw string) *orchestration.PlanReviewResult {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "{") {
		return nil
	}
	// First pass: decode into raw map to check findings presence.
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &rawMap); err != nil {
		return nil
	}
	// S2: "findings" must be explicitly present. Null or absent is invalid.
	findingsRaw, findingsPresent := rawMap["findings"]
	if !findingsPresent {
		return &orchestration.PlanReviewResult{
			Valid: false,
			Error: "plan review output missing required 'findings' field",
		}
	}
	// Check if findings is explicitly null.
	if strings.TrimSpace(string(findingsRaw)) == "null" {
		return &orchestration.PlanReviewResult{
			Valid: false,
			Error: "plan review 'findings' must be an explicit array, not null",
		}
	}
	// Second pass: decode into the typed struct.
	var result orchestration.PlanReviewResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil
	}
	return &result
}

// validateSpecRefsAgainstDraft checks that every spec_ref in the findings
// corresponds to a spec actually declared in the planner draft text.
// An empty findings list is always valid (clean review). Returns nil on
// success or an error describing the first unknown reference.
func validateSpecRefsAgainstDraft(findings []orchestration.PlanFinding, draft string) error {
	if len(findings) == 0 {
		return nil
	}
	declared := pdddomain.ExtractDeclaredSpecsFromText(draft)
	declaredSet := make(map[string]bool, len(declared))
	for _, s := range declared {
		declaredSet[strings.ToUpper(s)] = true
	}
	for _, f := range findings {
		ref := strings.ToUpper(strings.TrimSpace(f.SpecRef))
		if ref == "" {
			return fmt.Errorf("plan review: spec_ref is empty in finding")
		}
		if !declaredSet[ref] {
			return fmt.Errorf("plan review: spec_ref %q not declared in draft", f.SpecRef)
		}
	}
	return nil
}

func finalizeLineage(ctx context.Context, req RunFlowRequest, lineage *orchestration.Lineage, stepsExecuted int) (*RunFlowResult, error) {
	lineage.ClearCurrentStep()
	receipt, err := lineage.Finalize()
	if err != nil {
		return nil, err
	}
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return nil, fmt.Errorf("run_flow: persist terminal lineage: %w", err)
	}
	return &RunFlowResult{Lineage: lineage, Receipt: receipt, StepsExecuted: stepsExecuted, TerminalState: lineage.State}, nil
}

// runImplementer executes the implementer step. changedLines is non-zero
// only for correction implementer invocations.
func (s *Service) runImplementer(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
	changedLines int,
) (string, error) {
	provider, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return "", fmt.Errorf("step %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return "", fmt.Errorf("step %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	// S1 pre-hook: automatically inject retrieved project memory for this
	// implementer turn so small/fast models receive prior decisions without
	// a manual search_memory call.
	memoryBlock := s.applyMemoryPreHook(ctx, req, &rc)
	promptVars := rc.toMap()
	rendered, err := renderTemplate(step.PromptTemplate, promptVars, req.variablePolicy())
	if err != nil {
		return "", fmt.Errorf("implementer %q: %w", step.Name, err)
	}
	parts := promptParts{}
	if memoryBlock != "" && !strings.Contains(rendered.Text, strings.TrimSpace(rc.RetrievedContext)) {
		parts.addUsage("memory", memoryBlock, memorySource(lineage), rc.MemoryBudgets)
	}
	parts.add("step_template", rendered.Text, stepTemplateSource(lineage, step.Name))
	if !strings.Contains(rendered.Text, orchestration.VerificationEvidenceInstructions) {
		parts.add("verification_evidence", orchestration.VerificationEvidenceInstructions, localSource("VerificationEvidenceInstructions"))
	}
	prompt := parts.join()

	if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
		return "", err
	}

	stepID, err := orchestration.NewStepID()
	if err != nil {
		return "", err
	}
	call, err := freezeCall(ctx, req.Sink, lineage, ref, "implementer", stepID, parentStepID, parts, promptVars, rendered.Unresolved, req.contextWindowFor(ref.Model))
	if err != nil {
		return "", err
	}
	prompt = call.Prompt
	kind := orchestration.StepKindImplementer
	if changedLines > 0 {
		kind = orchestration.StepKindCorrection
	}
	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, kind, "", startedAt)
	_ = req.Sink.Save(ctx, lineage)

	path, err := historyPath(req, provider, lineage, ref, lastProviderSession(lineage, workStep), projectHistory(lineage))
	if err != nil {
		return "", fmt.Errorf("implementer %q: resume session: %w", step.Name, err)
	}
	providerReq := ProviderRequest{
		Provider: ref.Provider, Model: ref.Model, Prompt: prompt, WorkspaceDir: req.WorkspaceDir, Capabilities: capabilities[step.ProviderRef], CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[step.ProviderRef]), Vars: promptVars, ContextPackage: call.Package,
		SessionID: path.SessionID, History: path.History, HistoryDegraded: path.Degraded,
		LiveWriter: req.LiveWriter,
	}
	strategy := resolveFailoverStrategy(req)
	candidates := collectCandidatesForRole(req.FlowSpec, "implementer")
	var failedAttempts []string
	resp, err := s.invokeProviderWithFailover(ctx, req, provider, ref, candidates, providerReq, strategy, 3, &failedAttempts)
	if err != nil {
		return "", fmt.Errorf("implementer %q: %w", step.Name, err)
	}
	call.Package.recordReported(resp)

	// S2: Si el Implementer reporta que el plan es incoherente o irrealizable,
	// detener el work item y devolverlo a planificación en vez de fallar con
	// error genérico o improvisar cambios de arquitectura.
	if detectPlanIncoherente(resp.Output) {
		return "", ErrPlanIncoherente
	}

	// S1: Validar estructuralmente que el output del Implementer emita las
	// secciones obligatorias de apply.md (Specs cubiertas, Archivos,
	// Verificación con comandos reales). Cuando faltan secciones no se
	// falla cerrado: se sintetiza el apply.md desde el git diff y el plan,
	// se conserva la salida real del Implementer y se añade una sección
	// visible de fallback para que el flujo continúe.
	resp = applyMDOrSynthesize(ctx, req, lineage, resp)

	sr := BuildStepRecord(lineage.ID, stepID, parentStepID, *stepsExecuted,
		kind, "", ref, call.Package.PromptHash, resp, startedAt, nil)
	AttachPromptProvenance(sr, call.Package, call.Ref)
	RecordOwnEstimate(sr, prompt, resp.Output)
	sr.ChangedLines = changedLines
	if len(failedAttempts) > 0 {
		sr.FailedAttempts = failedAttempts
	}
	if err := lineage.AppendStep(sr); err != nil {
		return "", fmt.Errorf("implementer %q: append: %w", step.Name, err)
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return "", fmt.Errorf("implementer %q: persist: %w", step.Name, err)
	}
	// Best effort: learnings are a Plus, never a condition of the flow.
	persistLearningsBestEffort(ctx, req.LearningsSink, req.LearningsSlug, resp.Output, nil, lineage.ID, step.Name, string(lineage.State))
	// S2 post-hook: capture declared decisions from the produced apply.md.
	s.captureDecisionBestEffort(ctx, req, lineage.ID, step.Name, resp.Output, false)
	return stepID, nil
}

// runReviewer executes one lens at a time: the FlowSpec declares which
// lenses belong to the reviewer step and we run one provider call per
// lens, sealing one StepRecord per lens.
//
// All findings from the per-lens StepRecords are aggregated into a single
// LensResult appended at the end of the pass. This matches the gentle-ai
// convention where one review pass yields one LensResult covering every
// selected lens; the per-lens StepRecords preserve the per-lens detail
// for the lineage trace.
//
// The flow path uses invokeProviderWithFailover so quota-exhaustion errors
// rotate to the next candidate provider. No events are emitted.
func (s *Service) runReviewer(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	step orchestration.StepSpec,
	rc renderContext,
	parentStepID string,
	stepsExecuted *int,
) (string, error) {
	ref := lookupProviderRef(req.FlowSpec, step.ProviderRef)
	if ref == nil {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not in flow spec", step.Name, step.ProviderRef)
	}
	provider, ok := lookupProvider(providers, step.ProviderRef)
	if !ok {
		return "", fmt.Errorf("reviewer %q: provider_ref %q not registered", step.Name, step.ProviderRef)
	}

	strategy := resolveFailoverStrategy(req)
	candidates := collectCandidatesForRole(req.FlowSpec, "reviewer")

	invoker := func(ctx context.Context, pr ProviderRequest) (ProviderResponse, []string, error) {
		var failedAttempts []string
		resp, err := s.invokeProviderWithFailover(ctx, req, provider, ref, candidates, pr, strategy, 3, &failedAttempts)
		return resp, failedAttempts, err
	}

	return s.runReviewerLenses(ctx, req, lineage, providers, capabilities, step, rc,
		parentStepID, stepsExecuted, invoker, nil)
}

// combineLensResults merges the per-lens LensResults of a single review
// pass into one aggregated result that re-uses the first slot's lens name
// (the rest are appended under synthetic "all-lens" semantics). For
// gentle-ai compatibility the combined result carries the original lenses
// in a fresh LensResult whose Lens field is the empty Lens so consumers
// don't conflate it with a real per-lens slot.
//
// Wait - that breaks LensResult.Validate because Lens must be a known
// lens. Instead we aggregate the findings directly: the result's Lens is
// set to the first lens in the pass and the Findings slice concatenates
// every lens's findings. Counters are still updated per-call by
// AppendLensResult, so severity rollups remain correct.
func combineLensResults(pass []orchestration.LensResult) orchestration.LensResult {
	if len(pass) == 0 {
		return orchestration.LensResult{}
	}
	combined := orchestration.LensResult{Lens: pass[0].Lens}
	for _, lr := range pass {
		combined.Findings = append(combined.Findings, lr.Findings...)
	}
	return combined
}

// runCorrection is a thin wrapper over runImplementer that also measures
// changed lines against the previous implementer output.
//
// The correction prompt receives both the reviewer findings (as
// {{previous_output}}) and the previous implementer output (as
// {{previous_diff}}), so the Implementer can fix precisely the flagged
// locations without regenerating everything from scratch.
func (s *Service) runCorrection(
	ctx context.Context,
	req RunFlowRequest,
	lineage *orchestration.Lineage,
	providers map[string]Provider,
	capabilities map[string]governance.ResolvedCapabilities,
	implStep orchestration.StepSpec,
	rc renderContext,
	previousOutput, parentStepID string,
	stepsExecuted *int,
	reviewerFeedback string,
	observeWorkspace func() (*orchestration.ReviewWorkspace, error),
) (string, error) {
	provider, ok := lookupProvider(providers, implStep.ProviderRef)
	if !ok {
		return "", fmt.Errorf("correction: provider_ref %q not registered", implStep.ProviderRef)
	}
	ref := lookupProviderRef(req.FlowSpec, implStep.ProviderRef)
	if ref == nil {
		return "", fmt.Errorf("correction: provider_ref %q not in flow spec", implStep.ProviderRef)
	}
	if err := requireCapabilities(provider, req.RequiredCapabilities); err != nil {
		return "", err
	}

	// S3/S8: the correction receives the typed variable set. previous_output is
	// the reference to the corrected step, never its content; the findings, the
	// diff and the composite of the compatibility window have their own names.
	promptVars := correctionVars(rc, reviewerFeedback, previousOutput)
	// S1 pre-hook for the correction turn (an implementer turn): the same
	// retrieved memory the implementer saw, so corrections keep prior
	// decisions in scope.
	memoryBlock := s.applyMemoryPreHook(ctx, req, &rc)
	promptVars["retrieved_context"] = FormatRetrievedContext(rc.RetrievedContext)
	rendered, err := renderTemplate(implStep.PromptTemplate, promptVars, req.variablePolicy())
	if err != nil {
		return "", fmt.Errorf("correction: %w", err)
	}
	parts := promptParts{}
	if memoryBlock != "" && !strings.Contains(rendered.Text, strings.TrimSpace(rc.RetrievedContext)) {
		parts.addUsage("memory", memoryBlock, memorySource(lineage), rc.MemoryBudgets)
	}
	parts.add("step_template", rendered.Text, stepTemplateSource(lineage, implStep.Name))
	if !strings.Contains(rendered.Text, orchestration.VerificationEvidenceInstructions) {
		parts.add("verification_evidence", orchestration.VerificationEvidenceInstructions, localSource("VerificationEvidenceInstructions"))
	}
	prompt := parts.join()

	if err := s.checkExecutionBudget(req, lineage, prompt); err != nil {
		return "", err
	}

	stepID, err := orchestration.NewStepID()
	if err != nil {
		return "", err
	}
	call, err := freezeCall(ctx, req.Sink, lineage, ref, "correction", stepID, parentStepID, parts, promptVars, rendered.Unresolved, req.contextWindowFor(ref.Model))
	if err != nil {
		return "", err
	}
	prompt = call.Prompt
	startedAt := time.Now().UTC()
	lineage.SetCurrentStep(stepID, orchestration.StepKindCorrection, "", startedAt)
	_ = req.Sink.Save(ctx, lineage)

	path, err := historyPath(req, provider, lineage, ref, lastProviderSession(lineage, workStep), projectHistory(lineage))
	if err != nil {
		return "", fmt.Errorf("correction: resume session: %w", err)
	}
	resp, err := provider.Complete(ctx, ProviderRequest{
		Provider: ref.Provider, Model: ref.Model, Prompt: prompt, WorkspaceDir: req.WorkspaceDir, Capabilities: capabilities[implStep.ProviderRef], CapabilityRecords: capabilityRecords(req.capabilityRecords, capabilities[implStep.ProviderRef]), Vars: promptVars, ContextPackage: call.Package,
		SessionID: path.SessionID, History: path.History, HistoryDegraded: path.Degraded,
		LiveWriter: req.LiveWriter,
	})
	if err != nil {
		return "", fmt.Errorf("correction: %w", err)
	}
	call.Package.recordReported(resp)

	// S2: Si el Implementer reporta plan incoherente en la corrección,
	// detener y devolver a planificación.
	if detectPlanIncoherente(resp.Output) {
		return "", ErrPlanIncoherente
	}

	// S1: Validar secciones obligatorias de apply.md en la corrección. Cuando
	// faltan secciones se sintetiza el apply.md y se conserva la salida real,
	// consistente con el comportamiento del Implementer.
	resp = applyMDOrSynthesize(ctx, req, lineage, resp)

	changedLines := provider.CountChangedLines(previousOutput, resp.Output)

	sr := BuildStepRecord(lineage.ID, stepID, parentStepID, *stepsExecuted,
		orchestration.StepKindCorrection, "", ref, call.Package.PromptHash, resp, startedAt, nil)
	AttachPromptProvenance(sr, call.Package, call.Ref)
	RecordOwnEstimate(sr, prompt, resp.Output)
	sr.ChangedLines = changedLines
	if observeWorkspace != nil {
		sr.ReviewWorkspace, err = observeWorkspace()
		if err != nil {
			return "", err
		}
	}
	if err := lineage.AppendStep(sr); err != nil {
		return "", fmt.Errorf("correction: append: %w", err)
	}
	*stepsExecuted++
	if err := req.Sink.Save(ctx, lineage); err != nil {
		return "", fmt.Errorf("correction: persist: %w", err)
	}
	// Best effort: learnings are a Plus, never a condition of the flow.
	persistLearningsBestEffort(ctx, req.LearningsSink, req.LearningsSlug, resp.Output, nil, lineage.ID, "correction", string(lineage.State))
	// S2 post-hook: capture declared decisions from the corrected apply.md.
	s.captureDecisionBestEffort(ctx, req, lineage.ID, "correction", resp.Output, false)
	return stepID, nil
}

// normalizeFindings assigns fresh IDs to findings that lack one and
// validates each finding. Used by runReviewer before attaching to a
// LensResult.
func (s *Service) normalizeFindings(lens orchestration.Lens, in []orchestration.Finding) ([]orchestration.Finding, error) {
	out := make([]orchestration.Finding, 0, len(in))
	for _, f := range in {
		if f.ID == "" {
			id, err := orchestration.NewFindingID()
			if err != nil {
				return nil, err
			}
			f.ID = id
		}
		if f.Lens == "" {
			f.Lens = lens
		} else if f.Lens != lens {
			return nil, fmt.Errorf("finding lens %q does not match step lens %q", f.Lens, lens)
		}
		if err := f.Validate(); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// lensFindings turns the answer of a lens into the findings of that lens.
//
// A reviewer whose answer the engine could not read has not approved
// anything. Treating an unreadable answer as an answer without findings
// is how a review that found three major problems used to approve the
// work it was reviewing, so an unreadable answer becomes a critical
// finding and the lineage escalates saying why.
func (s *Service) lensFindings(lens orchestration.Lens, resp ProviderResponse) ([]orchestration.Finding, error) {
	in := make([]orchestration.Finding, 0, len(resp.Findings)+1)
	in = append(in, resp.Findings...)
	if resp.FindingsParseError != "" {
		in = append(in, unreadableReviewFinding(lens, resp.FindingsParseError))
	}
	return s.normalizeFindings(lens, in)
}

// unreadableReviewFinding describes a review the engine could not read.
//
// The id is derived from the lens and the error, so the same unreadable
// answer always seals the same finding.
func unreadableReviewFinding(lens orchestration.Lens, parseErr string) orchestration.Finding {
	sum := sha256.Sum256([]byte(string(lens) + "|" + parseErr))
	return orchestration.Finding{
		ID:       "f_" + hex.EncodeToString(sum[:8]),
		Lens:     lens,
		Location: "reviewer-output",
		Severity: orchestration.SeverityCritical,
		Claim:    "the reviewer output could not be read as findings: " + parseErr,
	}
}

// decideTerminal inspects the lineage's most recent LensResult and decides
// the next terminal state:
//
//   - StateApproved when the most recent lens pass produced no non-info
//     findings
//   - StateCorrectionRequired when the most recent lens pass produced
//     fixable findings (Minor/Major); the caller checks the budget
//   - StateEscalated when the most recent lens pass produced at least one
//     Critical finding, or when no lens results exist at all (a reviewer
//     produced zero output)
//
// The decision uses the most recent LensResult rather than the cumulative
// Counters because Counters are intentionally cumulative for the terminal
// Receipt, but a correction cycle should be re-evaluated against the fresh
// reviewer's output.
func decideTerminal(l *orchestration.Lineage) sdomain.State {
	results := l.LensResultsList()
	if len(results) == 0 {
		return sdomain.StateEscalated
	}
	last := results[len(results)-1]
	hasCrit, hasFixable := false, false
	for _, f := range last.Findings {
		switch f.Severity {
		case orchestration.SeverityCritical:
			hasCrit = true
		case orchestration.SeverityMajor, orchestration.SeverityMinor:
			hasFixable = true
		}
	}
	if hasCrit {
		return sdomain.StateEscalated
	}
	if !hasFixable {
		return sdomain.StateApproved
	}
	return sdomain.StateCorrectionRequired
}

// aggregateReviewerFeedback concatenates the claim of every fixable finding
// across the lens results, producing the prompt context for the next
// correction implementer.
func aggregateReviewerFeedback(l *orchestration.Lineage) string {
	var b strings.Builder
	for _, lr := range l.LensResultsList() {
		for _, f := range lr.Findings {
			if f.Severity == orchestration.SeverityInfo {
				continue
			}
			fmt.Fprintf(&b, "[%s][%s][%s] %s\n", f.Lens, f.Severity, f.Location, f.Claim)
		}
	}
	return strings.TrimSpace(b.String())
}

func mergeVars(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// implementerIndex finds the index of the implementer step that precedes
// the reviewer step with name `reviewerName` in the FlowSpec.
func implementerIndex(spec *orchestration.FlowSpec, reviewerName string) int {
	for i, s := range spec.Steps {
		if s.Name == reviewerName {
			// walk back to the previous implementer
			for j := i - 1; j >= 0; j-- {
				if strings.EqualFold(spec.Steps[j].Role, "implementer") {
					return j
				}
			}
			return -1
		}
	}
	return -1
}

type resolvedProfiles struct {
	byRef   map[string]governance.ResolvedCapabilities
	ordered []governance.ResolvedCapabilities
	records map[string]CapabilityRecords
}

// resolveProfiles performs deterministic, fail-fast profile resolution before
// lineage creation or any provider invocation. A profile is resolved once even
// when multiple provider references select it.
func resolveProfiles(ctx context.Context, req RunFlowRequest) (resolvedProfiles, error) {
	out := resolvedProfiles{byRef: make(map[string]governance.ResolvedCapabilities), records: make(map[string]CapabilityRecords)}
	used := make(map[string]bool)
	for _, step := range req.FlowSpec.Steps {
		if ref := lookupProviderRef(req.FlowSpec, step.ProviderRef); ref != nil && ref.ProfileID != "" {
			used[ref.Name] = true
		}
	}
	cache := make(map[string]governance.ResolvedCapabilities)
	for _, ref := range req.FlowSpec.Providers {
		if ref.ProfileID == "" || !used[ref.Name] {
			continue
		}
		resolved, ok := cache[ref.ProfileID]
		if !ok {
			if req.CapabilityResolver == nil {
				return resolvedProfiles{}, fmt.Errorf("run_flow: profile %q requires a CapabilityResolver", ref.ProfileID)
			}
			var err error
			resolved, err = req.CapabilityResolver.ResolveProfile(ctx, ref.ProfileID)
			if err != nil {
				return resolvedProfiles{}, fmt.Errorf("run_flow: resolve profile %q: %w", ref.ProfileID, err)
			}
			cache[ref.ProfileID] = resolved
			out.ordered = append(out.ordered, resolved)
			if catalog, ok := req.CapabilityResolver.(CapabilityCatalog); ok {
				profile, err := catalog.GetAgentProfile(ctx, ref.ProfileID)
				if err != nil {
					return resolvedProfiles{}, fmt.Errorf("run_flow: load profile %q: %w", ref.ProfileID, err)
				}
				skills, err := catalog.ListSkills(ctx)
				if err != nil {
					return resolvedProfiles{}, fmt.Errorf("run_flow: load skills: %w", err)
				}
				servers, err := catalog.ListMCPServers(ctx)
				if err != nil {
					return resolvedProfiles{}, fmt.Errorf("run_flow: load MCP servers: %w", err)
				}
				out.records[ref.ProfileID] = SelectCapabilityRecords(profile, skills, servers)
			}
		}
		out.byRef[ref.Name] = resolved
	}
	return out, nil
}

// validateRequest runs the v0.1 pre-flight checks.
func validateRequest(req RunFlowRequest) error {
	if req.FlowSpec == nil {
		return fmt.Errorf("run_flow: FlowSpec is required")
	}
	if strings.TrimSpace(req.Task) == "" {
		return fmt.Errorf("run_flow: Task is required")
	}
	if len(req.Providers) == 0 {
		return fmt.Errorf("run_flow: at least one Provider is required")
	}
	if req.Sink == nil {
		return fmt.Errorf("run_flow: Sink is required")
	}
	return nil
}

// requireCapabilities rejects a step whose adapter does not declare what the
// request requires. A requirement selects a safe path (replay instead of a
// session, a fallback that also satisfies it); it never widens permission,
// because the role guard and the policy remain the boundary (ADR 0044 D7).
func requireCapabilities(provider Provider, required []string) error {
	if err := ValidateRequiredCapabilities(provider, required); err != nil {
		return fmt.Errorf("run_flow: %w", err)
	}
	return nil
}

// DefaultHistoryBudgetTokens is the replay budget when the window of the
// model is unknown: a declared cap, not a count of messages (ADR 0045 D3).
const DefaultHistoryBudgetTokens = 8000

// SessionPath is what the engine hands a provider for one turn: the session
// to continue when the adapter declares it can, or the history to replay when
// it cannot (ADR 0044 D8).
type SessionPath struct {
	SessionID string
	History   []Turn
	// Degraded names the persisted steps whose request turn was not
	// persisted: their output is replayed, their request is not invented.
	Degraded []string
}

// ChooseSessionPath decides resume versus replay from the declared
// SessionContinuity: an adapter without it receives the history and never a
// session id it cannot use, and one with it continues the session instead of
// paying to resend what the session holds. Every route decides here.
func ChooseSessionPath(p Provider, sessionID string, history []Turn) SessionPath {
	if DeclaredCapabilities(p)[ProviderCapabilitySessionContinuity] {
		return SessionPath{SessionID: sessionID}
	}
	return SessionPath{History: history}
}

// BoundHistory keeps the most recent turns that fit the token budget,
// measured with the package counter. A fixed number of turns is not a bound:
// twenty short turns and twenty huge ones do not cost the same (ADR 0045 S4).
func BoundHistory(turns []Turn, budgetTokens int) []Turn {
	if budgetTokens <= 0 {
		budgetTokens = DefaultHistoryBudgetTokens
	}
	counter := contextmgmt.NewHeuristicCounter()
	used, start := 0, len(turns)
	for i := len(turns) - 1; i >= 0; i-- {
		cost := counter.CountTokens(turns[i].Content)
		// The last turn is kept even when it alone exceeds the budget: an
		// empty replay is worse than an oversized one.
		if start < len(turns) && used+cost > budgetTokens {
			break
		}
		used += cost
		start = i
	}
	return turns[start:]
}

// replayBudget is the token budget of a replay: the package budget of the
// step's own model when known (WU2), the declared default otherwise.
func (r RunFlowRequest) replayBudget(model string) int {
	if window := r.contextWindowFor(model); window.PackageBudget != nil {
		return *window.PackageBudget
	}
	return DefaultHistoryBudgetTokens
}

// historyProjection is the replay view of a lineage: the persisted turns in
// order and the steps whose request was not persisted.
type historyProjection struct {
	Turns    []Turn
	Degraded []string
}

// ResumeSessionPath is ChooseSessionPath with verified resumption: a handle is
// checked against its owner, provider and model before it is sent, and a
// mismatch is a typed error instead of a silent new session (ADR 0048 D4). A
// provider without continuity replays and the handle is neither sent nor
// retired.
func ResumeSessionPath(p Provider, owner orchestration.SessionOwner, ref orchestration.ProviderRef, stored *orchestration.ProviderSession, ownerResumable bool, history []Turn) (SessionPath, error) {
	if stored == nil {
		return ChooseSessionPath(p, "", history), nil
	}
	path := ChooseSessionPath(p, stored.ID, history)
	if path.SessionID == "" {
		return path, nil
	}
	id, err := orchestration.ResolveProviderSession(owner, ref, stored, ownerResumable)
	if err != nil {
		return SessionPath{}, err
	}
	path.SessionID = id
	return path, nil
}

// lineageSessionPath decides the session path of a lineage route: the owner is
// the lineage, not the attempt or the worktree, and a terminal lineage or one
// that already closed the handle cannot resume it (ADR 0048 D2, D4, D5).
func lineageSessionPath(provider Provider, lineage *orchestration.Lineage, ref orchestration.ProviderRef, stored *orchestration.ProviderSession, budget int, projection historyProjection) (SessionPath, error) {
	resumable := !lineage.State.Terminal()
	if stored != nil {
		resumable = resumable && !lineage.ProviderSessionClosed(stored.ID)
	}
	path, err := ResumeSessionPath(provider,
		orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: lineage.ID},
		ref, stored, resumable, BoundHistory(projection.Turns, budget))
	if err != nil {
		return SessionPath{}, err
	}
	path.Degraded = projection.Degraded
	return path, nil
}

// historyPath is lineageSessionPath with the replay budget of the step's model.
func historyPath(req RunFlowRequest, provider Provider, lineage *orchestration.Lineage, ref *orchestration.ProviderRef, stored *orchestration.ProviderSession, projection historyProjection) (SessionPath, error) {
	return lineageSessionPath(provider, lineage, *ref, stored, req.replayBudget(ref.Model), projection)
}

// readProviderSession reads a stored identity and keeps the legacy handle: a
// string without metadata is read as an identity with only its id, to be
// adopted once after a successful turn (ADR 0048 D3).
func readProviderSession(id string, typed *orchestration.ProviderSession) *orchestration.ProviderSession {
	if typed != nil && strings.TrimSpace(typed.ID) != "" {
		return typed
	}
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return &orchestration.ProviderSession{ID: id}
}

// stepKind matches the sealed steps of one kind.
func stepKind(kind orchestration.StepKind) func(*orchestration.StepRecord) bool {
	return func(step *orchestration.StepRecord) bool { return step.Kind == kind }
}

// workStep matches the implementer and correction turns: a correction
// continues the thread the implementer opened.
func workStep(step *orchestration.StepRecord) bool {
	return step.Kind == orchestration.StepKindImplementer || step.Kind == orchestration.StepKindCorrection
}

// lastProviderSession returns the identity of the session of the most recent
// sealed step that matches, so a route resumes the session it opened and never
// invents one. A legacy step reads its handle as an ownerless identity.
func lastProviderSession(lineage *orchestration.Lineage, match func(*orchestration.StepRecord) bool) *orchestration.ProviderSession {
	steps := lineage.StepsList()
	for i := len(steps) - 1; i >= 0; i-- {
		if !match(steps[i]) {
			continue
		}
		stored := readProviderSession(steps[i].ProviderSessionID, steps[i].ProviderSession)
		if stored == nil {
			continue
		}
		if !stored.HasOwner() && stored.Provider == "" {
			// A step sealed before identity existed still names who ran it:
			// the pair is metadata, not an owner (ADR 0048 D3-D4).
			stored = &orchestration.ProviderSession{ID: stored.ID, Provider: steps[i].Provider, Model: steps[i].Model}
		}
		return stored
	}
	return nil
}

// planRevisionSession returns the identity of the session of the latest plan
// revision, typed when it exists and legacy otherwise.
func planRevisionSession(lineage *orchestration.Lineage) *orchestration.ProviderSession {
	if len(lineage.PlanRevisions) == 0 {
		return nil
	}
	revision := lineage.PlanRevisions[len(lineage.PlanRevisions)-1]
	return readProviderSession(revision.ProviderSessionID, revision.ProviderSession)
}

// formalStep marks the turns that decide: a plan and its review are formal,
// so compaction never replaces them (ADR 0045 D4).
func formalStep(kind orchestration.StepKind) bool {
	switch kind {
	case orchestration.StepKindOrchestrator, orchestration.StepKindPlanner, orchestration.StepKindPlanReview:
		return true
	}
	return false
}

// projectHistory projects the sealed steps of a lineage into replay turns,
// in order. The request of a step is only replayed when the lineage persisted
// it: the task of the first turn and the feedback of a planner revision. Any
// other request is marked degraded instead of paraphrased (ADR 0045 D3).
func projectHistory(lineage *orchestration.Lineage) historyProjection {
	revisions := make(map[string]*orchestration.PlanRevision)
	for i := range lineage.PlanRevisions {
		revisions[lineage.PlanRevisions[i].StepID] = &lineage.PlanRevisions[i]
	}
	var projection historyProjection
	seeded := false
	for _, step := range lineage.StepsList() {
		if strings.TrimSpace(step.Output) == "" {
			continue
		}
		request, requestID := "", ""
		if revision := revisions[step.StepID]; revision != nil && revision.Feedback != "" {
			request, requestID = revision.Feedback, fmt.Sprintf("plan-revision/%d/request", revision.Revision)
		} else if !seeded && strings.TrimSpace(lineage.Task) != "" {
			request, requestID = lineage.Task, "task/"+lineage.ID
		}
		if request != "" {
			projection.Turns = append(projection.Turns, Turn{
				ID: requestID, Role: "user", Content: request, Sequence: step.Sequence,
			})
		} else {
			projection.Degraded = append(projection.Degraded, step.StepID)
		}
		seeded = true
		projection.Turns = append(projection.Turns, Turn{
			ID: step.StepID, Role: "assistant", Content: step.Output,
			Sequence: step.Sequence, Formal: formalStep(step.Kind),
		})
	}
	return projection
}

// buildProviderIndex validates that every registered Provider has a unique
// name and returns the name → provider lookup map.
func buildProviderIndex(ps []Provider) (map[string]Provider, error) {
	idx := make(map[string]Provider, len(ps))
	for _, p := range ps {
		if p.Name() == "" {
			return nil, fmt.Errorf("provider with empty name rejected")
		}
		if _, dup := idx[p.Name()]; dup {
			return nil, fmt.Errorf("duplicate provider %q", p.Name())
		}
		idx[p.Name()] = p
	}
	return idx, nil
}

// lookupProvider returns the registered provider for a ProviderRef name.
func lookupProvider(idx map[string]Provider, name string) (Provider, bool) {
	p, ok := idx[name]
	return p, ok
}

// lookupProviderRef finds the concrete (provider, model) for a ProviderRef
// name in the FlowSpec.
func lookupProviderRef(spec *orchestration.FlowSpec, name string) *orchestration.ProviderRef {
	for i := range spec.Providers {
		if spec.Providers[i].Name == name {
			return &spec.Providers[i]
		}
	}
	return nil
}

// resolveFailoverStrategy returns the strategy configured on the request,
// falling back to StrictFailoverStrategy when none is set.
func resolveFailoverStrategy(req RunFlowRequest) FailoverStrategy {
	if req.FailoverStrategy != nil {
		return req.FailoverStrategy
	}
	return StrictFailoverStrategy{}
}

// collectCandidatesForRole returns all ProviderRef entries in the FlowSpec
// that are referenced by steps with the given role. It deduplicates by
// ProviderRef name and preserves declaration order.
func collectCandidatesForRole(spec *orchestration.FlowSpec, role string) []orchestration.ProviderRef {
	seen := make(map[string]bool)
	var candidates []orchestration.ProviderRef
	for _, step := range spec.Steps {
		if strings.ToLower(strings.TrimSpace(step.Role)) != role {
			continue
		}
		if seen[step.ProviderRef] {
			continue
		}
		seen[step.ProviderRef] = true
		if ref := lookupProviderRef(spec, step.ProviderRef); ref != nil {
			candidates = append(candidates, *ref)
		}
	}
	return candidates
}

// invokeProviderWithFailover wraps a single provider.Complete call with the
// configured FailoverStrategy. On quota-exhaustion errors it rotates to the
// next candidate provider (up to maxRetries attempts). If all candidates
// exhaust quota, it returns ErrAllProvidersExhausted.
//
// failedAttempts is a slice that records the provider names that were tried
// and failed; it is appended to the StepRecord telemetry so the lineage
// preserves the cascade trace without mutating the original step.
func (s *Service) invokeProviderWithFailover(
	ctx context.Context,
	req RunFlowRequest,
	provider Provider,
	ref *orchestration.ProviderRef,
	candidates []orchestration.ProviderRef,
	providerReq ProviderRequest,
	strategy FailoverStrategy,
	maxRetries int,
	failedAttempts *[]string,
) (ProviderResponse, error) {
	*failedAttempts = nil
	if err := requireCapabilities(provider, req.RequiredCapabilities); err != nil {
		return ProviderResponse{}, err
	}
	if resetter, ok := strategy.(interface{ Reset() }); ok {
		resetter.Reset()
	}

	currentProvider := provider
	currentRef := ref
	lastResp := ProviderResponse{}
	var lastErr error
	// Keep the typed cause so the worker still recognizes a rate limit.
	exhausted := func() error {
		return errors.Join(fmt.Errorf("%w: tried %s", ErrAllProvidersExhausted, strings.Join(*failedAttempts, ", ")), lastErr)
	}

	for attempt := 0; attempt <= maxRetries; attempt++ {
		resp, err := currentProvider.Complete(ctx, providerReq)
		if err == nil && resp.StopReason == "" {
			// Success — return immediately.
			return resp, nil
		}

		*failedAttempts = append(*failedAttempts, currentRef.Name)

		// If the error is not a quota-exhaustion error, propagate it.
		if !strategy.IsQuotaExhausted(err, resp) {
			return resp, err
		}

		lastResp, lastErr = resp, err

		// Try to get the next candidate.
		nextRef, ok := strategy.NextCandidate(ctx, "", *currentRef, candidates, err)
		if !ok {
			// No more candidates — all exhausted.
			return lastResp, exhausted()
		}

		// Resolve the next provider from the registry.
		nextProvider, found := lookupProvider(buildProviderIndexFromSlice(req.Providers), nextRef.Name)
		if !found {
			return lastResp, exhausted()
		}
		// A fallback selects a safe path: it never moves the step onto an
		// adapter that lacks what the request requires (ADR 0044 D7).
		if err := requireCapabilities(nextProvider, req.RequiredCapabilities); err != nil {
			return lastResp, err
		}

		// A session belongs to the provider and model that opened it: a
		// fallback never receives another adapter's handle (ADR 0048 D2/D4).
		if nextRef.Provider != currentRef.Provider || nextRef.Model != currentRef.Model {
			providerReq.SessionID = ""
		}
		currentProvider = nextProvider
		currentRef = &nextRef
		// Update the request to target the new provider.
		providerReq.Provider = nextRef.Provider
		providerReq.Model = nextRef.Model
	}

	return lastResp, exhausted()
}

// buildProviderIndexFromSlice builds a name → Provider map from a slice.
func buildProviderIndexFromSlice(ps []Provider) map[string]Provider {
	idx := make(map[string]Provider, len(ps))
	for _, p := range ps {
		idx[p.Name()] = p
	}
	return idx
}
