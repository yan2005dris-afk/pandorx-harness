package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/workerpool"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newWorkerCmd returns the `pandorx worker` command.
func newWorkerCmd() *cobra.Command {
	var once bool
	var concurrencyFlag string
	var maxQueued int
	var leaseDuration time.Duration
	var queueTTL time.Duration
	var shutdownGrace time.Duration
	var worktreeRetention string
	c := &cobra.Command{
		Use:   "worker",
		Short: "Run the delegation job worker",
		Long: "Run the delegation job worker. It claims queued jobs from the " +
			"job store, runs the delegated flow for each, and updates the " +
			"job state. Use --once to drain the queue and exit, or run without " +
			"it for continuous operation. Continuous mode stops claiming on " +
			"the first shutdown signal and gives active jobs --shutdown-grace " +
			"to finish; a second signal cancels them without skipping cleanup. " +
			"--once does not install that signal policy: it drains the queue " +
			"and keeps the process default behavior for a signal. " +
			"A cancelled job keeps its worktree for diagnosis by default; " +
			"--worktree-retention cleanup removes it as maintenance.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("worker"); err != nil {
				return err
			}
			retention, err := run_flow.ParseWorktreeRetention(worktreeRetention)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			forceCtx := context.Background()
			if !once {
				if shutdownGrace <= 0 {
					return errors.New("--shutdown-grace must be positive")
				}
				parentCtx := ctx
				shutdown := workerShutdownSignalContext(ctx)
				ctx = shutdown.Drain
				forceCtx = shutdown.Force
				cmd.SetContext(ctx)
				defer func() {
					shutdown.Stop()
					cmd.SetContext(parentCtx)
				}()
			}

			// The worker resolves its workspace the same way the MCP server
			// does: the declared variable first, the working directory last.
			// A worker spawned by the server inherits the variable, so the
			// job runs in the workspace of the delegation and not wherever
			// the process happens to be standing.
			workspace, err := workerWorkspace()
			if err != nil {
				return err
			}

			machine, err := manageconfigfs.NewMachineConfigStoreFS("")
			if err != nil {
				return fmt.Errorf("the machine configuration: %w", err)
			}
			service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))
			providers := orchcli.BuildAvailableProviders(service)

			cfg, workspaceSink, closeSink, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
				DBPath:       workerDBPath(workspace),
				WorkspaceDir: workspace,
				Providers:    providers,
				WarnPrefix:   "pandorx worker",
				MaxQueued:    maxQueued,
			})
			if err != nil {
				return err
			}
			// The sink owns the workspace database: deferring it first makes it
			// close last, after the pool and its Job writer (LIFO).
			defer closeSink()

			cfg.WorktreeRetention = retention

			// Wire progress events to stderr (S8).
			if cfg.Events == nil {
				cfg.Events = orchcli.NewEventWriter(cmd.ErrOrStderr())
			}

			db := workspaceSink.DB()
			if db == nil {
				return errors.New("the workspace database is not open")
			}
			rawDB := db.DB
			jobsRepo := sqlite.NewDelegateJobRepositorySQLite(rawDB)
			jobSvc := delegate_jobs.NewService(jobsRepo).WithQueueTTL(queueTTL)
			if cfg.Jobs == nil {
				cfg.Jobs = jobsRepo
			}

			concurrency, err := orchdelegate.ResolveWorkerConcurrency(orchdelegate.WorkerConcurrencyRequest{Flag: concurrencyFlag})
			if err != nil {
				return err
			}
			// The effective scheduling policy is recorded in the worker log:
			// the limits are shared configuration, and the line with its hash
			// and values is the durable record of what this worker applied.
			policy := cfg.SchedulingPolicy
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: scheduling source=%s hash=%s policy=%s\n", cfg.SchedulingSource, policy.Fingerprint(), policy.JSON())
			// Shared capacity and anti-starvation are applied at claim time
			// over every worker of the database; slots and the memory gate
			// stay process-local.
			agingWait, _, _, err := policy.Durations()
			if err != nil {
				return err
			}
			jobSvc = jobSvc.WithSchedulingPolicy(project.SchedulingPolicy{
				GlobalLimit: policy.GlobalLimit, ProviderLimits: policy.ProviderLimits, ModelLimits: policy.ModelLimits,
				PriorityAgingWait: agingWait,
			})
			if capped := capWorkerConcurrency(concurrency, policy.GlobalLimit); capped != concurrency {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: --concurrency %d capped to the shared global limit %d\n", concurrency, capped)
				concurrency = capped
			}
			gate := newWorkerAdmissionGate(cmd)
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: up to %d jobs in parallel; a new job needs %d MiB free\n", concurrency, gate.reserve>>20)
			if n, err := sweepStaleJobTempDirs(jobTempRoot(), staleJobTempAge, time.Now()); err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: sweep job temp dirs: %v\n", err)
			} else if n > 0 {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: removed %d stale job temp dir(s)\n", n)
			}
			// Orphan worktrees (their repository is gone) are leftovers of
			// crashed jobs; clearing them is best effort and never blocks.
			if err := collectOrphanWorktrees(io.Discard, false); err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: worktree gc: %v\n", err)
			}
			if leaseDuration <= 0 {
				leaseDuration = 30 * time.Minute
			}
			// --once drains; continuous polls.
			if once {
				err := runOnce(ctx, cmd, cfg, jobSvc, gate, concurrency, leaseDuration)
				if err != nil {
					return err
				}
				return nil
			}
			return runContinuously(ctx, forceCtx, cmd, cfg, jobSvc, gate, concurrency, leaseDuration, shutdownGrace)
		},
	}
	c.Flags().BoolVar(&once, "once", false, "drain the queue and exit (does not install the shutdown signal policy)")
	c.Flags().StringVar(&concurrencyFlag, "concurrency", "auto", "jobs in parallel: \"auto\" (up to 5, or PANDORX_WORKER_CONCURRENCY) or a fixed number; a new job also waits for PANDORX_WORKER_MIN_FREE_MB (default 2048) of free RAM")
	c.Flags().IntVar(&maxQueued, "max-queued", 0, "maximum queued jobs allowed (0 = unlimited)")
	c.Flags().DurationVar(&leaseDuration, "lease", 30*time.Minute, "lease TTL for claimed jobs")
	c.Flags().DurationVar(&queueTTL, "queue-ttl", delegate_jobs.DefaultQueuedTTL, "expiration TTL for stale queued jobs (0 = unlimited)")
	c.Flags().DurationVar(&shutdownGrace, "shutdown-grace", 30*time.Second, "time for active jobs to finish after continuous worker shutdown is requested")
	c.Flags().StringVar(&worktreeRetention, "worktree-retention", string(run_flow.WorktreeRetentionPreserve), "what a cancelled job does with its worktree: \"preserve\" keeps it for diagnosis, \"cleanup\" removes it as maintenance")
	return c
}

