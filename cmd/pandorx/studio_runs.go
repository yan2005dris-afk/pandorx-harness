package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// studioRunDecision is what a board column means for a run: the role that
// executes the task, or the stop that says no run corresponds to it.
type studioRunDecision struct {
	// Role executes the task; it is one of the existing delegation roles.
	Role string
	// Stop closes the phase without a run: the next action is not execution.
	Stop error
}

// errHumanApprovalRequired reports a finished task: there is nothing to run
// and the next action is the human approval of the result.
var errHumanApprovalRequired = errors.New("studio: the task is done; the next action is the human approval")

// errUnmappedPhase reports a board column without a decision. A column added
// to the board is never guessed.
var errUnmappedPhase = errors.New("studio: the board column has no run decision")

// studioRunPhases is the phase table of the board. The board is a team kanban
// and grows (refinement, todo, QA, blocked, ...): adding a column is adding an
// entry here that reuses one of the existing roles according to its phase, or
// that stops when the next action is human. A new column never means a new
// role, and the lookup below never changes.
var studioRunPhases = map[board.TaskStatus]studioRunDecision{
	board.TaskStatusPlan:     {Role: "orchestrator"},           // planning and refinement
	board.TaskStatusProgress: {Role: "implementer"},            // implementation
	board.TaskStatusReview:   {Role: "reviewer"},               // review
	board.TaskStatusDone:     {Stop: errHumanApprovalRequired}, // the next action is human
}

// lookupStudioRunDecision resolves one column against a phase table. The logic
// is closed for modification and open for extension: a new column is a new
// table entry, and an unknown column fails closed instead of guessing a role.
func lookupStudioRunDecision(table map[board.TaskStatus]studioRunDecision, status board.TaskStatus) (studioRunDecision, error) {
	decision, ok := table[status]
	if !ok {
		return studioRunDecision{}, fmt.Errorf("%w: %q", errUnmappedPhase, status)
	}
	return decision, nil
}

// studioRunDecisionFor resolves the production table into a role or a stop.
func studioRunDecisionFor(status board.TaskStatus) (string, error) {
	decision, err := lookupStudioRunDecision(studioRunPhases, status)
	if err != nil {
		return "", err
	}
	if decision.Stop != nil {
		return "", decision.Stop
	}
	if decision.Role == "" {
		return "", fmt.Errorf("%w: %q names neither a role nor a stop", errUnmappedPhase, status)
	}
	return decision.Role, nil
}

// handleStudioAuthorize serves runs/authorize: Studio asks for a run, the
// broker reads the board phase, derives the execution role from it and lets
// the delegation use case resolve the frozen revision, the durable approval
// and the delegation policy inside the harness.
func (s *jobStdioSession) handleStudioAuthorize(ctx context.Context, params jobProtocolParams) (any, *jobRPCError) {
	if params.Type != "runs_authorize" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	taskSlug := strings.TrimSpace(params.TaskSlug)
	if taskSlug == "" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	status, err := s.studioTaskStatus(ctx, taskSlug)
	if err != nil {
		if errors.Is(err, board.ErrTaskNotFound) {
			return nil, rpcError(-32004, "task not found", "task_not_found")
		}
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: read task %s failed: %v\n", taskSlug, err)
		return nil, rpcError(-32000, "task unavailable", "internal_error")
	}
	role, err := studioRunDecisionFor(status)
	switch {
	case errors.Is(err, errHumanApprovalRequired):
		return nil, rpcError(-32002, "the task is done; the next action is the human approval", "human_approval_required")
	case errors.Is(err, errUnmappedPhase):
		return nil, rpcError(-32002, "the board column has no run decision", "phase_not_mapped")
	case err != nil:
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: resolve the run role of %s failed: %v\n", taskSlug, err)
		return nil, rpcError(-32000, "run unavailable", "internal_error")
	}

	run, err := s.authorizeRun(ctx, ipc.RunAuthorizationRequest{
		TaskSlug: taskSlug, Task: strings.TrimSpace(params.Task), CommandID: strings.TrimSpace(params.CommandID),
	}, role)
	switch {
	case err == nil:
		return run, nil
	case errors.Is(err, pdddomain.ErrTaskAbsent):
		return nil, rpcError(-32004, "task not found", "task_not_found")
	case errors.Is(err, pdddomain.ErrTaskAmbiguous), errors.Is(err, pdddomain.ErrTaskDivergent), errors.Is(err, pdddomain.ErrTaskDrift):
		return nil, rpcError(-32002, "task document is not usable", "invalid_state")
	case errors.Is(err, orchdelegate.ErrRunDelegatedRole), errors.Is(err, orchdelegate.ErrRunNotAuthorized), errors.Is(err, orchdelegate.ErrNotAuthorized):
		return nil, rpcError(-32003, "delegation not authorized", "unauthorized")
	case errors.Is(err, orchdelegate.ErrRunNotApproved), errors.Is(err, orchdelegate.ErrRunApprovalRevision):
		return nil, rpcError(-32002, "task revision is not approved", "invalid_state")
	case errors.Is(err, delegate_jobs.ErrRunNotFound):
		return nil, rpcError(-32004, "run not found", "run_not_found")
	default:
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: runs/authorize failed: %v\n", err)
		return nil, rpcError(-32000, "run unavailable", "internal_error")
	}
}

