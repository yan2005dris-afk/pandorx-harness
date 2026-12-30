package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mattn/go-isatty"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

// newJobCmd returns the `pandorx job` command group.
func newJobCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "job",
		Short: "Inspect or watch background delegation jobs",
		Long:  "Inspect or watch background delegation jobs executed by pandorx worker.",
	}
	cmd.AddCommand(newJobStatusCmd(), newJobChildrenCmd(), newJobTreeCmd(), newJobAnswerCmd(), newJobEventsCmd(), newJobStatsCmd(), newJobAttemptsCmd(), newJobPruneCmd(), newJobCancelCmd(), newJobStdioCmd(), newJobBrokerCmd())
	cmd.AddCommand(newJobWatchCmd())
	cmd.AddCommand(newJobWaitCmd())
	cmd.AddCommand(newJobPRPublishedCmd())
	return cmd
}

func resolveJobWorkspace(workspaceFlag string) (string, error) {
	resolved, err := worktree.ResolveWorkspace(workspaceFlag, os.Getenv(worktree.WorkspaceEnvVar))
	if err != nil {
		return "", fmt.Errorf("the workspace: %w", err)
	}
	return resolved.Dir, nil
}

func newJobStatusCmd() *cobra.Command {
	var workspaceFlag string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:    "status <source> <task_id>",
		Hidden: true, // alias of `pandorx status <id>`; see deprecatedAlias
		Short:  "Get the status of a job or lineage",
		Long:   "Get machine-readable status for a delegation job or lineage. Source must be job or lineage.",
		Args:   cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx job status")
			if err != nil {
				return err
			}
			defer closeSink()

			status, err := delegation.TaskStatus(cmd.Context(), cfg, args[0], args[1])
			if err != nil {
				return err
			}
			if jsonOutput {
				return writeJSON(cmd, status)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", status.Status, status.Summary)
			if err != nil {
				return err
			}
			return writeExecutionBudgetText(cmd.OutOrStdout(), status.ExecutionTimeoutMS, status.ExecutionDeadline)
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&jsonOutput, "json", true, "emit machine-readable JSON (default true)")
	deprecatedAlias(cmd, "pandorx status <id>")
	return cmd
}

