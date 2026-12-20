// Command pandorx is the multi-provider agent orchestrator CLI.
//
// v0.1 supports:
//
//	pandorx init [path]            create a .pandorx/ workspace
//	pandorx run --flow=<file>      execute a flow against providers (orchestration context)
//	pandorx lineage show|list      inspect stored lineages (orchestration context)
//	pandorx agent list|detect      inspect installed external agents (agents context)
//	pandorx version                print version
//
// Each subcommand delegates to its bounded context's inbound CLI. The
// orchestration context owns run + lineage in
// pandorx/internal/orchestration/adapters/cli/; governance owns
// config + capability; the agents context owns the external agent registry;
// chat owns chat (lands in v0.2); workspace owns init.
package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	agentscli "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/cli"
	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agentshost "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/list_agents"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	context_mgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"

	"github.com/spf13/cobra"

	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/docretriever"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/community"
	projectcontext7 "github.com/yan2005dris-afk/pandorx/internal/project/adapters/context7"
	projectorchestrator "github.com/yan2005dris-afk/pandorx/internal/project/adapters/orchestrator"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
	projectsearch "github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const version = "0.1.0"

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "pandorx",
		Short:         "Harness gobernado de orquestación y evaluación para agentes de código",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.AddCommand(
		traceCommand(),
		taskCommand(),
		newSetupCmd(),
		orchcli.NewRunCmd(newProjectContext, newWorkLog, newContextRetriever),
		orchcli.NewLineageCmd(),
		newDelegationCmd(),
		newJobCmd(),
		newSessionCmd(),
		newArtifactCmd(),
		newProjectCmd(),
		newStatusCmd(),
		newDelegateCmd(),
		newWorkerCmd(),
		newWorktreeCmd(),
		newCapabilityCmd(),
		newConfigCmd(),
		newInitCmd(),
		newAgentCmd(),
		newMemoryCmd(),
		orchcli.NewCodeCmd(),
		orchcli.NewDBCmd(),
		catalogReportCommand("list-roles", "List effective roles, sources and available providers", orchdelegation.ListRoles),
		catalogReportCommand("list-skills", "List effective skill IDs and descriptions", orchdelegation.ListAvailableSkills),
		projectMemoryRecordCommand("remember-project", "Store a structured project-memory declaration with caller provenance"),
		recordCommand("remember-knowledge", "Store shared technical knowledge with its source", false, rememberKnowledge),
		relationCommand("create-relation", "Link two records with a typed relation", createRelation),
		relationCommand("get-related-records", "Read one-hop incoming or outgoing record relations", relatedRecords),
		newSyncDocsCmd(),
		newSearchKnowledgeCmd(),
		newSearchCmd(),
		NewSyncCmd(),
		orchcli.NewApplyCmd(),
		newPlanCmd(),
		newPddCmd(),
		newReviewCmdWithApproval(),
		newVersionCmd(),
		newTestCmd(),
		newTelemetryCmd(),
		newInstallHooksCmd(),
		newHookGuardCmd(),
	)
	consolidateCommands(root)
	return root
}

// newProjectContext builds the provider of the project context from the
// open database handle. The composition happens here, at the root of the
// CLI, so neither context has to know the other exists.
func newProjectContext(db *platsqlite.DB) run_flow.ProjectContextProvider {
	repository := projectsqlite.NewProjectRepositorySQLite(db)
	return projectorchestrator.NewProjectContext(repository, repository)
}

// newWorkLog builds the recorder of the project work log from the open
// database handle. The composition happens here, at the root of the CLI.
func newWorkLog(db *platsqlite.DB) run_flow.WorkLogRecorder {
	return projectorchestrator.NewWorkRecorder(projectsqlite.NewProjectRepositorySQLite(db))
}