func workerID(idx int) string {
	return fmt.Sprintf("worker-%d-%d", os.Getpid(), idx)
}

// capWorkerConcurrency applies the shared global limit as a ceiling to the
// local slot count: a worker flag can lower the local concurrency but never
// raise the limit every worker of the workspace shares.
func capWorkerConcurrency(concurrency, globalLimit int) int {
	if globalLimit > 0 && concurrency > globalLimit {
		return globalLimit
	}
	return concurrency
}

// workerWorkspace resolves the workspace the worker runs in.
//
// The declared variable wins over the working directory: a worker spawned by
// the MCP server inherits the variable that names the workspace of the
// delegation, and the working directory of a detached process is not a
// promise about where the work belongs.
func workerWorkspace() (string, error) {
	if declared := strings.TrimSpace(os.Getenv(orchdelegation.WorkspaceEnvVar)); declared != "" {
		abs, err := filepath.Abs(declared)
		if err != nil {
			return "", fmt.Errorf("the workspace %q: %w", declared, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("the workspace %q: %w", declared, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("the workspace %q is not a directory", declared)
		}
		return abs, nil
	}
	workspace, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("the workspace: %w", err)
	}
	return workspace, nil
}

func runOnce(ctx context.Context, cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, gate *admissionGate, concurrency int, leaseDuration time.Duration) error {
	writer := workerpool.NewJobWriter(jobSvc, concurrency)
	err := newCommandWorkerPool(cmd, cfg, jobSvc, writer, gate, concurrency, leaseDuration, nil).Drain(ctx)
	if errors.Is(err, workerpool.ErrJobsFailed) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), err)
	}
	return err
}

// runContinuously serves until the drain context ends (first shutdown
// signal), then graces active runs. forceCtx ends the grace early (second
// signal) by canceling active runs; the join and cleanup still happen.
func runContinuously(ctx, forceCtx context.Context, cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, gate *admissionGate, concurrency int, leaseDuration, shutdownGrace time.Duration) error {
	if shutdownGrace <= 0 {
		return errors.New("--shutdown-grace must be positive")
	}
	writer := workerpool.NewJobWriter(jobSvc, concurrency)
	err := newCommandWorkerPool(cmd, cfg, jobSvc, writer, gate, concurrency, leaseDuration, forceCtx).ServeGracefully(ctx, shutdownGrace)
	switch {
	case errors.Is(err, workerpool.ErrShutdownForced):
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "worker shutdown forced by a second signal; active jobs were asked to stop and cleanup completed")
	case errors.Is(err, workerpool.ErrDrainDeadlineExceeded):
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "worker shutdown grace expired; active jobs were asked to stop and cleanup completed")
	}
	return err
}

// closeJobWriter joins the process writer after the pool finished. The
// cleanup context keeps a canceled worker context from abandoning the join.
func closeJobWriter(writer *workerpool.JobWriter) error {
	ctx, cancel := cleanupContext()
	defer cancel()
	return writer.Close(ctx)
}

// submitJobWrite sends one Job-state mutation through the single writer.
func submitJobWrite(ctx context.Context, writer *workerpool.JobWriter, lease delegate_jobs.Lease, kind workerpool.WriteKind, run func(workerpool.JobStateMutator) error) error {
	return writer.Submit(ctx, workerpool.WriteOp{JobID: lease.JobID, Generation: lease.Generation, Kind: kind, Run: run})
}

type commandAdmission struct{ gate *admissionGate }

func (a commandAdmission) Acquire(ctx context.Context) error { return a.gate.acquire(ctx) }
func (a commandAdmission) Release()                          { a.gate.release() }

func workerRetryDecision(job *project.DelegateJob, cause project.DelegateRecoveryCause, jitter func(time.Duration) time.Duration) project.DelegateRecoveryDecision {
	retriesUsed := uint(0)
	if job.RetryCount > 0 {
		retriesUsed = uint(job.RetryCount)
	}
	maxAttempts := uint(1)
	if job.MaxAttempts > 0 {
		maxAttempts = uint(job.MaxAttempts)
	}
	return project.EvaluateDelegateRecoveryWithPolicy(cause, retriesUsed, maxAttempts, jitter)
}

func workerRetryJitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(max) + 1))
}

// executionDeadline is the per-attempt deadline derived from the claim time.
// The budget is configured per Job but restarts at every claim, so queue wait,
// retry backoff and human pauses do not consume it. A zero timeout disables it.
func executionDeadline(job *project.DelegateJob, now time.Time) (time.Time, bool) {
	timeout := job.ExecutionTimeout()
	if timeout <= 0 {
		return time.Time{}, false
	}
	startedAt := job.StartedAt
	if startedAt.IsZero() {
		startedAt = now
	}
	return startedAt.Add(timeout), true
}

func newCommandWorkerPool(cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, writer *workerpool.JobWriter, gate *admissionGate, concurrency int, leaseDuration time.Duration, forceCtx context.Context) *workerpool.Pool {
	return workerpool.New(
		workerpool.Config{
			Concurrency: concurrency,
			LeaseTTL:    leaseDuration,
			WorkerID:    workerID,
			// The second shutdown signal cancels active runs before the grace
			// expires; the pool still joins every executor and heartbeat.
			ForceShutdown: forceCtx,
			// The pool closes the process writer after joining every executor
			// and heartbeat; the workspace database closes after the pool.
			CloseWriter: func() { _ = closeJobWriter(writer) },
		},
		jobSvc,
		commandAdmission{gate: gate},
		workerpool.RunnerFunc(func(ctx context.Context, job *project.DelegateJob, leaseTTL time.Duration) error {
			return executeJobWithWriter(ctx, cmd, cfg, jobSvc, writer, job, leaseTTL, workerRetryJitter)
		}),
		workerpool.Observer{
			ClaimError: func(err error) { _, _ = fmt.Fprintf(cmd.ErrOrStderr(), "claim job: %v\n", err) },
			Started: func(job *project.DelegateJob) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s role=%s state=running\n", job.ID, job.Role)
			},
			Failed: func(job *project.DelegateJob, _ error) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s role=%s state=failed\n", job.ID, job.Role)
			},
			PoolStart: func() {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "worker started: claiming and running delegations (Ctrl-C to stop)")
			},
			PoolStop: func() { _, _ = fmt.Fprintln(cmd.ErrOrStderr(), "worker stopped") },
		},
	)
}

