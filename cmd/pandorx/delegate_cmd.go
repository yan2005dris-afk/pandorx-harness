package main

import (
	"context"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// newDelegateCmd returns the `pandorx delegate` command.
//
// It runs the same governed delegation the MCP delegate tool runs: the role
// is resolved from the catalog of the machine, the review is not optional
// and the step is sealed into the lineage of the workspace. The command
// reads the machine configuration; it takes no YAML file.
func newDelegateCmd() *cobra.Command {
	var workspace, role, task, ticket, baseBranch string
	var skills []string
	var events bool
	var live bool
	var requireApproval bool
	var autoReview bool
	var background bool
	var phase string
	var resumeTicket bool
	var resumeLineageID string
	var idempotencyKey string
	var groupID string
	var authorizePRReview bool
	var maxAttempts int
	var priority int
	var executionTimeout time.Duration
	var maxTokens int
	var maxCostUSD float64
	var maxTurns int
	var requiredCapabilities []string
	var acceptTaskDrift bool
	cmd := &cobra.Command{
		Use:   "delegate",
		Short: "Delegate a task to a role of the catalog",
		Long: "Runs the same governed delegation the MCP delegate tool runs: the role is\n" +
			"resolved from the catalog of the machine, the review is not optional, and the\n" +
			"step is sealed into the lineage of the workspace.\n\n" +
			"The delegation is authorized or it does not run: same policy, same error as the tool.\n\n" +
			"With --events, prints progress lines per lineage step to stdout, followed by the final JSON.\n" +
			"With --live, streams real-time process stdout/stderr directly from the agent subprocess (zero extra LLM calls or token overhead).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("delegate"); err != nil {
				return err
			}
			groupID = strings.TrimSpace(groupID)
			if cmd.Flags().Changed("group") && groupID == "" {
				return fmt.Errorf("--group must not be empty")
			}
			if strings.TrimSpace(role) == "" {
				return fmt.Errorf("--role is required")
			}
			if maxAttempts < 1 || maxAttempts > int(project.DelegateRecoveryDefaultMaxAttempts) {
				return fmt.Errorf("--max-attempts must be between 1 and %d", project.DelegateRecoveryDefaultMaxAttempts)
			}
			if cmd.Flags().Changed("max-attempts") && !background {
				return fmt.Errorf("--max-attempts requires --background")
			}
			if err := project.ValidateDelegateJobPriority(priority); err != nil {
				return fmt.Errorf("--priority must be between %d and %d", project.DelegateJobPriorityMin, project.DelegateJobPriorityMax)
			}
			if cmd.Flags().Changed("priority") && !background {
				return fmt.Errorf("--priority requires --background")
			}
			if executionTimeout < 0 || executionTimeout > project.MaxExecutionTimeout {
				return fmt.Errorf("--execution-timeout must be between 0 and %s", project.MaxExecutionTimeout)
			}
			if cmd.Flags().Changed("execution-timeout") && !background {
				return fmt.Errorf("--execution-timeout requires --background")
			}
			if err := (sdomain.ExecutionBudget{MaxTokens: maxTokens, MaxCostUSD: maxCostUSD, MaxTurns: maxTurns}).Validate(); err != nil {
				return fmt.Errorf("delegate: %w", err)
			}
			if strings.TrimSpace(ticket) == "" && strings.TrimSpace(task) == "" {
				return fmt.Errorf("--task is required")
			}
			if strings.TrimSpace(ticket) == "" && cmd.Flags().Changed("base") {
				return fmt.Errorf("--base requires --ticket")
			}
			if strings.TrimSpace(ticket) == "" && resumeTicket {
				return fmt.Errorf("--resume-ticket requires --ticket")
			}
			resumeLineageID = strings.TrimSpace(resumeLineageID)
			if cmd.Flags().Changed("resume") && resumeLineageID == "" {
				return fmt.Errorf("--resume must not be empty")
			}
			if resumeLineageID != "" && background {
				return fmt.Errorf("--resume lineage is only supported for foreground execution")
			}
			if strings.TrimSpace(ticket) != "" && strings.TrimSpace(task) == "" {
				task = "Implement work item " + strings.TrimSpace(ticket)
			}
			if idempotencyKey != "" && !background {
				return fmt.Errorf("--idempotency-key requires --background")
			}
			if groupID != "" && !background {
				return fmt.Errorf("--group requires --background")
			}
			if cmd.Flags().Changed("authorize-pr-review") && groupID == "" {
				return fmt.Errorf("--authorize-pr-review requires --group")
			}
			effectiveApproval := requireApproval
			if autoReview {
				effectiveApproval = false
			}
			effectiveBaseBranch := ""
			if strings.TrimSpace(ticket) != "" {
				effectiveBaseBranch = baseBranch
			}
			var groupAuthorization *bool
			if cmd.Flags().Changed("authorize-pr-review") {
				groupAuthorization = &authorizePRReview
			}
			return runDelegate(cmd, workspace, role, task, ticket, effectiveBaseBranch, skills, events, live, effectiveApproval, background, resumeTicket, resumeLineageID, idempotencyKey, groupID, groupAuthorization, acceptTaskDrift)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&role, "role", "", "the role that runs the work: orchestrator, planner, implementer, reviewer, ...")
	cmd.Flags().StringVar(&task, "task", "", "the work to delegate")
	cmd.Flags().StringVar(&phase, "phase", "", "orchestrator phase: planning")
	cmd.Flags().StringVar(&ticket, "ticket", "", "PDD work-item slug to delegate in its own worktree")
	cmd.Flags().StringVar(&baseBranch, "base", "develop", "origin branch used as the ticket worktree base")
	cmd.Flags().StringVar(&resumeLineageID, "resume", "", "continue a delegated worker session in an existing lineage")
	cmd.Flags().BoolVar(&resumeTicket, "resume-ticket", false, "reuse an existing ticket branch and worktree")
	cmd.Flags().StringArrayVar(&skills, "skill", nil, "a skill ID to inject into the delegated role (repeatable)")
	cmd.Flags().BoolVar(&events, "events", false, "print one progress line per lineage step as it happens")
	cmd.Flags().BoolVar(&live, "live", false, "stream real-time process stdout/stderr from agent subprocess (zero extra LLM calls or token overhead)")
	cmd.Flags().BoolVar(&requireApproval, "require-review-approval", true, "pause after worker completes without executing reviewer lenses (default true)")
	cmd.Flags().BoolVar(&autoReview, "auto-review", false, "bypass human review checkpoint and automatically execute reviewer lenses")
	cmd.Flags().BoolVar(&background, "background", false, "enqueue the delegation as a job and return immediately")
	cmd.Flags().IntVar(&maxAttempts, "max-attempts", int(project.DelegateRecoveryDefaultMaxAttempts), "maximum total executions for a background job (1 disables retries; A14 caps this at 4)")
	cmd.Flags().IntVar(&priority, "priority", 0, "claim priority for a background job (-100..100, higher runs first)")
	cmd.Flags().DurationVar(&executionTimeout, "execution-timeout", 0, "per-attempt execution timeout for a background job (0 disables; defaults to 60m when omitted)")
	cmd.Flags().IntVar(&maxTokens, "max-tokens", 0, "cap of tokens for the execution (0 disables; the ticket can only tighten it)")
	cmd.Flags().Float64Var(&maxCostUSD, "max-cost-usd", 0, "cap of cost in USD for the execution (0 disables; the ticket can only tighten it)")
	cmd.Flags().IntVar(&maxTurns, "max-turns", 0, "cap of turns (completed steps) for the execution (0 disables; the ticket can only tighten it)")
	cmd.Flags().StringArrayVar(&requiredCapabilities, "require-capability", nil, "adapter capability the resolved provider must support (repeatable: live_output, session_continuity, capability_records)")
	cmd.Flags().StringVar(&idempotencyKey, "idempotency-key", "", "reuse the run of a retried request (and its background job)")
	cmd.Flags().BoolVar(&acceptTaskDrift, "accept-task-drift", false, "resume a review even when the task changed after it was frozen; the accepted snapshot is recorded")
	cmd.Flags().String("host", "", "calling host agent (claude, codex, antigravity, opencode, junie, mcode); with --background and native overflow allowed, a saturated queue returns the native subagent to spawn")
	cmd.Flags().StringVar(&groupID, "group", "", "associate a background job with a resumable group")
	cmd.Flags().BoolVar(&authorizePRReview, "authorize-pr-review", false, "explicitly authorize automatic PR reviews for a new group")
	return cmd
}

