package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// projectNativeOverflowStore is the store of the project's native overflow decision.
func projectNativeOverflowStore(workspace string) *govfs.DelegationPolicyStoreFS {
	return govfs.NewDelegationPolicyStoreFS(govfs.ProjectNativeOverflowPolicyPath(workspace))
}

// newNativeOverflowCmd returns `pandorx delegation native-overflow`: whether a
// background delegation that finds every external worker busy runs as the
// caller's native subagent instead of waiting in the queue.
func newNativeOverflowCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "native-overflow",
		Short: "Authorize native subagents when the external workers are saturated",
	}
	decide := func(use, short string, allowed bool) *cobra.Command {
		var reason string
		cmd := &cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if err := requireParentOrchestrator("delegation native-overflow " + use); err != nil {
					return err
				}
				if strings.TrimSpace(reason) == "" {
					return errors.New("native-overflow: --reason is required")
				}
				store := projectNativeOverflowStore(".")
				if err := store.Save(governance.DelegationPolicy{Allowed: allowed, Reason: strings.TrimSpace(reason), Source: "pandorx delegation native-overflow"}); err != nil {
					return err
				}
				return writeJSON(cmd, map[string]any{"allowed": allowed, "path": store.Path()})
			},
		}
		cmd.Flags().StringVar(&reason, "reason", "", "why (required)")
		return cmd
	}
	status := &cobra.Command{
		Use: "status", Short: "Show the native overflow decision of the project", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store := projectNativeOverflowStore(".")
			policy, err := store.Load()
			if err != nil {
				return err
			}
			path, _ := filepath.Abs(store.Path())
			out := map[string]any{"allowed": false, "path": path}
			if policy != nil {
				out["allowed"], out["reason"] = policy.Allowed, policy.Reason
			}
			return writeJSON(cmd, out)
		},
	}
	c.AddCommand(
		decide("allow", "Divert saturated background delegations to native subagents", true),
		decide("revoke", "Keep saturated delegations in the queue", false),
		status,
	)
	return c
}
