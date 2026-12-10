package run_flow_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// delegatedMaterializer records where the output of a step was written.
//
// The delegated run hands the path to the review, and the review reads the
// work from there: the context travels by reference.
type delegatedMaterializer struct {
	mu    sync.Mutex
	paths []string
}

func (m *delegatedMaterializer) Materialize(stepID, content string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := fmt.Sprintf("/tmp/%s.md", stepID)
	m.paths = append(m.paths, path)
	return path, nil
}

func (m *delegatedMaterializer) written() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.paths))
	copy(out, m.paths)
	return out
}

// delegatedRole builds a role of a delegated run.
func delegatedRole(id, ref, provider, model string) run_flow.DelegatedRole {
	return run_flow.DelegatedRole{
		Profile: governance.AgentProfile{ID: id, Version: "1.0.0", Provider: provider, Model: model},
		Ref:     ref,
	}
}

// delegatedRequest builds the request of a delegated run.
func delegatedRequest(worker, reviewer *scriptedProvider, sink run_flow.LineageSink, m run_flow.OutputMaterializer) run_flow.DelegatedRunRequest {
	return run_flow.DelegatedRunRequest{
		Task:                     "add a /ping endpoint",
		LineageName:              "delegate:implementer",
		Worker:                   delegatedRole("implementer", "worker", "mock", "a-model"),
		Reviewer:                 delegatedRole("reviewer", "reviewer", "mock", "a-model"),
		Lenses:                   orchestration.NativeLenses(),
		WorkPrompt:               "Do the work.",
		ReviewPromptTemplate:     "Review the work at {{work}}.",
		CorrectionPromptTemplate: "Fix the work at {{work}}: {{reviewer_feedback}}",
		WorkerProvider:           worker,
		ReviewerProvider:         reviewer,
		Sink:                     sink,
		Materializer:             m,
	}
}

type promptCapturingProvider struct {
	scriptedProvider
	lastPrompt string
}

func (p *promptCapturingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.lastPrompt = req.Prompt
	return p.scriptedProvider.Complete(ctx, req)
}

type nonReadingCapturingProvider struct {
	promptCapturingProvider
}

func (p *nonReadingCapturingProvider) ReadsWorkspace() bool {
	return false
}

// TestTheDelegatedRunAdaptsPromptForNonWorkspaceReader verifies that when the reviewer
// does not implement WorkspaceReader, the prompt receives the work output and change listing inline
// rather than file paths, and no extra change file is materialized.
func TestTheDelegatedRunAdaptsPromptForNonWorkspaceReader(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nfunc Ping() string { return \"pong\" }", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "[]", DurationMs: 10}
	reviewer := &nonReadingCapturingProvider{
		promptCapturingProvider: promptCapturingProvider{
			scriptedProvider: scriptedProvider{name: "http_reviewer", resp: []run_flow.ProviderResponse{
				empty, empty, empty, empty, empty,
			}},
		},
	}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}

	req := delegatedRequest(worker, &reviewer.scriptedProvider, sink, materializer)
	req.ReviewerProvider = reviewer
	req.ReviewPromptTemplate = "Review work:\n{{work}}\nChanges:\n{{change}}"

	res, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res.TerminalState)
	}
	// The prompt must contain the actual work output inline
	if !strings.Contains(reviewer.lastPrompt, "func Ping() string { return \"pong\" }") {
		t.Errorf("prompt does not contain inline work output:\n%s", reviewer.lastPrompt)
	}
	// The prompt must contain inline change description
	if !strings.Contains(reviewer.lastPrompt, "(no file changed in the workspace)") {
		t.Errorf("prompt does not contain inline change listing:\n%s", reviewer.lastPrompt)
	}
	// No change file was materialized, only the work step was materialized
	if len(materializer.written()) != 1 {
		t.Errorf("expected 1 file materialized, got %d: %v", len(materializer.written()), materializer.written())
	}
}

