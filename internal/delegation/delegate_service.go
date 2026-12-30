package delegation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/project"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"github.com/yan2005dris-afk/pandorx/internal/verifier"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

// delegateInput and delegateOutput keep internal helper signatures concise.
type delegateInput = DelegateRequest
type delegateOutput = DelegateResult

func delegateUnavailable(profile capabilities.AgentProfile, available []string) (DelegateOutput, error) {
	out := DelegateOutput{
		Role: profile.ID, Provider: profile.Provider, Model: profile.Model,
		State: string(jobs.DelegateJobFailed), ResultCode: orchdomain.NativeCauseUnavailable,
		Output: fmt.Sprintf("delegate: the role %q names the provider %q, which this server does not run; it runs: %s",
			profile.ID, profile.Provider, strings.Join(available, ", ")),
	}
	return out, errors.New(out.Output)
}

func delegatePDDGateFailure(result *runner.DelegatedRunResult, err error, profile capabilities.AgentProfile) (DelegateOutput, bool) {
	if result == nil || result.Lineage == nil {
		return DelegateOutput{}, false
	}
	resultCode := ""
	var scopeErr *runner.ErrScopeViolation
	var budgetErr *runner.ErrDiffBudgetExceeded
	switch {
	case errors.As(err, &scopeErr):
		resultCode = "scope_gate_violation"
	case errors.As(err, &budgetErr):
		resultCode = "diff_budget_exceeded"
	default:
		return DelegateOutput{}, false
	}
	return DelegateOutput{
		ResultCode:   resultCode,
		LineageID:    result.Lineage.ID,
		StepID:       result.WorkStepID,
		Role:         profile.ID,
		Provider:     profile.Provider,
		Model:        profile.Model,
		Output:       err.Error(),
		State:        string(result.TerminalState),
		Corrections:  result.Corrections,
		ChangedLines: result.ChangedLines,
		BudgetLines:  result.BudgetLines,
	}, true
}

func reconcileDelegateJob(in DelegateInput, job *jobs.DelegateJob) (DelegateOutput, error) {
	reviewApproval := in.RequireReviewApproval == nil || *in.RequireReviewApproval
	maxAttempts := effectiveMaxAttempts(in.MaxAttempts)
	executionTimeout, err := effectiveExecutionTimeout(in.ExecutionTimeout)
	if err != nil {
		return DelegateOutput{}, err
	}
	model := strings.TrimSpace(in.Model)
	if job.Role != in.Role || job.Task != in.Task || job.Phase != in.Phase || job.ReviewApprovalRequired() != reviewApproval ||
		job.TicketID != strings.TrimSpace(in.Ticket) ||
		job.GroupID != strings.TrimSpace(in.GroupID) ||
		job.BaseBranch != ticketBaseBranch(in) || job.Resume != in.Resume || job.MaxAttempts != maxAttempts ||
		job.Priority != in.Priority || job.ExecutionTimeoutMS != executionTimeout ||
		(job.IdempotencyKey != "" && model != "" && model != job.Model && model != job.Provider+"/"+job.Model) ||
		(job.IdempotencyKey != "" && !slices.Equal(job.Skills, in.Skills)) {
		return DelegateOutput{}, fmt.Errorf("delegate: idempotency key belongs to another request")
	}
	return DelegateOutput{
		Role: job.Role, Provider: job.Provider, Model: job.Model, State: job.State,
		JobID: job.ID, TicketID: job.TicketID, GroupID: job.GroupID, Priority: job.Priority, LineageID: job.LineageID, NeedsInput: job.State == string(jobs.DelegateJobNeedsInput), Question: job.Question, Options: job.Options, MultiSelect: job.MultiSelect,
	}, nil
}

func effectiveMaxAttempts(maxAttempts int) int {
	if maxAttempts == 0 {
		return int(jobs.DelegateRecoveryDefaultMaxAttempts)
	}
	return maxAttempts
}

// effectiveExecutionTimeout resolves the per-attempt budget in milliseconds:
// nil keeps the conservative default, 0 disables it and a positive value is
// validated against the durable range.
func effectiveExecutionTimeout(requested *time.Duration) (int64, error) {
	if requested == nil {
		return int64(jobs.DefaultExecutionTimeout / time.Millisecond), nil
	}
	if *requested < 0 || *requested > jobs.MaxExecutionTimeout {
		return 0, fmt.Errorf("delegate: execution timeout must be between 0 and %s", jobs.MaxExecutionTimeout)
	}
	return requested.Milliseconds(), nil
}

func ticketBaseBranch(in DelegateInput) string {
	return strings.TrimSpace(in.BaseBranch)
}

// frozenDispatchConfig captures the resolved configuration of a dispatch as
// the canonical snapshot consumed by the run and persisted in the lineage (ADR 0040 D2).
func frozenDispatchConfig(profile capabilities.AgentProfile, required []string, budget int, executionTimeout int64,
	executionBudget state.ExecutionBudget,
	policy *orchdomain.PDDGatePolicy, requireApproval bool, baseBranch string) orchdomain.FrozenConfig {
	lenses := make([]string, 0, len(orchdomain.NativeLenses()))
	for _, lens := range orchdomain.NativeLenses() {
		lenses = append(lenses, string(lens))
	}
	return orchdomain.FrozenConfig{
		Role: profile.ID, Provider: profile.Provider, Model: profile.Model,
		Skills: profile.SkillIDs, RequiredCapabilities: required,
		BudgetLines: budget, ExecutionTimeoutMS: executionTimeout, ExecutionBudget: executionBudget,
		Lenses: lenses, BaseBranch: baseBranch,
		PDDGatePolicy: policy, RequireReviewApproval: requireApproval,
	}
}

