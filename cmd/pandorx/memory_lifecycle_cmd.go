package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newMemoryReviewCmd() *cobra.Command {
	var workspace string
	var pending, migrated bool
	var version int
	cmd := &cobra.Command{
		Use:   "review",
		Short: "Review proposed and migration-marked project memories",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			versionSet := cmd.Flags().Changed("version")
			if pending == migrated {
				return fmt.Errorf("memory review: select exactly one of --pending or --migrated")
			}
			if versionSet && !migrated {
				return fmt.Errorf("memory review: --version requires --migrated")
			}
			if versionSet && version <= 0 {
				return fmt.Errorf("memory review: version must be positive")
			}
			db, service, err := openMemoryLifecycleService(workspace)
			if err != nil {
				return err
			}
			defer db.Close()
			if pending {
				result, err := service.ReviewPending(cmd.Context())
				if err != nil {
					return err
				}
				return writeJSON(cmd, struct {
					Memories []project.Decision `json:"memories"`
					Count    int                `json:"count"`
				}{result, len(result)})
			}
			if !versionSet {
				version = 0
			}
			result, err := service.ReviewMigrated(cmd.Context(), version)
			if err != nil {
				return err
			}
			return writeJSON(cmd, struct {
				Memories []knowledge.MigratedReview `json:"memories"`
				Count    int                        `json:"count"`
			}{result, len(result)})
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().BoolVar(&pending, "pending", false, "list proposed memories awaiting confirmation")
	cmd.Flags().BoolVar(&migrated, "migrated", false, "list legacy memories awaiting reclassification")
	cmd.Flags().IntVar(&version, "version", 0, "filter migrated review rows by migration version")
	return cmd
}

func newMemoryLifecycleCommands() []*cobra.Command {
	return newMemoryLifecycleCommandsWithTTY(terminalStreamsConnected)
}

func newMemoryLifecycleCommandsWithTTY(isTTY func(io.Reader, io.Writer) bool) []*cobra.Command {
	return []*cobra.Command{
		newMemoryTransitionCmdWithTTY("confirm", "Approve a proposed project memory", false, isTTY),
		newMemoryTransitionCmdWithTTY("discard", "Reject a project memory", true, isTTY),
		newMemoryTransitionCmdWithTTY("deprecate", "Deprecate a project memory", true, isTTY),
		newMemorySupersedeCmdWithTTY(isTTY),
		newMemoryReclassifyCmdWithTTY(isTTY),
	}
}

func newMemoryTransitionCmdWithTTY(action, short string, needsReason bool, isTTY func(io.Reader, io.Writer) bool) *cobra.Command {
	var workspace, reason string
	cmd := &cobra.Command{
		Use:   action + " <id>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if needsReason && strings.TrimSpace(reason) == "" {
				return fmt.Errorf("memory %s: --reason is required", action)
			}
			if err := confirmMemoryMutation(cmd, action, isTTY); err != nil {
				return err
			}
			db, service, err := openMemoryLifecycleService(workspace)
			if err != nil {
				return err
			}
			defer db.Close()
			result, err := service.Transition(cmd.Context(), args[0], action, reason)
			if err != nil {
				return err
			}
			if _, mirrorErr := regenerateMemoryViewsForWorkspace(cmd.Context(), workspace, db); mirrorErr != nil {
				reportMemoryViewFailure(cmd.ErrOrStderr(), mirrorErr)
			}
			return writeJSON(cmd, result)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	if needsReason {
		cmd.Flags().StringVar(&reason, "reason", "", "why this lifecycle transition is being made")
	}
	return cmd
}

func newMemoryReclassifyCmdWithTTY(isTTY func(io.Reader, io.Writer) bool) *cobra.Command {
	var workspace, category, reason string
	var confirm bool
	cmd := &cobra.Command{
		Use:   "reclassify <id>",
		Short: "Resolve a memory category review",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(category) == "" || strings.TrimSpace(reason) == "" {
				return fmt.Errorf("memory reclassify: --category and --reason are required")
			}
			if err := confirmMemoryMutation(cmd, "reclassify", isTTY); err != nil {
				return err
			}
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()
			reviewer, err := memoryReviewerIdentity(ws.Dir)
			if err != nil {
				return err
			}
			service := knowledge.NewLifecycleService(projectsqlite.NewProjectRepositorySQLite(db))
			updated, previous, err := service.Reclassify(cmd.Context(), args[0], project.Category(knowledge.NormalizeProjectCategory(category)), reason, reviewer, confirm)
			if err != nil {
				return err
			}
			if _, mirrorErr := regenerateProjectMemoryViews(cmd.Context(), ws.Dir, db); mirrorErr != nil {
				reportMemoryViewFailure(cmd.ErrOrStderr(), mirrorErr)
			}
			return writeJSON(cmd, struct {
				Decision         *project.Decision `json:"decision"`
				PreviousCategory project.Category  `json:"previous_category"`
				NewCategory      project.Category  `json:"new_category"`
				ReviewedBy       string            `json:"reviewed_by"`
				ReviewedAt       *time.Time        `json:"reviewed_at"`
			}{updated, previous, updated.Category, updated.ReviewedBy, updated.ReviewedAt})
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&category, "category", "", "new canonical memory category")
	cmd.Flags().StringVar(&reason, "reason", "", "why the memory is being reclassified")
	cmd.Flags().BoolVar(&confirm, "confirm", false, "also approve the memory for automatic recall")
	return cmd
}

func newMemorySupersedeCmdWithTTY(isTTY func(io.Reader, io.Writer) bool) *cobra.Command {
	var workspace, reason, replacementPath string
	cmd := &cobra.Command{
		Use:   "supersede <id>",
		Short: "Replace a memory with a linked version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(reason) == "" || strings.TrimSpace(replacementPath) == "" {
				return fmt.Errorf("memory supersede: --reason and --replacement-json are required")
			}
			if err := confirmMemoryMutation(cmd, "supersede", isTTY); err != nil {
				return err
			}
			data, err := os.ReadFile(replacementPath)
			if err != nil {
				return fmt.Errorf("memory supersede: read replacement JSON: %w", err)
			}
			var replacement knowledge.RememberProjectInput
			if err := json.Unmarshal(data, &replacement); err != nil {
				return fmt.Errorf("memory supersede: replacement JSON: %w", err)
			}
			if replacement.Provenance == project.MemoryProvenanceHumanConfirmed {
				return fmt.Errorf("memory supersede: replacement cannot assert human_confirmed; confirm it separately")
			}
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			db, err := openRecordProject(ws.Dir)
			if err != nil {
				return err
			}
			defer db.Close()
			service := knowledge.NewLifecycleService(projectsqlite.NewProjectRepositorySQLite(db))
			result, err := service.Supersede(cmd.Context(), args[0], knowledge.SupersedeInput{Reason: reason, Replacement: replacement})
			if err != nil {
				return err
			}
			if _, mirrorErr := regenerateProjectMemoryViews(cmd.Context(), ws.Dir, db); mirrorErr != nil {
				reportMemoryViewFailure(cmd.ErrOrStderr(), mirrorErr)
			}
			return writeJSON(cmd, result)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&reason, "reason", "", "why the old memory is being replaced")
	cmd.Flags().StringVar(&replacementPath, "replacement-json", "", "JSON file containing the replacement memory declaration")
	return cmd
}