// TestTheDelegatedRunIsReviewedAndApproved covers the delegated run: the work
// runs, the review runs after it, and a work the review approves is
// approved.
func TestTheDelegatedRunIsReviewedAndApproved(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe work", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty, empty,
	}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}

	res, err := run_flow.NewService().RunDelegated(context.Background(),
		delegatedRequest(worker, reviewer, sink, materializer))
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res.TerminalState)
	}
	if res.WorkStepID == "" {
		t.Error("the run did not report the step of the work")
	}
	if !strings.Contains(res.Output, "the work") {
		t.Errorf("the run reports the output %q, want it to contain the work", res.Output)
	}
	// The work and one step per lens.
	if len(res.Lineage.StepsList()) != 6 {
		t.Fatalf("the lineage holds %d steps, want the work and the five lenses", len(res.Lineage.StepsList()))
	}
	lenses := 0
	for _, step := range res.Lineage.StepsList() {
		if step.Kind == orchestration.StepKindLens {
			lenses++
		}
	}
	if lenses != 5 {
		t.Errorf("the lineage holds %d lens steps, want five", lenses)
	}
	// The review reads the work from the file, not from the prompt.
	if len(materializer.written()) != 1 {
		t.Errorf("the run wrote %d files, want the one of the work", len(materializer.written()))
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Errorf("the receipt does not validate: %v", err)
	}
}

// TestTheDelegatedRunEscalatesWhenTheBudgetIsExhausted covers the bound: the
// corrections the review asks for are bounded by the budget of the work, and
// a work that exhausts it ends escalated.
func TestTheDelegatedRunEscalatesWhenTheBudgetIsExhausted(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "the work", DurationMs: 10},
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe work corrected\n+one line\n", DurationMs: 10},
	}, changedLinesHint: 5}
	finding := findingWithoutLens(t, "internal/x.go:1", orchestration.SeverityMajor, "the work does not hold")
	// The finding carries no lens: the engine attributes it to the lens
	// that ran the call, so the script does not have to know which call
	// answers which lens.
	withFinding := func() run_flow.ProviderResponse {
		return run_flow.ProviderResponse{Output: "the review", DurationMs: 10, Findings: []orchestration.Finding{finding}}
	}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		withFinding(), withFinding(), withFinding(), withFinding(), withFinding(),
		withFinding(), withFinding(), withFinding(), withFinding(), withFinding(),
	}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}
	req := delegatedRequest(worker, reviewer, sink, materializer)
	// The cap of the work: one correction of five lines is already more than
	// the work may change.
	req.BudgetLines = 5

	res, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}
	if res.Corrections != 1 {
		t.Errorf("the run took %d corrections, want the one the cap allows", res.Corrections)
	}
	if res.ChangedLines != 5 {
		t.Errorf("the corrections cost %d lines, want the 5 of the script", res.ChangedLines)
	}
	if res.BudgetLines != 5 {
		t.Errorf("the run reports the cap %d, want 5", res.BudgetLines)
	}
}

