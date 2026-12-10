package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/plan_scaffold"
)

// newPlanCmd constructs the `pandorx plan` command group.
func newPlanCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Manage and validate PDD implementation plans",
	}

	cmd.AddCommand(newPlanValidateCmd())
	cmd.AddCommand(newPlanScaffoldCmd())
	return cmd
}

// newPlanValidateCmd constructs the `pandorx plan validate <path>` command.
func newPlanValidateCmd() *cobra.Command {
	var strict bool

	cmd := &cobra.Command{
		Use:   "validate <path>",
		Short: "Validate that a plan.md file contains all 7 canonical PDD sections",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			planPath := args[0]
			validate := orchestration.ValidatePlan
			if strict {
				validate = orchestration.ValidatePlanStrict
			}
			if err := validate(planPath); err != nil {
				return fmt.Errorf("plan validation failed: %w", err)
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Plan %s satisfies canonical PDD structure (7 sections present and ordered).\n", planPath)
			return nil
		},
	}

	cmd.Flags().BoolVar(&strict, "strict", false, "enforce strict canonical validation (require sizing lines)")
	return cmd
}

// newPlanScaffoldCmd constructs the `pandorx plan scaffold` command.
// It scaffolds pdd/tasks/<slug>.md and pdd/plan/<slug>.md from a
// compact structured JSON input (file or stdin) or CLI flags.
func newPlanScaffoldCmd() *cobra.Command {
	var slug, title, description, size, deliveryStrategy, fromJSON, root string

	cmd := &cobra.Command{
		Use:   "scaffold",
		Short: "Scaffold PDD task and plan files deterministically from structured input",
		Long: `Generates pdd/tasks/<slug>.md and pdd/plan/<slug>.md with the
7 canonical PDD sections, validates them with the strict validator.

Input is provided as JSON via --from-json <file|-> (file path or stdin
when "-") or via flags. JSON schema matches plan_scaffold.ScaffoldInput.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			effectiveSlug := strings.TrimSpace(slug)
			if effectiveSlug == "" && len(args) == 1 {
				effectiveSlug = strings.TrimSpace(args[0])
			}

			var input plan_scaffold.ScaffoldInput

			if strings.TrimSpace(fromJSON) != "" {
				data, err := readJSONInput(cmd, fromJSON)
				if err != nil {
					return fmt.Errorf("read --from-json: %w", err)
				}
				if len(strings.TrimSpace(string(data))) == 0 {
					return fmt.Errorf("plan scaffold: empty input from --from-json=%q", fromJSON)
				}
				if err := json.Unmarshal(data, &input); err != nil {
					return fmt.Errorf("plan scaffold: decode JSON input: %w", err)
				}
				// Flags override JSON when explicitly provided.
				if effectiveSlug != "" {
					input.Slug = effectiveSlug
				}
				if strings.TrimSpace(title) != "" {
					input.Title = title
				}
				if strings.TrimSpace(description) != "" {
					input.Description = description
				}
				if strings.TrimSpace(size) != "" {
					input.Size = size
				}
				if strings.TrimSpace(deliveryStrategy) != "" {
					input.DeliveryStrategy = deliveryStrategy
				}
			} else {
				if effectiveSlug == "" {
					return fmt.Errorf("plan scaffold: --slug is required (or provide --from-json)")
				}
				input = plan_scaffold.ScaffoldInput{
					Slug:             effectiveSlug,
					Title:            title,
					Description:      description,
					Size:             size,
					DeliveryStrategy: deliveryStrategy,
				}
				// Provide a minimal spec so flag-only invocation can still
				// produce a valid strict plan when specs are omitted.
				if len(input.Specs) == 0 {
					input.Specs = []plan_scaffold.SpecDef{
						{Title: title, Description: description},
					}
					if strings.TrimSpace(title) == "" {
						return fmt.Errorf("plan scaffold: --title is required when --from-json is not provided")
					}
				}
			}
			if strings.TrimSpace(input.Slug) == "" {
				input.Slug = effectiveSlug
			}
			rootDir := strings.TrimSpace(root)
			if rootDir == "" {
				rootDir = "."
			}
			svc := plan_scaffold.NewService(rootDir)
			result, err := svc.Scaffold(input)
			if err != nil {
				return fmt.Errorf("plan scaffold failed: %w", err)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Created %s\n", result.TaskPath)
			fmt.Fprintf(out, "Created %s\n", result.PlanPath)
			return nil
		},
	}

	cmd.Flags().StringVar(&slug, "slug", "", "work item slug")
	cmd.Flags().StringVar(&title, "title", "", "work item title")
	cmd.Flags().StringVar(&description, "description", "", "description/scope")
	cmd.Flags().StringVar(&size, "size", "", "task size: S, M, L, or XL")
	cmd.Flags().StringVar(&deliveryStrategy, "delivery-strategy", "", "delivery strategy (e.g. 'Single Pull Request a develop.')")
	cmd.Flags().StringVar(&fromJSON, "from-json", "", "JSON input file, or '-' to read from stdin")
	cmd.Flags().StringVar(&root, "root", ".", "repository root (default: current directory)")
	return cmd
}

func readJSONInput(cmd *cobra.Command, fromJSON string) ([]byte, error) {
	if fromJSON == "-" {
		return io.ReadAll(cmd.InOrStdin())
	}
	return os.ReadFile(fromJSON)
}
