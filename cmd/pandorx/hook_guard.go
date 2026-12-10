package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/apply_hooks"
)

// newHookGuardCmd returns the lightweight CLI entry point that runs compiled
// Go guard logic from shell-based Git hooks or agent lifecycle hooks.
//
// Usage:
//
//	pandorx hook-guard pre-push
//	pandorx hook-guard commit-msg --file=<path>
//	pandorx hook-guard pre-tool --cmd=<command>
func newHookGuardCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook-guard",
		Short: "Run deterministic hook guards from compiled Go logic",
		Long: `Run the same checks as the shell-based Git and agent hooks, but from
compiled Go code. This avoids duplicating validation logic in shell scripts
and ensures the guard logic is tested and consistent.

Subcommands:
  pre-push     Run branch, sync and CI guards before a push.
  commit-msg   Validate that a commit message contains a Risk: line.
  pre-tool     Check whether a command matches a dangerous pattern.`,
	}

	cmd.AddCommand(
		newHookGuardPrePushCmd(),
		newHookGuardCommitMsgCmd(),
		newHookGuardPreToolCmd(),
	)
	return cmd
}

func newHookGuardPrePushCmd() *cobra.Command {
	workspace := ""
	cmd := &cobra.Command{
		Use:   "pre-push",
		Short: "Run branch, sync and CI guards before a push",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			ws := workspace
			if ws == "" {
				var err error
				ws, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("cannot determine working directory: %w", err)
				}
			}
			svc := apply_hooks.NewService()
			if err := svc.GuardPrePush(ws); err != nil {
				fmt.Fprintln(os.Stderr, "ERROR:", err)
				os.Exit(1)
			}
			fmt.Println("✓ All pre-push guards passed.")
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "Workspace root (default: current directory)")
	return cmd
}

func newHookGuardCommitMsgCmd() *cobra.Command {
	file := ""
	cmd := &cobra.Command{
		Use:   "commit-msg",
		Short: "Validate that a commit message contains a Risk: line",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if file == "" {
				return fmt.Errorf("--file is required")
			}
			svc := apply_hooks.NewService()
			if err := svc.GuardCommitMsg(file); err != nil {
				fmt.Fprintln(os.Stderr, "ERROR:", err)
				os.Exit(1)
			}
			fmt.Println("✓ Commit message passes Risk: validation.")
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "Path to the commit message file (required)")
	return cmd
}

func newHookGuardPreToolCmd() *cobra.Command {
	command := ""
	cmd := &cobra.Command{
		Use:   "pre-tool",
		Short: "Check whether a command matches a dangerous pattern",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if command == "" {
				return fmt.Errorf("--cmd is required")
			}
			svc := apply_hooks.NewService()
			if err := svc.GuardPreTool(command); err != nil {
				fmt.Fprintln(os.Stderr, "BLOCKED:", err)
				os.Exit(1)
			}
			fmt.Println("✓ Command is safe.")
			return nil
		},
	}
	cmd.Flags().StringVar(&command, "cmd", "", "The command string to check (required)")
	return cmd
}
