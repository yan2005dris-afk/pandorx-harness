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
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// handleStudioAuthorize serves runs/authorize: Studio asks for a run and the
// broker resolves the frozen revision, the durable approval and the
// delegation policy inside the harness.
func (s *jobStdioSession) handleStudioAuthorize(ctx context.Context, params jobProtocolParams) (any, *jobRPCError) {
	if params.Type != "runs_authorize" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	taskSlug, role := strings.TrimSpace(params.TaskSlug), strings.TrimSpace(params.Role)
	if taskSlug == "" || role == "" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	run, err := s.authorizeRun(ctx, ipc.RunAuthorizationRequest{
		TaskSlug: taskSlug, Role: role, Task: strings.TrimSpace(params.Task), CommandID: strings.TrimSpace(params.CommandID),
	})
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

// authorizeRun dispatches one governed run through the existing delegation
// use case, which consumes the approved revision and calls AuthorizeRun. The
// returned run is the A46 projection, never the internal struct.
func (s *jobStdioSession) authorizeRun(ctx context.Context, request ipc.RunAuthorizationRequest) (ipc.Run, error) {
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
		Role: request.Role, Task: task, Ticket: request.TaskSlug, Background: true,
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
