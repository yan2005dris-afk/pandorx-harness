package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage pandorx configurations and API keys",
	}

	cmd.AddCommand(newSetKeyCmd())
	cmd.AddCommand(newUnsetKeyCmd())
	cmd.AddCommand(newListModelsCmd())

	return cmd
}

func newSetKeyCmd() *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "set-key <provider> <api_key>",
		Short: "Store an API key for a provider (claude, gemini, openai)",
		Long: "Stores an API key for a provider in the configuration of the machine,\n" +
			"next to the global capability catalog. A credential belongs to the machine:\n" +
			"the key that pays for the tokens is the same in every project.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			provider := args[0]
			key := args[1]

			// The project scope is refused with the reason, not with a
			// silent success: a credential that travels with a repository
			// is a credential that leaks.
			if scope != "" && scope != "machine" {
				return fmt.Errorf("a credential cannot be stored in the scope %q: credentials live in the configuration of the machine (%s)",
					scope, machineConfigHint())
			}

			machine, err := manageconfigfs.NewMachineConfigStoreFS("")
			if err != nil {
				return err
			}
			project := manageconfigfs.NewConfigStoreFS(".")
			svc := manage_config.NewService(machine, project)

			if err := svc.SetAPIKey(context.Background(), provider, key); err != nil {
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "API key stored for provider %q in %s\n", provider, machine.Path())
			return nil
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "machine", "the scope to write in: machine (a credential never lives in a project)")
	return cmd
}

func newUnsetKeyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset-key <provider>",
		Short: "Remove an API key for a provider (claude, gemini, openai, minimax)",
		Long:  "Removes an API key for a provider from the configuration of the machine.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			provider := args[0]
			machine, err := manageconfigfs.NewMachineConfigStoreFS("")
			if err != nil {
				return err
			}
			project := manageconfigfs.NewConfigStoreFS(".")
			svc := manage_config.NewService(machine, project)

			if err := svc.DeleteAPIKey(context.Background(), provider); err != nil {
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "API key removed for provider %q in %s\n", provider, machine.Path())
			return nil
		},
	}
	return cmd
}

// machineConfigHint says where the configuration of the machine lives, for
// the messages that have to point at it.
func machineConfigHint() string {
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return "~/.pandorx/config.json"
	}
	return machine.Path()
}

func newListModelsCmd() *cobra.Command {
	var workspaceDir string
	cmd := &cobra.Command{
		Use:   "list-models",
		Short: "List all supported models, token pricing, and recommended roles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			machine, err := manageconfigfs.NewMachineConfigStoreFS("")
			if err != nil {
				return err
			}
			project := manageconfigfs.NewConfigStoreFS(workspaceDir)
			svc := manage_config.NewService(machine, project)

			// The merged catalog: the models of the project first, then
			// the models of the machine, then the official ones. A model
			// that the setup registered has to show up here, or registering
			// it was pointless.
			models, err := svc.GetCombinedCatalog(context.Background())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "Available Model Catalog:")
			fmt.Fprintln(out, "----------------------------------------------------------------------------------------")
			fmt.Fprintf(out, "%-28s %-10s %-12s %-12s %s\n", "MODEL ID", "PROVIDER", "IN $/M Tok", "OUT $/M Tok", "ROLES")
			fmt.Fprintln(out, "----------------------------------------------------------------------------------------")
			for _, m := range models {
				fmt.Fprintf(out, "%-28s %-10s $%-11.2f $%-11.2f %v\n", m.ID, m.Provider, m.InputCostPerMToken, m.OutputCostPerMToken, m.RecommendedRoles)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspaceDir, "dir", ".", "workspace directory")
	return cmd
}
