package delegate

import (
	"context"
	"errors"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	"io"
	"io/fs"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var (
	ErrServiceNotConfigured = errors.New("delegate: service is not configured")
	ErrPortUnavailable      = errors.New("delegate: required port is not configured")
	ErrNotAuthorized        = errors.New("delegate: the delegation is not authorized")
)

// CatalogReader resolves roles and their declared capabilities.
type CatalogReader interface {
	ListSkills(context.Context) ([]governance.Skill, error)
	ListMCPServers(context.Context) ([]governance.MCPServer, error)
	ListAgentProfiles(context.Context) ([]governance.AgentProfile, error)
	GetAgentProfile(context.Context, string) (governance.AgentProfile, error)
}

// DelegationAuthorizer decides whether delegation may run.
type DelegationAuthorizer interface {
	DelegationAllowed(context.Context) (bool, error)
}

// WorkBoard reads the project's work log as a board.
type WorkBoard interface {
	Board(context.Context) (worklog.Board, error)
}

// PDDTaskReader reads a PDD task and its plan from the project board.
type PDDTaskReader interface {
	GetTaskBySlug(context.Context, string) (board.Task, error)
}

// JobStore persists and resumes background delegation jobs.
type JobStore interface {
	Enqueue(context.Context, *project.DelegateJob) error
	Get(context.Context, string) (*project.DelegateJob, error)
	List(context.Context, ...string) ([]project.DelegateJob, error)
	CountQueued(context.Context) (int, error)
	AnswerInputCheckpoint(context.Context, *project.DelegateJob, string, project.CheckpointAnswerDetail) error
	FindByIdempotencyKey(context.Context, string) (*project.DelegateJob, error)
	ResolveSuspendedJob(context.Context, string, string, string, string, bool) error
}

// RunnerStart reports whether a background runner was started and its process ID.
type RunnerStart struct {
	Started bool
	PID     int
}

// RunnerStarter ensures a worker is available for queued jobs.
type RunnerStarter interface {
	EnsureRunner(context.Context, int) (RunnerStart, error)
}

// Materializer writes run outputs and work tickets where delegated agents can read them.
type Materializer interface {
	Materialize(string, string) (string, error)
	MaterializeTicket(string, string) (string, error)
}

// MaterializerFactory creates a materializer rooted at a workspace.
type MaterializerFactory interface {
	New(string) Materializer
}

// WorkspaceFiles reads workspace metadata needed to build delegation prompts and tickets.
type WorkspaceFiles interface {
	Lstat(string) (fs.FileInfo, error)
	ReadFile(string) ([]byte, error)
	Stat(string) (fs.FileInfo, error)
}

// PlanSymbolMap resolves the declared-file symbol context for a work item.
type PlanSymbolMap interface {
	Resolve(context.Context, string, string) string
}

// TicketWorktreeRequest describes an isolated ticket workspace to prepare.
type TicketWorktreeRequest struct {
	WorkspaceDir string
	TicketSlug   string
	Task         string
	BaseBranch   string
	Resume       bool
}

// TicketWorktree is the Git workspace prepared for a ticket delegation.
type TicketWorktree struct {
	Dir     string
	Branch  string
	BaseSHA string
}

// TicketWorktreeFactory prepares a ticket branch and its isolated workspace.
type TicketWorktreeFactory interface {
	CreateTicketWorktree(context.Context, TicketWorktreeRequest) (TicketWorktree, error)
}

// Config contains the dependencies shared by all delegation entrypoints.
type Config struct {
	PDDTasks PDDTaskReader
	// ProjectWorkspace is the project directory that owns the DB, even in an isolated worktree.
	ProjectWorkspace string
	ProjectDBPath    string

	Providers     map[string]run_flow.Provider
	Catalog       CatalogReader
	Sink          run_flow.LineageSink
	WorkspaceDir  string
	Authorization DelegationAuthorizer
	// Runs is the durable execution-run store. Nil keeps the pre-run
	// dispatch behaviour: the short-circuit of a retry is then the Job key.
	Runs delegate_jobs.RunRepository
	// Approvals is the refinement approval ledger of the workspace. Nil
	// keeps the pre-ledger review behaviour.
	Approvals refinement.Ledger
	// Projector writes an applied review approval to its task revision
	// (markdown authoritative, board mirror). Nil closes approvals without a
	// task revision.
	Projector *refinement.Projector
	// NativeOverflow diverts background work to a host-native subagent when the
	// external workers are saturated; nil disables overflow.
	NativeOverflow     NativeOverflow
	Board              WorkBoard
	Events             run_flow.EventSink
	Observer           run_flow.WorkspaceObserver
	Jobs               JobStore
	ReviewJobID        string
	InputBaseSHA       string `json:"input_base_sha,omitempty"`
	InputBranch        string `json:"input_branch,omitempty"`
	ReviewWorktree     string
	MaxQueued          int
	Runner             RunnerStarter
	LearningsSink      run_flow.LearningsSink
	ContextRetriever   run_flow.ContextRetriever
	WorkLogRecorder    run_flow.WorkLogRecorder
	DecisionRecorder   run_flow.DecisionRecorder
	AllowModelOverride bool
	// SchedulingPolicy is the effective shared scheduling section.
	SchedulingPolicy governance.SchedulingConfig
	// RoleAssignments is the machine's model choice per role. When it names a
	// model for a role, it wins over the model recorded in the catalog
	// profile; the profile still carries skills, permissions and MCP servers.
	RoleAssignments governance.RoleAssignments
	// ModelProviders maps a catalog model id to the provider that serves it.
	ModelProviders map[string]string
	// Warn receives one line when the role assignment and the catalog profile
	// disagree. Nil means silent.
	Warn                func(string)
	LiveWriter          io.Writer
	MaterializerFactory MaterializerFactory
	WorkspaceFiles      WorkspaceFiles
	PlanSymbolMap       PlanSymbolMap
	TicketWorktrees     TicketWorktreeFactory
}
