package main

import (
	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func newJobStdioCmd() *cobra.Command {
	var workspace string
	cmd := &cobra.Command{
		Use:   "stdio",
		Short: "Subscribe to durable Job events over local STDIO",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job stdio"); err != nil {
				return err
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := ipc.EffectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return ipc.ServeStdioWithDB(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), dir, dbPath, project.AnswerSurfaceStdio)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}
