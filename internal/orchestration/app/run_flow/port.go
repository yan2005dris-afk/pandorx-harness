package run_flow

import (
	"context"
	"io"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// Provider is the outbound port that run_flow consumes to talk to a coding
// agent CLI. Implementations live under internal/orchestration/adapters/providers
// and MUST NOT depend on this package.
//
// A Provider is identified by Name() (e.g. "claude", "antigravity",
// "opencode"). The Service resolves the right Provider from RunFlowRequest's
// Provider registry using the provider name embedded in the FlowSpec's
// ProviderRef entries.
// CapabilityResolver resolves an agent profile into provider-neutral capabilities.
// Implementations live outside run_flow so this port does not depend on a
// capability-management application package.
type CapabilityResolver interface {
	ResolveProfile(context.Context, string) (governance.ResolvedCapabilities, error)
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
	GetAgentProfile(context.Context, string) (governance.AgentProfile, error)
	ListSkills(context.Context) ([]governance.Skill, error)
	ListMCPServers(context.Context) ([]governance.MCPServer, error)
}

type Provider interface {
	// Name returns the stable identifier used by FlowSpec (e.g. "claude").
	Name() string

	// Complete runs a single turn against the underlying CLI and returns the
	// model's final response.
	Complete(ctx context.Context, req ProviderRequest) (ProviderResponse, error)

	// CountChangedLines estimates how many lines the response would change
	// if applied as a correction against the supplied original output.
	// Implementations should return 0 for non-correcting outputs. Used by
	// the bounded correction cycle to enforce MaxCorrectionChangedLines.
	CountChangedLines(original, corrected string) int
}

// SessionCloser is an optional port implemented by providers that can close
// the session they opened on the provider side (ADR 0048 D5). A provider that
// does not implement it is closed by the harness only, and the report says so:
// the harness never promises to erase the provider's store (R5).
type SessionCloser interface {
	// CloseSession closes the provider-side session id. Closing a session
	// the provider already forgot is not an error.
	CloseSession(ctx context.Context, id string) error
}

// Turn is one exchange of a conversation, projected from a persisted turn
// (ADR 0045 D3): the identity is the one the store wrote and the role is
// never rewritten.
type Turn struct {
	// ID is the identity of the persisted turn: the StepRecord id in a flow,
	// the chat message id in a conversation.
	ID string
	// Role is "user", "assistant" or "system". A system turn stays system.
	Role string
	// Content is the persisted text, verbatim.
	Content string
	// Sequence is the persisted order of the turn.
	Sequence int
	// Formal marks a turn compaction never replaces (ADR 0045 D4).
	Formal bool
}

// WorkspaceReader is implemented by the providers that run with the files of
// the project at hand: a CLI that can read the workspace.
//
// A provider that does not implement it keeps no filesystem. The harness
// tells the orchestrator so, instead of letting it answer from what it
// assumes the documentation says.
type WorkspaceReader interface {
	// ReadsWorkspace reports whether the provider can read the files of
	// the workspace.
	ReadsWorkspace() bool
}

// ProviderReadsWorkspace reports whether the provider can read the files of the
// workspace using local tools or execution.
func ProviderReadsWorkspace(p Provider) bool {
	if reader, ok := p.(WorkspaceReader); ok {
		return reader.ReadsWorkspace()
	}
	return false
}

// ProviderCapabilitySet describes optional behavior implemented by one
// concrete provider adapter. CapabilityRecords means the adapter turns the
// resolved governance records into provider-readable configuration; it is
// distinct from OutputMaterializer, which persists step output for later
// agents to read.
//
// A field is the typed declaration of one capability named in the descriptor
// table (capability_requirements.go): adding a capability is a field here and
// one row there, and no consumer repeats the list.
type ProviderCapabilitySet struct {
	LiveOutput        bool
	SessionContinuity bool
	CapabilityRecords bool
	// WorkspaceReading is filled by CapabilitiesOf from WorkspaceReader: the
	// behavior port declares it, so an adapter cannot claim to read files it
	// has no way to read.
	WorkspaceReading bool
}

// ProviderCapabilityReporter is an optional port implemented by providers
// that can report their concrete capabilities. Providers that do not
// implement it are treated as supporting none of these optional behaviors.
type ProviderCapabilityReporter interface {
	ProviderCapabilities() ProviderCapabilitySet
}

// CapabilitiesOf reports the optional capabilities of p, defaulting to none
// when the adapter does not declare them. Workspace reading is read from
// WorkspaceReader, the port that owns that fact, so the reporter cannot
// disagree with the behavior.
func CapabilitiesOf(p Provider) ProviderCapabilitySet {
	var set ProviderCapabilitySet
	if reporter, ok := p.(ProviderCapabilityReporter); ok {
		set = reporter.ProviderCapabilities()
	}
	set.WorkspaceReading = ProviderReadsWorkspace(p)
	return set
}

// ProviderRequest is the input to a Provider. It carries the resolved prompt
// (after template rendering) and the (provider, model) pair the caller picked
// from the FlowSpec.
type ProviderRequest struct {
	Provider     string
	Model        string
	Prompt       string
	WorkspaceDir string
	// Capabilities contains the resolved profile selected by the flow ref.
	// It is empty when no profile was configured.
	Capabilities governance.ResolvedCapabilities
	// Lens is the lens tag attached to the request when the step is a
	// reviewer step. Empty for orchestrator/implementer/correction steps.
	Lens orchestration.Lens
	// Lenses is the set of lenses a consolidated review pass runs. When it
	// is non-empty the provider attributes each finding to the lens the
	// answer names, instead of imposing the single lens of the request.
	//
	// A per-lens review leaves it empty and fills Lens instead: there the
	// caller knows which lens is running and the answer does not get to
	// rename it.
	Lenses []orchestration.Lens
	// CapabilityRecords contains full records when a selected profile can be
	// materialized by the provider. It is nil for profile-less flows.
	CapabilityRecords *CapabilityRecords
	Vars              map[string]string

	// SessionID identifies the conversation this turn belongs to. It is
	// empty on the first turn of a conversation: the provider opens the
	// session and answers with the id it opened.
	SessionID string
	// SessionOwner and StoredSession are the durable identity of
	// SessionID. The adapter verifies it before resuming and never sends
	// a handle of another owner, provider or model (ADR 0048 D4).
	SessionOwner  orchestration.SessionOwner
	StoredSession *orchestration.ProviderSession
	// History carries the turns before this one. A provider with a
	// server-side session ignores it and continues its own; a provider
	// without one needs it to keep the thread.
	History []Turn
	// HistoryDegraded names the persisted steps whose request turn was not
	// persisted: their sealed output is replayed and their request is not
	// invented (ADR 0045 D3).
	HistoryDegraded []string

	// ContextPackage is the frozen manifest of this call (ADR 0034 §1,
	// ADR 0045 D1). It is assembled and validated before dispatch and reused
	// verbatim by retries of the same attempt.
	ContextPackage *ContextPackage

	// LiveWriter receives real-time execution streaming (stdout/stderr) from CLI providers.
	LiveWriter io.Writer
}

// ProviderResponse is what the Provider hands back to the Service. The
// Service hashes the Output to seal the StepRecord.
type ProviderResponse struct {
	Output            string
	TokensIn          int
	TokensOut         int
	CostUSD           float64
	TokensInMeasured  *bool `json:"tokens_in_measured,omitempty"`
	TokensOutMeasured *bool `json:"tokens_out_measured,omitempty"`
	CostMeasured      *bool `json:"cost_measured,omitempty"`
	DurationMs        int64
	// StopReason lets Providers signal failures the CLI exposed (auth,
	// sandbox violation, network). The Service maps a non-empty StopReason
	// to lineage invalidation rather than approval.
	StopReason string
	// Findings is the structured list the lens provider emitted. Empty
	// for non-lens steps. Lens providers parse the model's output and
	// return one Finding per observation; the Service validates and
	// appends them to the lineage's LensResult for that lens.
	Findings []orchestration.Finding
	// FindingsParseError says why the provider could not read the findings
	// out of the reviewer's answer. A non-empty value means the review
	// produced prose the engine could not speak: the review did not pass,
	// it failed to report. The Service turns it into a critical finding so
	// the run escalates instead of approving a review nobody could read.
	//
	// A provider that read the answer leaves it empty. An empty Findings
	// with an empty FindingsParseError is a review that found nothing.
	FindingsParseError string

	// SessionID is the session the provider used. It is empty when the
	// provider has no server-side session.
	SessionID string
	// SessionResumed reports that the provider continued an existing
	// session instead of opening a new one. It is informative, not proof
	// (ADR 0048 D4): adapters may derive it from the request.
	SessionResumed bool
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