// Delegate runs the work of a role and seals the step that proves it.
//
// The work passes through pandorx on purpose. An orchestrator that called the
// other agent directly would leave the lineage without a sealed step, and the
// receipt with a hole.
//
// The delegation opens its own lineage: the caller cannot know which flow, if
// any, the caller belongs to, and a client that named a lineage would be
// naming the record it writes into.
//
// The lineage holds the work and the review of it, and it ends where the
// review says: approved when there was nothing to fix, escalated when the
// review found something critical or the cap of the work ran out.
func execute(ctx context.Context, cfg runner.DelegateConfig, in delegateInput) (delegateOutput, error) {
	requestedGroupID := in.GroupID
	in.GroupID = strings.TrimSpace(in.GroupID)
	if requestedGroupID != "" && in.GroupID == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: group id must not be empty")
	}
	if in.GroupID != "" && !in.Background {
		return DelegateOutput{}, fmt.Errorf("delegate: --group requires background mode")
	}
	if in.AuthorizePRReview != nil && (in.GroupID == "" || !in.Background) {
		return DelegateOutput{}, fmt.Errorf("delegate: PR review authorization requires a background group")
	}
	hasAnswer := in.Answer != "" || in.SelectedOptions != nil
	if in.ResumeLineageID != "" && strings.TrimSpace(in.ResumeLineageID) == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: --resume lineage ID must not be empty")
	}
	if resumeLineageID := strings.TrimSpace(in.ResumeLineageID); resumeLineageID != "" {
		if in.Background {
			return DelegateOutput{}, fmt.Errorf("delegate: --resume lineage is only supported for foreground execution")
		}
		if hasAnswer || strings.TrimSpace(in.ReviewDecision) != "" || strings.TrimSpace(in.TargetID) != "" || in.ResumeInputLineage != "" {
			return DelegateOutput{}, fmt.Errorf("delegate: --resume lineage cannot be combined with another resume or answer operation")
		}
	}
	if hasAnswer && (strings.TrimSpace(in.TargetID) == "" || in.Background || in.ReviewDecision != "" || in.Answer != "" && in.SelectedOptions != nil) {
		return DelegateOutput{}, fmt.Errorf("answer requires one response and a target job")
	}
	if strings.TrimSpace(in.ReviewDecision) != "" {
		if strings.TrimSpace(in.TargetID) == "" || in.Background || in.Answer != "" {
			return DelegateOutput{}, fmt.Errorf("delegate: review decision requires a target lineage and foreground execution")
		}
		return resumeDelegatedReview(ctx, cfg, in)
	}
	if strings.TrimSpace(in.Ticket) == "" && (strings.TrimSpace(in.BaseBranch) != "" || in.Resume) {
		return DelegateOutput{}, fmt.Errorf("delegate: --base and --resume-ticket require --ticket")
	}

	planningReason := ""
	if in.Phase == "" && in.Role == "orchestrator" && in.Ticket == "" && in.ResumeLineageID == "" && cfg.ReviewJobID == "" {
		reason, clarify := runner.PlanningIntent(runner.ProjectWorkspace(cfg), in.Task)
		if clarify {
			return DelegateOutput{Notice: runner.PlanningClarification + " " + reason}, nil
		}
		if reason != "" {
			planningReason = reason
			in.Phase = "planning"
			in.Background = true
		}
	}
	if in.Phase != "" {
		if in.Phase != "planning" || in.Role != "orchestrator" {
			return DelegateOutput{}, fmt.Errorf("delegate: the planning phase is only available for the orchestrator role")
		}
		if in.RequireReviewApproval != nil && !*in.RequireReviewApproval {
			return DelegateOutput{}, fmt.Errorf("delegate: the planning phase requires human review approval")
		}
		if !in.Background && (cfg.ReviewJobID == "" || cfg.InputBaseSHA == "") {
			return DelegateOutput{}, fmt.Errorf("delegate: planning requires a background job in an isolated Git worktree")
		}
		if in.Ticket != "" || in.ResumeLineageID != "" {
			return DelegateOutput{}, fmt.Errorf("delegate: planning starts without an implementation ticket or a lineage override")
		}
	}

	if in.Priority != 0 && !in.Background {
		return DelegateOutput{}, fmt.Errorf("delegate: priority requires background mode")
	}
	if err := jobs.ValidateDelegateJobPriority(in.Priority); err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
	}
	if in.ExecutionTimeout != nil && !in.Background {
		return DelegateOutput{}, fmt.Errorf("delegate: execution timeout requires background mode")
	}
	executionTimeout, err := effectiveExecutionTimeout(in.ExecutionTimeout)
	if err != nil {
		return DelegateOutput{}, err
	}
	if err := in.ExecutionBudget.Validate(); err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
	}

	// Background mode: enqueue the job and return immediately.
	if in.Background {
		if in.MaxAttempts < 0 {
			return DelegateOutput{}, fmt.Errorf("delegate: max attempts must be non-negative")
		}
		in.MaxAttempts = effectiveMaxAttempts(in.MaxAttempts)
		// If no job store is configured, return an error.
		if cfg.Jobs == nil {
			return DelegateOutput{}, missingPort("delegate: the server has no job store configured for background delegation")
		}
		if strings.TrimSpace(in.Role) == "" {
			return DelegateOutput{}, fmt.Errorf("delegate: a role is required")
		}
		if strings.TrimSpace(in.Task) == "" {
			return DelegateOutput{}, fmt.Errorf("delegate: a task is required")
		}
		// Validate authorization even for background mode.
		allowed, err := delegationAuthorized(ctx, cfg)
		if err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: read the authorization: %w", err)
		}
		if !allowed {
			return DelegateOutput{}, runner.ErrNotAuthorized
		}

		if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
			job, err := cfg.Jobs.FindByIdempotencyKey(ctx, key)
			switch {
			case err == nil && job != nil:
				if in.AuthorizePRReview != nil {
					groups, ok := cfg.Jobs.(jobs.GroupRepository)
					if !ok {
						return DelegateOutput{}, missingPort("delegate: the job store cannot read group authorization")
					}
					group, err := groups.Group(ctx, in.GroupID)
					if err != nil {
						return DelegateOutput{}, fmt.Errorf("delegate: read group authorization: %w", err)
					}
					if group.AuthorizePRReview != *in.AuthorizePRReview {
						return DelegateOutput{}, fmt.Errorf("delegate: idempotency key belongs to a request with different group authorization")
					}
				}
				return reconcileDelegateJob(in, job)
			case err != nil && !errors.Is(err, jobs.ErrNotFound):
				return DelegateOutput{}, fmt.Errorf("delegate: reconcile job: %w", err)
			}
		}

		// Every external slot is taken: with the project's authorization the
		// work goes to the caller's native subagent instead of waiting.
		if in.Phase == "" && cfg.NativeOverflow != nil && strings.TrimSpace(in.Host) != "" && externalSaturated(ctx, cfg.Jobs) {
			assignment, ok, err := cfg.NativeOverflow.Divert(ctx, runner.OverflowRequest{
				Host: strings.TrimSpace(in.Host), Role: in.Role, Task: in.Task,
				Ticket: in.Ticket, IdempotencyKey: strings.TrimSpace(in.IdempotencyKey),
			})
			if err != nil {
				return DelegateOutput{}, fmt.Errorf("delegate: native overflow: %w", err)
			}
			if ok {
				return DelegateOutput{
					ResultCode: runner.ResultCapacitySaturated, Role: in.Role, State: runner.ResultCapacitySaturated,
					NativeOverflow: &assignment,
					Output: fmt.Sprintf("external workers are saturated (%d slots): spawn the native subagent %q once as a leaf agent, then close fallback %s with `pandorx delegation native-fallback finish`",
						WorkerConcurrencyCeiling(), assignment.Agent, assignment.FallbackID),
				}, nil
			}
		}

		if cfg.Catalog == nil {
			return DelegateOutput{}, missingPort("delegate: the server has no catalog to resolve the role against")
		}
		// Enforce max-queued limit (S9).
		if cfg.MaxQueued > 0 {
			if n, err := cfg.Jobs.CountQueued(ctx); err == nil && n >= cfg.MaxQueued {
				return DelegateOutput{}, fmt.Errorf("delegate: too many queued jobs (%d): maximum is %d", n, cfg.MaxQueued)
			}
		}

		// A broken catalog is not an absent role. The roles are listed first, so
		// a store that cannot answer says so, with its own cause, instead of
		// being read as a catalog that holds nothing.
		available, err := roleIDs(ctx, cfg)
		if err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: read the catalog: %w", err)
		}
		profile, err := resolveProfile(ctx, cfg, in.Role)
		if err != nil {
			if !contains(available, in.Role) {
				return DelegateOutput{}, unknownRole(available, in.Role)
			}
			return DelegateOutput{}, fmt.Errorf("delegate: read the role %q: %w", in.Role, err)
		}

		if profile.ID == string(orchdomain.StepKindLens) {
			return DelegateOutput{}, fmt.Errorf("delegate: the role %q cannot be delegated: %q is the kind of a review lens, and a delegated step is not one", profile.ID, profile.ID)
		}

		if err := applyModelOverride(cfg, &profile, in.Model); err != nil {
			return DelegateOutput{}, err
		}

		if _, ok := cfg.Providers[profile.Provider]; !ok {
			return delegateUnavailable(profile, providerNames(cfg))
		}

		// An invalid capability or fallback chain never waits in the queue.
		required, err := requiredCapabilities(in)
		if err != nil {
			return DelegateOutput{}, err
		}
		if err := validateAdapterCapabilities(cfg, profile, required); err != nil {
			return capabilityUnavailable(profile, err)
		}
		if _, err := stepFailover(cfg, profile.ID, profile.Provider, required); err != nil {
			return DelegateOutput{}, err
		}

		// Assign the sequence number and write the job to the store.
		now := time.Now().UTC()
		resolvedTicket, err := resolveTicket(ctx, cfg, in)
		if err != nil {
			return DelegateOutput{}, err
		}
		ticket := resolvedTicket.Entry
		ticketID := ""
		ticketBudget := 0
		ticketExecutionBudget := state.ExecutionBudget{}
		if ticket != nil {
			ticketID = ticket.ID
			// The cap travels with the fingerprint: a later ticket edit is a different request.
			ticketBudget = ticket.CorrectionBudgetLines
			ticketExecutionBudget = ticket.ExecutionBudget
		}
		// An inherited cap from the parent batch can only tighten the ticket's.
		budget := effectiveBudgetLines(ticketBudget, in.BudgetLines)
		executionBudget := ticketExecutionBudget.MostRestrictive(in.ExecutionBudget)
		if err := executionBudget.Validate(); err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
		}

		// Create the delegation job.
		job := &jobs.DelegateJob{
			ID:                    generateJobID(),
			Role:                  in.Role,
			Provider:              profile.Provider,
			Model:                 profile.Model,
			Task:                  in.Task,
			Phase:                 in.Phase,
			TicketID:              ticketID,
			GroupID:               in.GroupID,
			AuthorizePRReview:     in.AuthorizePRReview,
			BaseBranch:            ticketBaseBranch(in),
			Resume:                in.Resume,
			Skills:                in.Skills,
			IdempotencyKey:        strings.TrimSpace(in.IdempotencyKey),
			RequireReviewApproval: in.RequireReviewApproval,
			MaxAttempts:           in.MaxAttempts,
			Priority:              in.Priority,
			ExecutionTimeoutMS:    executionTimeout,
			MaxTokens:             executionBudget.MaxTokens,
			MaxCostUSD:            executionBudget.MaxCostUSD,
			MaxTurns:              executionBudget.MaxTurns,
			BudgetLines:           budget,
			RequiredCapabilities:  required,
			State:                 string(jobs.DelegateJobQueued),
			CreatedAt:             now,
		}

		// A ticket-backed dispatch is a run: it consumes the approved revision
		// and keys its Job by the run, so a retry duplicates neither (ADR 0040 D3/D4).
		runID := ""
		if resolvedTicket.Frozen != nil && cfg.Runs != nil {
			reviewApproval := in.RequireReviewApproval == nil || *in.RequireReviewApproval
			runConfig := frozenDispatchConfig(profile, required, budget, executionTimeout, executionBudget,
				resolvedTicket.Policy, reviewApproval, ticketBaseBranch(in))
			run, dispatched, err := AuthorizeRun(ctx, cfg, RunAuthorization{
				Frozen: *resolvedTicket.Frozen, Config: runConfig, Job: job,
				IdempotencyKey: in.IdempotencyKey, AcceptTaskDrift: in.AcceptTaskDrift,
			})
			if err != nil {
				return DelegateOutput{}, err
			}
			job, runID = dispatched, run.ID
		} else if err := cfg.Jobs.Enqueue(ctx, job); err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: enqueue job: %w", err)
		}
		out, err := reconcileDelegateJob(in, job)
		if err != nil {
			return DelegateOutput{}, err
		}
		out.RunID = runID
		// Each queued delegation can start one ephemeral worker while the
		// shared global ceiling has a free slot.
		queuedCount := 1
		if n, err := cfg.Jobs.CountQueued(ctx); err == nil {
			queuedCount = n
		}
		alive := runnerAlive(ctx, cfg.Jobs)
		if queuedCount > 0 && !runnerAtCapacity(ctx, cfg.Jobs, cfg.SchedulingPolicy.GlobalLimit) {
			if cfg.Runner != nil {
				start, err := cfg.Runner.EnsureRunner(ctx, queuedCount)
				if err != nil {
					if !alive {
						out.Notice = fmt.Sprintf("queued, waiting for runner: %v", err)
					}
				} else if start.Started {
					out.Notice = fmt.Sprintf("queued; started a worker (pid %d)", start.PID)
				} else if !alive {
					out.Notice = "queued, waiting for runner"
				}
			} else if !alive {
				out.Notice = "queued, waiting for runner"
			}
		}
		if planningReason != "" {
			out.Notice = strings.TrimSpace("Fase de planificación: " + planningReason + ". " + out.Notice)
		}
		return out, nil
	}

	if hasAnswer {
		if cfg.Jobs == nil {
			return DelegateOutput{}, missingPort("delegate: the server has no job store configured to resume jobs")
		}
		targetID := strings.TrimSpace(in.TargetID)
		err := jobs.AnswerCheckpoint(ctx, cfg.Jobs, jobs.AnswerInput{
			JobID: targetID, Answer: in.Answer, Selections: in.SelectedOptions, Surface: jobs.AnswerSurfaceTool,
			CommandID: strings.TrimSpace(in.IdempotencyKey),
		}, jobs.OSAccount())
		if err != nil && !errors.Is(err, jobs.ErrAlreadyAnswered) {
			return DelegateOutput{}, fmt.Errorf("delegate: answer job checkpoint: %w", err)
		}
		job, err := cfg.Jobs.Get(ctx, targetID)
		if err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: get resumed job: %w", err)
		}
		out := DelegateOutput{
			Role:     job.Role,
			Provider: job.Provider,
			Model:    job.Model,
			State:    job.State,
			JobID:    job.ID,
			TicketID: job.TicketID,
			GroupID:  job.GroupID,
			Notice:   "resumed with answer, queued for runner",
		}
		if cfg.Runner != nil && !runnerAtCapacity(ctx, cfg.Jobs, cfg.SchedulingPolicy.GlobalLimit) {
			_, _ = cfg.Runner.EnsureRunner(ctx, 1)
		}
		return out, nil
	}

	if in.TargetID != "" && in.ReviewDecision == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: naming a target is not allowed when starting a delegation")
	}

	if strings.TrimSpace(in.Role) == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: a role is required")
	}
	if strings.TrimSpace(in.Task) == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: a task is required")
	}
	if cfg.Catalog == nil {
		return DelegateOutput{}, missingPort("delegate: the server has no catalog to resolve the role against")
	}
	if cfg.Sink == nil {
		return DelegateOutput{}, missingPort("delegate: the server has no lineage sink to seal the step into")
	}
	// The delegation is authorized or it does not run. The server fails
	// closed, and so does the CLI: a caller that reaches this far without
	// the authorization is refused the same way.
	allowed, err := delegationAuthorized(ctx, cfg)
	if err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: read the authorization: %w", err)
	}
	if !allowed {
		return DelegateOutput{}, runner.ErrNotAuthorized
	}

	// A broken catalog is not an absent role. The roles are listed first, so
	// a store that cannot answer says so, with its own cause, instead of
	// being read as a catalog that holds nothing.
	available, err := roleIDs(ctx, cfg)
	if err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: read the catalog: %w", err)
	}
	profile, err := resolveProfile(ctx, cfg, in.Role)
	if err != nil {
		if !contains(available, in.Role) {
			return DelegateOutput{}, unknownRole(available, in.Role)
		}
		return DelegateOutput{}, fmt.Errorf("delegate: read the role %q: %w", in.Role, err)
	}

	if profile.ID == string(orchdomain.StepKindLens) {
		return DelegateOutput{}, fmt.Errorf("delegate: the role %q cannot be delegated: %q is the kind of a review lens, and a delegated step is not one", profile.ID, profile.ID)
	}

	if err := applyModelOverride(cfg, &profile, in.Model); err != nil {
		return DelegateOutput{}, err
	}

	if _, ok := cfg.Providers[profile.Provider]; !ok {
		return delegateUnavailable(profile, providerNames(cfg))
	}

	required, err := requiredCapabilities(in)
	if err != nil {
		return DelegateOutput{}, err
	}
	if err := validateAdapterCapabilities(cfg, profile, required); err != nil {
		return capabilityUnavailable(profile, err)
	}
	workerFailover, err := stepFailover(cfg, profile.ID, profile.Provider, required)
	if err != nil {
		return DelegateOutput{}, err
	}

	if len(in.Skills) > 0 {
		for _, sk := range in.Skills {
			if !contains(profile.SkillIDs, sk) {
				profile.SkillIDs = append(profile.SkillIDs, sk)
			}
		}
	}

	records, resolved, err := resolveCapabilities(ctx, cfg, profile)
	if err != nil {
		return DelegateOutput{}, err
	}

	// The review is not optional. A delegation that nobody reviews is a
	// step nobody checked, and the cap of the corrections would travel to
	// nowhere.
	reviewer, err := reviewerRole(ctx, cfg, profile.ID)
	if err != nil {
		return DelegateOutput{}, err
	}
	reviewerRecords, reviewerResolved, err := resolveCapabilities(ctx, cfg, reviewer)
	if err != nil {
		return DelegateOutput{}, err
	}

	ticketResolution, err := resolveTicket(ctx, cfg, in)
	if err != nil {
		return DelegateOutput{}, err
	}
	// A run-backed execution never follows a task that drifted from the
	// revision it authorized (ADR 0040 D2); the flag accepts the snapshot.
	if in.ExecutionRunID != "" && cfg.Runs != nil {
		run, err := cfg.Runs.Get(ctx, in.ExecutionRunID)
		if err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: read the run %s: %w", in.ExecutionRunID, err)
		}
		if ticketResolution.Frozen != nil {
			if err := runTaskDrift(run, *ticketResolution.Frozen); err != nil && !in.AcceptTaskDrift {
				return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
			}
		}
	}
	ticket, pddGatePolicy := ticketResolution.Entry, ticketResolution.Policy
	sqlitePlan := ticketResolution.Frozen != nil && ticketResolution.Frozen.Representation == pdd.RepresentationSQLite
	if ticket != nil && ticketBaseBranch(in) != "" && cfg.InputBaseSHA == "" {
		if cfg.TicketWorktrees == nil {
			return DelegateOutput{}, missingPort("delegate: no ticket worktree factory is configured")
		}
		worktree, err := cfg.TicketWorktrees.CreateTicketWorktree(ctx, worktree.TicketWorktreeRequest{
			WorkspaceDir: cfg.WorkspaceDir,
			TicketSlug:   ticket.ID,
			Task:         in.Task,
			BaseBranch:   ticketBaseBranch(in),
			Resume:       in.Resume,
		})
		if err != nil {
			return DelegateOutput{}, err
		}
		cfg.WorkspaceDir = worktree.Dir
		cfg.InputBranch, cfg.InputBaseSHA, cfg.ReviewWorktree = worktree.Branch, worktree.BaseSHA, worktree.Dir
	}

	materializer, err := newMaterializer(cfg, cfg.WorkspaceDir)
	if err != nil {
		return DelegateOutput{}, err
	}
	ticketPath := ""
	if ticket != nil && !sqlitePlan {
		ticketPath, err = materializer.MaterializeTicket(ticket.ID, renderTicket(ticket))
		if err != nil {
			return DelegateOutput{}, err
		}
	}

	// The budget travels with the work: the cap the ticket declares is the
	// cap the delegation corrects itself under, tightened by an inherited one.
	ticketBudget := 0
	ticketExecutionBudget := state.ExecutionBudget{}
	if ticket != nil {
		ticketBudget = ticket.CorrectionBudgetLines
		ticketExecutionBudget = ticket.ExecutionBudget
	}
	budget := effectiveBudgetLines(ticketBudget, in.BudgetLines)
	executionBudget := ticketExecutionBudget.MostRestrictive(in.ExecutionBudget)
	if err := executionBudget.Validate(); err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
	}

	learningsSlug := profile.ID
	if ticket != nil && ticket.ID != "" {
		learningsSlug = ticket.ID
	}

	flowSvc := runner.NewRunFlowService()
	if cfg.ContextRetriever != nil && !sqlitePlan {
		flowSvc = flowSvc.WithContextRetriever(cfg.ContextRetriever)
	}
	if cfg.DecisionRecorder != nil {
		flowSvc = flowSvc.WithDecisionRecorder(cfg.DecisionRecorder)
	}
	if cfg.WorkLogRecorder != nil {
		flowSvc = flowSvc.WithWorkLogRecorder(cfg.WorkLogRecorder)
	}

	effectiveApproval := true
	if in.RequireReviewApproval != nil {
		effectiveApproval = *in.RequireReviewApproval
	}

	contextFiles := cfg.WorkspaceFiles
	planSlug := ""
	if sqlitePlan {
		contextFiles = nil
		planSlug = ticket.ID
	}
	workPrompt := delegatePrompt(profile, in.Task, ticketPath, cfg.WorkspaceDir, contextFiles)
	if profile.ID == "orchestrator" && in.Phase == "" && cfg.ReviewJobID != "" {
		workPrompt += "\n\nFor a new child batch, ask the parent for approval using PANDORX_NEEDS_INPUT. Set question to " + jobs.ChildDelegationPrefix +
			`followed by JSON {"mode":"pandorx","units":[{"role":"implementer","ticket":"approved-ticket-slug","task":"optional extra instruction"}]}. Use mode "native" when requesting the parent's native host. The parent will send the decision or results through this job; release your worker slot by returning the question and waiting for resume.`
	}
	if in.Phase == "planning" {
		workPrompt = runner.PlanningScopeInstructions + "\n\n" + workPrompt
		pddGatePolicy = &orchdomain.PDDGatePolicy{DeclaredFiles: []string{"docs/plan/**.md"}, PlanningOnly: true}
	}
	if sqlitePlan {
		workPrompt = runner.SQLitePlanInstructions(cfg, planSlug) + "\n\n" + workPrompt
	}
	if !sqlitePlan {
		symbolSlug := extractActivePlanSlug(in.Task, learningsSlug)
		if symMap := resolvePlanSymbolMap(ctx, cfg.PlanSymbolMap, cfg.WorkspaceDir, symbolSlug); symMap != "" {
			workPrompt += "\n\n## Workspace AST Symbols (Section 7)\n" + symMap
		}
	}
	canRead := runner.ProviderReadsWorkspace(cfg.Providers[reviewer.Provider])
	reviewPrompt := delegateReviewPrompt(ticketPath, cfg.Observer != nil && (profile.ID != "orchestrator" || pddGatePolicy != nil), cfg.WorkspaceDir, contextFiles, canRead)
	correctionPrompt := delegateCorrectionPrompt(ticketPath)
	if sqlitePlan {
		reviewPrompt = runner.SQLiteReviewPrompt(cfg, ticket, canRead) + "\n\n" + reviewPrompt
		correctionPrompt = runner.SQLitePlanInstructions(cfg, planSlug) + "\n\n" + correctionPrompt
	}

	var resume *orchdomain.Lineage
	if in.ResumeInputLineage != "" {
		resume, err = cfg.Sink.Load(ctx, in.ResumeInputLineage)
		if err != nil || resume == nil || resume.State != state.StateNeedsInput {
			return DelegateOutput{}, fmt.Errorf("cannot load input checkpoint %s", in.ResumeInputLineage)
		}
	}
	// The resolved configuration travels with the frozen task, so a resumed
	// review reads it from the lineage payload (ADR 0040 D2).
	frozenConfig := frozenDispatchConfig(profile, required, budget, executionTimeout, executionBudget,
		pddGatePolicy, effectiveApproval, ticketBaseBranch(in))
	result, err := flowSvc.RunDelegated(ctx, runner.DelegatedRunRequest{
		ResumeLineage:            resume,
		ResumeLineageID:          strings.TrimSpace(in.ResumeLineageID),
		WorkspaceDir:             cfg.WorkspaceDir,
		Observer:                 cfg.Observer,
		Task:                     in.Task,
		LineageName:              "delegate:" + profile.ID,
		BudgetLines:              budget,
		ExecutionBudget:          executionBudget,
		ExecutionSeed:            in.ExecutionSeed,
		Worker:                   runner.DelegatedRole{Profile: profile, Ref: workerRef},
		Reviewer:                 runner.DelegatedRole{Profile: reviewer, Ref: reviewerRef},
		Lenses:                   orchdomain.NativeLenses(),
		WorkPrompt:               workPrompt,
		ReviewPromptTemplate:     reviewPrompt,
		CorrectionPromptTemplate: correctionPrompt,
		SQLitePlanSlug:           planSlug,
		FrozenTask:               ticketResolution.Frozen,
		FrozenConfig:             &frozenConfig,
		ExecutionRunID:           in.ExecutionRunID,
		WorkerProvider:           cfg.Providers[profile.Provider],
		ReviewerProvider:         cfg.Providers[reviewer.Provider],
		Sink:                     cfg.Sink,
		Events:                   cfg.Events,
		Materializer:             materializer,
		LearningsSink:            cfg.LearningsSink,
		LearningsSlug:            learningsSlug,
		Capabilities: map[string]capabilities.ResolvedCapabilities{
			workerRef:   resolved,
			reviewerRef: reviewerResolved,
		},
		CapabilityRecords:     delegatedCapabilityRecords(profile.ID, records, reviewer.ID, reviewerRecords),
		RequireReviewApproval: effectiveApproval,
		ReviewJobID:           cfg.ReviewJobID,
		InputBranch:           cfg.InputBranch, InputBaseSHA: cfg.InputBaseSHA, ReviewWorktree: cfg.ReviewWorktree,
		ReviewDecision: in.ReviewDecision,
		ReviewFeedback: in.ReviewFeedback,
		PDDGatePolicy:  pddGatePolicy,
		LiveWriter:     cfg.LiveWriter,

		RequiredCapabilities: required,
		WorkerFailover:       workerFailover,
		FallbackProviders:    providerSlice(cfg),
	})
	if err != nil {
		var failure *runner.ProviderFailure
		if result != nil && result.Lineage != nil && errors.As(err, &failure) {
			return DelegateOutput{
				LineageID: result.Lineage.ID,
				Role:      profile.ID, Provider: profile.Provider, Model: profile.Model,
				State: string(jobs.DelegateJobFailed), ResultCode: failure.Code,
				Output: failure.Message,
			}, nil
		}
		if gateFailure, ok := delegatePDDGateFailure(result, err, profile); ok {
			return gateFailure, err
		}
		return delegatedFailure(result, profile, err)
	}

	return DelegateOutput{
		LineageID:  result.Lineage.ID,
		StepID:     result.WorkStepID,
		Role:       profile.ID,
		Provider:   profile.Provider,
		Model:      profile.Model,
		NeedsInput: result.TerminalState == state.StateNeedsInput, Question: result.InputQuestion.Question, Options: result.InputQuestion.Options, MultiSelect: result.InputQuestion.MultiSelect,
		Output:       result.Output,
		TokensIn:     result.TokensIn,
		TokensOut:    result.TokensOut,
		CostUSD:      result.CostUSD,
		State:        string(result.TerminalState),
		Corrections:  result.Corrections,
		ChangedLines: result.ChangedLines,
		BudgetLines:  result.BudgetLines,

		AwaitingReviewApproval: result.AwaitingReviewApproval,
		ReviewPauseReason:      result.Lineage.ReviewPauseReason,
		EscalationReason:       result.EscalationReason,
	}, nil
}

