package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// newDelegationCmd returns the `pandorx delegation` command group.
//
// The delegation runs code on behalf of another agent, so it is not on by
// default: the tool is exposed only when the delegation is authorized, and
// the authorization is a decision a person takes and can read back.
func newDelegationCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delegation",
		Short: "Authorize or refuse the delegation of work to another agent",
		Long: "The delegation runs code on behalf of another agent. It is authorized by\n" +
			"a person, and the decision is persisted so it survives into the next session.",
	}
	cmd.PersistentFlags().Bool("global", false, "the machine-scoped policy instead of the one of the project")
	cmd.AddCommand(newDelegationAllowCmd(), newDelegationDenyCmd(), newDelegationStatusCmd(), newNativeFallbackCmd(), newNativeOverflowCmd())
	return cmd
}

// machineDelegationStore returns the store of the machine policy.
func machineDelegationStore() (*govfs.DelegationPolicyStoreFS, error) {
	path, err := govfs.MachineDelegationPolicyPath("")
	if err != nil {
		return nil, err
	}
	return govfs.NewDelegationPolicyStoreFS(path), nil
}

// projectDelegationStore returns the store of the policy of the project.
func projectDelegationStore() *govfs.DelegationPolicyStoreFS {
	return govfs.NewDelegationPolicyStoreFS(govfs.ProjectDelegationPolicyPath("."))
}

// delegationStores returns the machine store and the project store.
func delegationStores() (*govfs.DelegationPolicyStoreFS, *govfs.DelegationPolicyStoreFS, error) {
	machine, err := machineDelegationStore()
	if err != nil {
		return nil, nil, err
	}
	return machine, projectDelegationStore(), nil
}

// delegationStoreForScope returns the store the command writes to.
func delegationStoreForScope(cmd *cobra.Command) (*govfs.DelegationPolicyStoreFS, governance.DelegationScope, error) {
	global, err := cmd.Flags().GetBool("global")
	if err != nil {
		return nil, "", err
	}
	machine, project, err := delegationStores()
	if err != nil {
		return nil, "", err
	}
	if global {
		return machine, governance.ScopeGlobal, nil
	}
	return project, governance.ScopeProject, nil
}

func newDelegationAllowCmd() *cobra.Command {
	var reason, source string
	var autoReview bool
	cmd := &cobra.Command{
		Use:   "allow",
		Short: "Authorize the delegation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("delegation allow"); err != nil {
				return err
			}
			store, scope, err := delegationStoreForScope(cmd)
			if err != nil {
				return err
			}
			if autoReview && scope != governance.ScopeGlobal {
				return fmt.Errorf("delegation allow: --auto-review is a decision of the machine; pass --global")
			}
			policy := governance.DelegationPolicy{Allowed: true, Reason: reason, Source: source, AutoReview: autoReview}
			if err := store.Save(policy); err != nil {
				return err
			}
			return writeJSON(cmd, map[string]any{
				"allowed":     true,
				"auto_review": autoReview,
				"scope":       scope,
				"path":        store.Path(),
			})
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the delegation is authorized")
	cmd.Flags().StringVar(&source, "source", "an explicit request", "where the decision came from")
	cmd.Flags().BoolVar(&autoReview, "auto-review", false, "also authorize skipping the human review checkpoint (machine scope only)")
	return cmd
}