// runDelegate resolves the composition of the delegation and calls the
// shared implementation both the tool and this command use.
func runDelegate(cmd *cobra.Command, workspaceFlag, role, task, ticket, baseBranch string, skills []string, events, live, requireApproval, background, resumeTicket bool, resumeLineageID, idempotencyKey, groupID string, authorizePRReview *bool, acceptTaskDrift bool) error {
	ctx := cmd.Context()

	resolved, err := orchdelegation.ResolveWorkspace(workspaceFlag, os.Getenv(orchdelegation.WorkspaceEnvVar))
	if err != nil {
		return fmt.Errorf("the workspace: %w", err)
	}

	workspace := resolved.Dir
	if !requireApproval {
		if err := requireAutoReviewAuthorization(workspace); err != nil {
			return fmt.Errorf("pandorx delegate: %w", err)
		}
	}
	if ticket != "" {
		ticket = strings.TrimSpace(ticket)
		if filepath.Base(ticket) != ticket || ticket == "." || ticket == ".." {
			return fmt.Errorf("delegate: ticket %q must be a PDD work-item slug", ticket)
		}
	}
	cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx delegate")
	if err != nil {
		return err
	}
	defer closeSink()

	if events {
		cfg.Events = orchcli.NewEventWriter(cmd.OutOrStdout())
	}
	if live {
		d := demuxer.New(cmd.OutOrStdout())
		defer d.Flush()
		cfg.LiveWriter = d
	}

	phase, _ := cmd.Flags().GetString("phase")
	maxAttempts, _ := cmd.Flags().GetInt("max-attempts")
	priority, _ := cmd.Flags().GetInt("priority")
	// An omitted flag keeps the service default; an explicit 0 disables the
	// timeout, so the pointer carries the difference.
	var executionTimeout *time.Duration
	if cmd.Flags().Changed("execution-timeout") {
		requested, _ := cmd.Flags().GetDuration("execution-timeout")
		executionTimeout = &requested
	}
	if role == "orchestrator" && ticket == "" {
		cfg.Runner = orchprocess.NewWorkerSpawnerExec(workspace, cfg.DBPath)
	}
	approvalVal := requireApproval
	host, _ := cmd.Flags().GetString("host") // absent in callers that do not declare it
	requiredCapabilities, _ := cmd.Flags().GetStringArray("require-capability")
	maxTokens, _ := cmd.Flags().GetInt("max-tokens")
	maxCostUSD, _ := cmd.Flags().GetFloat64("max-cost-usd")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{
		Host:                  strings.TrimSpace(host),
		Role:                  role,
		Task:                  task,
		Phase:                 phase,
		Ticket:                ticket,
		GroupID:               groupID,
		AuthorizePRReview:     authorizePRReview,
		BaseBranch:            baseBranch,
		Resume:                resumeTicket,
		ResumeLineageID:       resumeLineageID,
		Skills:                skills,
		Background:            background,
		IdempotencyKey:        idempotencyKey,
		MaxAttempts:           maxAttempts,
		Priority:              priority,
		ExecutionTimeout:      executionTimeout,
		ExecutionBudget:       sdomain.ExecutionBudget{MaxTokens: maxTokens, MaxCostUSD: maxCostUSD, MaxTurns: maxTurns},
		RequiredCapabilities:  requiredCapabilities,
		RequireReviewApproval: &approvalVal,
		AcceptTaskDrift:       acceptTaskDrift,
	})
	if err != nil {
		return err
	}
	if err := writeJSON(cmd, out); err != nil {
		return err
	}
	// capacity_saturated is an instruction for the host, not a failure.
	if out.ResultCode != "" && out.ResultCode != orchdelegate.ResultCapacitySaturated {
		return fmt.Errorf("%s: %s", out.ResultCode, out.Output)
	}
	return nil
}

