package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type setupFlowRunner struct {
	config    *manage_config.Service
	workspace string
	dbPath    string
}

func (r setupFlowRunner) RunRequirement(ctx context.Context, request tui.RequirementRequest) (tui.RequirementResult, error) {
	assignments, err := r.config.GetRoleAssignments(ctx)
	if err != nil {
		return tui.RequirementResult{}, fmt.Errorf("read role assignments: %w", err)
	}
	models, err := r.config.GetCombinedCatalog(ctx)
	if err != nil {
		return tui.RequirementResult{}, fmt.Errorf("read model catalog: %w", err)
	}
	roleModels := []struct{ role, model string }{
		{"orchestrator", assignments.OrchestratorModel},
		{"planner", assignments.PlannerModel},
		{"implementer", assignments.ImplementerModel},
		{"reviewer", assignments.ReviewerModel},
	}
	providersByRole := make(map[string]string, len(roleModels))
	modelWindows := make(map[string]int, len(models))
	for _, model := range models {
		if model.MaxContextTokens > 0 {
			modelWindows[model.ID] = model.MaxContextTokens
		}
	}
	selections := make([]string, 0, len(roleModels))
	for _, item := range roleModels {
		model, ok := lookupModel(models, item.model)
		if !ok {
			return tui.RequirementResult{}, fmt.Errorf("role %s references unknown model %q", item.role, item.model)
		}
		if !governance.RuntimeHasAdapter(model.Provider) {
			return tui.RequirementResult{}, fmt.Errorf("the selected %s model %q has no run_flow adapter yet", model.Provider, model.ID)
		}
		providersByRole[item.role] = model.Provider
		selections = append(selections, model.Provider+":"+item.role)
	}
	sort.Strings(selections)
	providers, err := orchcli.BuildProviders(strings.Join(selections, ","), r.config)
	if err != nil {
		return tui.RequirementResult{}, fmt.Errorf("configure flow providers: %w", err)
	}

	spec := pddFlowSpec(roleModels, providersByRole)
	if err := spec.Validate(); err != nil {
		return tui.RequirementResult{}, fmt.Errorf("validate PDD flow: %w", err)
	}
	sink, err := orchsqlite.Open(r.dbPath)
	if err != nil {
		return tui.RequirementResult{}, fmt.Errorf("open lineage store: %w", err)
	}
	defer sink.Close()
	capabilities, err := manage_capabilities.NewService(sink)
	if err != nil {
		return tui.RequirementResult{}, err
	}
	projectSource := projectsqlite.NewSearchSource(sink.DB())
	retriever := newMemoryContextRetriever(
		projectSource,
		orchsqlite.NewLineageSearchSource(sink.DB()),
		projectSource,
	)
	approvals := pddsqlite.NewApprovalStoreSQLite(sink.DB())
	// The lineage belongs to the conversation that opened the plan. The chat
	// resolves it from its active scope; a caller without one (the flow used
	// outside the chat) keeps the general thread of the workspace.
	chatSessionID := request.ChatSessionID
	if chatSessionID == "" {
		chatSessionID = workspaceChatSessionID(r.workspace)
	}
	result, err := run_flow.NewService().
		WithContextRetriever(retriever).
		WithApprovalLedger(approvals).
		WithProjector(&refinement.Projector{
			Ledger: approvals, Mirror: pddsqlite.NewBoardStoreSQLite(sink.DB()), WorkspaceDir: r.workspace,
		}).
		Run(ctx, run_flow.RunFlowRequest{
			WorkspaceDir: r.workspace, FlowSpec: spec, Task: request.Task, LineageID: request.LineageID,
			ChatSessionID: chatSessionID,
			PlanDecision:  request.PlanDecision, PlanRevision: request.PlanRevision, PlanFeedback: request.PlanFeedback,
			Providers: providers, CapabilityResolver: capabilities, Sink: sink, StorePath: r.dbPath,
			ModelContextWindows: modelWindows,
		})
	if err != nil {
		return tui.RequirementResult{}, err
	}
	if result.PlanningQuestion != "" {
		return tui.RequirementResult{Summary: result.PlanningQuestion + " " + result.PlanningReason}, nil
	}
	response := tui.RequirementResult{
		LineageID: result.Lineage.ID, State: string(result.TerminalState),
		AwaitingPlanApproval: result.AwaitingPlanApproval, PlanRevision: result.PlanRevision,
		PlanReview: result.PlanReview,
	}
	if len(result.Lineage.PlanRevisions) > 0 {
		for _, step := range result.Lineage.StepsList() {
			if step.StepID == result.Lineage.PlanRevisions[len(result.Lineage.PlanRevisions)-1].StepID {
				response.Plan = step.Output
				break
			}
		}
	}
	if result.PlanningReason != "" {
		response.Plan = "Fase de planificación: " + result.PlanningReason + ". Diseño para aprobación en " + result.Lineage.ReviewWorktree + ".\n\n" + response.Plan
	}
	if !result.AwaitingPlanApproval {
		if request.PlanDecision == "reject" {
			response.Summary = fmt.Sprintf("Plan rechazado; la implementación no se ejecutó. Lineage: %s", result.Lineage.ID)
		} else {
			response.Summary = fmt.Sprintf("Flujo PDD finalizado con estado %s. Lineage: %s", result.TerminalState, result.Lineage.ID)
		}
	}
	return response, nil
}