func newDelegationDenyCmd() *cobra.Command {
	var reason, source string
	cmd := &cobra.Command{
		Use:   "deny",
		Short: "Refuse the delegation",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("delegation deny"); err != nil {
				return err
			}
			store, scope, err := delegationStoreForScope(cmd)
			if err != nil {
				return err
			}
			policy := governance.DelegationPolicy{Allowed: false, Reason: reason, Source: source}
			if err := store.Save(policy); err != nil {
				return err
			}
			return writeJSON(cmd, map[string]any{
				"allowed": false,
				"scope":   scope,
				"path":    store.Path(),
			})
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the delegation is refused")
	cmd.Flags().StringVar(&source, "source", "an explicit request", "where the decision came from")
	return cmd
}

func newDelegationStatusCmd() *cobra.Command {
	var jobID string
	var tail bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the effective authorization of the delegation, or a job's live tail",
		Long: "Without flags, shows the effective authorization of the delegation. " +
			"With --job <id> it shows that job's state (same fields as the task_status " +
			"MCP tool with source=job); with --tail (or while the job is running) it " +
			"also includes recent_output, the trailing lines of the per-job live log.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(jobID) != "" {
				noticeDeprecated("pandorx delegation status --job", "pandorx status <job_id>")
				return runDelegationJobStatus(cmd, strings.TrimSpace(jobID), tail)
			}
			machine, project, err := delegationStores()
			if err != nil {
				return err
			}
			authorizer := govfs.NewDelegationAuthorizerFS(machine, project)
			decision, err := authorizer.Decision()
			if err != nil {
				return err
			}
			projectPath, err := filepath.Abs(project.Path())
			if err != nil {
				return err
			}
			return writeJSON(cmd, map[string]any{
				"allowed":      decision.Allowed,
				"auto_review":  decision.AutoReview,
				"scope":        decision.Scope,
				"reason":       decision.Reason,
				"source":       decision.Source,
				"machine_path": machine.Path(),
				"project_path": projectPath,
			})
		},
	}
	cmd.Flags().StringVar(&jobID, "job", "", "show the state of a delegation job instead of the authorization")
	_ = cmd.Flags().MarkHidden("job") // alias of `pandorx status <job_id>`
	cmd.Flags().BoolVar(&tail, "tail", false, "include recent_output (live log tail) in the job report")
	return cmd
}

// runDelegationJobStatus prints the state of one delegation job as JSON,
// including the live tail when --tail is passed or the job is running.
func runDelegationJobStatus(cmd *cobra.Command, jobID string, tail bool) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("the workspace: %w", err)
	}
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		return fmt.Errorf("open the project database: %w", err)
	}
	defer func() { _ = db.Close() }()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job, err := delegate_jobs.NewService(repo).Get(ctx, jobID)
	if err != nil {
		if err == delegate_jobs.ErrNotFound {
			return fmt.Errorf("job %q not found", jobID)
		}
		return fmt.Errorf("read job %q: %w", jobID, err)
	}

	summary := ""
	if job.Error != "" {
		summary = job.Error
	} else if job.Output != "" {
		summary = truncateJobOutput(job.Output, 200)
	}
	recent := ""
	if tail || job.State == string(project.DelegateJobRunning) {
		if t, terr := delegate_jobs.TailLog(jobID, delegate_jobs.DefaultRecentOutputLines); terr == nil {
			recent = t
		}
	}
	lastActivity := lastJobLogLine(recent)
	if lastActivity == "" {
		lastActivity = summary
	}
	if lastActivity == "" && job.Role != "" {
		lastActivity = fmt.Sprintf("job %s (%s)", job.State, job.Role)
	}
	if lastActivity == "" {
		lastActivity = "job " + job.State
	}
	return writeJSON(cmd, map[string]any{
		"job_id":         job.ID,
		"status":         job.State,
		"title":          job.Task,
		"role":           job.Role,
		"provider":       job.Provider,
		"model":          job.Model,
		"lineage_id":     job.LineageID,
		"summary":        summary,
		"recent_output":  recent,
		"last_activity":  lastActivity,
		"progress_phase": delegationJobPhase(job.State),
	})
}

func delegationJobPhase(state string) string {
	switch state {
	case "queued":
		return "queued"
	case "running":
		return "running"
	case "done", "skipped":
		return "completed"
	case "failed", "expired":
		return "failed"
	default:
		if state == "" {
			return "queued"
		}
		return state
	}
}

func lastJobLogLine(tail string) string {
	trimmed := strings.TrimSpace(tail)
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func truncateJobOutput(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