// newContextRetriever builds the retriever that queries project memory,
// lineages and the tiered knowledge cascade (S5): the Planner and the
// Reviewer receive cached official docs and community findings alongside
// the RAG block. External levels run only on cache miss and degrade to the
// local answer when offline.
//
// knowledgeDB is the shared knowledge database (~/.pandorx/knowledge/knowledge.db)
// holding tech_docs and community_gotchas; projectDB holds the per-project
// lineages and search index.
func newContextRetriever(workspace string, projectDB, knowledgeDB *platsqlite.DB) run_flow.ContextRetriever {
	projectSource := projectsqlite.NewSearchSource(projectDB)
	lineageSource := orchsqlite.NewLineageSearchSource(projectDB)
	rag := newMemoryContextRetriever(projectSource, lineageSource, projectSource)
	docs := doccache.NewService(projectsqlite.NewDocStoreSQLite(knowledgeDB), projectcontext7.New())
	tiered := doccache.NewTieredService(
		docs,
		projectsqlite.NewCommunityStoreSQLite(knowledgeDB),
		community.New(),
	)
	knowledge := docretriever.New(nil, docs).WithTiered(tiered).WithKnowledgeBudget(run_flow.KnowledgeTotalBudgetTokens)
	return &detailedContextRetriever{memory: rag, knowledge: knowledge}
}

// The caps come from run_flow's budget plan (ADR 0034 §5).
const (
	contextRecallBudgetTokens = run_flow.MemoryRecallBudgetTokens
	contextTotalBudgetTokens  = run_flow.MemoryTotalBudgetTokens
)

// memoryContextRetriever injects approved project decisions through Recall and
// retains worklog/lineage as a bounded secondary source. Its total budget is a
// deterministic heuristic-token ceiling, shared by both sections.
type memoryContextRetriever struct {
	recall   *recall.Service
	searcher recall.MemorySearch
	project  projectsearch.QueryDocumentSource
	lineage  projectsearch.QueryDocumentSource
	counter  *context_mgmt.HeuristicCounter
}

// detailedContextRetriever keeps the Recall metadata seam visible to run_flow
// while preserving the existing tiered technical-knowledge enrichment.
type detailedContextRetriever struct {
	memory    *memoryContextRetriever
	knowledge *docretriever.CompositeContextRetriever
}

func (r *detailedContextRetriever) RecallContext(ctx context.Context, query string, budgetTokens int) (run_flow.RecallContextResult, error) {
	result, err := r.memory.RecallContext(ctx, query, budgetTokens)
	if err != nil {
		return result, err
	}
	if r.knowledge != nil {
		knowledge, usage, knowledgeErr := r.knowledge.RetrieveContextWithUsage(ctx, query, run_flow.KnowledgeTotalBudgetTokens)
		if knowledgeErr == nil && strings.TrimSpace(knowledge) != "" {
			if result.Context != "" {
				result.Context += "\n\n"
			}
			result.Context += knowledge
			result.Budgets = append(result.Budgets, usage)
		}
	}
	return result, nil
}

func (r *detailedContextRetriever) RecordUsed(ctx context.Context, used []run_flow.RecalledMemory) error {
	return r.memory.RecordUsed(ctx, used)
}

func (r *detailedContextRetriever) RetrieveContext(ctx context.Context, query string) (string, error) {
	result, err := r.RecallContext(ctx, query, contextTotalBudgetTokens)
	if err != nil {
		return "", err
	}
	// A context read must not fail because usage telemetry is unavailable.
	_ = r.RecordUsed(ctx, result.Used)
	return withRecallNotice(result.Context, result.Notice), nil
}

func newMemoryContextRetriever(project, lineage projectsearch.QueryDocumentSource, recorder recall.AccessRecorder) *memoryContextRetriever {
	searcher := projectsearch.NewMemorySearchService()
	return &memoryContextRetriever{
		recall:   recall.NewService(searcher, project, recorder),
		searcher: searcher,
		project:  project,
		lineage:  lineage,
		counter:  context_mgmt.NewHeuristicCounter(),
	}
}

func (r *memoryContextRetriever) RetrieveContext(ctx context.Context, query string) (string, error) {
	result, err := r.RecallContext(ctx, query, contextTotalBudgetTokens)
	if err != nil {
		return "", err
	}
	_ = r.RecordUsed(ctx, result.Used)
	return withRecallNotice(result.Context, result.Notice), nil
}