// executeJob runs one claimed job through the shared composition. It checks
// authorization first (S6): a job whose policy was revoked fails without running.
//
// A job runs inside an isolated git worktree when the workspace is a git
// repository, so concurrent workers never collide in the parent working tree.
// When the workspace is not a repository the job runs in the shared workspace.
func executeJob(ctx context.Context, cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, job *project.DelegateJob, leaseDuration time.Duration) error {
	return executeJobWithRetryJitter(ctx, cmd, cfg, jobSvc, job, leaseDuration, workerRetryJitter)
}

// executeJobWithRetryJitter runs one job with a writer scoped to that job. The
// worker pool shares one writer across every job of the process instead.
func executeJobWithRetryJitter(ctx context.Context, cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, job *project.DelegateJob, leaseDuration time.Duration, jitter func(time.Duration) time.Duration) error {
	writer := workerpool.NewJobWriter(jobSvc, 1)
	defer func() { _ = closeJobWriter(writer) }()
	return executeJobWithWriter(ctx, cmd, cfg, jobSvc, writer, job, leaseDuration, jitter)
}

func scheduleWorkerRetry(
	persistCtx context.Context,
	writer *workerpool.JobWriter,
	job *project.DelegateJob,
	lease delegate_jobs.Lease,
	finishedAt time.Time,
	resultCode string,
	decision project.DelegateRecoveryDecision,
	detailJSON string,
	jobEvents *jobLogEventSink,
) (string, error, bool) {
	if !decision.Retry {
		return resultCode, nil, false
	}
	if resultCode == "" {
		resultCode = "provider_start_transient"
	}
	nextAttemptAt := finishedAt.Add(decision.Delay)
	persistErr := submitJobWrite(persistCtx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
		return m.ScheduleRetryWithDetail(persistCtx, lease, decision, resultCode, finishedAt, nextAttemptAt, detailJSON)
	})
	if persistErr == nil {
		logJob(job.ID, fmt.Sprintf("job=%s state=queued retry_count=%d next_attempt_at=%s result_code=%s", job.ID, decision.NextRetryOrdinal, nextAttemptAt.Format(time.RFC3339Nano), resultCode))
		jobEvents.Emit(run_flow.Event{JobID: job.ID, Step: "job", State: string(project.DelegateJobQueued), ResultCode: resultCode, Phase: run_flow.EventPhaseEnd})
		return resultCode, nil, true
	}
	if errors.Is(persistErr, delegate_jobs.ErrRetryNotAllowed) || errors.Is(persistErr, delegate_jobs.ErrRetryUnavailable) {
		return resultCode, nil, false
	}
	return resultCode, persistErr, false
}

// executionSeedForJob projects the durable ledger seed of a Job from its
// sealed steps, the same projection `job stats` shows. A Job without a
// declared budget pays no extra read because nothing is gated.
func executionSeedForJob(ctx context.Context, jobs *delegate_jobs.Service, job *project.DelegateJob) ([]sdomain.ExecutionEntry, error) {
	if job == nil || job.ExecutionBudget().IsZero() {
		return nil, nil
	}
	stats, err := jobs.ReadJobStats(ctx, job.ID)
	if err != nil {
		return nil, fmt.Errorf("read the execution ledger of job %s: %w", job.ID, err)
	}
	seed := make([]sdomain.ExecutionEntry, 0, len(stats.Steps))
	for _, step := range stats.Steps {
		seed = append(seed, step.ExecutionEntry())
	}
	return seed, nil
}