// resumeDelegatedReview resumes a paused delegated review from its checkpoint.
//
// When a delegation is paused at awaiting_review_approval, the user calls
// delegate again with ReviewDecision and TargetID. This function loads the
// existing lineage, validates the decision, and either rejects it, runs the
// reviewer lenses on the saved work, or starts a correction cycle.
//
// The lineage ID is always preserved: the resumed work continues on the same
// lineage, not a new one.
func resumeDelegatedReview(ctx context.Context, cfg runner.DelegateConfig, in delegateInput) (delegateOutput, error) {
	decision := strings.TrimSpace(in.ReviewDecision)
	targetID := strings.TrimSpace(in.TargetID)

	// S4: Validate the decision is one of the allowed values.
	switch decision {
	case "approve", "reject", "request_changes":
		// valid
	default:
		return DelegateOutput{}, fmt.Errorf("delegate: review decision %q is not valid; must be one of: approve, reject, request_changes", decision)
	}

	// S3: request_changes requires feedback.
	if decision == "request_changes" {
		feedback := strings.TrimSpace(in.ReviewFeedback)
		if feedback == "" {
			return DelegateOutput{}, fmt.Errorf("delegate: request_changes requires review_feedback")
		}
	}

	// Blocker 1: Check authorization before proceeding, just like the main
	// delegate path does. The server fails closed without an authorizer.
	allowed, err := delegationAuthorized(ctx, cfg)
	if err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: read the authorization: %w", err)
	}
	if !allowed {
		return DelegateOutput{}, fmt.Errorf("delegate: the delegation is not authorized")
	}

	// S1: Load the existing lineage from the sink.
	if cfg.Sink == nil {
		return DelegateOutput{}, missingPort("delegate: the server has no lineage sink to load the target")
	}
	lineage, err := cfg.Sink.Load(ctx, targetID)
	if err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: load the target lineage %q: %w", targetID, err)
	}

	if lineage == nil || lineage.ID != targetID {
		return DelegateOutput{}, fmt.Errorf("delegate: lineage %q not found", targetID)
	}
	if strings.TrimSpace(in.Role) == "" || lineage.FlowName != "delegate:"+in.Role {
		return DelegateOutput{}, fmt.Errorf("delegate: lineage %q flow %q does not match delegated role %q", targetID, lineage.FlowName, in.Role)
	}

	// Blocker 3: Verify step integrity on every sealed step.
	for _, step := range lineage.StepsList() {
		if err := step.Verify(); err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: lineage %q step %q integrity check failed: %w", targetID, step.StepID, err)
		}
	}

	// The decision is an idempotent approval: a retry returns the stored
	// result without running the lenses or the correction again, and a second
	// decision for the same review revision is a typed conflict
	// (ADR 0039 D3/D4).
	request, err := pdd.NewRequest(lineage.ID, pdd.ProposalKindReview, lineage.EnsureReviewRevision(),
		lineage.SQLitePlanSlug, decision, in.ReviewFeedback, in.ApprovalKey)
	if err != nil {
		return DelegateOutput{}, err
	}
	if lineage.State != state.StateAwaitingReviewApproval {
		if cfg.Approvals == nil {
			return DelegateOutput{}, fmt.Errorf("delegate: lineage %q is in state %q, not awaiting_review_approval", targetID, lineage.State)
		}
		if _, err := cfg.Approvals.GetByProposal(ctx, request.Proposal); err != nil {
			if errors.Is(err, pdd.ErrApprovalNotFound) {
				return DelegateOutput{}, fmt.Errorf("delegate: lineage %q is in state %q, not awaiting_review_approval", targetID, lineage.State)
			}
			return DelegateOutput{}, err
		}
	}
	outcome, err := pdd.Claim(ctx, cfg.Approvals, request, lineage.State != state.StateAwaitingReviewApproval)
	if err != nil {
		return DelegateOutput{}, err
	}
	if !outcome.Run {
		if outcome.Reconcile {
			if err := applyReviewApproval(ctx, cfg, lineage, outcome.Approval); err != nil {
				return DelegateOutput{}, err
			}
		}
		stepID, output := delegatedWorkStep(lineage, in.Role)
		return DelegateOutput{LineageID: lineage.ID, StepID: stepID, Role: in.Role, Output: output, State: string(lineage.State)}, nil
	}
	lineage.RecordReviewFeedback(in.ReviewFeedback)
	if err := cfg.Sink.Save(ctx, lineage); err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: persist the review decision: %w", err)
	}
	if err := applyReviewApproval(ctx, cfg, lineage, outcome.Approval); err != nil {
		return DelegateOutput{}, err
	}

	// S4: Reject repeated decisions on terminal states (already covered by
	// the state check above, but also check if the lineage was already sealed).
	if lineage.Status == orchdomain.StatusApproved || lineage.Status == orchdomain.StatusEscalated || lineage.Status == orchdomain.StatusInvalidated {
		return DelegateOutput{}, fmt.Errorf("delegate: lineage %q is already in terminal status %q", targetID, lineage.Status)
	}

	// S1: Validate the lineage has a task (objective).
	if strings.TrimSpace(lineage.Task) == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: lineage %q has no task objective", targetID)
	}

	// Find the work step output from the sealed steps.
	workStepID, workOutput := delegatedWorkStep(lineage, in.Role)
	if workStepID == "" {
		return DelegateOutput{}, fmt.Errorf("delegate: lineage %q has no implementer step to resume", targetID)
	}

	// S2: "reject" transitions to invalidated without invoking any provider.
	if decision == "reject" {
		if err := lineage.Transition(state.StateInvalidated); err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: reject the lineage %q: %w", targetID, err)
		}
		lineage.ClearCurrentStep()
		lineage.ReviewPauseReason = ""
		if _, err := lineage.Finalize(); err != nil {
			return DelegateOutput{}, err
		}
		if err := cfg.Sink.Save(ctx, lineage); err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: persist the rejected lineage: %w", err)
		}
		if err := updateRecoveryJob(ctx, cfg.Jobs, lineage, workStepID, workOutput); err != nil {
			return DelegateOutput{}, err
		}
		return DelegateOutput{
			LineageID: lineage.ID,
			StepID:    workStepID,
			Role:      in.Role,
			State:     string(lineage.State),
			Output:    workOutput,
		}, nil
	}

	// For "approve" and "request_changes", we need the full delegated run
	// machinery to run reviewer lenses or corrections on the existing lineage.
	// Resolve the roles and providers.
	if cfg.Catalog == nil {
		return DelegateOutput{}, missingPort("delegate: the server has no catalog to resolve the role against")
	}
	profile, err := resolveProfile(ctx, cfg, in.Role)
	if err != nil {
		return DelegateOutput{}, fmt.Errorf("delegate: read the role %q: %w", in.Role, err)
	}
	reviewer, err := reviewerRole(ctx, cfg, profile.ID)
	if err != nil {
		return DelegateOutput{}, err
	}
	if _, ok := cfg.Providers[profile.Provider]; !ok {
		return DelegateOutput{}, fmt.Errorf("delegate: the role %q names the provider %q, which this server does not run", profile.ID, profile.Provider)
	}
	if _, ok := cfg.Providers[reviewer.Provider]; !ok {
		return DelegateOutput{}, fmt.Errorf("delegate: the reviewer names the provider %q, which this server does not run", reviewer.Provider)
	}

	// Resolve capabilities.
	records, resolved, err := resolveCapabilities(ctx, cfg, profile)
	if err != nil {
		return DelegateOutput{}, err
	}
	reviewerRecords, reviewerResolved, err := resolveCapabilities(ctx, cfg, reviewer)
	if err != nil {
		return DelegateOutput{}, err
	}

	var sqliteTicket *project.WorkLogEntry
	planSlug := lineage.SQLitePlanSlug
	if planSlug == "" && lineage.FrozenTask != nil {
		planSlug = lineage.FrozenTask.Slug
	}
	if planSlug != "" {
		resolved, err := resolvePlanTicket(ctx, cfg, planSlug)
		if err != nil {
			return DelegateOutput{}, fmt.Errorf("delegate: read PDD plan for review: %w", err)
		}
		if resolved.Entry == nil {
			return DelegateOutput{}, fmt.Errorf("delegate: missing PDD plan %q for review", planSlug)
		}
		if lineage.SQLitePlanSlug != "" {
			sqliteTicket = resolved.Entry
		}
		// The review never follows a newer plan in silence: a drift needs an
		// explicit decision and the accepted snapshot replaces the old one.
		if lineage.FrozenTask != nil && resolved.Frozen != nil {
			if err := lineage.FrozenTask.Drift(*resolved.Frozen); err != nil {
				if !in.AcceptTaskDrift {
					return DelegateOutput{}, fmt.Errorf("delegate: %w", err)
				}
				lineage.FrozenTask = resolved.Frozen
			}
		}
	}
	if lineage.ReviewWorktree != "" {
		cfg.WorkspaceDir = lineage.ReviewWorktree
	}
	materializer, err := newMaterializer(cfg, cfg.WorkspaceDir)
	if err != nil {
		return DelegateOutput{}, err
	}

	flowSvc := runner.NewRunFlowService()
	if cfg.ContextRetriever != nil && sqliteTicket == nil {
		flowSvc = flowSvc.WithContextRetriever(cfg.ContextRetriever)
	}
	if cfg.DecisionRecorder != nil {
		flowSvc = flowSvc.WithDecisionRecorder(cfg.DecisionRecorder)
	}
	if cfg.WorkLogRecorder != nil {
		flowSvc = flowSvc.WithWorkLogRecorder(cfg.WorkLogRecorder)
	}

	canRead := runner.ProviderReadsWorkspace(cfg.Providers[reviewer.Provider])
	contextFiles := cfg.WorkspaceFiles
	if sqliteTicket != nil {
		contextFiles = nil
	}
	reviewPrompt := delegateReviewPrompt("", cfg.Observer != nil && (profile.ID != "orchestrator" || lineage.PDDGatePolicy != nil), cfg.WorkspaceDir, contextFiles, canRead)
	correctionPrompt := delegateCorrectionPrompt("")
	if sqliteTicket != nil {
		reviewPrompt = runner.SQLiteReviewPrompt(cfg, sqliteTicket, canRead) + "\n\n" + reviewPrompt
		correctionPrompt = runner.SQLitePlanInstructions(cfg, sqliteTicket.ID) + "\n\n" + correctionPrompt
	}

	result, err := flowSvc.RunDelegated(ctx, runner.DelegatedRunRequest{
		ResumeLineage:            lineage,
		WorkspaceDir:             cfg.WorkspaceDir,
		Task:                     lineage.Task,
		BudgetLines:              lineage.CorrectionBudgetLines,
		Worker:                   runner.DelegatedRole{Profile: profile, Ref: workerRef},
		Reviewer:                 runner.DelegatedRole{Profile: reviewer, Ref: reviewerRef},
		Lenses:                   orchdomain.NativeLenses(),
		ReviewPromptTemplate:     reviewPrompt,
		CorrectionPromptTemplate: correctionPrompt,
		WorkerProvider:           cfg.Providers[profile.Provider],
		ReviewerProvider:         cfg.Providers[reviewer.Provider],
		Sink:                     cfg.Sink,
		Events:                   cfg.Events,
		Materializer:             materializer,
		Observer:                 cfg.Observer,
		Capabilities: map[string]capabilities.ResolvedCapabilities{
			workerRef:   resolved,
			reviewerRef: reviewerResolved,
		},
		CapabilityRecords: delegatedCapabilityRecords(profile.ID, records, reviewer.ID, reviewerRecords),
		ReviewDecision:    decision,
		ReviewFeedback:    in.ReviewFeedback,
	})
	if err != nil {
		return delegatedFailure(result, profile, err)
	}

	if err := updateRecoveryJob(ctx, cfg.Jobs, result.Lineage, result.WorkStepID, result.Output); err != nil {
		return DelegateOutput{}, err
	}
	return DelegateOutput{
		AwaitingReviewApproval: result.AwaitingReviewApproval,
		ReviewPauseReason:      result.Lineage.ReviewPauseReason,
		LineageID:              result.Lineage.ID,
		StepID:                 result.WorkStepID,
		Role:                   profile.ID,
		Provider:               profile.Provider,
		Model:                  profile.Model,
		Output:                 result.Output,
		TokensIn:               result.TokensIn,
		TokensOut:              result.TokensOut,
		CostUSD:                result.CostUSD,
		State:                  string(result.TerminalState),
		Corrections:            result.Corrections,
		ChangedLines:           result.ChangedLines,
		BudgetLines:            result.BudgetLines,
		EscalationReason:       result.EscalationReason,
	}, nil
}

