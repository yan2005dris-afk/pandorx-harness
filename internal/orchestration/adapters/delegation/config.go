package delegation

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"io"
	"time"
)

// DelegationAuthorizer reports whether the delegation is authorized.
//
// The delegation tool is listed only when the delegation is authorized: a
// model that does not see the tool cannot ask for it. The authorization is
// persisted, so the decision of one session survives into the next.
type DelegationAuthorizer interface {
	DelegationAllowed(ctx context.Context) (bool, error)
}

// RunnerStart reports whether a runner was started and its process ID.
type RunnerStart = delegate.RunnerStart

// RunnerStarter ensures that a worker or runner is available to process
// queued background delegation jobs.
type RunnerStarter = delegate.RunnerStarter

// Config describes the server.
type Config struct {
	PDDTasks delegate.PDDTaskReader
	// ProjectWorkspace is the project directory that owns the DB, even in an isolated worktree.
	ProjectWorkspace string

	// ClaimHandoff records a delivery and its project cursor in one transaction.
	ClaimHandoff func(context.Context, *project.WorkLogEntry) (bool, error)

	// Addr is the address to bind. It must be a loopback address: the server
	// executes code and must not be reachable from another machine.
	Addr string

	// Token authenticates every request. It is required.
	Token string

	// Providers is the closed set of providers the server may run. A client
	// names one of them; it never names a binary.
	Providers map[string]run_flow.Provider

	// Catalog resolves the roles. It is optional: without it the server has no
	// roles to describe.
	Catalog manage_capabilities.CatalogReader

	// WorkspaceCatalog is the catalog of the workspace, without the global
	// floor. It is optional: with it the server can say which layer every
	// role came from.
	WorkspaceCatalog manage_capabilities.CatalogReader

	// Sink persists the lineage of every delegation. A lineage belongs to one
	// workspace, so this is the workspace sink.
	Sink run_flow.LineageSink

	// Approvals is the refinement approval ledger of the workspace. Optional:
	// without it a review decision keeps its pre-ledger behaviour.
	Approvals refinement.Ledger
	// Runs is the durable execution-run store of the workspace. Optional:
	// without it a dispatch keeps the pre-run behaviour.
	Runs delegate_jobs.RunRepository
	// Projector writes an applied review approval to its task revision.
	// Optional: without it the approval closes without a task revision.
	Projector *refinement.Projector

	// WorkspaceDir is the directory the delegated agent works in.
	WorkspaceDir string

	// Workspace is the resolved workspace of the server: the directory it
	// works in and the layer that declared it. It is optional: without it
	// the server has no resolution to report.
	Workspace *Workspace

	// DBPath is the path of the project database the server opened. It is
	// optional: without it the resolution line has no base to name.
	DBPath string

	// Stderr is where the resolution line is written. It is optional: the
	// server writes to the standard error of the process when it is not
	// given.
	Stderr io.Writer

	// Authorization decides whether the delegation tool is exposed. It is
	// optional: without it the delegation is not authorized, and the server
	// exposes no delegation tool at all.
	Authorization DelegationAuthorizer

	// Board is the board of the project: the work log read as a board. It
	// is optional: without it the server cannot offer work.
	Board WorkBoard

	// Events receives progress events as steps of delegated runs are sealed.
	// It is optional: without it no events are emitted.
	Events run_flow.EventSink

	// Observer enables the empty-change guard of delegated runs: a work
	// that left the workspace as it found it is escalated, never approved.
	// It is optional: without it the verdict of the review stands alone.
	Observer run_flow.WorkspaceObserver

	// Jobs is the store of delegation jobs. It is optional: without it the
	// server cannot offer background delegation.
	Jobs JobStore

	// Background execution identifies the job and its isolated workspace.
	ReviewJobID    string
	InputBaseSHA   string `json:"input_base_sha,omitempty"`
	InputBranch    string `json:"input_branch,omitempty"`
	ReviewWorktree string

	// MaxQueued is the maximum number of queued jobs allowed per client.
	// Zero means unlimited. Enqueueing beyond it returns an error.
	MaxQueued int

	// NativeOverflow diverts saturated background delegations to the caller's
	// native subagent; nil keeps them queued.
	NativeOverflow delegate.NativeOverflow

	// AuthorizationPoll is how often the authorization is read again while the
	// server runs. Zero means the default.
	AuthorizationPoll time.Duration

	// Runner starts a worker when a background job is enqueued and no runner
	// is currently active. It is optional.
	Runner RunnerStarter

	// WorktreeStrategy controls the worker's post-job worktree lifecycle.
	// It belongs to worker execution and is not consumed by the delegation use case.
	WorktreeStrategy run_flow.WorktreeStrategy

	// WorktreeRetention decides what a worker does with the worktree of a
	// cancelled job: preserve it for diagnosis (the default) or remove it as
	// maintenance. It belongs to worker execution and is not consumed by the
	// delegation use case.
	WorktreeRetention run_flow.WorktreeRetention

	// ToolAllowlist restricts the tools this server exposes to one role.
	// Empty means unrestricted: every tool is announced and callable.
	// A non-empty list is the role allowlist from the profile: tools not
	// named in it are neither announced in tools/list nor callable in
	// tools/call.
	ToolAllowlist []string

	// LearningsSink receives the ## Aprendizajes section of a delegated
	// implementer output. Nil means no persistence.
	LearningsSink run_flow.LearningsSink

	// ContextRetriever retrieves project memory and lineages for automated
	// pre-hook prompt injection during delegated runs. Optional.
	ContextRetriever run_flow.ContextRetriever

	// WorkLogRecorder records work and captured decisions to the project work log. Optional.
	WorkLogRecorder run_flow.WorkLogRecorder

	// DecisionRecorder records architectural decisions automatically extracted
	// from outputs during delegated runs. Optional.
	DecisionRecorder run_flow.DecisionRecorder

	// AllowModelOverride says whether callers of delegate can dynamically
	// override the model of the role. When false, specifying a model returns an error.
	AllowModelOverride bool

	// RoleAssignments is the machine's model choice per role. The delegation
	// resolves the effective provider and model from it, not from the catalog
	// profile, so changing a role in the setup changes what runs.
	RoleAssignments governance.RoleAssignments

	// ModelProviders maps a catalog model id to the provider that serves it.
	ModelProviders map[string]string

	// Warn receives one line when the role assignment and the catalog profile
	// disagree. Nil means silent.
	Warn func(string)

	// JobLogDir is the directory holding per-job log files (<job_id>.log).
	// Empty means the default delegate_jobs directory (~/.pandorx/jobs).
	// task_status reads the trailing lines as recent_output for running jobs.
	JobLogDir string

	// SchedulingPolicy is the effective scheduling section resolved from the
	// shared workspace configuration. Global limits come only from it: the
	// worker flags govern local slots and cannot raise them.
	SchedulingPolicy governance.SchedulingConfig

	// SchedulingSource names the configuration layer that set the policy
	// ("workspace", "machine" or "default"). It is recorded with the policy.
	SchedulingSource string

	// LiveWriter receives real-time output streaming from delegated runs. Optional.
	LiveWriter io.Writer

	// These ports may override their file-system defaults in tests or embeddings.
	MaterializerFactory delegate.MaterializerFactory
	WorkspaceFiles      delegate.WorkspaceFiles
	PlanSymbolMap       delegate.PlanSymbolMap
}