func executeJobWithWriter(ctx context.Context, cmd *cobra.Command, cfg orchdelegation.Config, jobSvc *delegate_jobs.Service, writer *workerpool.JobWriter, job *project.DelegateJob, leaseDuration time.Duration, jitter func(time.Duration) time.Duration) (err error) {
	// The agent and its test runs get a temp dir on disk, removed at the end.
	if jobCtx, cleanupTemp, tmpErr := prepareJobTempDir(ctx, job.ID); tmpErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s %v; using the inherited temp dir\n", job.ID, tmpErr)
	} else {
		ctx = jobCtx
		defer cleanupTemp()
	}

	// Heartbeat while running. The heartbeat owns the lease: when it is lost
	// (another worker claimed the job or the lease expired), it cancels the
	// execution so no result is published by a worker that no longer owns it.
	// Every write goes through the writer: terminal and heartbeat never overlap.
	lease := delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
	defer writer.Release(lease.JobID, lease.Generation)
	// The run this Job executes, if any. A crash between enqueue and the
	// AttachJob CAS leaves it unbound; the Job key still names it, so
	// reconciliation binds it instead of losing the run.
	runID := orchdelegate.ExecutionRunIDForJob(ctx, cfg.Runs, job)
	reconcileRun := func() {
		if runID == "" {
			return
		}
		runCtx, cancel := cleanupContext()
		defer cancel()
		if _, reconcileErr := orchdelegation.DelegationService(cfg).Reconcile(runCtx, runID); reconcileErr != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "run=%s reconcile=failed error=%q\n", runID, reconcileErr)
			logJob(job.ID, fmt.Sprintf("run=%s reconcile=failed error=%q", runID, reconcileErr))
		}
	}
	// Registered before the terminal write defer, so it observes the Job once
	// the terminal (or retry) write is durable.
	defer reconcileRun()
	execCtx, cancelExec := context.WithCancelCause(ctx)
	defer cancelExec(nil)
	// The budget is per Attempt and starts at the claim: queue wait, retry
	// backoff and human pauses happen between claims and do not consume it.
	// A zero timeout keeps the historical unbounded execution.
	if deadline, bounded := executionDeadline(job, time.Now().UTC()); bounded {
		var cancelDeadline context.CancelFunc
		execCtx, cancelDeadline = context.WithDeadlineCause(execCtx, deadline, delegate_jobs.ErrExecutionTimeout)
		defer cancelDeadline()
	}
	stopHeartbeat := startHeartbeat(execCtx, writer, lease, leaseDuration, func(hbErr error) {
		logJob(job.ID, fmt.Sprintf("job=%s lease=lost error=%q", job.ID, hbErr.Error()))
		cancelExec(hbErr)
	})
	defer stopHeartbeat()
	ctx = execCtx
	if err := submitJobWrite(ctx, writer, lease, workerpool.WriteAttemptStart, func(m workerpool.JobStateMutator) error {
		return m.StartAttempt(ctx, lease, time.Now().UTC())
	}); err != nil {
		return fmt.Errorf("start job attempt: %w", err)
	}
	// The claim is confirmed: project the attempt and the running state onto
	// the run before the provider is invoked.
	reconcileRun()

	logJob(job.ID, fmt.Sprintf("job=%s state=running role=%s task=%q claimed_by=%s", job.ID, job.Role, job.Task, job.ClaimedBy))

	logDir := cfg.JobLogDir
	if logDir == "" {
		logDir = delegate_jobs.JobLogDir()
	}
	jobEvents := &jobLogEventSink{jobID: job.ID, logDir: logDir, upstream: cfg.Events}

	// Publish failure only after the terminal result is available to waiters.
	var lineageID string
	var resultCode string
	var stepID, partialOutput string
	// providerResult is the delegation result, kept for the timeout detail: it
	// carries measured usage only when the provider returned before the deadline.
	var providerResult orchdelegate.Result
	// cleanupCancelledWorktree is set by the worktree defer when a cancelled
	// job must be cleaned. The outer defer owns the confirmation of the
	// cancellation, so it also owns the cleanup: a worktree is removed only
	// after the job is durably cancelled.
	var cleanupCancelledWorktree func()
	providerEffects := &providerEffectTracker{}
	defer func() {
		// Stop renewing before the terminal write (the old LIFO order did not).
		stopHeartbeat()
		if err == nil {
			return
		}
		// An exhausted budget is terminal, never a retry.
		var budgetExceeded *sdomain.ErrExecutionBudgetExceeded
		if errors.As(err, &budgetExceeded) && resultCode == "" {
			resultCode = sdomain.ExecutionBudgetExceededResultCode
		}
		finishedAt := time.Now().UTC()
		persistCtx, cancel := cleanupContext()
		defer cancel()
		cancellationRequested := writer.CancellationRequested(job.ID, lease.Generation) ||
			errors.Is(context.Cause(execCtx), delegate_jobs.ErrCancellationRequested)
		rateLimit, rateLimited := run_flow.RateLimitOf(err)
		decision := workerRetryDecision(job, project.DelegateRecoveryCauseTransientBeforeEffect, jitter)
		detailJSON := ""
		if rateLimited {
			resultCode = run_flow.ProviderRateLimited
			_, cap, jitterMax, _ := cfg.SchedulingPolicy.Durations()
			detail := project.RetryAfterDelay(project.DelegateRecoveryBackoff(uint(job.RetryCount)+1),
				rateLimit.RetryAfter, rateLimit.RetryAfterKnown, project.RetryAfterPolicy{Cap: cap, Jitter: jitterMax}, jitter)
			decision.Delay = detail.Delay
			source := "backoff"
			if detail.Known {
				source = "retry_after"
			}
			detailJSON = detail.EventDetail(source)
			// A cooldown is recorded for pre-effect and ambiguous limits alike:
			// a rate limit after the start only cools the provider.
			scope := strings.TrimSpace(rateLimit.Provider)
			if scope == "" {
				scope = strings.TrimSpace(job.Provider)
			}
			if scope != "" {
				cooldown := delegate_jobs.ProviderCooldown{Scope: scope, Until: finishedAt.Add(detail.Delay), ReasonCode: run_flow.ProviderRateLimited, Source: source, JobID: job.ID, Capped: detail.Capped}
				if cooldownErr := jobSvc.SetProviderCooldown(persistCtx, cooldown); cooldownErr != nil {
					logJob(job.ID, fmt.Sprintf("job=%s provider_cooldown=failed error=%q", job.ID, cooldownErr.Error()))
				}
			}
		}
		var persistErr error
		if errors.Is(context.Cause(execCtx), delegate_jobs.ErrExecutionTimeout) {
			// The attempt deadline fired. The invocation marker is set before
			// the first provider call, so only a provider that was provably
			// never invoked is retried; an invoked or unprovable one is
			// terminal and indeterminate. The lease CAS still decides whether
			// the outcome is written, and a pending human cancellation wins.
			invoked := providerEffects.invoked.Load()
			timeout := job.ExecutionTimeout()
			elapsed := finishedAt.Sub(job.StartedAt)
			if job.StartedAt.IsZero() || elapsed < 0 {
				elapsed = 0
			}
			detail := executionTimeoutDetail(job, timeout, elapsed, executionUsage{
				TokensIn: providerResult.TokensIn, TokensOut: providerResult.TokensOut, CostUSD: providerResult.CostUSD,
			})
			resultCode = delegate_jobs.ExecutionTimeoutResultCode
			if invoked {
				resultCode = delegate_jobs.ExecutionTimeoutIndeterminateResultCode
			} else {
				// The provider was provably never invoked, so the retry policy
				// applies under the timeout-before-effect cause.
				decision := workerRetryDecision(job, project.DelegateRecoveryCauseTimeoutBeforeEffect, jitter)
				var retryScheduled bool
				resultCode, persistErr, retryScheduled = scheduleWorkerRetry(persistCtx, writer, job, lease, finishedAt, resultCode, decision, detail, jobEvents)
				if retryScheduled {
					err = nil
					return
				}
			}
			if persistErr == nil {
				persistErr = submitJobWrite(persistCtx, writer, lease, workerpool.WriteTimeout, func(m workerpool.JobStateMutator) error {
					return m.FailExecutionTimeout(persistCtx, lease, lineageID, stepID, partialOutput, resultCode, executionTimeoutMessage(invoked), detail, finishedAt)
				})
			}
		} else {
			// Retry only before any effect: a typed temporary start failure or a
			// rate limit the adapter proved pre-effect. A post-start rate limit is
			// ambiguous and only leaves the cooldown above.
			retrySafe := context.Cause(execCtx) == nil && !providerEffects.started.Load() &&
				resultCode != sdomain.ExecutionBudgetExceededResultCode &&
				(cliexec.RetryableBeforeEffect(err) || (rateLimited && rateLimit.BeforeEffect))
			if retrySafe && !cancellationRequested {
				var retryScheduled bool
				resultCode, persistErr, retryScheduled = scheduleWorkerRetry(persistCtx, writer, job, lease, finishedAt, resultCode, decision, detailJSON, jobEvents)
				if retryScheduled {
					err = nil
					return
				}
			}
			if persistErr == nil && resultCode != "" {
				persistErr = submitJobWrite(persistCtx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
					return m.FailProvider(persistCtx, lease, lineageID, resultCode, err.Error(), finishedAt)
				})
			} else if persistErr == nil {
				persistErr = submitJobWrite(persistCtx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
					return m.Fail(persistCtx, lease, err.Error(), finishedAt)
				})
			}
		}
		if errors.Is(persistErr, delegate_jobs.ErrLeaseLost) {
			if !cancellationRequested {
				// A lost lease publishes no terminal, but cancellation still
				// outranks it: one probe heartbeat tells them apart.
				probeErr := submitJobWrite(persistCtx, writer, lease, workerpool.WriteHeartbeat, func(m workerpool.JobStateMutator) error {
					return m.Heartbeat(persistCtx, lease, time.Now().UTC().Add(leaseDuration))
				})
				cancellationRequested = errors.Is(probeErr, delegate_jobs.ErrCancellationRequested)
			}
		}
		if cancellationRequested {
			confirmErr := submitJobWrite(persistCtx, writer, lease, workerpool.WriteCancellation, func(m workerpool.JobStateMutator) error {
				return m.ConfirmCancellation(persistCtx, lease, lineageID, stepID, partialOutput, finishedAt)
			})
			if confirmErr != nil {
				if cleanupCancelledWorktree != nil {
					line := fmt.Sprintf("job=%s worktree_state=preserved reason=%q", job.ID, "cancellation not confirmed")
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), line)
					logJob(job.ID, line)
				}
				err = errors.Join(err, fmt.Errorf("confirm job cancellation: %w", confirmErr))
				return
			}
			logJob(job.ID, fmt.Sprintf("job=%s state=cancelled managed_process=stopped artifacts=partial external_rollback=not_performed", job.ID))
			emitJobCompletion(jobEvents, job, string(project.DelegateJobCancelled), lineageID, "managed process stopped; artifacts may be partial; external effects were not rolled back")
			if cleanupCancelledWorktree != nil {
				// The cancellation is durable: only now is the worktree of
				// the job removed when the retention policy asks for it.
				cleanupCancelledWorktree()
			}
			err = nil
			return
		}
		if errors.Is(persistErr, delegate_jobs.ErrLeaseLost) {
			// Another worker owns the job now: keep the local error but do not
			// publish a failure event for an execution that no longer owns it.
			logJob(job.ID, fmt.Sprintf("job=%s lease=lost error=%q", job.ID, err.Error()))
			return
		}
		if persistErr != nil {
			err = errors.Join(err, fmt.Errorf("persist job failure: %w", persistErr))
			return
		}
		logJob(job.ID, fmt.Sprintf("job=%s state=failed error=%q", job.ID, err.Error()))
		event := run_flow.JobCompletionEvent(job.ID, lineageID, string(project.DelegateJobFailed), err.Error())
		event.ResultCode = resultCode
		jobEvents.Emit(event)
	}()

	// Re-check authorization at execution time (S6).
	if cfg.Authorization != nil {
		allowed, err := cfg.Authorization.DelegationAllowed(ctx)
		if err != nil {
			return fmt.Errorf("the delegation is not authorized: read the authorization: %w", err)
		}
		if !allowed {
			return fmt.Errorf("the delegation is not authorized")
		}
	} else {
		return fmt.Errorf("the delegation is not authorized")
	}

	// Zero-token pre-flight check (S2): if the referenced ticket is already
	// completed/done/merged/closed on the board, skip the job without invoking
	// any LLM provider.
	if ticketCompleted(ctx, cfg.Board, job.TicketID) {
		logJob(job.ID, "job="+job.ID+" state=skipped reason=ticket_completed")
		if err := submitJobWrite(ctx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
			return m.Skip(ctx, lease, "ticket already completed", time.Now().UTC())
		}); err != nil {
			return fmt.Errorf("skip job: %w", err)
		}
		emitJobCompletion(jobEvents, job, string(project.DelegateJobSkipped), "", "ticket already completed")
		return nil
	}

	// Run the sync path with the same composition (S5) inside the isolated
	// worktree of the job (S1, S2). The role is re-resolved inside Delegate
	// against the current catalog; skills/ticket are carried by reference.
	logJob(job.ID, "job="+job.ID+" phase=delegating")
	runCfg := cfg
	runCfg.ReviewJobID = job.ID
	keepForReview := false
	worktrees := run_flow.NewWorktreeManager(cfg.WorkspaceDir)
	if cfg.WorktreeStrategy != nil {
		worktrees.SetStrategy(cfg.WorktreeStrategy)
	}
	var wt *run_flow.JobWorktree
	var wtErr error
	var resumeInput string
	if job.HasInputCheckpoint && job.UserAnswer != "" {
		saved, loadErr := cfg.Sink.Load(ctx, job.LineageID)
		if loadErr != nil {
			return fmt.Errorf("cannot load paused lineage %s: %w", job.LineageID, loadErr)
		}
		if saved == nil {
			return fmt.Errorf("missing input lineage %s", job.LineageID)
		}
		if string(saved.State) != "needs_input" {
			return fmt.Errorf("lineage %s is outside the input checkpoint", saved.ID)
		}
		if saved.ReviewJobID != job.ID {
			return fmt.Errorf("checkpoint belongs to another job")
		}
		resumeInput = saved.ID
		if saved.ReviewWorktree == "" {
			wtErr = run_flow.ErrNotGitRepository
		} else {
			wt, wtErr = worktrees.ReopenInput(ctx, job.ID, saved.ReviewWorktree, saved.InputBranch, saved.InputBaseSHA)
		}
	}
	if resumeInput == "" {
		options := run_flow.WorktreeOptions{
			JobID:    job.ID,
			Task:     job.Task,
			TicketID: job.TicketID,
		}
		if isTicketWorktreeJob(job) {
			options.BaseBranch = job.BaseBranch
			options.BranchName = run_flow.TicketBranchName(job.TicketID, job.Task)
			options.Resume = job.Resume
			options.Directory, wtErr = storage.TicketWorktreePath(cfg.WorkspaceDir, job.TicketID)
		}
		if wtErr == nil {
			wt, wtErr = worktrees.CreateWithOptions(ctx, options)
		}
	}
	switch {
	case wtErr == nil:
		runCfg.InputBranch, runCfg.InputBaseSHA = wt.Branch, wt.BaseSHA()
		runCfg.WorkspaceDir = wt.Dir
		runCfg.ReviewWorktree = wt.Dir
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree=%s branch=%s\n", job.ID, wt.Dir, wt.Branch)
		logJob(job.ID, fmt.Sprintf("job=%s worktree=%s branch=%s", job.ID, wt.Dir, wt.Branch))
		// Ticket worktrees are durable artifacts, so retain their directory
		// and branch after the job. The strategy handles lifecycle for
		// transient worktrees, including pruning their git metadata.
		defer func() {
			if keepForReview || isTicketWorktreeJob(job) {
				return
			}
			if cause := context.Cause(ctx); cause != nil || errors.Is(err, delegate_jobs.ErrLeaseLost) {
				if errors.Is(cause, delegate_jobs.ErrCancellationRequested) && cfg.WorktreeRetention == run_flow.WorktreeRetentionCleanup {
					// The policy asks for maintenance, but the job is not
					// cancelled durably yet: the outer defer confirms the
					// cancellation and then removes the worktree.
					cleanupCancelledWorktree = func() {
						cleanupCtx, cancel := cleanupContext()
						defer cancel()
						state, cleanupErr := cancelledWorktreeState(cleanupCtx, wt, cfg.WorktreeRetention, keepForReview, isTicketWorktreeJob(job))
						line := worktreeRetentionLine(job.ID, state, wt, cleanupErr)
						_, _ = fmt.Fprintln(cmd.ErrOrStderr(), line)
						logJob(job.ID, line)
					}
					return
				}
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_state=preserved branch=%s worktree=%s reason=%q\n", job.ID, wt.Branch, wt.Dir, "lease lost or execution cancelled")
				logJob(job.ID, fmt.Sprintf("job=%s worktree_state=preserved branch=%s worktree=%s reason=%q", job.ID, wt.Branch, wt.Dir, "lease lost or execution cancelled"))
				return
			}
			cleanupCtx, cancel := cleanupContext()
			defer cancel()
			if perr := wt.HandlePostJob(cleanupCtx, err); perr != nil {
				if err != nil {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_state=preservation_failed error=%q\n", job.ID, perr.Error())
					logJob(job.ID, fmt.Sprintf("job=%s worktree_state=preservation_failed error=%q", job.ID, perr.Error()))
				} else {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_cleanup=failed error=%q\n", job.ID, perr.Error())
					logJob(job.ID, fmt.Sprintf("job=%s worktree_cleanup=failed error=%q", job.ID, perr.Error()))
				}
				return
			}
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_state=preserved branch=%s worktree=%s\n", job.ID, wt.Branch, wt.Dir)
				logJob(job.ID, fmt.Sprintf("job=%s worktree_state=preserved branch=%s worktree=%s", job.ID, wt.Branch, wt.Dir))
			} else {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_state=cleaned\n", job.ID)
				logJob(job.ID, "job="+job.ID+" worktree_state=cleaned")
			}
		}()
	case errors.Is(wtErr, run_flow.ErrNotGitRepository):
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree=skipped reason=%q\n", job.ID, wtErr.Error())
		logJob(job.ID, fmt.Sprintf("job=%s worktree=skipped reason=%q", job.ID, wtErr.Error()))
	default:
		return fmt.Errorf("prepare the isolated worktree of the job: %w", wtErr)
	}

	jobLogWriter := &jobLogAppender{dir: logDir, jobID: job.ID}
	dm := demuxer.New(jobLogWriter)
	runCfg.LiveWriter = dm
	runCfg.Events = jobEvents

	taskText := job.Task
	if strings.TrimSpace(job.UserAnswer) != "" {
		taskText = fmt.Sprintf("%s\n\n[Previous Question]: %s\n[User Answer to Previous Question]: %s", taskText, job.Question, strings.TrimSpace(job.UserAnswer))
	}

	model := job.Model
	if job.Provider != "" && model != "" {
		model = job.Provider + "/" + model
	}
	// A retry continues the ledger of the Job instead of resetting it.
	executionSeed, err := executionSeedForJob(ctx, jobSvc, job)
	if err != nil {
		return err
	}
	runCfg.Providers = trackProviderEffects(cfg.Providers, providerEffects)
	out, err := orchdelegation.DelegationService(runCfg).Execute(ctx, orchdelegate.Request{
		ResumeInputLineage:    resumeInput,
		Role:                  job.Role,
		Task:                  taskText,
		Phase:                 job.Phase,
		Ticket:                job.TicketID,
		BaseBranch:            job.BaseBranch,
		Resume:                job.Resume,
		Skills:                job.Skills,
		Model:                 model,
		Background:            false,
		RequiredCapabilities:  job.RequiredCapabilities,
		RequireReviewApproval: job.RequireReviewApproval,
		ExecutionRunID:        runID,
		ExecutionBudget:       job.ExecutionBudget(),
		ExecutionSeed:         executionSeed,
	})
	providerResult = out
	lease.Provider = out.Provider
	lease.Model = out.Model
	lineageID = out.LineageID
	resultCode = out.ResultCode
	stepID, partialOutput = out.StepID, out.Output
	if cancellationCause := context.Cause(ctx); errors.Is(cancellationCause, delegate_jobs.ErrCancellationRequested) {
		return cancellationCause
	}
	if timeoutCause := executionTimeoutCause(ctx); timeoutCause != nil {
		return timeoutCause
	}
	if err != nil {
		return err
	}
	if out.ResultCode != "" {
		resultCode = out.ResultCode
		return errors.New(out.Output)
	}

	// S1: the checkpoint commit. The implementer's work is committed on the
	// branch of the job before the job is closed, so the work survives the
	// review pass even when the review never ran. The commit is best effort:
	// a job whose work cannot be checkpointed still completed its work.
	if wt != nil && !out.NeedsInput {
		// A lost lease or a cancelled job must not publish more work: the
		// checkpoint commit is the last external effect before completion.
		if cause := context.Cause(ctx); cause != nil {
			return fmt.Errorf("the job stopped before publishing its work: %w", cause)
		}
		if checkErr := jobSvc.VerifyLease(ctx, lease); checkErr != nil {
			cancelExec(checkErr)
			return fmt.Errorf("verify lease before checkpoint: %w", checkErr)
		}
		checkpointCtx, cancelCheckpoint := context.WithTimeout(ctx, worktreeCleanupTimeout)
		checkpointErr := wt.Checkpoint(checkpointCtx, "pandorx: checkpoint before review "+out.LineageID)
		checkpointTimedOut := errors.Is(checkpointCtx.Err(), context.DeadlineExceeded)
		cancelCheckpoint()
		if cerr := checkpointErr; cerr != nil {
			if cause := context.Cause(ctx); cause != nil {
				return fmt.Errorf("the job stopped during its Git checkpoint: %w", cause)
			}
			if checkpointTimedOut {
				return fmt.Errorf("the Git checkpoint exceeded its %s timeout: %w (Git error: %v)", worktreeCleanupTimeout, context.DeadlineExceeded, cerr)
			}
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_checkpoint=failed error=%q\n", job.ID, cerr.Error())
			logJob(job.ID, fmt.Sprintf("job=%s worktree_checkpoint=failed error=%q", job.ID, cerr.Error()))
		} else {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "job=%s worktree_checkpoint=committed\n", job.ID)
			logJob(job.ID, "job="+job.ID+" worktree_checkpoint=committed")
		}
	}

	// Check if the delegation ended in awaiting_review_approval or needs_input pause state
	if out.AwaitingReviewApproval || out.State == string(project.DelegateJobAwaitingReviewApproval) {
		keepForReview = true
		output := out.Output
		if out.ReviewPauseReason != "" {
			output = out.ReviewPauseReason + "\n\n" + output
		}
		output = boundedJobOutput(output, out.LineageID, out.StepID)
		if timeoutCause := executionTimeoutCause(ctx); timeoutCause != nil {
			return timeoutCause
		}
		if err := submitJobWrite(ctx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
			return m.PauseAwaitingReview(ctx, lease, out.LineageID, out.StepID, output)
		}); err != nil {
			return fmt.Errorf("pause awaiting review: %w", err)
		}
		message := fmt.Sprintf("job=%s state=awaiting_review_approval lineage=%s", job.ID, out.LineageID)
		if out.ReviewPauseReason != "" {
			message += fmt.Sprintf(" reason=%q", out.ReviewPauseReason)
		}
		logJob(job.ID, message)
		emitJobCompletion(jobEvents, job, string(project.DelegateJobAwaitingReviewApproval), out.LineageID, "")
		return nil
	}

	if out.NeedsInput || out.State == string(project.DelegateJobNeedsInput) {
		keepForReview = true
		q := out.Output
		if q == "" {
			q = out.Question
		}
		if timeoutCause := executionTimeoutCause(ctx); timeoutCause != nil {
			return timeoutCause
		}
		if err := submitJobWrite(ctx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
			return m.PauseNeedsInput(ctx, lease, q, out.LineageID, out.StepID)
		}); err != nil {
			return fmt.Errorf("pause needs input: %w", err)
		}
		logJob(job.ID, fmt.Sprintf("job=%s state=needs_input question=%q lineage=%s", job.ID, q, out.LineageID))
		emitJobCompletion(jobEvents, job, string(project.DelegateJobNeedsInput), out.LineageID, "")
		return nil
	}

	// S9: escalated terminal state still seals the lineage; the job is done.
	// Fail only on errors, not on escalated/approved.
	if timeoutCause := executionTimeoutCause(ctx); timeoutCause != nil {
		return timeoutCause
	}
	if err := submitJobWrite(ctx, writer, lease, workerpool.WriteTerminal, func(m workerpool.JobStateMutator) error {
		return m.Complete(ctx, lease, out.LineageID, out.StepID, boundedJobOutput(out.Output, out.LineageID, out.StepID), time.Now().UTC())
	}); err != nil {
		return fmt.Errorf("complete job: %w", err)
	}
	logJob(job.ID, fmt.Sprintf("job=%s state=done lineage=%s", job.ID, out.LineageID))
	emitJobCompletion(jobEvents, job, string(project.DelegateJobDone), out.LineageID, "")
	return nil
}