// delegatedFailure maps a delegated run error to the durable result the
// worker persists: budget exhaustion is escalated with its own code and the
// preserved lineage, every other failure keeps its behavior (ADR 0046 D5).
func delegatedFailure(result *runner.DelegatedRunResult, profile capabilities.AgentProfile, err error) (DelegateOutput, error) {
	var exceeded *state.ErrExecutionBudgetExceeded
	if result != nil && result.Lineage != nil && errors.As(err, &exceeded) {
		return DelegateOutput{
			LineageID:  result.Lineage.ID,
			Role:       profile.ID,
			Provider:   profile.Provider,
			Model:      profile.Model,
			State:      string(state.StateEscalated),
			ResultCode: state.ExecutionBudgetExceededResultCode,
			Output:     exceeded.Error(),
		}, nil
	}
	return DelegateOutput{}, err
}

// delegatedWorkStep returns the last sealed work step of a delegated lineage.
func delegatedWorkStep(lineage *orchdomain.Lineage, role string) (string, string) {
	for _, step := range slices.Backward(lineage.StepsList()) {
		if step.Kind == orchdomain.StepKind(role) || step.Kind == orchdomain.StepKindCorrection {
			return step.StepID, step.Output
		}
	}
	return "", ""
}

func updateRecoveryJob(ctx context.Context, jobs runner.DelegateJobStore, lineage *orchdomain.Lineage, stepID, output string) error {
	if jobs == nil || lineage.ReviewJobID == "" {
		return nil
	}
	awaitingReview := lineage.State == state.StateAwaitingReviewApproval
	if awaitingReview && lineage.ReviewPauseReason != "" {
		output = lineage.ReviewPauseReason + "\n\n" + output
	}
	// The review job is suspended (no live lease) while the human decides, so
	// this is an administrative transition guarded by its expected state.
	return jobs.ResolveSuspendedJob(ctx, lineage.ReviewJobID, lineage.ID, stepID, output, awaitingReview)
}

