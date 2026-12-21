package runner

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// CapabilityResolver resolves an agent profile into provider-neutral capabilities.
// Implementations live outside run_flow so this port does not depend on a
// capability-management application package.
type CapabilityResolver interface {
	ResolveProfile(context.Context, string) (capabilities.ResolvedCapabilities, error)
}

// WorkLogRecorder records a unit of work in the project memory.
//
// The port takes plain values so the orchestration context does not depend
// on the types of another context. The recorder is optional: a flow without
// one records nothing.
type WorkLogRecorder interface {
	// RecordWork appends a unit of work to the log of the project.
	RecordWork(ctx context.Context, kind, title, body, status string, files []string) error
}

// DecisionRecorder persists an architectural decision extracted automatically
// from a completed plan or apply step (issue #272, S2).
//
// The port takes plain values — kind, title, body and the canonical
// source_url pointing to the step or task that produced the decision — so the
// orchestration context does not depend on storage types. The recorder is
// optional and best-effort: without it, decisions fall back to the
// WorkLogRecorder when present and are otherwise dropped without failing the
// flow.
type DecisionRecorder interface {
	// RecordDecision appends an architectural decision to the project memory.
	RecordDecision(ctx context.Context, kind, title, body, sourceURL string) error
}

// ProjectContextProvider returns the context of the project a flow runs on,
// rendered for the agent.
//
// The orchestrator receives it in its first turn, so the agent knows the
// architectural decisions of the project before it plans. The provider is
// optional: a flow without one behaves exactly as before.
type ProjectContextProvider interface {
	ProjectContext(ctx context.Context) (string, error)
}

// ContextRetriever retrieves deterministic relevant context from memory and lineages.
type ContextRetriever interface {
	RetrieveContext(ctx context.Context, query string) (string, error)
}

// RecalledMemory is the lineage-safe identity and score of one injected memory.
type RecalledMemory struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

// RecallContextResult is the bounded memory context selected for one query.
type RecallContextResult struct {
	Context string
	Used    []RecalledMemory
	Notice  string
	Budgets []ContextBudgetUsage
}

// ContextBudgetUsage is one producer's report about an injection cap: id,
// limit, used tokens and any declared truncation.
type ContextBudgetUsage struct {
	ID            string
	Limit         int
	Used          int
	Truncated     bool
	DroppedTokens int
	Marker        string
}

// RecallContextProvider exposes ranked memories and batches access recording.
// It supplements ContextRetriever so existing integrations remain compatible.
type RecallContextProvider interface {
	RecallContext(ctx context.Context, query string, budgetTokens int) (RecallContextResult, error)
	RecordUsed(ctx context.Context, used []RecalledMemory) error
}

// Injection caps of one package (ADR 0034 §5-§6): the single owner of the
// numbers the producers apply and the assembler records.
const (
	MemoryRecallBudgetTokens   = 750
	MemoryTotalBudgetTokens    = 1000
	KnowledgeTotalBudgetTokens = 1000
	DefaultRecallTokenBudget   = MemoryTotalBudgetTokens
)

// CapabilityCatalog is an optional extension implemented by catalog-backed
// resolvers. It lets providers receive full records without changing domain
// provenance or requiring providers to access storage directly.
type CapabilityCatalog interface {
	GetAgentProfile(context.Context, string) (capabilities.AgentProfile, error)
	ListSkills(context.Context) ([]capabilities.Skill, error)
	ListMCPServers(context.Context) ([]capabilities.MCPServer, error)
}

// LineageSink is the outbound port that persists Lineages. The default
// implementation is the bbolt adapter; the v0.1 facade accepts any sink so
// tests can use an in-memory fake.
type LineageSink interface {
	Save(ctx context.Context, lineage *orchestration.Lineage) error
	Load(ctx context.Context, lineageID string) (*orchestration.Lineage, error)
}

// OutputMaterializer writes the output of a step where the next agent can
// read it.
//
// The lineage holds the output of every step, but the store that holds it is
// a file an agent cannot read while the server holds it: bbolt takes an
// exclusive lock. The materialized copy is what the review reads and what the
// correction corrects, and it is what keeps the context travelling by
// reference instead of by content.
type OutputMaterializer interface {
	// Materialize writes the output of a step and returns the path it was
	// written to.
	Materialize(stepID, content string) (string, error)
}