// maxJobOutputBytes bounds the output kept inline in the Job row. The full
// output lives in the step's artifact store, so the row keeps a preview and
// says where the rest is (ADR 0047 D5).
const maxJobOutputBytes = sdomain.DefaultPreviewBytes

// boundedJobOutput returns what delegation_jobs.output keeps: the whole
// output when it is small, or a preview with a marker that declares the cut
// and points at the step that owns the full output. It never truncates
// silently.
func boundedJobOutput(output, lineageID, stepID string) string {
	preview, summary := sdomain.BoundOutput(output, maxJobOutputBytes)
	if !summary.Truncated {
		return output
	}
	direction := ""
	if lineageID != "" && stepID != "" {
		direction = fmt.Sprintf("pandorx lineage show %s --output %s", lineageID, stepID)
	}
	return preview + "\n\n" + summary.Marker(direction)
}

type providerEffectTracker struct {
	// started records that a provider call returned in a way that may have
	// had an external effect. It is the existing retry-safety signal.
	started atomic.Bool
	// invoked is set before the first provider call, so a call that never
	// returns (a hang cut by the deadline) still proves it was invoked. It is
	// pessimistic on purpose: it is never cleared.
	invoked atomic.Bool
}

type effectTrackingProvider struct {
	run_flow.Provider
	tracker *providerEffectTracker
}