// resolveProfile reads the role from the catalog and applies the model the
// machine assigned to it.
func resolveProfile(ctx context.Context, cfg runner.DelegateConfig, role string) (capabilities.AgentProfile, error) {
	profile, err := cfg.Catalog.GetAgentProfile(ctx, role)
	if err != nil {
		return capabilities.AgentProfile{}, err
	}
	return applyRoleAssignment(cfg, profile, role), nil
}

// applyRoleAssignment lets the role assignments choose the provider and model.
//
// The catalog profile still carries the skills, permissions and MCP servers of
// the role. The assignment is the single source of truth for what runs, so a
// role changed in the setup changes what the delegation executes.
func applyRoleAssignment(cfg runner.DelegateConfig, profile capabilities.AgentProfile, role string) capabilities.AgentProfile {
	model := assignedModelForRole(cfg.RoleAssignments, role)
	if model == "" {
		return profile
	}
	provider := cfg.ModelProviders[model]
	if provider == "" {
		if cfg.Warn != nil {
			cfg.Warn(fmt.Sprintf("delegate: role %q names model %q, which the catalog does not know; the profile keeps %s/%s",
				role, model, profile.Provider, profile.Model))
		}
		return profile
	}
	if provider == profile.Provider && model == profile.Model {
		return profile
	}
	if cfg.Warn != nil {
		cfg.Warn(fmt.Sprintf("delegate: role %q runs %s/%s from role_assignments instead of %s/%s from the catalog profile",
			role, provider, model, profile.Provider, profile.Model))
	}
	profile.Provider, profile.Model = provider, model
	return profile
}

