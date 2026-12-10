package main

import (
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
)

func addPDDItemCommands(parent *cobra.Command) {
	var role string
	list := &cobra.Command{Use: "list", Short: "List PDD work items as JSON", Args: cobra.NoArgs}
	read := &cobra.Command{Use: "read <slug>", Short: "Read a PDD work item as JSON", Args: cobra.ExactArgs(1)}
	next := &cobra.Command{Use: "next --role ROLE", Short: "Claim the next ready work-log ticket for a role", Args: cobra.NoArgs}
	next.Flags().StringVar(&role, "role", "", "role claiming the ticket")
	next.MarkFlagRequired("role")
	for _, cmd := range []*cobra.Command{list, read, next} {
		var workspace string
		cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then cwd)")
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			if cmd == next {
				return claimPDDTicket(cmd, ws.Dir, role)
			}
			store := artifacts.NewStore(artifacts.DefaultRoot(ws.Dir))
			if cmd == read {
				item, err := store.ReadWorkItem(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				return writeJSON(cmd, item)
			}
			items, err := store.ListWorkItems(cmd.Context())
			if err != nil {
				return err
			}
			if items == nil {
				items = []artifacts.WorkItemRef{}
			}
			return writeJSON(cmd, items)
		}
		parent.AddCommand(cmd)
	}
}

func claimPDDTicket(cmd *cobra.Command, workspace, role string) error {
	cfg, closeSink, err := commandDelegationConfig(cmd, workspace, "pandorx pdd next")
	if err != nil {
		return err
	}
	defer closeSink()
	allowed, err := cfg.Authorization.DelegationAllowed(cmd.Context())
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("delegation is not authorized for %s", workspace)
	}
	result, err := orchdelegation.NextTask(cmd.Context(), cfg, role)
	if err != nil {
		return err
	}
	return writeJSON(cmd, result)
}