// JobStore is the interface for a delegation job store.
type JobStore interface {
	Enqueue(ctx context.Context, job *project.DelegateJob) error
	Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error)
	Complete(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string, finishedAt time.Time) error
	Fail(ctx context.Context, lease delegate_jobs.Lease, errorMessage string, finishedAt time.Time) error
	FailProvider(ctx context.Context, lease delegate_jobs.Lease, lineageID, code, message string, finishedAt time.Time) error
	Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error
	ExpireClaimed(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error
	Skip(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error
	Get(ctx context.Context, id string) (*project.DelegateJob, error)
	List(ctx context.Context, kind ...string) ([]project.DelegateJob, error)
	Heartbeat(ctx context.Context, lease delegate_jobs.Lease, leaseExpiresAt time.Time) error
	LastHeartbeat(ctx context.Context, id string) (time.Time, error)
	CountQueued(ctx context.Context) (int, error)
	MaxSeq(ctx context.Context) (int, error)
	ResumeWithAnswer(ctx context.Context, id string, answer string) error
	AnswerInputCheckpoint(ctx context.Context, job *project.DelegateJob, answer string, detail project.CheckpointAnswerDetail) error
	FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error)
	PauseNeedsInput(ctx context.Context, lease delegate_jobs.Lease, question string, lineageID string, stepID string) error
	PauseAwaitingReview(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string) error
	ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error
}

// WorkBoard is the board of the project: the work log read as a board.
//
// The server depends on the port, not on the store: the composition root
// wires it, and the board of the project is the same board the human reads.
type WorkBoard interface {
	// Board returns every ticket of the project with its derived state.
	Board(ctx context.Context) (worklog.Board, error)
	// Record appends an entry to the work log.
	Record(ctx context.Context, entry *project.WorkLogEntry) (*project.WorkLogEntry, error)
}