func (r setupFlowRunner) PendingCheckpoint(ctx context.Context, scope tui.PendingScope) (*tui.PendingPlan, error) {
	sink, err := orchsqlite.Open(r.dbPath)
	if err != nil {
		return nil, err
	}
	defer sink.Close()

	ids, err := sink.List(ctx)
	if err != nil {
		return nil, err
	}
	// A pending proposal is recovered by its conversation and task, never
	// by being the latest one of the workspace: a plan from one dialogue
	// must not be approved in another (ADR 0039 D6).
	matches := make([]*tui.PendingPlan, 0, 1)
	for _, id := range ids {
		l, err := sink.Load(ctx, id)
		if err != nil || l == nil {
			continue
		}
		if l.State != sdomain.StateAwaitingPlanApproval || len(l.PlanRevisions) == 0 {
			continue
		}
		rev := l.PlanRevisions[len(l.PlanRevisions)-1]
		if rev.Decision != "" || !scope.Matches(l.ChatSessionID, l.SQLitePlanSlug) {
			continue
		}
		matches = append(matches, &tui.PendingPlan{
			LineageID: l.ID,
			Revision:  rev.Revision,
			Task:      l.Task,
		})
	}
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			ids = append(ids, match.LineageID)
		}
		return nil, fmt.Errorf("pending checkpoint: %d proposals await a decision (%s); decide one before starting another", len(matches), strings.Join(ids, ", "))
	}
}

// pddFlowVersion is the version of the built-in PDD flow template. A change
// to its steps or prompts must publish a new version instead of editing this
// one in place (ADR 0043 D2).
const pddFlowVersion = "1"

func pddFlowSpec(roles []struct{ role, model string }, providerByRole map[string]string) *orchdomain.FlowSpec {
	// The role order and roleModels are both fixed by this product flow.
	roleNames := []string{"orchestrator", "planner", "implementer", "reviewer"}
	modelByRole := make(map[string]string, len(roles))
	for _, item := range roles {
		modelByRole[item.role] = item.model
	}
	providers := make([]orchdomain.ProviderRef, 0, len(roleNames))
	for _, role := range roleNames {
		providers = append(providers, orchdomain.ProviderRef{Name: role, Provider: providerByRole[role], Model: modelByRole[role]})
	}
	return &orchdomain.FlowSpec{
		Schema:    orchdomain.FlowSchemaV1,
		Version:   pddFlowVersion,
		Name:      "pdd",
		Providers: providers,
		Steps: []orchdomain.StepSpec{
			{Name: "coordinate", Role: "orchestrator", ProviderRef: "orchestrator", PromptTemplate: "Clarify and coordinate the human request without authoring the technical implementation plan. Request: {{task}}\nProject context: {{project_profile}}"},
			{Name: "plan", Role: "planner", ProviderRef: "planner", PromptTemplate: "Produce a concrete, reviewable implementation plan. Request: {{task}}\nProject context: {{project_profile}}\nContext: {{previous_output}}\nRequested revisions: {{plan_feedback}}"},
			{Name: "implement", Role: "implementer", ProviderRef: "implementer", PromptTemplate: orchdomain.DefaultImplementerPromptTemplate},
			{Name: "review", Role: "reviewer", ProviderRef: "reviewer", PromptTemplate: "Review the implementation through lens {{lens}}. Request: {{task}}\nImplementation: {{previous_output}}", Lenses: []string{"specs-contract", "reuse-cohesion", "complexity-clarity", "security-resilience", "adversarial-invariants"}},
		},
	}
}

func setupFlowDBPath(workspace string) string {
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return filepath.Join(workspace, ".pandorx", "pandorx.db")
	}
	return path
}

// lookupModel finds a model of the catalog by its id.
func lookupModel(catalog []governance.ModelCatalogEntry, id string) (governance.ModelCatalogEntry, bool) {
	for _, entry := range catalog {
		if entry.ID == id {
			return entry, true
		}
	}
	return governance.ModelCatalogEntry{}, false
}