// studioTaskStatus reads the board phase of a task. It is the same read the
// Studio task contract serves, so the role follows what the frontend shows.
func (s *jobStdioSession) studioTaskStatus(ctx context.Context, slug string) (board.TaskStatus, error) {
	db, err := platsqlite.OpenReadOnly(s.dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	task, err := pddsqlite.NewBoardStoreSQLite(db).GetTaskBySlug(ctx, slug)
	if err != nil {
		return "", err
	}
	return task.Status, nil
}

// authorizeRun dispatches one governed run through the existing delegation
// use case, which consumes the approved revision and calls AuthorizeRun. The
// returned run is the A46 projection, never the internal struct.
func (s *jobStdioSession) authorizeRun(ctx context.Context, request ipc.RunAuthorizationRequest, role string) (ipc.Run, error) {
	cfg, closeSink, err := brokerDelegationConfig(ctx, s.workspace, s.dbPath, s.diagnostics)
	if err != nil {
		return ipc.Run{}, err
	}
	defer closeSink()

	task := request.Task
	if task == "" {
		task = "Implement work item " + request.TaskSlug
	}
	reviewApproval := true
	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{
		Role: role, Task: task, Ticket: request.TaskSlug, Background: true,
		IdempotencyKey: request.CommandID, RequireReviewApproval: &reviewApproval,
	})
	if err != nil {
		return ipc.Run{}, err
	}
	runID := strings.TrimSpace(out.RunID)
	if runID == "" && out.JobID != "" {
		// A repeated authorization returns the Job; its key still names the run.
		if job, err := cfg.Jobs.Get(ctx, out.JobID); err == nil {
			runID = orchdelegate.ExecutionRunIDForJob(ctx, cfg.Runs, job)
		}
	}
	if runID == "" {
		return ipc.Run{}, delegate_jobs.ErrRunNotFound
	}
	run, err := cfg.Runs.Get(ctx, runID)
	if err != nil {
		return ipc.Run{}, err
	}

	// The run is durable; starting a worker is best effort, like the answer
	// path: a failure leaves the Job queued for the next runner.
	ensureRunner := s.ensureRunner
	if ensureRunner == nil {
		ensureRunner = func(ctx context.Context, workspace, dbPath string) error {
			_, err := orchprocess.NewWorkerSpawnerExec(workspace, dbPath).EnsureRunner(ctx, 1)
			return err
		}
	}
	if out.JobID != "" {
		if err := ensureRunner(ctx, s.workspace, s.dbPath); err != nil {
			_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: runner start failed after authorizing %s: %v\n", run.ID, err)
		}
	}
	return studioRun(run), nil
}

// brokerDelegationConfig composes the delegation of the workspace for the
// broker: the same machine and project layers the CLI uses, over the database
// the session pinned instead of the environment.
func brokerDelegationConfig(ctx context.Context, workspace, dbPath string, diagnostics io.Writer) (orchdelegation.Config, func(), error) {
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	cmd.SetErr(diagnostics)
	return commandDelegationConfigWithDB(cmd, workspace, dbPath, "pandorx job broker")
}
