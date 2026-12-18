package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// executionRunSchemaVersion is the workspace schema that added execution_runs
// (ADR 0040). Reading a run at an older schema shows nothing and never migrates.
const executionRunSchemaVersion = 19

// openRunReadDB opens the workspace database read-only when it already carries
// execution_runs. A missing or older database returns (nil, nil): there is no
// run to show and a read must not migrate it.
func openRunReadDB(ctx context.Context, rootDir string) (*sqlite.DB, error) {
	path, err := storage.ProjectDBPath(rootDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workspace database %s: %w", path, err)
	}
	db, err := sqlite.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	version, err := db.SchemaVersion(ctx, sqlite.ScopeWorkspace)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("read workspace schema version of %s: %w", path, err)
	}
	if version < executionRunSchemaVersion {
		_ = db.Close()
		return nil, nil
	}
	return db, nil
}

// resolveRunWorkspace resolves the project directory shared by the run commands.
func resolveRunWorkspace(workspaceFlag string) (string, error) {
	resolved, err := orchdelegation.ResolveWorkspace(workspaceFlag, os.Getenv(orchdelegation.WorkspaceEnvVar))
	if err != nil {
		return "", fmt.Errorf("the workspace: %w", err)
	}
	return resolved.Dir, nil
}

func newRunShowCmd() *cobra.Command {
	var workspace string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <run-id>",
		Short: "Show one execution run",
		Long:  "Reads one run from execution_runs without migrating the workspace or starting work.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rootDir, err := resolveRunWorkspace(workspace)
			if err != nil {
				return err
			}
			db, err := openRunReadDB(cmd.Context(), rootDir)
			if err != nil {
				return err
			}
			if db == nil {
				return fmt.Errorf("run show: %s has no execution runs (the workspace schema predates them); open it with a pandorx command that migrates it", rootDir)
			}
			defer db.Close()

			run, err := projectsqlite.NewExecutionRunRepositorySQLite(db.DB).Get(cmd.Context(), args[0])
			if errors.Is(err, delegate_jobs.ErrRunNotFound) {
				return fmt.Errorf("run %q not found", args[0])
			}
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, runJSON(run))
			}
			writeRunText(cmd, run)
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the run as JSON")
	return cmd
}

// runJSON is the stable JSON shape of a run: snake_case keys, the frozen task
// and the authorization flattened by meaning, and the opaque references grouped.
func runJSON(run project.ExecutionRun) map[string]any {
	task, auth, refs := run.Task, run.Authorization, run.References
	return map[string]any{
		"id": run.ID, "state": run.State, "generation": run.Generation,
		"task":            map[string]any{"slug": task.Slug, "representation": task.Representation, "revision": task.Revision, "status": task.Status, "plan_hash": task.PlanHash},
		"authorization":   map[string]any{"basis": auth.Basis, "approval_id": auth.ApprovalID, "scope": auth.Scope, "source": auth.Source, "reason": auth.Reason},
		"references":      map[string]any{"job_id": refs.JobID, "attempt_id": refs.AttemptID, "lineage_id": refs.LineageID, "step_id": refs.StepID},
		"idempotency_key": run.IdempotencyKey, "request_hash": run.RequestHash,
		"created_at": run.CreatedAt, "updated_at": run.UpdatedAt,
	}
}

// writeRunText prints one run as stable key: value lines.
func writeRunText(cmd *cobra.Command, run project.ExecutionRun) {
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "run: %s\n", run.ID)
	_, _ = fmt.Fprintf(out, "state: %s (generation %d)\n", run.State, run.Generation)
	_, _ = fmt.Fprintf(out, "task: %s [%s] revision %d status %s plan_hash %s\n", run.Task.Slug, run.Task.Representation, run.Task.Revision, run.Task.Status, run.Task.PlanHash)
	_, _ = fmt.Fprintf(out, "authorization: %s approval=%s scope=%s source=%s reason=%q\n", run.Authorization.Basis, run.Authorization.ApprovalID, run.Authorization.Scope, run.Authorization.Source, run.Authorization.Reason)
	_, _ = fmt.Fprintf(out, "job: %s\nattempt: %s\nlineage: %s\nstep: %s\n", run.References.JobID, run.References.AttemptID, run.References.LineageID, run.References.StepID)
	_, _ = fmt.Fprintf(out, "idempotency_key: %s request_hash: %s\n", run.IdempotencyKey, run.RequestHash)
}

func newRunListCmd() *cobra.Command {
	var workspace, task string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List execution runs",
		Long:  "Lists runs newest first, optionally only those of one task, without migrating the workspace.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rootDir, err := resolveRunWorkspace(workspace)
			if err != nil {
				return err
			}
			db, err := openRunReadDB(cmd.Context(), rootDir)
			if err != nil {
				return err
			}
			runs := []project.ExecutionRun{}
			if db != nil {
				defer db.Close()
				repo := projectsqlite.NewExecutionRunRepositorySQLite(db.DB)
				if strings.TrimSpace(task) == "" {
					runs, err = repo.ListAll(cmd.Context())
				} else {
					runs, err = repo.ListByTask(cmd.Context(), strings.TrimSpace(task))
				}
				if err != nil {
					return err
				}
			}
			if asJSON {
				views := make([]map[string]any, 0, len(runs))
				for _, run := range runs {
					views = append(views, runJSON(run))
				}
				return writeJSON(cmd, map[string]any{"count": len(views), "runs": views})
			}
			if len(runs) == 0 {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), "No execution runs recorded.")
				return err
			}
			for _, run := range runs {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s [%s] task=%s revision=%d job=%s\n", run.ID, run.State, run.Task.Slug, run.Task.Revision, run.References.JobID); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&task, "task", "", "only runs of this task slug")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the runs as JSON")
	return cmd
}