func (p *effectTrackingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.tracker.invoked.Store(true)
	response, err := p.Provider.Complete(ctx, req)
	// Only a rate limit proven pre-effect leaves no provider work started;
	// every other failure (including an ambiguous limit) may have.
	if !cliexec.RetryableBeforeEffect(err) && !run_flow.RateLimitBeforeEffect(err) {
		p.tracker.started.Store(true)
	}
	return response, err
}

func (p *effectTrackingProvider) ReadsWorkspace() bool {
	return run_flow.ProviderReadsWorkspace(p.Provider)
}

func (p *effectTrackingProvider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.CapabilitiesOf(p.Provider)
}

func trackProviderEffects(providers map[string]run_flow.Provider, tracker *providerEffectTracker) map[string]run_flow.Provider {
	tracked := make(map[string]run_flow.Provider, len(providers))
	for name, provider := range providers {
		tracked[name] = &effectTrackingProvider{Provider: provider, tracker: tracker}
	}
	return tracked
}

// executionUsage is the provider consumption known at the deadline. A zero
// value means unknown: the attempt schema does not account for tokens or cost,
// so only a late provider result with non-zero counters can prove usage.
type executionUsage struct {
	TokensIn  int
	TokensOut int
	CostUSD   float64
}

// jsonValue renders measured usage as an object and everything else as the
// literal "unknown", so a consumer can distinguish zero from unmeasured.
func (u executionUsage) jsonValue() string {
	if u.TokensIn <= 0 && u.TokensOut <= 0 && u.CostUSD <= 0 {
		return `"unknown"`
	}
	return fmt.Sprintf(`{"tokens_in":%d,"tokens_out":%d,"cost_usd":%g}`, u.TokensIn, u.TokensOut, u.CostUSD)
}