// assignedModelForRole returns the model the machine assigned to a role.
func assignedModelForRole(assignments config.RoleAssignments, role string) string {
	switch role {
	case "orchestrator":
		return strings.TrimSpace(assignments.OrchestratorModel)
	case "planner":
		return strings.TrimSpace(assignments.PlannerModel)
	case "implementer":
		return strings.TrimSpace(assignments.ImplementerModel)
	case "reviewer":
		return strings.TrimSpace(assignments.ReviewerModel)
	default:
		return ""
	}
}

// reviewerRoleID is the role that reviews the delegated work.
//
// It is the convention the flow already uses: the roles of the state machine
// are orchestrator, implementer and reviewer, and the catalog holds them.
const reviewerRoleID = "reviewer"

// workerRef and reviewerRef are the names the two roles are known by inside
// the delegated run.
const (
	workerRef   = "worker"
	reviewerRef = "reviewer"
)

// delegatedCapabilityRecords holds the records of the roles that carry
// something to materialize.
//
// A role with no skill and no MCP server materializes nothing: a provider
// that receives empty records still creates its materialization directory, and
// a delegation with no capability must not leave one behind.
func delegatedCapabilityRecords(
	workerID string, worker runner.CapabilityRecords,
	reviewerID string, reviewer runner.CapabilityRecords,
) map[string]runner.CapabilityRecords {
	out := map[string]runner.CapabilityRecords{}
	if len(worker.Skills) > 0 || len(worker.MCPServers) > 0 {
		out[workerID] = worker
	}
	if len(reviewer.Skills) > 0 || len(reviewer.MCPServers) > 0 {
		out[reviewerID] = reviewer
	}
	return out
}

// reviewerRole resolves the role that reviews the delegated work.
//
// The work may not review itself: a work that reviews itself is not
// reviewed. And the catalog must hold the reviewer: a delegation without a
// reviewer is refused instead of going unchecked, because the delegation
// exists to hand work over to somebody else.
func reviewerRole(ctx context.Context, cfg runner.DelegateConfig, workerID string) (capabilities.AgentProfile, error) {
	if workerID == reviewerRoleID {
		return capabilities.AgentProfile{}, fmt.Errorf("delegate: the role %q cannot review its own work", workerID)
	}
	profile, err := resolveProfile(ctx, cfg, reviewerRoleID)
	if err != nil {
		return capabilities.AgentProfile{}, fmt.Errorf("delegate: the catalog holds no %q role to review the work with: %w", reviewerRoleID, err)
	}
	if _, ok := cfg.Providers[profile.Provider]; !ok {
		return capabilities.AgentProfile{}, fmt.Errorf("delegate: the %q role names the provider %q, which this server does not run; it runs: %s",
			reviewerRoleID, profile.Provider, strings.Join(providerNames(cfg), ", "))
	}
	return profile, nil
}

// ticketResolution is the ticket a delegation comes from plus its frozen snapshot.
type ticketResolution struct {
	Entry  *project.WorkLogEntry
	Policy *orchdomain.PDDGatePolicy
	Frozen *pdd.FrozenTask
}

// resolveTicket finds the ticket of the work log the delegation comes from.
//
// The ticket decides the role: a ticket that names a role is delegated to that
// role, and a caller that names another one is refused. The server knows which
// role the work needs, and the caller does not have to repeat it.
func resolveTicket(ctx context.Context, cfg runner.DelegateConfig, in DelegateInput) (ticketResolution, error) {
	if strings.TrimSpace(in.Ticket) == "" {
		return ticketResolution{}, nil
	}
	slug, _, valid := pddTicketCandidates(strings.TrimSpace(in.Ticket))
	// The markdown living document is authoritative: it must never be
	// shadowed by the SQLite mirror (ADR 0033 D2).
	if valid {
		resolved, err := resolvePlanTicket(ctx, cfg, slug)
		if err != nil {
			return ticketResolution{}, err
		}
		if resolved.Entry != nil {
			resolved.Policy = verifier.PDDGatePolicyFromPlan(resolved.Entry.Body)
			return resolved, nil
		}
	}
	if cfg.Board != nil {
		board, err := cfg.Board.Board(ctx)
		if err != nil {
			return ticketResolution{}, fmt.Errorf("delegate: read the board: %w", err)
		}
		for _, ticket := range board.Tickets {
			if ticket.Entry.ID != in.Ticket {
				continue
			}
			if ticket.Entry.Role != "" && ticket.Entry.Role != in.Role {
				return ticketResolution{}, fmt.Errorf("delegate: the ticket %q asks for the role %q, not %q", in.Ticket, ticket.Entry.Role, in.Role)
			}
			entry := ticket.Entry
			return ticketResolution{Entry: &entry}, nil
		}
	}
	if cfg.Board == nil {
		return ticketResolution{}, missingPort("delegate: the server has no board of the project to find the ticket in")
	}
	return ticketResolution{}, fmt.Errorf("delegate: no usable plan for ticket %q in the SQLite board, work log, or PDD files: %w", in.Ticket, pdd.ErrTaskAbsent)
}

// resolvePlanTicket prefers the markdown living document over the SQLite
// mirror (ADR 0033 D2); the snapshot names the representation it read.
func resolvePlanTicket(ctx context.Context, cfg runner.DelegateConfig, slug string) (ticketResolution, error) {
	ticket, frozen, err := resolvePDDWorkItemTicket(cfg.WorkspaceFiles, runner.ProjectWorkspace(cfg), slug)
	if err != nil {
		return ticketResolution{}, err
	}
	if ticket != nil {
		return ticketResolution{Entry: ticket, Frozen: frozen}, nil
	}
	if cfg.PDDTasks == nil {
		return ticketResolution{}, nil
	}
	plan, err := cfg.PDDTasks.GetTaskBySlug(ctx, slug)
	if errors.Is(err, pdd.ErrTaskNotFound) || (err == nil && strings.TrimSpace(plan.PlanMarkdown) == "") {
		return ticketResolution{}, nil
	}
	if err != nil {
		return ticketResolution{}, fmt.Errorf("delegate: read PDD plan %q from SQLite: %w", slug, err)
	}
	if plan.Status != pdd.TaskStatusPlan && plan.Status != pdd.TaskStatusProgress {
		return ticketResolution{}, fmt.Errorf("delegate: SQLite PDD plan %q has status %q; expected plan or progress", slug, plan.Status)
	}
	return ticketResolution{
		Entry: &project.WorkLogEntry{ID: slug, Kind: project.WorkKindTask, Title: plan.Title, Body: plan.PlanMarkdown, Status: project.WorkStatusOpen},
		Frozen: &pdd.FrozenTask{
			Slug: slug, Representation: pdd.RepresentationSQLite,
			Revision: plan.Revision, Status: string(plan.Status),
			PlanHash: pdd.TaskContentHash([]byte(plan.PlanMarkdown)),
		},
	}, nil
}

var pddTicketSlugPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func resolvePDDWorkItemTicket(files worktree.WorkspaceFiles, workspace, reference string) (*project.WorkLogEntry, *pdd.FrozenTask, error) {
	slug, paths, ok := pddTicketCandidates(strings.TrimSpace(reference))
	if !ok {
		return nil, nil, nil
	}
	if files == nil {
		if !strings.HasPrefix(strings.TrimSpace(reference), "pdd/") {
			return nil, nil, nil
		}
		return nil, nil, missingPort("delegate: workspace files are required to resolve a PDD ticket")
	}
	if strings.TrimSpace(workspace) == "" {
		if !strings.HasPrefix(strings.TrimSpace(reference), "pdd/") {
			return nil, nil, nil
		}
		return nil, nil, missingPort("delegate: workspace directory is required to resolve a PDD ticket")
	}
	var existing []string
	for _, path := range paths {
		info, err := files.Lstat(filepath.Join(workspace, filepath.FromSlash(path)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("delegate: inspect PDD ticket %s: %w", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("delegate: PDD ticket %s is not a regular file", path)
		}
		existing = append(existing, path)
	}
	if len(existing) == 0 {
		return nil, nil, nil
	}
	if len(existing) > 1 {
		return nil, nil, fmt.Errorf("delegate: PDD work item %q is ambiguous; found %s; keep one living document: %w",
			slug, strings.Join(existing, ", "), pdd.ErrTaskAmbiguous)
	}
	content, err := files.ReadFile(filepath.Join(workspace, filepath.FromSlash(existing[0])))
	if err != nil {
		return nil, nil, fmt.Errorf("delegate: read PDD ticket %s: %w", existing[0], err)
	}
	revision, err := pdd.DocumentRevision(content)
	if err != nil {
		return nil, nil, fmt.Errorf("delegate: read PDD ticket %s revision: %w", existing[0], err)
	}
	status, err := pdd.DocumentStatus(content)
	if err != nil {
		return nil, nil, fmt.Errorf("delegate: read PDD ticket %s status: %w", existing[0], err)
	}
	if column, ok := pdd.ColumnFromPath(existing[0]); ok {
		columnStatus, _ := pdd.StatusFor(column)
		if status != "" && status != columnStatus {
			return nil, nil, fmt.Errorf("delegate: PDD task %q: document %s says Status %q but the column is %q: %w",
				slug, existing[0], status, columnStatus, pdd.ErrTaskDivergent)
		}
		if status == "" {
			status = columnStatus
		}
	}
	return &project.WorkLogEntry{
		ID:     slug,
		Kind:   project.WorkKindTask,
		Title:  pddTicketTitle(content, slug),
		Body:   string(content),
		Status: project.WorkStatusOpen,
	}, &pdd.FrozenTask{
		Slug: slug, Representation: pdd.RepresentationMarkdown,
		Revision: revision, Status: status,
		PlanHash: pdd.TaskContentHash(content),
	}, nil
}

func pddTicketCandidates(reference string) (string, []string, bool) {
	if strings.Contains(reference, "\\") || filepath.IsAbs(reference) {
		return "", nil, false
	}
	if !strings.Contains(reference, "/") {
		if !pddTicketSlugPattern.MatchString(reference) {
			return "", nil, false
		}
		var paths []string
		for _, column := range []string{"plan", "progress", "review", "archive", "active"} {
			paths = append(paths, filepath.ToSlash(filepath.Join("pdd", column, reference+".md")))
		}
		paths = append(paths, filepath.ToSlash(filepath.Join("pdd", "active", reference, "plan.md")))
		return reference, paths, true
	}

	clean := filepath.ToSlash(filepath.Clean(reference))
	if clean != reference {
		return "", nil, false
	}
	parts := strings.Split(clean, "/")
	var slug string
	switch {
	case len(parts) == 3 && parts[0] == "pdd" && strings.HasSuffix(parts[2], ".md"):
		column := parts[1]
		if column != "plan" && column != "progress" && column != "review" && column != "archive" && column != "active" {
			return "", nil, false
		}
		slug = strings.TrimSuffix(parts[2], ".md")
	case len(parts) == 4 && parts[0] == "pdd" && parts[1] == "active" && parts[3] == "plan.md":
		slug = parts[2]
	default:
		return "", nil, false
	}
	if !pddTicketSlugPattern.MatchString(slug) {
		return "", nil, false
	}
	return slug, []string{clean}, true
}

func pddTicketTitle(content []byte, fallback string) string {
	for _, line := range strings.SplitN(string(content), "\n", 20) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "# ") {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(line, "#"))
		title = strings.TrimPrefix(title, "Plan: ")
		return title
	}
	return fallback
}

// renderTicket writes the ticket the way a person reads it.
func renderTicket(ticket *project.WorkLogEntry) string {
	lines := []string{"# " + ticket.Title, ""}
	if ticket.Body != "" {
		lines = append(lines, ticket.Body, "")
	}
	if ticket.Role != "" {
		lines = append(lines, "Role: "+ticket.Role, "")
	}
	if ticket.Contract != nil {
		lines = append(lines, "## Contract", "")
		if ticket.Contract.Artifact != "" {
			lines = append(lines, "- Artifact: "+ticket.Contract.Artifact)
		}
		if ticket.Contract.Input != "" {
			lines = append(lines, "- Input: "+ticket.Contract.Input)
		}
		if ticket.Contract.Output != "" {
			lines = append(lines, "- Output: "+ticket.Contract.Output)
		}
		lines = append(lines, "")
	}
	if ticket.Spec != nil {
		if ticket.Spec.Context != "" {
			lines = append(lines, "## Contexto", "", ticket.Spec.Context, "")
		}
		if ticket.Spec.Objective != "" {
			lines = append(lines, "## Objetivo", "", ticket.Spec.Objective, "")
		}
		appendItems := func(title string, items []string) {
			if len(items) == 0 {
				return
			}
			lines = append(lines, "## "+title, "")
			for _, item := range items {
				lines = append(lines, "- "+item)
			}
			lines = append(lines, "")
		}
		appendItems("Requerimientos", ticket.Spec.Requirements)
		appendItems("Criterios de aceptación", ticket.Spec.Acceptance)
		appendItems("Consideraciones técnicas", ticket.Spec.Technical)
		appendItems("Referencias", ticket.Spec.References)
		appendItems("Entregables", ticket.Spec.Deliverables)
	}
	return strings.Join(lines, "\n")
}

// projectContextSection returns a prompt section that points the delegated
// agent to project guardrails and architectural context files in the workspace.
// It degrades cleanly when files are absent.
var workspacePathReference = regexp.MustCompile(`[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)+`)