func openMemoryLifecycleService(workspace string) (*platsqlite.DB, *knowledge.LifecycleService, error) {
	ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
	if err != nil {
		return nil, nil, err
	}
	db, err := openRecordProject(ws.Dir)
	if err != nil {
		return nil, nil, err
	}
	return db, knowledge.NewLifecycleService(projectsqlite.NewProjectRepositorySQLite(db)), nil
}

func regenerateMemoryViewsForWorkspace(ctx context.Context, workspace string, db *platsqlite.DB) (bool, error) {
	ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
	if err != nil {
		return false, err
	}
	return regenerateProjectMemoryViews(ctx, ws.Dir, db)
}

func confirmMemoryMutation(cmd *cobra.Command, action string, isTTY func(io.Reader, io.Writer) bool) error {
	if !isTTY(cmd.InOrStdin(), cmd.ErrOrStderr()) {
		return fmt.Errorf("memory %s: interactive terminal confirmation is required", action)
	}
	if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "This will %s project memory. Type CONFIRMAR to continue: ", action); err != nil {
		return fmt.Errorf("memory %s: write confirmation prompt: %w", action, err)
	}
	answer, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	if err != nil && err != io.EOF {
		return fmt.Errorf("memory %s: read confirmation: %w", action, err)
	}
	if strings.TrimSpace(answer) != "CONFIRMAR" {
		return fmt.Errorf("memory %s: confirmation was not provided", action)
	}
	return nil
}

func memoryReviewerIdentity(workspace string) (string, error) {
	if output, err := exec.Command("git", "-C", workspace, "config", "user.name").Output(); err == nil {
		if name := strings.TrimSpace(string(output)); name != "" {
			return name, nil
		}
	}
	if user := strings.TrimSpace(os.Getenv("USER")); user != "" {
		return user, nil
	}
	return "", fmt.Errorf("memory reclassify: reviewer identity unavailable; configure git user.name or USER")
}
