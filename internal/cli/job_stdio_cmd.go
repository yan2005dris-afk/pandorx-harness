package cli

import (
	"context"
	"io"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

func init() {
	ipc.DelegationConfigBuilder = func(ctx context.Context, workspace, dbPath string, diagnostics io.Writer) (delegation.DelegationConfig, *runner.BoltSink, func(), error) {
		cmd := &cobra.Command{}
		cmd.SetContext(ctx)
		cmd.SetErr(diagnostics)
		return commandDelegationWithDB(cmd, workspace, dbPath, "pandorx job broker")
	}
}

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
			return ipc.ServeStdioWithDB(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), dir, dbPath, jobs.AnswerSurfaceStdio)
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}
