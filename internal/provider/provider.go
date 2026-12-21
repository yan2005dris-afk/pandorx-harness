// Package provider defines the contracts between the runner and the coding
// agent CLIs, and hosts the adapters that implement them (claude, codex,
// gemini, antigravity, devin, junie, mcode, minimax, ollama, opencode, mock)
// plus the shared execution helpers (cliexec, demuxer, textutil).
//
// The contracts are the canonical source of truth (ADR 0051, WU11): the
// runner keeps type aliases for compatibility until it is consolidated, and
// the adapter subpackages import this package instead of the runner.
//
// A Provider is identified by Name() (e.g. "claude", "antigravity",
// "opencode"). The runner resolves the right Provider from the request's
// provider registry using the provider name embedded in the FlowSpec's
// ProviderRef entries. Implementations MUST NOT depend on the runner.
package provider

import (
	"context"
	"io"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// Provider is the outbound port the runner consumes to talk to a coding
// agent CLI.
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

// StreamingProvider is the optional port of a provider that can deliver the
// answer as it is generated. A provider that does not implement it answers with
// Complete, and the caller shows the whole answer at once.
type StreamingProvider interface {
	// CompleteStream runs a single turn and hands each incremental fragment of
	// the answer to onDelta as it arrives. The returned response is the same
	// projection Complete gives (final text, usage, session). When the CLI
	// cannot stream, the adapter degrades to Complete.
	CompleteStream(ctx context.Context, req ProviderRequest, onDelta func(string) error) (ProviderResponse, error)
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
// distinct from the runner's output materializer, which persists step output
// for later agents to read.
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
	Capabilities capabilities.ResolvedCapabilities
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

// ProviderResponse is what the Provider hands back to the runner. The runner
// hashes the Output to seal the StepRecord.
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
	// sandbox violation, network). The runner maps a non-empty StopReason
	// to lineage invalidation rather than approval.
	StopReason string
	// Findings is the structured list the lens provider emitted. Empty
	// for non-lens steps. Lens providers parse the model's output and
	// return one Finding per observation; the runner validates and
	// appends them to the lineage's LensResult for that lens.
	Findings []orchestration.Finding
	// FindingsParseError says why the provider could not read the findings
	// out of the reviewer's answer. A non-empty value means the review
	// produced prose the engine could not speak: the review did not pass,
	// it failed to report. The runner turns it into a critical finding so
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

// CapabilityRecords contains full catalog records for one selected profile.
// It is deliberately outside the domain so catalog storage and provenance
// remain provider-neutral and unchanged.
type CapabilityRecords struct {
	Profile    capabilities.AgentProfile
	Skills     []capabilities.Skill
	MCPServers []capabilities.MCPServer
	// ToolAllowlist mirrors the profile allowlist so materializers can
	// hand it to the MCP servers of the role. Empty means unrestricted.
	ToolAllowlist []string
}