// executionTimeoutDetail is the bounded audit payload of a fired deadline. It
// carries no prompt, provider output or secret, and reports usage only when it
// was measured.
func executionTimeoutDetail(job *project.DelegateJob, timeout, elapsed time.Duration, usage executionUsage) string {
	return fmt.Sprintf(`{"timeout_ms":%d,"elapsed_ms":%d,"attempt":%d,"provider":%q,"model":%q,"usage":%s}`,
		timeout.Milliseconds(), elapsed.Milliseconds(), job.LeaseGeneration, job.Provider, job.Model, usage.jsonValue())
}

// executionTimeoutMessage is the Job error of a fired deadline.
func executionTimeoutMessage(invoked bool) string {
	if invoked {
		return "execution deadline exceeded after the provider may have started work; the outcome is indeterminate"
	}
	return "execution deadline exceeded before the provider was invoked"
}

// logJob appends one line to the per-job log read back by task_status as
// recent_output. It is best-effort and never fails the job.
func logJob(jobID, line string) {
	_ = delegate_jobs.AppendJobLog(jobID, line)
}

type jobLogAppender struct {
	dir   string
	jobID string
}

func (j *jobLogAppender) Write(p []byte) (n int, err error) {
	text := string(p)
	lines := strings.Split(text, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			_ = delegate_jobs.AppendJobLogInDir(j.dir, j.jobID, l)
		}
	}
	return len(p), nil
}

