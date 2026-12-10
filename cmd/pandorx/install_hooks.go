package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/apply_hooks"
)

// newInstallHooksCmd returns the command that installs deterministic Git and
// agent lifecycle hooks in the workspace.
func newInstallHooksCmd() *cobra.Command {
	installGit := true
	installAgents := true
	force := false
	workspace := ""

	cmd := &cobra.Command{
		Use:   "install-hooks",
		Short: "Install deterministic Git and agent lifecycle hooks",
		Long: `Install deterministic lifecycle hooks for Git and compatible coding agents.

Git hooks installed:
  .git/hooks/pre-push   — branch guard, sync check, local CI gate
  .git/hooks/commit-msg — Risk: line validation

Agent hooks installed:
  .agents/hooks.json    — Antigravity PreToolUse/PostToolUse hooks
  .codex/hooks.json     — Codex PreToolUse/PostToolUse hooks

If the workspace is not a Git repository, git hooks are skipped with a warning.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws := workspace
			if ws == "" {
				var err error
				ws, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("cannot determine working directory: %w", err)
				}
			}

			svc := apply_hooks.NewService()
			res, err := svc.Install(apply_hooks.Options{
				Workspace:     ws,
				InstallGit:    installGit,
				InstallAgents: installAgents,
				Force:         force,
			})
			if err != nil {
				return err
			}

			fmt.Fprintln(cmd.OutOrStdout(), "Hooks installed:")
			if res.GitHooksInstalled {
				fmt.Fprintln(cmd.OutOrStdout(), "  ✓ Git hooks (pre-push, commit-msg)")
			}
			if res.AgentHooksInstalled {
				fmt.Fprintln(cmd.OutOrStdout(), "  ✓ Agent hooks (.agents/hooks.json, .codex/hooks.json)")
			}
			for _, w := range res.Warnings {
				fmt.Fprintf(cmd.OutOrStdout(), "  ⚠ %s\n", w)
			}

			return nil
		},
	}
	cmd.Flags().BoolVar(&installGit, "git", installGit, "Install Git hooks (pre-push, commit-msg)")
	cmd.Flags().BoolVar(&installAgents, "agents", installAgents, "Install agent lifecycle hooks (.agents/, .codex/)")
	cmd.Flags().BoolVar(&force, "force", force, "Force overwrite existing hooks")
	cmd.Flags().StringVar(&workspace, "workspace", "", "Workspace root (default: current directory)")
	return cmd
}