// delegateDBPath returns the path the delegation seals its lineage into.
func delegateDBPath(workspace string) string {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		return env
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return filepath.Join(workspace, ".pandorx", "pandorx.db")
	}
	return path
}

func commandDelegationConfig(cmd *cobra.Command, workspace, prefix string) (orchdelegation.Config, func(), error) {
	return commandDelegationConfigWithDB(cmd, workspace, delegateDBPath(workspace), prefix)
}

// commandDelegationConfigWithDB is commandDelegationConfig for a caller that
// already pinned the database path, like a broker session that resolved it once.
func commandDelegationConfigWithDB(cmd *cobra.Command, workspace, dbPath, prefix string) (orchdelegation.Config, func(), error) {
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return orchdelegation.Config{}, nil, fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))
	providers := orchcli.BuildAvailableProviders(service)

	cfg, _, closeSink, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath:       dbPath,
		WorkspaceDir: workspace,
		Providers:    providers,
		WarnPrefix:   prefix,
	})
	return cfg, closeSink, err
}

// delegationLimits resolves the shared delegation limits of a workspace (workspace over machine over defaults),
// the same caps every worker of the workspace applies.
func delegationLimits(ctx context.Context, workspace string) (governance.DelegationLimitsConfig, string, error) {
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return governance.DelegationLimitsConfig{}, "", fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(workspace))
	return service.GetDelegationLimitsConfig(ctx)
}