// newJobWatchCmd returns `pandorx job watch <job_id>`.
func newJobWatchCmd() *cobra.Command {
	var jsonOutput bool
	var timeout time.Duration
	var workspaceFlag string
	cmd := &cobra.Command{
		Use:    "watch <job_id>",
		Hidden: true, // alias of `pandorx status <job_id> --watch`; see deprecatedAlias
		Short:  "Watch the execution of a background job in real time",
		Long: "Watch the execution of a background delegation job in real time. " +
			"Streams activity from the job log until the job reaches a terminal state. " +
			"Exits 0 on done, or non-zero on failure, expiration, or timeout.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jobID := strings.TrimSpace(args[0])
			if jobID == "" {
				return errors.New("job watch: job id is empty")
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}

			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(workspace)
			db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()

			repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
			jobSvc := jobs.NewService(repo)

			// Initial read of job
			initialJob, err := jobSvc.Get(ctx, jobID)
			if err != nil {
				if err == jobs.ErrNotFound {
					return fmt.Errorf("job %q not found", jobID)
				}
				return fmt.Errorf("read job %q: %w", jobID, err)
			}

			out := cmd.OutOrStdout()
			var terminalJob *jobs.DelegateJob

			isTerminal := func() bool {
				j, err := jobSvc.Get(ctx, jobID)
				if err != nil {
					return false
				}
				now := time.Now().UTC()
				// Check for dead worker lease expiration
				if j.State == string(jobs.DelegateJobRunning) && !j.LeaseExpiresAt.IsZero() && now.After(j.LeaseExpiresAt) {
					j.State = string(jobs.DelegateJobFailed)
					terminalJob = j
					return true
				}
				if isTerminalJobState(j.State) {
					terminalJob = j
					return true
				}
				return false
			}

			// If already terminal, don't block
			if isTerminalJobState(initialJob.State) {
				terminalJob = initialJob
			}

			logOut := out
			if jsonOutput {
				logOut = io.Discard
			}
			watchErr := jobs.WatchLog(ctx, jobID, logOut, func() bool {
				return isTerminal()
			}, jobs.WatchOptions{
				LogDir: jobs.JobLogDir(),
			})

			if watchErr != nil && !errors.Is(watchErr, context.Canceled) && !errors.Is(watchErr, context.DeadlineExceeded) {
				return fmt.Errorf("watch job log: %w", watchErr)
			}
			if errors.Is(watchErr, context.DeadlineExceeded) || (ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job watch timed out after %s\n", timeout)
				return fmt.Errorf("job %s timed out", jobID)
			}

			// Fetch final state if not set
			if terminalJob == nil {
				if j, err := jobSvc.Get(context.Background(), jobID); err == nil {
					terminalJob = j
				} else {
					terminalJob = initialJob
				}
			}

			jobState := terminalJob.State
			now := time.Now().UTC()
			if jobState == string(jobs.DelegateJobRunning) && !terminalJob.LeaseExpiresAt.IsZero() && now.After(terminalJob.LeaseExpiresAt) {
				jobState = string(jobs.DelegateJobFailed)
			}

			if jsonOutput {
				if err := json.NewEncoder(out).Encode(map[string]any{"job_id": jobID, "state": jobState, "lineage_id": terminalJob.LineageID, "question": terminalJob.Question, "options": terminalJob.Options, "multi_select": terminalJob.MultiSelect, "result_code": terminalJob.ResultCode, "cancel_reason": terminalJob.CancelReason, "error": terminalJob.Error}); err != nil {
					return err
				}
				if jobState == "done" || jobState == "needs_input" || jobState == "awaiting_review_approval" {
					return nil
				}
				return fmt.Errorf("job %s finished with state %s", jobID, jobState)
			}
			if jobState == string(jobs.DelegateJobNeedsInput) {
				if strings.HasPrefix(terminalJob.Question, jobs.ChildDelegationPrefix) {
					return fmt.Errorf("job %s requested a child batch; inspect it with pandorx job children %s", jobID, jobID)
				}
				q := state.InputQuestion{Question: terminalJob.Question, Options: terminalJob.Options, MultiSelect: terminalJob.MultiSelect}
				input := cmd.InOrStdin()
				file, interactive := input.(*os.File)
				outputFile, visible := out.(*os.File)
				if !interactive || !visible || !isatty.IsTerminal(file.Fd()) || !isatty.IsTerminal(outputFile.Fd()) {
					return json.NewEncoder(out).Encode(q)
				}
				if err := requireParentOrchestrator("job watch response"); err != nil {
					return err
				}
				answer, err := promptJobAnswer(input, out, q)
				if err != nil || answer == "" {
					return err
				}
				var selections []string
				if len(q.Options) > 0 {
					if err := json.Unmarshal([]byte(answer), &selections); err != nil {
						return err
					}
				}
				if err := jobs.AnswerCheckpoint(ctx, repo, jobs.AnswerInput{
					JobID: jobID, Answer: answer, Selections: selections, Surface: jobs.AnswerSurfaceCLI,
				}, jobs.OSAccount()); err != nil && !errors.Is(err, jobs.ErrAlreadyAnswered) {
					return err
				}
				_, err = delegation.NewWorkerSpawnerExec(workspace, dbPath).EnsureRunner(ctx, 1)
				return err
			}
			summaryLine := fmt.Sprintf("job=%s state=%s lineage=%s", terminalJob.ID, jobState, terminalJob.LineageID)
			if terminalJob.ResultCode != "" {
				summaryLine += " result_code=" + terminalJob.ResultCode
			}
			if terminalJob.CancelReason != "" {
				summaryLine += fmt.Sprintf(" cancel_reason=%q", terminalJob.CancelReason)
			}
			_, _ = fmt.Fprintln(out, summaryLine)

			if jobState != string(jobs.DelegateJobDone) {
				return fmt.Errorf("job %s finished with state %s", jobID, jobState)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit the job result as JSON")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "maximum time to wait for the job (e.g. 10m, 1h)")
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	deprecatedAlias(cmd, "pandorx status <job_id> --watch")
	return cmd
}

func promptJobAnswer(input io.Reader, out io.Writer, q state.InputQuestion) (string, error) {
	fmt.Fprintln(out, q.Question)
	for i, opt := range q.Options {
		suffix := ""
		if opt.Recommended {
			suffix = " (recommended)"
		}
		fmt.Fprintf(out, "%d. %s%s\n", i+1, opt.Label, suffix)
	}
	scanner := bufio.NewScanner(input)
	if len(q.Options) > 0 {
		if q.MultiSelect {
			fmt.Fprintln(out, "Enter option numbers separated by spaces:")
		} else {
			fmt.Fprintln(out, "Enter one option number:")
		}
	}
	if !scanner.Scan() {
		return "", scanner.Err()
	}
	answer := strings.TrimSpace(scanner.Text())
	if len(q.Options) > 0 {
		var labels []string
		for _, field := range strings.Fields(answer) {
			i, err := strconv.Atoi(field)
			if err != nil || i < 1 || i > len(q.Options) {
				return "", fmt.Errorf("invalid option %q", field)
			}
			labels = append(labels, q.Options[i-1].Label)
		}
		var err error
		answer, err = q.Selection(labels)
		if err != nil {
			return "", err
		}
	}
	if answer == "" {
		return "", nil
	}
	fmt.Fprintf(out, "Send %s? [y/N] ", answer)
	if !scanner.Scan() || !strings.EqualFold(strings.TrimSpace(scanner.Text()), "y") {
		return "", scanner.Err()
	}
	return answer, nil
}

func isTerminalJobState(state string) bool {
	switch state {
	case string(jobs.DelegateJobDone),
		string(jobs.DelegateJobFailed),
		string(jobs.DelegateJobExpired),
		string(jobs.DelegateJobSkipped),
		string(jobs.DelegateJobCancelled),
		string(jobs.DelegateJobNeedsInput),
		string(jobs.DelegateJobAwaitingReviewApproval):
		return true
	default:
		return false
	}
}

// formatExecutionTimeout renders a per-attempt budget for humans: zero is an
// explicit "disabled", never an unknown value.
func formatExecutionTimeout(ms int64) string {
	if ms <= 0 {
		return "disabled"
	}
	return (time.Duration(ms) * time.Millisecond).String()
}

// writeExecutionBudgetText prints the execution budget when it is known. The
// pointers are nil for a source that has no job (a lineage) or no deadline.
func writeExecutionBudgetText(out io.Writer, timeoutMS *int64, deadline *time.Time) error {
	if timeoutMS != nil {
		if _, err := fmt.Fprintf(out, "execution_timeout: %s\n", formatExecutionTimeout(*timeoutMS)); err != nil {
			return err
		}
	}
	if deadline != nil {
		if _, err := fmt.Fprintf(out, "execution_deadline: %s\n", deadline.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

// newJobWaitCmd returns `pandorx job wait <job_id>`.
func newJobWaitCmd() *cobra.Command {
	var timeout time.Duration
	var jsonOutput bool
	var workspaceFlag string
	var groupID string
	var groupCursor int64
	var until string
	cmd := &cobra.Command{
		Use:   "wait [job_id]",
		Short: "Wait for a background job or delegation group",
		Long: "Wait for one background job or, with --group, for a group event requiring attention or group completion. " +
			"Group waits use a resumable event cursor and filesystem notifications rather than periodic state polling.",
		Args: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(groupID) != "" {
				if len(args) != 0 {
					return errors.New("job wait: do not pass a job id with --group")
				}
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			groupID = strings.TrimSpace(groupID)
			if cmd.Flags().Changed("group") && groupID == "" {
				return fmt.Errorf("job wait: group id must not be empty")
			}
			if groupID != "" && until != "needs-attention" {
				return fmt.Errorf("job wait: unsupported group wait condition %q (want needs-attention)", until)
			}
			jobID := ""
			if groupID == "" {
				jobID = strings.TrimSpace(args[0])
				if jobID == "" {
					return errors.New("job wait: job id is empty")
				}
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}

			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(workspace)
			db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()

			repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
			if groupID != "" {
				groupResult, err := waitForGroup(ctx, dbPath, repo, groupID, groupCursor)
				if err != nil {
					if errors.Is(err, context.DeadlineExceeded) {
						groupResult.TimedOut = true
						if jsonOutput {
							if outputErr := writeJSON(cmd, groupResult); outputErr != nil {
								return outputErr
							}
						} else {
							if outputErr := writeGroupWaitText(cmd, groupResult); outputErr != nil {
								return outputErr
							}
						}
						_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "group wait timed out after %s\n", timeout)
						return fmt.Errorf("group %s timed out", groupID)
					}
					return err
				}
				if jsonOutput {
					return writeJSON(cmd, groupResult)
				}
				return writeGroupWaitText(cmd, groupResult)
			}
			jobSvc := jobs.NewService(repo)
			return waitForSingleJob(ctx, cmd, jobSvc, jobID, jsonOutput, timeout)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "maximum time to wait for the job (e.g. 10m, 1h)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output job result as JSON")
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&groupID, "group", "", "wait for a delegation group instead of one job")
	cmd.Flags().Int64Var(&groupCursor, "cursor", 0, "resume a group wait after this event cursor")
	cmd.Flags().StringVar(&until, "until", "needs-attention", "group wait condition (only needs-attention is supported)")
	return cmd
}

// jobWaitPollInterval controls how frequently waitForSingleJob polls SQLite.
// Tests override this to keep wait tests fast.
var jobWaitPollInterval = time.Second

func waitForJobAtDB(ctx context.Context, cmd *cobra.Command, dbPath, jobID string, jsonOutput bool, timeout time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		return fmt.Errorf("open project database: %w", err)
	}
	defer func() { _ = db.Close() }()
	repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	return waitForSingleJob(ctx, cmd, jobs.NewService(repo), jobID, jsonOutput, timeout)
}

func waitForSingleJob(ctx context.Context, cmd *cobra.Command, jobSvc *jobs.Service, jobID string, jsonOutput bool, timeout time.Duration) error {
	out := cmd.OutOrStdout()
	job, err := jobSvc.Get(ctx, jobID)
	if err != nil {
		if err == jobs.ErrNotFound {
			return fmt.Errorf("job %q not found", jobID)
		}
		return fmt.Errorf("read job %q: %w", jobID, err)
	}

	pollInterval := jobWaitPollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	for {
		now := time.Now().UTC()
		state := job.State
		if state == string(jobs.DelegateJobRunning) && !job.LeaseExpiresAt.IsZero() && now.After(job.LeaseExpiresAt) {
			state = string(jobs.DelegateJobFailed)
		}
		if isTerminalJobState(state) {
			job.State = state
			break
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job wait timed out after %s\n", timeout)
				return fmt.Errorf("job %s timed out", jobID)
			}
			return ctx.Err()
		case <-time.After(pollInterval):
		}
		job, err = jobSvc.Get(ctx, jobID)
		if err != nil {
			if err == jobs.ErrNotFound {
				return fmt.Errorf("job %q disappeared during wait", jobID)
			}
			return fmt.Errorf("read job %q: %w", jobID, err)
		}
	}

	waited := delegation.JobWaitResult(job)
	if jsonOutput {
		if err := writeJSON(cmd, waited); err != nil {
			return err
		}
		switch job.State {
		case string(jobs.DelegateJobNeedsInput), string(jobs.DelegateJobAwaitingReviewApproval):
			return nil
		}
	} else {
		_, _ = fmt.Fprintf(out, "job=%s state=%s lineage=%s\n", job.ID, job.State, job.LineageID)
		if err := writeExecutionBudgetText(out, waited.ExecutionTimeoutMS, waited.ExecutionDeadline); err != nil {
			return err
		}
		if job.CancelReason != "" {
			_, _ = fmt.Fprintf(out, "cancel_reason: %s\n", job.CancelReason)
		}
		if job.Output != "" {
			_, _ = fmt.Fprintf(out, "output:\n%s\n", job.Output)
		}
		if job.Error != "" {
			_, _ = fmt.Fprintf(out, "error: %s\n", job.Error)
		}
	}

	if job.State != string(jobs.DelegateJobDone) {
		return fmt.Errorf("job %s finished with state %s", jobID, job.State)
	}
	return nil
}

func writeGroupWaitText(cmd *cobra.Command, result groupWaitOutput) error {
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "group=%s cursor=%d complete=%t timed_out=%t\n", result.GroupID, result.Cursor, result.Complete, result.TimedOut); err != nil {
		return err
	}
	for _, event := range result.Events {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "kind=%s issue=%s job=%s state=%s pr=%s lineage=%s\n",
			event.Kind, event.TicketID, event.JobID, event.State, event.PRURL, event.LineageID); err != nil {
			return err
		}
	}
	for _, job := range result.Jobs {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "job=%s issue=%s state=%s lineage=%s output=%s error=%s\n",
			job.ID, job.TicketID, job.State, job.LineageID, job.Output, job.Error); err != nil {
			return err
		}
	}
	return nil
}
