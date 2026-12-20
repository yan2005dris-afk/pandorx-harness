//go:build windows

package main

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
)

func newJobBrokerCmd() *cobra.Command {
	var workspace string
	var pipeName string
	cmd := &cobra.Command{
		Use:   "broker",
		Short: "Serve job subscriptions over an explicit local Windows named pipe",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job broker"); err != nil {
				return err
			}
			if pipeName == "" {
				return errors.New("job broker: --pipe is required")
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := ipc.EffectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return ipc.ServeWindowsBroker(cmd.Context(), pipeName, dir, dbPath, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&pipeName, "pipe", "", `Windows named-pipe endpoint (for example \\.\pipe\pandorx-jobs)`)
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}