type jobLogEventSink struct {
	jobID    string
	logDir   string
	upstream run_flow.EventSink
}

func (s *jobLogEventSink) Emit(e run_flow.Event) {
	phase := ""
	if e.Phase != "" {
		phase = " phase=" + string(e.Phase)
	}
	line := fmt.Sprintf("event lineage=%s step=%s state=%s%s", e.LineageID, e.Step, e.State, phase)
	if e.JobID != "" {
		line += " job=" + e.JobID
	}
	if e.ResultCode != "" {
		line += " result_code=" + e.ResultCode
	}
	_ = delegate_jobs.AppendJobLogInDir(s.logDir, s.jobID, line)
	if s.upstream != nil {
		s.upstream.Emit(e)
	}
}

// emitJobCompletion emits the terminal event of a background job. It is the
// event an agent waits for instead of blocking on the delegation: one event
// per job, carrying the job id, the lineage (when one was sealed), the terminal
// state and the warning of a failure.
func emitJobCompletion(sink run_flow.EventSink, job *project.DelegateJob, state, lineageID, warning string) {
	if sink == nil || job == nil {
		return
	}
	sink.Emit(run_flow.Event{
		LineageID: lineageID,
		JobID:     job.ID,
		Step:      "job",
		State:     state,
		Warning:   warning,
		Phase:     run_flow.EventPhaseEnd,
	})
}

// worktreeCleanupTimeout bounds the cleanup of a worktree after a job, so a
// cancelled job context cannot leave the worktree behind.
const worktreeCleanupTimeout = 30 * time.Second

// cleanupContext detaches the cleanup from the job context: a cancelled job
// still removes or persists its worktree.
func cleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), worktreeCleanupTimeout)
}

// executionTimeoutCause reports the typed cause once the attempt deadline has
// fired. It gates every write that could close the Job after the deadline: a
// pause or a completion must never hide a timeout.
func executionTimeoutCause(ctx context.Context) error {
	if cause := context.Cause(ctx); errors.Is(cause, delegate_jobs.ErrExecutionTimeout) {
		return cause
	}
	return nil
}

// startHeartbeat renews the lease through the process writer. A failed renewal
// is reported to onFailure; the stop function waits for the goroutine.
func startHeartbeat(ctx context.Context, writer *workerpool.JobWriter, lease delegate_jobs.Lease, leaseTTL time.Duration, onFailure func(error)) func() {
	done := make(chan struct{})
	var stopOnce sync.Once
	var wg sync.WaitGroup
	interval := leaseTTL / 3
	if interval <= 0 {
		interval = time.Minute
	}
	if interval > time.Minute {
		interval = time.Minute
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				renewCtx, cancel := context.WithTimeout(ctx, interval)
				err := renewLease(renewCtx, writer, lease, leaseTTL)
				cancel()
				if err == nil {
					continue
				}
				if ctx.Err() != nil {
					return
				}
				// Once renewal fails, continued execution could overlap a new
				// owner. Stop even if SQLite is unavailable or retries ran out.
				if onFailure != nil {
					onFailure(fmt.Errorf("heartbeat renewal failed: %w", err))
				}
				return
			}
		}
	}()
	stop := func() {
		stopOnce.Do(func() { close(done) })
		wg.Wait()
	}
	return stop
}

// heartbeatAttempts bounds the retries of one heartbeat renewal when SQLite is
// busy. A lost lease or a cancellation request is never retried.
const heartbeatAttempts = 3

// renewLease renews the lease through the writer, retrying only SQLite
// contention. It returns ErrLeaseLost or ErrCancellationRequested when the
// worker no longer owns the job.
func renewLease(ctx context.Context, writer *workerpool.JobWriter, lease delegate_jobs.Lease, leaseTTL time.Duration) error {
	var err error
	backoff := 50 * time.Millisecond
	for attempt := 0; attempt < heartbeatAttempts; attempt++ {
		err = submitJobWrite(ctx, writer, lease, workerpool.WriteHeartbeat, func(m workerpool.JobStateMutator) error {
			return m.Heartbeat(ctx, lease, time.Now().UTC().Add(leaseTTL))
		})
		if err == nil {
			return nil
		}
		if errors.Is(err, delegate_jobs.ErrLeaseLost) || errors.Is(err, delegate_jobs.ErrCancellationRequested) || ctx.Err() != nil {
			return err
		}
		if !sqliteContention(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	return err
}

// sqliteContention reports the busy/locked errors a retry can resolve.
func sqliteContention(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "locked") || strings.Contains(msg, "busy")
}

func workerDBPath(workspace string) string {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		return env
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return filepath.Join(workspace, ".pandorx", "pandorx.db")
	}
	return path
}

func effectiveWorkerDBPath(workspace string) (string, error) {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		path, err := filepath.Abs(env)
		if err != nil {
			return "", fmt.Errorf("resolve project database path: %w", err)
		}
		return path, nil
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return "", fmt.Errorf("resolve project database path: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve project database path: %w", err)
	}
	return path, nil
}

func ticketCompleted(ctx context.Context, board orchdelegation.WorkBoard, ticketID string) bool {
	id := strings.TrimSpace(ticketID)
	if id == "" || board == nil {
		return false
	}
	b, err := board.Board(ctx)
	if err != nil {
		return false
	}
	for _, ticket := range b.Tickets {
		if ticket.Entry.ID != id {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(string(ticket.Entry.Status))) {
		case string(project.WorkStatusDone), "completed", "merged", "closed":
			return true
		}
		return false
	}
	return false
}

var _ = strings.TrimSpace

// isTicketWorktreeJob reports whether the job runs in a persistent ticket
// worktree. Jobs with a ticket but no base branch (MCP delegations, legacy
// work-log tickets) still use a transient worktree that must be cleaned up.
func isTicketWorktreeJob(job *project.DelegateJob) bool {
	return job.TicketID != "" && job.BaseBranch != ""
}
