// Package cli hosts the orchestration context's cobra inbound
// adapters. This file (lineage.go) owns the `lineage show`, `lineage list`
// and `lineage review` subcommands.
package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/show_lineage"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/telemetry"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// NewLineageCmd returns the cobra command for `pandorx lineage ...`,
// which exposes `show <id>`, `list` and `review <id>`.
func NewLineageCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "lineage", Short: "Inspect stored lineages and re-run their review"}
	cmd.AddCommand(newLineageShowCmd(), newLineageListCmd(), newLineageReviewCmd())
	return cmd
}

func newLineageShowCmd() *cobra.Command {
	var dbPath, outputStep, format string
	cmd := &cobra.Command{
		Use:   "show <id>",
		Short: "Show a stored lineage",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if dbPath == "" {
				return fmt.Errorf("storage: path is required")
			}
			db, err := platsqlite.Open(dbPath)
			if err != nil {
				return err
			}
			defer db.Close()
			store := orchsqlite.NewLineageStoreSQLite(db)
			// A bounded payload is hydrated from its references, so
			// `--output` prints the whole output the run sealed, not the
			// stored preview (ADR 0047 D5).
			if root := orchsqlite.ContextManifestRoot(dbPath); root != "" {
				artifacts, err := storage.NewArtifactStore(root, orchsqlite.LineageArtifactOwner)
				if err != nil {
					return err
				}
				store.WithArtifacts(artifacts)
			}
			res, err := show_lineage.NewService().Run(context.Background(), show_lineage.Request{
				LineageID: args[0], Sink: store,
			})
			if err != nil {
				return err
			}
			if res.Lineage == nil {
				return fmt.Errorf("lineage %q not found", args[0])
			}
			l := res.Lineage
			// The flag was passed explicitly, so an empty value is a step
			// name that does not exist, not a request for the summary. The
			// sibling flag --db refuses its empty value the same way.
			if cmd.Flags().Changed("output") {
				// The prompt of a step points at the output of another
				// step instead of carrying it, so this is how the agent
				// that received the reference reads it.
				for _, step := range l.StepsList() {
					if step.StepID == outputStep {
						fmt.Fprintln(cmd.OutOrStdout(), step.Output)
						return nil
					}
				}
				return fmt.Errorf("lineage %q has no step %q", l.ID, outputStep)
			}
			switch strings.ToLower(strings.TrimSpace(format)) {
			case "", "plain":
			case "otlp":
				raw, err := telemetry.ExportLineageOTLPJSON(l)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), string(raw))
				return nil
			default:
				return fmt.Errorf("lineage show: unsupported format %q (valid: plain, otlp)", format)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "id: %s\n", l.ID)
			fmt.Fprintf(cmd.OutOrStdout(), "flow: %s\n", l.FlowName)
			if pin, ok := l.PinnedTemplate(); ok {
				fmt.Fprintf(cmd.OutOrStdout(), "flow_schema: %s\n", pin.Schema)
				fmt.Fprintf(cmd.OutOrStdout(), "flow_version: %s\n", pin.Version)
				fmt.Fprintf(cmd.OutOrStdout(), "flow_hash: %s\n", pin.Hash)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "task: %s\n", l.Task)
			fmt.Fprintf(cmd.OutOrStdout(), "state: %s\n", l.State)
			fmt.Fprintf(cmd.OutOrStdout(), "status: %s\n", l.Status)
			fmt.Fprintf(cmd.OutOrStdout(), "steps: %d\n", len(l.StepsList()))
			fmt.Fprintf(cmd.OutOrStdout(), "lens_results: %d\n", len(l.LensResultsList()))
			fmt.Fprintf(cmd.OutOrStdout(), "correction_attempts: %d\n", l.CorrectionAttempts)
			fmt.Fprintf(cmd.OutOrStdout(), "changed_lines: %d\n", l.CorrectionChangedLines)
			fmt.Fprintf(cmd.OutOrStdout(), "execution: %s\n",
				sdomain.NewExecutionReport(l.ExecutionBudgetInForce(), l.ExecutionUsage()).Text())
			return nil
		},
	}
	cmd.Flags().StringVar(&dbPath, "db", defaultDBPath(), "path to the bbolt lineage database")
	cmd.Flags().StringVar(&outputStep, "output", "", "print the output of this step instead of the summary of the lineage")
	cmd.Flags().StringVar(&format, "format", "", "output format (plain or otlp)")
	return cmd
}

