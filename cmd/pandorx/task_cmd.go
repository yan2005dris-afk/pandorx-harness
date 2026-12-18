package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func taskCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Manage PDD tasks and subtasks in the project SQLite board",
	}
	cmd.AddCommand(
		taskCreateCommand(),
		taskListCommand(),
		taskShowCommand(),
		taskSubtaskCommand(),
		taskImportPDDCommand(),
		taskExportPDDCommand(),
	)
	return cmd
}

func taskCreateCommand() *cobra.Command {
	var workspace, slug, title, status string
	var expectedRevision int64
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create or update a parent PDD task in SQLite",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			task := board.Task{
				Slug:   slug,
				Title:  title,
				Status: board.TaskStatus(status),
			}
			if cmd.Flags().Changed("expected-revision") {
				task.ExpectedRevision = &expectedRevision
			}
			task, err = pddsqlite.NewBoardStoreSQLite(db).UpsertTask(cmd.Context(), task)
			if err != nil {
				return reportTaskError(cmd, asJSON, err)
			}
			if asJSON {
				return writeJSON(cmd, task)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s [%s] %s (revision %d)\n", task.Slug, task.Status, task.Title, task.Revision)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&slug, "slug", "", "task slug (required)")
	cmd.Flags().StringVar(&title, "title", "", "task title")
	cmd.Flags().StringVar(&status, "status", string(board.TaskStatusPlan), "task status: plan, progress, review, done")
	cmd.Flags().Int64Var(&expectedRevision, "expected-revision", 0, "revision read before updating an existing task")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit task as JSON")
	return cmd
}

func taskListCommand() *cobra.Command {
	var workspace, status string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List PDD tasks stored in SQLite",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			tasks, err := pddsqlite.NewBoardStoreSQLite(db).ListTasks(cmd.Context(), board.TaskStatus(status))
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, map[string]any{"count": len(tasks), "tasks": tasks})
			}
			for _, t := range tasks {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%-10s %s — %s\n", t.Status, t.Slug, t.Title); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&status, "status", "", "filter by status: plan, progress, review, done")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit tasks as JSON")
	return cmd
}

func taskShowCommand() *cobra.Command {
	var workspace, dbPath string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <slug>",
		Short: "Show a PDD task and its subtasks",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			var db *sqlite.DB
			if dbPath == "" {
				db, err = openRecordProject(ws.Dir)
				if err != nil {
					return err
				}
			} else {
				// --db may point at a database this binary did not create:
				// open it strictly read-only and refuse a mismatched schema
				// instead of running the workspace migration on it.
				db, err = sqlite.OpenReadOnly(dbPath)
				if err != nil {
					return err
				}
				version, verr := db.SchemaVersion(cmd.Context(), sqlite.ScopeWorkspace)
				if verr != nil {
					db.Close()
					return fmt.Errorf("task show: read workspace schema version of %s: %w", dbPath, verr)
				}
				if version != sqlite.WorkspaceSchemaVersion() {
					db.Close()
					return fmt.Errorf("task show: %s is at workspace schema version %d, want %d; refusing to migrate a foreign database (use a matching pandorx binary or migrate it explicitly)", dbPath, version, sqlite.WorkspaceSchemaVersion())
				}
			}
			defer db.Close()

			task, err := pddsqlite.NewBoardStoreSQLite(db).GetTaskBySlug(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, task)
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s [%s] %s (revision %d)\n", task.Slug, task.Status, task.Title, task.Revision); err != nil {
				return err
			}
			if task.LineageID != "" || task.ChatSessionID != "" || task.ReviewVerdict != "" {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  lineage: %s  chat: %s  verdict: %s\n", task.LineageID, task.ChatSessionID, task.ReviewVerdict); err != nil {
					return err
				}
			}
			if approval, ok, err := latestApproval(cmd.Context(), pddsqlite.NewApprovalStoreSQLite(db), task.Slug); err != nil {
				return err
			} else if ok {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  approval: %s [%s] %s %s task-revision=%d key=%s\n",
					approval.ID, approval.State, approval.Decision, approval.Proposal, approval.TaskRevision, approval.IdempotencyKey); err != nil {
					return err
				}
			}
			if runs, err := projectsqlite.NewExecutionRunRepositorySQLite(db.DB).ListByTask(cmd.Context(), task.Slug); err != nil {
				return err
			} else if len(runs) > 0 {
				latest := runs[0]
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  run: %s [%s] job=%s revision=%d\n",
					latest.ID, latest.State, latest.References.JobID, latest.Task.Revision); err != nil {
					return err
				}
			}
			for _, sub := range task.Subtasks {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "  %d. [%s] %s (%s)\n", sub.Seq, sub.Status, sub.Title, sub.Role); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&dbPath, "db", "", "path to an existing project SQLite database (opened read-only)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit task as JSON")
	return cmd
}