func projectContextSection(files worktree.WorkspaceFiles, workspaceDir string, contextPaths ...string) string {
	if files == nil || workspaceDir == "" {
		return ""
	}
	var parts []string
	ctxPath := filepath.Join(workspaceDir, "pdd", "context", "project-context.md")
	if _, err := files.Stat(ctxPath); err == nil {
		parts = append(parts, "- `pdd/context/project-context.md`: project context with architecture decisions, stack details, and conventions.")
	}
	agents := map[string]struct{}{"AGENTS.md": {}}
	for _, context := range contextPaths {
		for _, candidate := range workspacePathReference.FindAllString(context, -1) {
			if !filepath.IsLocal(filepath.FromSlash(candidate)) || strings.Contains(candidate, "\\") {
				continue
			}
			dir := filepath.Dir(filepath.FromSlash(candidate))
			if info, err := files.Stat(filepath.Join(workspaceDir, filepath.FromSlash(candidate))); err == nil && info.IsDir() {
				dir = filepath.FromSlash(candidate)
			}
			for dir != "." && dir != ".." && dir != string(filepath.Separator) {
				agents[filepath.ToSlash(filepath.Join(dir, "AGENTS.md"))] = struct{}{}
				dir = filepath.Dir(dir)
			}
		}
	}
	var agentPaths []string
	for relative := range agents {
		if _, err := files.Stat(filepath.Join(workspaceDir, filepath.FromSlash(relative))); err == nil {
			agentPaths = append(agentPaths, relative)
		}
	}
	sort.Strings(agentPaths)
	for _, relative := range agentPaths {
		if relative == "AGENTS.md" {
			parts = append(parts, "- `AGENTS.md`: coding conventions, build commands, and guardrails for this repository.")
		} else {
			parts = append(parts, fmt.Sprintf("- `%s`: coding conventions and guardrails for this subdirectory.", relative))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	lines := append([]string{
		"## Project Context & Guardrails",
		"Before you start, read the following files in the workspace to understand project conventions and constraints:",
		"",
	}, parts...)
	lines = append(lines, "")
	lines = append(lines, "Respect the conventions, naming patterns, and constraints described in these files.")
	return strings.Join(lines, "\n")
}

const delegatedExecutionInstructions = "Execute your assigned role and report evidence or blockers to the parent orchestrator. The parent coordinates additional agents and owns worker processes."

// delegatePrompt renders the work of a delegation.
func delegatePrompt(profile capabilities.AgentProfile, task string, ticketPath string, workspaceDir string, files worktree.WorkspaceFiles) string {
	parts := []string{delegatedExecutionInstructions}
	if strings.TrimSpace(profile.Description) != "" {
		parts = append(parts, profile.Description)
	}
	if strings.TrimSpace(task) != "" {
		parts = append(parts, task)
	}
	if ticketPath != "" {
		// The direction, not the content: what to read, where it is, and
		// how to read it. A prompt that pasted the whole specification
		// would grow with it, and the delegated agent would work on a copy
		// that nobody can correct.
		parts = append(parts, fmt.Sprintf(
			"The specification of the work is not in this prompt. "+
				"Read the ticket before you start: %s", ticketPath))
	}
	if profile.ID == "implementer" {
		parts = append(parts, orchdomain.VerificationEvidenceInstructions)
	}
	ctxSection := projectContextSection(files, workspaceDir, task, ticketPath)
	if ctxSection != "" {
		parts = append(parts, ctxSection)
	}
	return strings.Join(parts, "\n\n")
}

var workItemCardPath = regexp.MustCompile(`pdd/(?:plan|progress|review|archive)/([a-zA-Z0-9_-]+)\.md`)

func extractActivePlanSlug(task, fallbackSlug string) string {
	const marker = "pdd/active/"
	if idx := strings.Index(task, marker); idx != -1 {
		rest := task[idx+len(marker):]
		if end := strings.IndexAny(rest, "/ \t\r\n\"'`.,)"); end > 0 {
			return rest[:end]
		}
	}
	if matches := workItemCardPath.FindStringSubmatch(task); matches != nil {
		return matches[1]
	}
	return strings.TrimSpace(fallbackSlug)
}

func resolvePlanSymbolMap(ctx context.Context, resolver runner.PlanSymbolMap, workspaceDir, slug string) string {
	if resolver == nil || strings.TrimSpace(workspaceDir) == "" || slug == "." || slug == ".." || filepath.Base(slug) != slug {
		return ""
	}
	return resolver.Resolve(ctx, workspaceDir, slug)
}

// delegateReviewPrompt renders the prompt of the review.
//
// When the reviewer can read the workspace with local tools, the prompt carries
// directions by reference (file paths). When the reviewer is a non-tool HTTP provider,
// the changes and work content are injected inline and instructions do not require
// running local tools.
func delegateReviewPrompt(ticketPath string, withChange bool, workspaceDir string, files worktree.WorkspaceFiles, readsWorkspace ...bool) string {
	canRead := true
	if len(readsWorkspace) > 0 {
		canRead = readsWorkspace[0]
	}

	parts := []string{
		"Review the work that the delegated role produced.",
		delegatedExecutionInstructions,
	}
	// The mandate of the lens says what this pass is responsible for looking
	// at. Without it the reviewer receives only the name of the lens and has
	// to guess what it means, and five lenses become one. The mandate is
	// prepended, not offered as a template variable, so a template that does
	// not reference it still gets it.
	parts = append(parts, "The mandate of your lens is: {{lens_mandate}}\n\n"+
		"Look for what your lens is responsible for. A finding that another lens would raise is not yours; "+
		"report it only if it is the one your lens is about.")
	if canRead {
		parts = append(parts, "The work is in the file at {{work}}. Read it first.")
		if withChange {
			parts = append(parts, "The files the work really changed in the workspace are listed in the file at {{change}}. Open them: a work that changed no file did not do what it says.")
		}
		if ticketPath != "" {
			parts = append(parts, fmt.Sprintf(
				"The specification of the work is in the ticket at %s. Read it too: the review is against the specification, not against taste.",
				ticketPath))
		}
		ctxSection := projectContextSection(files, workspaceDir)
		if ctxSection != "" {
			parts = append(parts, ctxSection+"\n\nUse these files to evaluate whether the work complies with project-specific invariants and conventions.")
		}
	} else {
		parts = append(parts,
			"Analyze the provided work and changeset directly without attempting to execute local file reading tools.",
			"Work content:\n{{work}}")
		if withChange {
			parts = append(parts, "Changeset / modified files:\n{{change}}")
		}
		if ticketPath != "" {
			parts = append(parts, fmt.Sprintf(
				"Specification ticket path: %s. Review against the specification requirements.", ticketPath))
		}
	}

	parts = append(parts,
		"Answer with the findings of your lens as a JSON array. Each finding has the shape:",
		`{"id":"f_<16 hex chars>","lens":"<the lens you are running>","location":"<path>:<line>","severity":"info|minor|major|critical","claim":"<one sentence>","proof_refs":["<path>:<line>"],"evidence":"<concrete evidence>","evidence_class":"direct|indirect|heuristic","causal_disposition":"introduced|behavior_activated|worsened|pre_existing"}`,
		"If you find no issues, return []. Return ONLY the JSON array, no prose, no code fence.")
	return strings.Join(parts, "\n\n")
}

// delegateCorrectionPrompt renders the prompt of a correction.
//
// The correction is the work that answers the review, so it receives the
// claim of the review and the work it has to fix.
func delegateCorrectionPrompt(ticketPath string) string {
	parts := []string{
		"The review asked for corrections and you are the one who makes them.",
		delegatedExecutionInstructions,
		"The work you are correcting is in the file at {{work}}. Read it.",
	}
	if ticketPath != "" {
		parts = append(parts, fmt.Sprintf(
			"The specification of the work is in the ticket at %s.", ticketPath))
	}
	parts = append(parts,
		"This is what the review found:",
		"{{reviewer_feedback}}",
		"Fix what the review found and nothing else. A finding you believe is wrong is not a fix: say so and leave the work as it is.",
		orchdomain.VerificationEvidenceInstructions)
	return strings.Join(parts, "\n\n")
}

// capabilities resolves the capabilities the role references.
func resolveCapabilities(ctx context.Context, cfg runner.DelegateConfig, profile capabilities.AgentProfile) (runner.CapabilityRecords, capabilities.ResolvedCapabilities, error) {
	skills, err := cfg.Catalog.ListSkills(ctx)
	if err != nil {
		return runner.CapabilityRecords{}, capabilities.ResolvedCapabilities{}, fmt.Errorf("delegate: list the skills: %w", err)
	}
	servers, err := cfg.Catalog.ListMCPServers(ctx)
	if err != nil {
		return runner.CapabilityRecords{}, capabilities.ResolvedCapabilities{}, fmt.Errorf("delegate: list the MCP servers: %w", err)
	}
	resolved, err := profile.Resolve(skills, servers)
	if err != nil {
		return runner.CapabilityRecords{}, capabilities.ResolvedCapabilities{}, fmt.Errorf("delegate: resolve the role %q: %w", profile.ID, err)
	}
	return runner.SelectCapabilityRecords(profile, skills, servers), resolved, nil
}

// roleIDs lists the roles the catalog holds, sorted.
func roleIDs(ctx context.Context, cfg runner.DelegateConfig) ([]string, error) {
	profiles, err := cfg.Catalog.ListAgentProfiles(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(profiles))
	for _, p := range profiles {
		ids = append(ids, p.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// unknownRole reports the roles the catalog holds, so the caller can pick one
// instead of guessing.
func unknownRole(available []string, role string) error {
	if len(available) == 0 {
		return fmt.Errorf("delegate: unknown role %q; the catalog holds no role", role)
	}
	return fmt.Errorf("delegate: unknown role %q; the catalog holds: %s", role, strings.Join(available, ", "))
}

// contains reports whether the list holds the value.
func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// providerNames lists the providers the server may run, sorted.
func providerNames(cfg runner.DelegateConfig) []string {
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// delegationAuthorized reports whether the delegation is authorized. Without an
// authorizer the delegation is not authorized: the server fails closed.
func delegationAuthorized(ctx context.Context, cfg runner.DelegateConfig) (bool, error) {
	if cfg.Authorization == nil {
		return false, nil
	}
	return cfg.Authorization.DelegationAllowed(ctx)
}

// generateJobID generates a unique identifier for a delegation job.
func generateJobID() string {
	return fmt.Sprintf("job-%d", time.Now().UnixNano())
}

// runnerAlive reports whether there is a live worker by checking for a
// running job with an unexpired lease. A job that is merely queued is not a
// job in progress.
func runnerAlive(ctx context.Context, store runner.DelegateJobStore) bool {
	return activeRunnersCount(ctx, store) > 0
}

// activeRunnersCount counts the number of running jobs with an unexpired lease.
func activeRunnersCount(ctx context.Context, store runner.DelegateJobStore) int {
	count, _ := activeRunnerCount(ctx, store)
	return count
}

func activeRunnerCount(ctx context.Context, store runner.DelegateJobStore) (int, error) {
	if store == nil {
		return 0, nil
	}
	running, err := store.List(ctx, string(jobs.DelegateJobRunning))
	if err != nil {
		return 0, err
	}
	if len(running) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	count := 0
	for _, j := range running {
		if !j.LeaseExpiresAt.IsZero() && j.LeaseExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

// runnerAtCapacity reports whether the active leases have reached the
// effective shared ceiling; a store error fails closed to avoid overspawning.
func runnerAtCapacity(ctx context.Context, jobs runner.DelegateJobStore, globalLimit int) bool {
	active, err := activeRunnerCount(ctx, jobs)
	if err != nil {
		return true
	}
	return active >= workerConcurrencyCeiling(globalLimit)
}

// requiredCapabilities normalizes the requested capabilities: an unknown name
// is a request error, never a capability that silently passes.
func requiredCapabilities(in DelegateRequest) ([]string, error) {
	required, err := runner.NormalizeRequiredCapabilities(in.RequiredCapabilities)
	if err != nil {
		return nil, fmt.Errorf("delegate: %w", err)
	}
	return required, nil
}

// validateAdapterCapabilities checks the required capabilities against the
// adapter that will run the request; provider availability has its own error.
func validateAdapterCapabilities(cfg runner.DelegateConfig, profile capabilities.AgentProfile, required []string) error {
	provider, ok := cfg.Providers[profile.Provider]
	if !ok {
		return nil
	}
	return runner.ValidateRequiredCapabilities(provider, required)
}

// capabilityUnavailable reports a missing capability with the sanitized code
// a worker persists, and never with a substitute provider.
func capabilityUnavailable(profile capabilities.AgentProfile, err error) (DelegateOutput, error) {
	out := DelegateOutput{
		Role: profile.ID, Provider: profile.Provider, Model: profile.Model,
		State: string(jobs.DelegateJobFailed), ResultCode: runner.ProviderCapabilityUnavailable,
		Output: err.Error(),
	}
	return out, err
}

// providerSlice lists the configured adapters for the run_flow policy.
func providerSlice(cfg runner.DelegateConfig) []runner.Provider {
	providers := make([]runner.Provider, 0, len(cfg.Providers))
	for _, p := range cfg.Providers {
		providers = append(providers, p)
	}
	return providers
}

func stepFailover(cfg runner.DelegateConfig, role, provider string, required []string) (runner.FailoverStrategy, error) {
	strategy, err := runner.ResolveStepFailover(cfg.SchedulingPolicy, role, provider, providerSlice(cfg), required, cfg.AllowModelOverride)
	if err != nil {
		return nil, fmt.Errorf("delegate: %w", err)
	}
	return strategy, nil
}

// applyModelOverride validates and applies an optional dynamic model override to a role profile.
func applyModelOverride(cfg runner.DelegateConfig, profile *capabilities.AgentProfile, modelOverride string) error {
	trimmed := strings.TrimSpace(modelOverride)
	if trimmed == "" {
		return nil
	}
	// If the model override matches the profile's configured model or default, no override is needed.
	if trimmed == profile.Model || trimmed == profile.Provider+"/"+profile.Model {
		return nil
	}
	if !cfg.AllowModelOverride {
		return fmt.Errorf("delegate: dynamic model override is disabled in configuration (allow_model_override = false)")
	}

	targetProvider := profile.Provider
	targetModel := trimmed

	// Support explicit <provider>/<model> notation (e.g. "ollama/qwen2.5-coder:7b").
	if slash := strings.Index(trimmed, "/"); slash > 0 {
		targetProvider = trimmed[:slash]
		targetModel = trimmed[slash+1:]
	} else if strings.HasPrefix(trimmed, "ollama_chat/") {
		targetProvider = "ollama"
		targetModel = strings.TrimPrefix(trimmed, "ollama_chat/")
	}

	profile.Provider = targetProvider
	profile.Model = targetModel
	return nil
}