func (r *memoryContextRetriever) RecallContext(ctx context.Context, query string, budgetTokens int) (run_flow.RecallContextResult, error) {
	if strings.TrimSpace(query) == "" {
		return run_flow.RecallContextResult{}, nil
	}
	totalBudget := min(budgetTokens, contextTotalBudgetTokens)
	memoryBudget := min(budgetTokens, contextRecallBudgetTokens)
	memories, err := r.recall.Recall(ctx, query, memoryBudget, recall.Options{Limit: 50})
	if err != nil {
		return run_flow.RecallContextResult{}, err
	}

	var sections []string
	if memories.Context != "" {
		sections = append(sections, "Project memory:\n"+memories.Context)
	}
	base := strings.Join(sections, "\n\n")
	used := r.counter.CountTokens(base)
	if remaining := totalBudget - used; remaining <= 0 {
		return run_flow.RecallContextResult{Context: base, Used: toRunFlowUsed(memories.Used), Notice: memories.Notice}, nil
	}

	secondary, searchErr := r.searcher.Search(ctx, query, projectsearch.Filter{Limit: 50}, r.project, r.lineage)
	if searchErr != nil && len(secondary) == 0 {
		return run_flow.RecallContextResult{Context: base, Used: toRunFlowUsed(memories.Used), Notice: memories.Notice}, nil
	}
	sort.SliceStable(secondary, func(i, j int) bool {
		if secondary[i].Score != secondary[j].Score {
			return secondary[i].Score > secondary[j].Score
		}
		if secondary[i].Document.Source != secondary[j].Document.Source {
			return secondary[i].Document.Source < secondary[j].Document.Source
		}
		return secondary[i].Document.ID < secondary[j].Document.ID
	})
	var lines []string
	for _, result := range secondary {
		doc := result.Document
		// Recall owns decisions; keep only worklog and lineage records in the
		// compatibility source to avoid bypassing state and review filters.
		if doc.Source != "lineage" && doc.Category != "worklog" {
			continue
		}
		title := doc.Title
		if title == "" {
			title = doc.ID
		}
		line := fmt.Sprintf("- [%s/%s] %s — %s", doc.Source, doc.Category, title, result.Snippet)
		candidateLines := append(append([]string(nil), lines...), line)
		candidateSections := append(append([]string(nil), sections...), "Related work and lineage:\n"+strings.Join(candidateLines, "\n"))
		if r.counter.CountTokens(strings.Join(candidateSections, "\n\n")) > totalBudget {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > 0 {
		sections = append(sections, "Related work and lineage:\n"+strings.Join(lines, "\n"))
	}
	return run_flow.RecallContextResult{Context: strings.Join(sections, "\n\n"), Used: toRunFlowUsed(memories.Used), Notice: memories.Notice}, nil
}

func (r *memoryContextRetriever) RecordUsed(ctx context.Context, used []run_flow.RecalledMemory) error {
	return r.recall.RecordUsed(ctx, fromRunFlowUsed(used))
}

func toRunFlowUsed(used []recall.Used) []run_flow.RecalledMemory {
	result := make([]run_flow.RecalledMemory, 0, len(used))
	for _, item := range used {
		result = append(result, run_flow.RecalledMemory{ID: item.ID, Score: item.Score})
	}
	return result
}

func fromRunFlowUsed(used []run_flow.RecalledMemory) []recall.Used {
	result := make([]recall.Used, 0, len(used))
	for _, item := range used {
		result = append(result, recall.Used{ID: item.ID, Score: item.Score})
	}
	return result
}

func withRecallNotice(contextText, notice string) string {
	if notice == "" {
		return contextText
	}
	warning := "## Aviso de memoria\n" + notice
	if contextText == "" {
		return warning
	}
	return contextText + "\n\n" + warning
}

// newDetectionService builds the service that inspects the machine for the
// supported agents.
//
// The composition happens here, at the root of the CLI, so neither context
// has to know the other exists. The command of the agents and the setup of
// the machine share it: both ask the same question about the same machine.
func newDetectionService() *detect_agents.Service {
	projectDir, err := os.Getwd()
	if err != nil {
		projectDir = "."
	}
	return detect_agents.NewService(
		agentshost.NewEnvironmentHost(),
		agentsfs.NewManifestStoreFS(),
		agents.Registry(),
		projectDir,
	)
}

// newAgentCmd wires the external agent registry into the CLI. The agents
// context is the composition point for the detection service and lister service.
func newAgentCmd() *cobra.Command {
	lister := list_agents.NewService(agents.Registry())
	detector := newDetectionService()
	return agentscli.NewAgentCmd(lister, detector)
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the pandorx version",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			fmt.Println("pandorx", version)
		},
	}
}