func taskSubtaskCommand() *cobra.Command {
	var workspace, slug, title, role, status, evidence string
	var seq int
	var expectedRevision int64
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "subtask",
		Short: "Create or update a subtask under a parent task",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			repo := pddsqlite.NewBoardStoreSQLite(db)
			task, err := repo.GetTaskBySlug(cmd.Context(), slug)
			if err != nil {
				return err
			}
			sub := board.Subtask{
				TaskID:   task.ID,
				Seq:      seq,
				Title:    title,
				Role:     role,
				Status:   board.SubtaskStatus(status),
				Evidence: evidence,
			}
			if cmd.Flags().Changed("expected-revision") {
				sub.ExpectedRevision = &expectedRevision
			}
			sub, err = repo.UpsertSubtask(cmd.Context(), sub)
			if err != nil {
				return reportTaskError(cmd, asJSON, err)
			}
			if asJSON {
				return writeJSON(cmd, sub)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s [%s] %s\n", sub.ID, sub.Status, sub.Title)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&slug, "slug", "", "parent task slug (required)")
	cmd.Flags().IntVar(&seq, "seq", 1, "subtask sequence number")
	cmd.Flags().StringVar(&title, "title", "", "subtask title (required)")
	cmd.Flags().StringVar(&role, "role", "implementer", "role responsible for the subtask")
	cmd.Flags().StringVar(&status, "status", string(board.SubtaskStatusPending), "status: pending, in_progress, done, failed, skipped")
	cmd.Flags().StringVar(&evidence, "evidence", "", "optional execution evidence")
	cmd.Flags().Int64Var(&expectedRevision, "expected-revision", 0, "parent task revision (required to update an existing subtask)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit subtask as JSON")
	return cmd
}

func taskImportPDDCommand() *cobra.Command {
	var workspace string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "import-pdd",
		Short: "Import existing pdd/plan|progress|review|archive/*.md files into SQLite",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			res, err := board.ImportPDDMarkdown(cmd.Context(), pddsqlite.NewBoardStoreSQLite(db), ws.Dir)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, res)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Imported %d PDD tasks into SQLite\n", res.Imported)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit import summary as JSON")
	return cmd
}

func taskExportPDDCommand() *cobra.Command {
	var workspace, slug string
	var expectedRevision int64
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "export-pdd",
		Short: "Export SQLite PDD tasks to their living pdd/<column>/<slug>.md document",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()

			var expected *int64
			if cmd.Flags().Changed("expected-revision") {
				if slug == "" {
					return fmt.Errorf("export-pdd: --expected-revision requires --slug")
				}
				expected = &expectedRevision
			}
			res, err := board.ExportPDDMarkdown(cmd.Context(), pddsqlite.NewBoardStoreSQLite(db), ws.Dir, slug, expected)
			if err != nil {
				return reportTaskError(cmd, asJSON, err)
			}
			if asJSON {
				return writeJSON(cmd, res)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Exported %d PDD tasks to Markdown\n", res.Exported)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&slug, "slug", "", "optional task slug to export (defaults to all tasks)")
	cmd.Flags().Int64Var(&expectedRevision, "expected-revision", 0, "markdown revision (requires --slug)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit export summary as JSON")
	return cmd
}

type ExitConflict struct{}

func (ExitConflict) Error() string { return "revision conflict" }

// reportTaskError emits the stable revision_conflict JSON payload (ADR 0033
// D4) when the command runs with --json, and returns the original error
// otherwise.
func reportTaskError(cmd *cobra.Command, asJSON bool, err error) error {
	var conflict *pdddomain.RevisionConflictError
	if !asJSON || !errors.As(err, &conflict) {
		return err
	}
	payload := map[string]any{"code": conflict.Code(), "slug": conflict.Slug, "representation": conflict.Representation,
		"expected_revision": conflict.Expected, "actual_revision": conflict.Actual, "error": conflict.Error()}
	if writeErr := writeJSON(cmd, payload); writeErr != nil {
		return writeErr
	}
	return ExitConflict{}
}
