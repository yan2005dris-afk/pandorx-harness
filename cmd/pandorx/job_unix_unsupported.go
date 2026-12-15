//go:build !linux && !darwin && !windows

package main

import (
	"errors"

	"github.com/spf13/cobra"
)

func newJobUnixBrokerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "broker",
		Short: "Serve job subscriptions over a local Unix socket",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("job broker is supported only on Linux and macOS")
		},
	}
	cmd.Flags().String("socket", "", "Unix socket path")
	cmd.Flags().String("workspace", "", "project directory")
	return cmd
}
