//go:build linux || darwin

package main

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
)

func newJobBrokerCmd() *cobra.Command {
	var workspace string
	var socketPath string
	cmd := &cobra.Command{
		Use:   "broker",
		Short: "Serve job subscriptions over an explicit local Unix socket",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job broker"); err != nil {
				return err
			}
			if socketPath == "" {
				return errors.New("job broker: --socket is required")
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := ipc.EffectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return ipc.ServeUnixBroker(cmd.Context(), socketPath, dir, dbPath, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&socketPath, "socket", "", "Unix socket path (its parent must be an owned mode-0700 directory)")
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}