func TestDelegatedReviewCanResumeAfterQuotaFailure(t *testing.T) {
	for _, tc := range []struct {
		name             string
		explicitApproval bool
		firstPass        []run_flow.ProviderResponse
	}{
		{"automatic review", false, []run_flow.ProviderResponse{{StopReason: "HTTP 429 rate limit"}}},
		{"partial approved review", true, []run_flow.ProviderResponse{{Output: "[]"}, {StopReason: "HTTP 429 rate limit"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "sealed work"}}}
			reviewer := &scriptedProvider{name: "mock", resp: tc.firstPass}
			sink := newMemorySink()
			req := delegatedRequest(worker, reviewer, sink, &delegatedMaterializer{})
			req.Lenses = []orchestration.Lens{orchestration.LensSpecsContract, orchestration.LensReuseCohesion}
			req.RequireReviewApproval = tc.explicitApproval
			svc := run_flow.NewService()
			if tc.explicitApproval {
				checkpoint, err := svc.RunDelegated(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				req.ResumeLineage = checkpoint.Lineage
				req.ReviewDecision = "approve"
			}
			paused, err := svc.RunDelegated(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if paused.TerminalState != sdomain.StateAwaitingReviewApproval || !paused.AwaitingReviewApproval {
				t.Fatalf("pause = %+v", paused)
			}
			id := paused.Lineage.ID
			persisted, err := sink.Load(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(persisted.ReviewPauseReason, "429") || persisted.CurrentStepInfo() != nil {
				t.Fatalf("missing durable pause diagnosis: %+v", persisted)
			}
			if len(persisted.StepsList()) != len(tc.firstPass) || len(persisted.LensResultsList()) != 0 {
				t.Fatal("partial review was lost or treated as complete")
			}
			req.ResumeLineage = persisted
			req.ReviewDecision = "approve"
			req.ReviewerProvider = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "[]"}, {Output: "[]"}}}
			done, err := svc.RunDelegated(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if done.Lineage.ID != id || done.WorkStepID != paused.WorkStepID || done.TerminalState != sdomain.StateApproved || worker.CallCount() != 1 {
				t.Fatalf("retry changed lineage, work or verdict: %+v", done)
			}
			if err := done.Receipt.Validate(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type failingReviewSaveSink struct{ *memorySink }

func (s failingReviewSaveSink) Save(ctx context.Context, lineage *orchestration.Lineage) error {
	if lineage.State == sdomain.StateReviewing && len(lineage.LensResultsList()) != 0 {
		return fmt.Errorf("persistence error 429")
	}
	return s.memorySink.Save(ctx, lineage)
}

func TestDelegatedReviewPersistenceErrorsStillInvalidate(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "sealed work"}}}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "[]"}}}
	sink := failingReviewSaveSink{newMemorySink()}
	req := delegatedRequest(worker, reviewer, sink, &delegatedMaterializer{})
	req.Lenses = []orchestration.Lens{orchestration.LensSpecsContract}
	result, err := run_flow.NewService().RunDelegated(context.Background(), req)
	if err == nil || result.TerminalState != sdomain.StateInvalidated || result.AwaitingReviewApproval {
		t.Fatalf("want an invalidated result and a persistence error, got %+v, %v", result, err)
	}
}

func TestWorkerAsksAndContinuesInSameLineage(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: `PANDORX_NEEDS_INPUT {"question":"Which?","options":[{"label":"A,B"}]}`},
		{Output: "completed edits"},
	}}
	sink := newMemorySink()
	req := delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
	req.ReviewJobID = "job-one"
	req.RequireReviewApproval = true
	flow := run_flow.NewService()
	first, err := flow.RunDelegated(context.Background(), req)
	if err != nil || first.TerminalState != sdomain.StateNeedsInput {
		t.Fatalf("pause: %+v %v", first, err)
	}
	req.ResumeLineage = first.Lineage
	req.WorkPrompt += " Answer: A,B"
	next, err := flow.RunDelegated(context.Background(), req)
	if err != nil || next.TerminalState != sdomain.StateAwaitingReviewApproval || next.Lineage.ID != first.Lineage.ID || len(next.Lineage.StepsList()) != 2 {
		t.Fatalf("resume: %+v %v", next, err)
	}
}

func TestRunDelegatedRecordsTicketBaseInLineage(t *testing.T) {
	for _, test := range []struct {
		name    string
		baseSHA string
		branch  string
	}{
		{name: "ticket worktree", baseSHA: "0123456789abcdef", branch: "feat/ticket-slug"},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "sealed work"}}}
			req := delegatedRequest(worker, &scriptedProvider{name: "mock"}, newMemorySink(), &delegatedMaterializer{})
			req.InputBaseSHA, req.InputBranch, req.ReviewWorktree = test.baseSHA, test.branch, "/worktrees/ticket-slug"
			req.RequireReviewApproval = true
			result, err := run_flow.NewService().RunDelegated(context.Background(), req)
			if err != nil {
				t.Fatalf("RunDelegated: %v", err)
			}
			if result.Lineage.InputBaseSHA != test.baseSHA || result.Lineage.InputBranch != test.branch {
				t.Fatalf("lineage base = %q/%q, want %q/%q", result.Lineage.InputBaseSHA, result.Lineage.InputBranch, test.baseSHA, test.branch)
			}
		})
	}
}
