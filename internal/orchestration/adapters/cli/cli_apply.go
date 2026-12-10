// This file (apply.go) owns the `pandorx apply` command, which publishes
// the skills of the chosen roles into the agents the person chose.
package cli

import (
	"encoding/json"
	"fmt"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agentshost "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"

	"github.com/spf13/cobra"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// NewApplyCmd returns the cobra command for `pandorx apply`.
//
// The command reads what the setup recorded —the agents the person chose
// and the skills that go with them— and writes it where the agents read
// it. It writes nothing of its own: the choice is the input, and the
// manifest of the agents is the record of what came out.
func NewApplyCmd() *cobra.Command {
	var dryRun, revert, verify bool
	var presetName string
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Publish the skills of the chosen roles into the chosen agents",
		Long: "Publishes the skills of the chosen roles into the agents the person chose:\n" +
			"the body of every skill in the shared canonical layer, and in each agent the\n" +
			"reference its runtime supports. What is published is recorded in the manifest\n" +
			"of the agents, and only what the manifest records is undone.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var preset governance.CapabilityPreset
			if cmd.Flags().Changed("preset") {
				if revert || verify {
					return fmt.Errorf("--preset can only be used when publishing")
				}
				var err error
				preset, err = governance.ParseCapabilityPreset(presetName)
				if err != nil {
					return err
				}
			}
			service := apply_skills.NewService(
				agentsfs.NewManifestStoreFS(),
				orchsqlite.NewGlobalCatalogReader(""),
				agentshost.NewEnvironmentHost(),
				agents.Registry(),
			)

			// The project of the publication is the resolved workspace:
			// the file of the project travels with the repository, and it
			// is written in the project the person works in.
			workspace, err := resolveWorkspace("")
			if err != nil {
				return err
			}
			request := apply_skills.Request{
				DryRun:     dryRun,
				Preset:     preset,
				Scopes:     []apply_skills.Scope{apply_skills.ScopeMachine, apply_skills.ScopeProject},
				ProjectDir: workspace.Dir,
			}

			if verify {
				verification, err := service.Verify(cmd.Context())
				if err != nil {
					return err
				}
				if err := writeApplyVerification(cmd, verification); err != nil {
					return err
				}
				if len(verification.Problems) > 0 {
					return fmt.Errorf("the machine is not in the state the manifest describes: %d problems", len(verification.Problems))
				}
				return nil
			}

			var report *apply_skills.Report
			if revert {
				report, err = service.Revert(cmd.Context(), request)
			} else {
				report, err = service.Apply(cmd.Context(), request)
			}
			if err != nil {
				return err
			}
			return writeApplyReport(cmd, report)
		},
	}
	cmd.Flags().StringVar(&presetName, "preset", "", "select recommended, minimal, frontend-ui, backend-db, or full")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be published without writing anything")
	cmd.Flags().BoolVar(&revert, "revert", false, "remove what pandorx published")
	cmd.Flags().BoolVar(&verify, "verify", false, "check that what the manifest says is published is really there")
	return cmd
}

// writeApplyReport prints the report of the apply as JSON.
//
// The report is the answer to the two questions the person has: what was
// published and what was left alone. JSON keeps it readable by a machine
// as well.
func writeApplyReport(cmd *cobra.Command, report *apply_skills.Report) error {
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
	return err
}

// writeApplyVerification prints the result of the verification as JSON.
func writeApplyVerification(cmd *cobra.Command, verification *apply_skills.Verification) error {
	payload, err := json.MarshalIndent(verification, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(payload))
	return err
}