func newLineageListCmd() *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every stored lineage id",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if dbPath == "" {
				return fmt.Errorf("storage: path is required")
			}
			db, err := platsqlite.Open(dbPath)
			if err != nil {
				return err
			}
			defer db.Close()
			ids, err := orchsqlite.NewLineageStoreSQLite(db).List(context.Background())
			if err != nil {
				return err
			}
			for _, id := range ids {
				fmt.Fprintln(cmd.OutOrStdout(), id)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dbPath, "db", defaultDBPath(), "path to the bbolt lineage database")
	return cmd
}

// newLineageReviewCmd returns the cobra command for `pandorx lineage review
// <id>`, which runs the review lenses over the work a stored lineage already
// carries.
//
// The command exists for the work whose reviewer failed: the implementer is
// done and its work is in the lineage, so the review runs again alone and
// nothing else does.
func newLineageReviewCmd() *cobra.Command {
	var dbPath, providerName string
	var events bool
	cmd := &cobra.Command{
		Use:   "review <id>",
		Short: "Re-run the review lenses over a stored lineage",
		Long: `review runs the review lenses over the work a stored lineage already
carries, without running the orchestrator and without running the implementer
again. It is the way to review a work whose reviewer failed.

The lineage keeps its steps: the review appends one step per lens and one
consolidated result, and the verdict is the one the engine takes after every
review.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := run_flow.RequireParentOrchestrator("review rerun"); err != nil {
				return err
			}
			ctx := context.Background()
			sink, err := orchsqlite.Open(dbPath)
			if err != nil {
				return err
			}
			defer sink.Close()

			lineage, err := sink.Load(ctx, args[0])
			if err != nil {
				return err
			}
			if lineage == nil {
				return fmt.Errorf("lineage %q not found", args[0])
			}

			cfg := configService(workspaceOf(dbPath))
			ref, provider, err := resolveReviewer(ctx, cfg, lineage, providerName)
			if err != nil {
				return err
			}

			var eventSink run_flow.EventSink
			if events {
				eventSink = NewEventWriter(cmd.OutOrStdout())
			}

			res, err := run_flow.NewService().ReviewLineage(ctx, run_flow.ReviewLineageRequest{
				Lineage:      lineage,
				Sink:         sink,
				Provider:     provider,
				ProviderRef:  ref,
				WorkspaceDir: workspaceOf(dbPath),
				StorePath:    dbPath,
				Events:       eventSink,
			})
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "lineage_id: %s\n", res.Lineage.ID)
			fmt.Fprintf(out, "terminal_state: %s\n", res.TerminalState)
			fmt.Fprintf(out, "steps_executed: %d\n", res.StepsExecuted)
			total := 0
			for _, lens := range res.Lenses {
				total += lens.Findings
				fmt.Fprintf(out, "lens: %s findings: %d critical: %d major: %d minor: %d info: %d\n",
					lens.Lens, lens.Findings, lens.Critical, lens.Major, lens.Minor, lens.Info)
			}
			fmt.Fprintf(out, "findings_total: %d\n", total)
			if res.NeedsCorrection {
				fmt.Fprintln(out, "The review found something to fix. This command does not correct: the work waits for a human.")
			}
			if res.TerminalState == sdomain.StateApproved {
				if err := res.Receipt.Validate(); err != nil {
					return fmt.Errorf("terminal receipt failed validate: %w", err)
				}
				fmt.Fprintln(out)
				fmt.Fprintf(out, "--- receipt (%s) ---\n", res.Receipt.Schema)
				b, err := marshalReceipt(res.Receipt)
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(b))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dbPath, "db", defaultDBPath(), "path to the lineage database")
	cmd.Flags().StringVar(&providerName, "provider", "", "provider that runs the review (default: the reviewer of the machine, else the one the lineage used)")
	cmd.Flags().BoolVar(&events, "events", false, "stream the progress of the review")
	return cmd
}

// resolveReviewer decides who reviews the lineage again.
//
// The flag wins, and only the flag: a provider the person named is never
// exchanged for another one behind their back. Then the reviewer the machine
// configured for the role, then the reviewer the lineage itself used, because
// the review of a lineage is the review it already had. A machine that never
// configured a reviewer and a lineage that never had one leave the command
// without a reviewer, and it says so: a review nobody asked for is worse
// than no review.
func resolveReviewer(
	ctx context.Context,
	cfg *manage_config.Service,
	lineage *orchestration.Lineage,
	providerName string,
) (orchestration.ProviderRef, run_flow.Provider, error) {
	ref := orchestration.ProviderRef{Name: "reviewer"}
	recorded, hasRecorded := recordedReviewer(lineage)

	var candidates []orchestration.ProviderRef
	switch {
	case providerName != "":
		ref.Provider = providerName
		if hasRecorded && recorded.Provider == providerName {
			// The model the lineage was reviewed with is the model that
			// reviews it again.
			ref.Model = recorded.Model
		}
		candidates = []orchestration.ProviderRef{ref}
	default:
		configured, ok, err := configuredReviewer(ctx, cfg)
		if err != nil {
			// A machine whose reviewer is broken may still have a lineage
			// that knows a reviewer that works.
			if !hasRecorded {
				return ref, nil, err
			}
		} else if ok {
			candidates = append(candidates, configured)
		}
		if hasRecorded {
			candidates = append(candidates, recorded)
		}
		if len(candidates) == 0 {
			return ref, nil, fmt.Errorf(
				"lineage %s has no reviewer to run again: pass --provider=<provider> or configure the reviewer of the machine",
				lineage.ID)
		}
	}

	var lastErr error
	for _, candidate := range candidates {
		if !reviewableProvider(candidate.Provider) {
			lastErr = fmt.Errorf("the provider %q cannot run a review (use one of: %s)",
				candidate.Provider, strings.Join(reviewProviders(), ", "))
			continue
		}
		providers, err := buildProviders(candidate.Provider, cfg)
		if err != nil {
			lastErr = err
			continue
		}
		if len(providers) == 0 {
			lastErr = fmt.Errorf("the provider %q could not be built", candidate.Provider)
			continue
		}
		return candidate, providers[0], nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("the reviewer of the lineage could not be built")
	}
	return ref, nil, lastErr
}

// recordedReviewer returns the provider and the model the last lens step of
// the lineage ran with.
func recordedReviewer(lineage *orchestration.Lineage) (orchestration.ProviderRef, bool) {
	steps := lineage.StepsList()
	for i := len(steps) - 1; i >= 0; i-- {
		step := steps[i]
		if step == nil || step.Kind != orchestration.StepKindLens {
			continue
		}
		return orchestration.ProviderRef{Name: "reviewer", Provider: step.Provider, Model: step.Model}, true
	}
	return orchestration.ProviderRef{}, false
}

// configuredReviewer returns the reviewer the machine configured for the
// role, with the provider that serves the model it chose.
func configuredReviewer(ctx context.Context, cfg *manage_config.Service) (orchestration.ProviderRef, bool, error) {
	if cfg == nil {
		return orchestration.ProviderRef{}, false, nil
	}
	assignments, err := cfg.GetConfiguredRoleAssignments(ctx)
	if err != nil {
		return orchestration.ProviderRef{}, false, err
	}
	if assignments.ReviewerModel == "" {
		return orchestration.ProviderRef{}, false, nil
	}
	catalog, err := cfg.GetCombinedCatalog(ctx)
	if err != nil {
		return orchestration.ProviderRef{}, false, err
	}
	for _, entry := range catalog {
		if entry.ID != assignments.ReviewerModel {
			continue
		}
		return orchestration.ProviderRef{Name: "reviewer", Provider: entry.Provider, Model: entry.ID}, true, nil
	}
	return orchestration.ProviderRef{}, false, fmt.Errorf(
		"the reviewer model %q of the machine is not in the model catalog", assignments.ReviewerModel)
}

// reviewProviders are the providers a review can run with.
//
// buildProviders answers an unknown name with a mock, and a mock approves
// every work it sees. A review nobody asked for is worse than a refusal, so
// the command refuses the names it cannot run.
func reviewProviders() []string {
	return []string{
		"mock",
		governance.ProviderClaude,
		governance.ProviderGemini,
		governance.ProviderMiniMax,
		governance.ProviderMCode,
		governance.ProviderAntigravity,
		governance.ProviderCodex,
		governance.ProviderOpenCode,
		governance.ProviderJunie,
	}
}

// reviewableProvider reports whether this build can run a review with the
// named provider.
func reviewableProvider(name string) bool {
	for _, known := range reviewProviders() {
		if known == name {
			return true
		}
	}
	return false
}
