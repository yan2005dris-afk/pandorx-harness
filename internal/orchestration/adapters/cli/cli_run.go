// Package cli hosts the orchestration context's cobra inbound
// adapters. This file (run.go) owns the `run` subcommand plus the
// provider registry wiring it depends on.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/codex"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/demuxer"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/junie"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/ollama"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/opencode"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/report"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// NewRunCmd returns the cobra command for `pandorx run --flow=<file>
// --task=<description>`. The command opens a SQLite sink, wires the
// provider registry from `--provider`, and dispatches to run_flow.Service.
func NewRunCmd(
	newProjectContext func(*platsqlite.DB) run_flow.ProjectContextProvider,
	newWorkLog func(*platsqlite.DB) run_flow.WorkLogRecorder,
	newContextRetriever func(workspace string, projectDB, knowledgeDB *platsqlite.DB) run_flow.ContextRetriever,
) *cobra.Command {
	var (
		flowPath     string
		task         string
		provider     string
		dbPath       string
		budget       int
		lineageID    string
		planDecision string
		planRevision int
		planFeedback string
		approvalKey  string
		live         bool
		required     []string
	)
	cmd := &cobra.Command{
		Use:   "run --flow=<file> --task=<description>",
		Short: "Execute a flow against providers",
		Long: `run executes the flow defined in --flow against the configured
providers. By default, the in-process mock is selected. Use --provider to
select a flow adapter: claude, gemini, minimax, codex, antigravity, mcode,
opencode, junie, devin, or ollama. The selected provider must have its required
executable, service, or credentials; transport and capability support vary.

When the run completes, the lineage id is printed to stdout and the
terminal receipt is emitted as a pretty-printed JSON object.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Deciding the Planner checkpoint is a parent-orchestrator action,
			// the same way approving a review is: a delegated agent requests
			// changes to its parent instead of deciding its own plan.
			if planDecision != "" {
				if err := run_flow.RequireParentOrchestrator("run --plan-decision"); err != nil {
					return err
				}
			}
			if flowPath == "" {
				return fmt.Errorf("--flow is required")
			}
			if task == "" && lineageID == "" {
				return fmt.Errorf("--task is required")
			}
			spec, err := orchestration.LoadFlowSpec(flowPath)
			if err != nil {
				return err
			}

			sink, err := orchsqlite.Open(dbPath)
			if err != nil {
				return err
			}
			defer sink.Close()

			knowledgeDB, err := platsqlite.Open(storage.KnowledgeDBPath(), platsqlite.ScopeKnowledge)
			if err != nil {
				return fmt.Errorf("open knowledge db: %w", err)
			}
			defer knowledgeDB.Close()

			providers, err := buildProviders(provider, configService(workspaceOf(dbPath)))
			if err != nil {
				return err
			}
			capabilities, err := manage_capabilities.NewService(sink)
			if err != nil {
				return err
			}

			approvals := pddsqlite.NewApprovalStoreSQLite(sink.DB())
			svc := run_flow.NewService().WithApprovalLedger(approvals).
				WithProjector(&refinement.Projector{
					Ledger: approvals, Mirror: pddsqlite.NewBoardStoreSQLite(sink.DB()), WorkspaceDir: workspaceOf(dbPath),
				})
			if newProjectContext != nil {
				svc = svc.WithProjectContext(newProjectContext(sink.DB()))
			}
			if newWorkLog != nil {
				svc = svc.WithWorkLogRecorder(newWorkLog(sink.DB()))
			}
			if newContextRetriever != nil {
				svc = svc.WithContextRetriever(newContextRetriever(workspaceOf(dbPath), sink.DB(), knowledgeDB))
			}
			var liveWriter *demuxer.Demuxer
			if live {
				warnUnsupportedLiveOutput(cmd.ErrOrStderr(), providers)
				liveWriter = demuxer.New(cmd.OutOrStdout())
				defer liveWriter.Flush()
			}

			workspace, err := os.Getwd()
			if err != nil {
				return err
			}
			res, err := svc.Run(cmd.Context(), run_flow.RunFlowRequest{
				WorkspaceDir: workspace,
				FlowSpec:     spec,
				StorePath:    dbPath, Task: task,
				LineageID:             lineageID,
				PlanDecision:          planDecision,
				PlanRevision:          planRevision,
				PlanFeedback:          planFeedback,
				ApprovalKey:           approvalKey,
				Providers:             providers,
				CapabilityResolver:    capabilities,
				Sink:                  sink,
				CorrectionBudgetLines: budget,
				LiveWriter:            liveWriter,
				RequiredCapabilities:  required,
			})
			if err != nil {
				return err
			}

			if res.PlanningQuestion != "" {
				fmt.Fprintln(cmd.OutOrStdout(), res.PlanningQuestion, res.PlanningReason)
				return nil
			}
			if res.PlanningReason != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "Fase de planificación: %s. Diseño para aprobación en %s.\n", res.PlanningReason, res.Lineage.ReviewWorktree)
			}
			if res.Replayed {
				fmt.Printf("lineage_id: %s\n", res.Lineage.ID)
				fmt.Printf("approval_id: %s\n", res.ApprovalID)
				fmt.Println("The decision was already recorded; no work was re-executed.")
				return nil
			}
			fmt.Printf("lineage_id: %s\n", res.Lineage.ID)
			fmt.Printf("steps_executed: %d\n", res.StepsExecuted)
			if res.AwaitingPlanApproval {
				fmt.Printf("state: %s\n", res.TerminalState)
				fmt.Printf("plan_revision: %d\n", res.PlanRevision)
				// S3: Print PlanReview findings when available.
				if res.PlanReview != nil && res.PlanReview.Valid {
					if len(res.PlanReview.Findings) == 0 {
						fmt.Println("Plan review: clean (no findings).")
					} else {
						fmt.Printf("Plan review: %d finding(s):\n", len(res.PlanReview.Findings))
						for i, f := range res.PlanReview.Findings {
							fmt.Printf("  %d. [%s] %s\n     Expected: %s\n", i+1, f.SpecRef, f.MissingScenario, f.ExpectedResult)
						}
					}
				}
				fmt.Println("The Planner checkpoint is awaiting an explicit human decision.")
				writeArtifacts(flowPath, res.Lineage)
				return nil
			}
			fmt.Printf("terminal_state: %s\n", res.TerminalState)
			fmt.Printf("correction_attempts: %d\n", res.Receipt.CorrectionAttempts)
			if res.Receipt.ChangedLines > 0 {
				fmt.Printf("changed_lines: %d\n", res.Receipt.ChangedLines)
			}
			if err := res.Receipt.Validate(); err != nil {
				return fmt.Errorf("terminal receipt failed validate: %w", err)
			}
			fmt.Println()
			fmt.Printf("--- receipt (%s) ---\n", res.Receipt.Schema)
			b, err := marshalReceipt(res.Receipt)
			if err != nil {
				return err
			}
			fmt.Println(string(b))

			writeArtifacts(flowPath, res.Lineage)
			return nil
		},
	}
	cmd.Flags().StringVar(&flowPath, "flow", "", "path to flow YAML")
	cmd.Flags().StringVar(&task, "task", "", "task description for the orchestrator")
	cmd.Flags().StringVar(&provider, "provider", "mock", providerFlagHelpText)
	cmd.Flags().StringVar(&dbPath, "db", defaultDBPath(), "path to the SQLite lineage database")
	cmd.Flags().IntVar(&budget, "budget", 0, "correction budget in changed lines (0 = use default of 200)")
	cmd.Flags().StringVar(&lineageID, "lineage", "", "lineage id to resume")
	cmd.Flags().StringVar(&planDecision, "plan-decision", "", `human plan decision: "approve", "reject", or "request_changes"`)
	cmd.Flags().IntVar(&planRevision, "plan-revision", 0, "revision number of the plan being decided")
	cmd.Flags().StringVar(&planFeedback, "plan-feedback", "", "feedback for the planner when requesting changes")
	cmd.Flags().StringVar(&approvalKey, "approval-key", "", "idempotency key of the plan decision (default: derived from the proposal and decision)")
	cmd.Flags().BoolVar(&live, "live", false, "stream real-time process stdout/stderr from agent subprocess (zero extra LLM calls or token overhead)")
	cmd.Flags().StringArrayVar(&required, "require-capability", nil, "adapter capability every step provider must support (repeatable: "+strings.Join(run_flow.KnownProviderCapabilities(), ", ")+")")
	return cmd
}

// buildProviders returns one Provider per comma-separated name.
//
//	v0.1 supports:
//	- "mock" (default): in-process deterministic mock
//	- "claude": Claude Code via the `claude` CLI
//	- "claude:alias1,alias2": one Claude adapter per flow alias
//	- "antigravity": Antigravity via the `agy` CLI
//	- "antigravity:alias1,alias2": one agy adapter per flow alias
//	- "mock:<alias>": in-process mock under that alias.
//	- bare aliases: mock under that name (dev convenience).
//
// Real adapters for OpenCode, Aider, and Codex land in v0.2.
// providerKey resolves the credential of a provider.
//
// A provider that needs a credential and has none is refused: the message
// says how to store one, because a credential that nobody can find is a
// credential that is not there.
func providerKey(cfg *manage_config.Service, provider string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("the provider %q needs a credential and there is no configuration to read one from", provider)
	}
	key, err := cfg.GetAPIKey(context.Background(), provider)
	if err != nil {
		return "", fmt.Errorf("read the credential of %q: %w", provider, err)
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("the provider %q needs a credential: store one with `pandorx config set-key %s <key>`", provider, provider)
	}
	return key, nil
}

// providerBuilder constructs a single run_flow.Provider given the resolved
// transport context. mode is the effective mode (after governance.EffectiveMode).
type providerBuilder func(cfg *manage_config.Service, hasCLI bool, mode string) (run_flow.Provider, error)

// providerBuilders maps each provider id to its factory function. Adding a
// provider to this table is all that is required to make it buildable by
// buildProviderInstance; there is no switch to extend.
var providerBuilders = map[string]providerBuilder{
	governance.ProviderClaude:  buildClaudeProvider,
	governance.ProviderGemini:  buildGeminiProvider,
	governance.ProviderMiniMax: buildMiniMaxProvider,
	governance.ProviderOpenAI:  buildOpenAIProvider,
	governance.ProviderJunie: func(cfg *manage_config.Service, _ bool, _ string) (run_flow.Provider, error) {
		return buildJunieProvider(cfg), nil
	},
	governance.ProviderOllama: buildOllamaProvider,
}

func buildClaudeProvider(cfg *manage_config.Service, hasCLI bool, mode string) (run_flow.Provider, error) {
	if mode == "cli" && hasCLI {
		return claude.New(), nil
	}
	key, err := providerKey(cfg, governance.ProviderClaude)
	if err != nil {
		return nil, err
	}
	return claude.NewWithAPIKey(key), nil
}

func buildGeminiProvider(cfg *manage_config.Service, hasCLI bool, mode string) (run_flow.Provider, error) {
	if mode == "cli" && hasCLI {
		return antigravity.New(), nil
	}
	key, err := providerKey(cfg, governance.ProviderGemini)
	if err != nil {
		return nil, err
	}
	return gemini.New(gemini.NewHTTPAPIStrategy(key)), nil
}

func buildMiniMaxProvider(cfg *manage_config.Service, hasCLI bool, mode string) (run_flow.Provider, error) {
	if mode == "cli" && hasCLI {
		return mcode.New(), nil
	}
	key, err := providerKey(cfg, governance.ProviderMiniMax)
	if err != nil {
		return nil, err
	}
	return minimax.NewProvider(key), nil
}

// buildOpenAIProvider is in the table so openai is a valid prefix; the adapter
// is not yet implemented.
func buildOpenAIProvider(cfg *manage_config.Service, _ bool, _ string) (run_flow.Provider, error) {
	if _, err := providerKey(cfg, governance.ProviderOpenAI); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("provider %q is selectable in the model catalog but has no run_flow adapter", governance.ProviderOpenAI)
}

// buildOllamaProvider passes the raw saved mode (not the effective mode) to
// NewWithConfig, matching the behaviour of the original switch case.
func buildOllamaProvider(cfg *manage_config.Service, _ bool, _ string) (run_flow.Provider, error) {
	var rawMode string
	if cfg != nil {
		rawMode, _ = cfg.GetProviderMode(context.Background(), governance.ProviderOllama)
	}
	return ollama.NewWithConfig(rawMode), nil
}

// buildProviderInstance builds a single run_flow.Provider according to the
// configured transport mode (CLI local vs API key). Construction is resolved
// through providerBuilders — there is no hand-written switch on provider IDs.
func buildProviderInstance(providerID string, cfg *manage_config.Service) (run_flow.Provider, error) {
	desc, ok := governance.Provider(providerID)
	if !ok {
		return nil, fmt.Errorf("provider %q is not registered", providerID)
	}

	factory, ok := providerBuilders[providerID]
	if !ok {
		return nil, fmt.Errorf("provider %q cannot be built by buildProviderInstance", providerID)
	}

	_, err := lookPath(desc.CLIBinary)
	hasCLI := desc.CLIBinary != "" && err == nil

	var saved string
	if cfg != nil {
		saved, _ = cfg.GetProviderMode(context.Background(), providerID)
	}
	mode := governance.EffectiveMode(saved, hasCLI, availableModesForCLI(hasCLI))

	return factory(cfg, hasCLI, mode)
}

// knownAliasPrefixes is the set of alias prefixes the parser recognises. It is
// derived from the governance registry (all provider ids) plus "mock:" (the
// in-process provider that is not in the registry). The order matches the
// canonical registry order, with "mock:" inserted immediately before "openai:".
var knownAliasPrefixes = func() []string {
	ids := governance.AllProviderIDs()
	out := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		if id == governance.ProviderOpenAI {
			out = append(out, "mock:")
		}
		out = append(out, id+":")
	}
	return out
}()

// providerFlagHelpText is the usage string for the --provider flag. It is
// derived from the governance registry: all providers with HasFlowAdapter=true,
// in registry order, plus "mock" as the default.
var providerFlagHelpText = func() string {
	var names []string
	for _, id := range governance.AllProviderIDs() {
		desc, ok := governance.Provider(id)
		if !ok || !desc.HasFlowAdapter {
			continue
		}
		names = append(names, `"`+id+`"`)
	}
	return `provider registry: "mock" (default), ` + strings.Join(names, ", ") +
		`; a provider that needs a credential reads it from the configuration of the machine`
}()

// parseProviderEntries splits a provider spec while preserving multi-alias syntax
// like "claude:reviewer,planner" or "codex:planner,worker".
func parseProviderEntries(s string) []string {
	knownPrefixes := knownAliasPrefixes
	rawParts := strings.Split(s, ",")
	var entries []string
	var currentPrefix string
	var currentAliases []string

	flush := func() {
		if currentPrefix != "" {
			entries = append(entries, currentPrefix+strings.Join(currentAliases, ","))
			currentPrefix = ""
			currentAliases = nil
		}
	}

	for _, p := range rawParts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		foundPrefix := ""
		for _, kp := range knownPrefixes {
			if strings.HasPrefix(p, kp) {
				foundPrefix = kp
				break
			}
		}

		if foundPrefix != "" {
			flush()
			currentPrefix = foundPrefix
			currentAliases = append(currentAliases, strings.TrimPrefix(p, foundPrefix))
		} else if currentPrefix != "" {
			currentAliases = append(currentAliases, p)
		} else {
			entries = append(entries, p)
		}
	}
	flush()
	return entries
}

func buildProviders(name string, cfg *manage_config.Service) ([]run_flow.Provider, error) {
	if name == "" || name == "mock" {
		return []run_flow.Provider{mock.New()}, nil
	}
	parts := parseProviderEntries(name)
	if len(parts) == 0 {
		return nil, fmt.Errorf("--provider is empty")
	}
	providers := make([]run_flow.Provider, 0, len(parts))
	for _, entry := range parts {
		switch {
		case entry == "claude":
			p, err := buildProviderInstance(governance.ProviderClaude, cfg)
			if err != nil {
				return nil, err
			}
			providers = append(providers, p)
		case strings.HasPrefix(entry, "claude:"):
			p, err := buildProviderInstance(governance.ProviderClaude, cfg)
			if err != nil {
				return nil, err
			}
			aliases := splitCSV(strings.TrimPrefix(entry, "claude:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: p})
			}
		case entry == "gemini":
			p, err := buildProviderInstance(governance.ProviderGemini, cfg)
			if err != nil {
				return nil, err
			}
			if p.Name() != "gemini" {
				p = &namedProvider{name: "gemini", inner: p}
			}
			providers = append(providers, p)
		case strings.HasPrefix(entry, "gemini:"):
			p, err := buildProviderInstance(governance.ProviderGemini, cfg)
			if err != nil {
				return nil, err
			}
			aliases := splitCSV(strings.TrimPrefix(entry, "gemini:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: p})
			}
		case entry == "minimax":
			p, err := buildProviderInstance(governance.ProviderMiniMax, cfg)
			if err != nil {
				return nil, err
			}
			if p.Name() != "minimax" {
				p = &namedProvider{name: "minimax", inner: p}
			}
			providers = append(providers, p)
		case entry == "openai" || strings.HasPrefix(entry, "openai:"):
			return nil, fmt.Errorf("provider %q is selectable in the model catalog but has no run_flow adapter", "openai")
		case entry == "codex":
			// codex runs local CLI OpenAI Codex with ambient auth.
			providers = append(providers, codex.New())
		case strings.HasPrefix(entry, "codex:"):
			aliases := splitCSV(strings.TrimPrefix(entry, "codex:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: codex.New()})
			}
		case strings.HasPrefix(entry, "minimax:"):
			p, err := buildProviderInstance(governance.ProviderMiniMax, cfg)
			if err != nil {
				return nil, err
			}
			aliases := splitCSV(strings.TrimPrefix(entry, "minimax:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: p})
			}
		case entry == "antigravity":
			// The runtime of antigravity carries its own authentication, so
			// it needs no credential from the configuration.
			providers = append(providers, antigravity.New())
		case strings.HasPrefix(entry, "antigravity:"):
			aliases := splitCSV(strings.TrimPrefix(entry, "antigravity:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: antigravity.New()})
			}
		case entry == "mcode":
			// mcode runs local CLI MiniMax Code with ambient auth.
			providers = append(providers, mcode.New())
		case strings.HasPrefix(entry, "mcode:"):
			aliases := splitCSV(strings.TrimPrefix(entry, "mcode:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: mcode.New()})
			}
		case entry == "opencode":
			providers = append(providers, buildOpenCodeProvider(cfg))
		case strings.HasPrefix(entry, "opencode:"):
			inner := buildOpenCodeProvider(cfg)
			aliases := splitCSV(strings.TrimPrefix(entry, "opencode:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: inner})
			}
		case entry == "junie":
			providers = append(providers, buildJunieProvider(cfg))
		case strings.HasPrefix(entry, "junie:"):
			inner := buildJunieProvider(cfg)
			aliases := splitCSV(strings.TrimPrefix(entry, "junie:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: inner})
			}
		case entry == "devin":
			// devin runs local CLI with the session stored by `devin auth login`.
			providers = append(providers, devin.New())
		case strings.HasPrefix(entry, "devin:"):
			aliases := splitCSV(strings.TrimPrefix(entry, "devin:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: devin.New()})
			}
		case entry == "ollama":
			var mode string
			if cfg != nil {
				mode, _ = cfg.GetProviderMode(context.Background(), governance.ProviderOllama)
			}
			providers = append(providers, ollama.NewWithConfig(mode))
		case strings.HasPrefix(entry, "ollama:"):
			var mode string
			if cfg != nil {
				mode, _ = cfg.GetProviderMode(context.Background(), governance.ProviderOllama)
			}
			inner := ollama.NewWithConfig(mode)
			aliases := splitCSV(strings.TrimPrefix(entry, "ollama:"))
			for _, alias := range aliases {
				providers = append(providers, &namedProvider{name: alias, inner: inner})
			}
		case strings.HasPrefix(entry, "mock:"):
			aliases := splitCSV(strings.TrimPrefix(entry, "mock:"))
			for _, alias := range aliases {
				providers = append(providers, namedMock(alias))
			}
		default:
			// bare alias -> mock under that name (dev convenience)
			providers = append(providers, namedMock(entry))
		}
	}
	return providers, nil
}

// BuildProviders exposes the configured provider registry to other inbound
// adapters, including the interactive PDD setup.
func BuildProviders(name string, cfg *manage_config.Service) ([]run_flow.Provider, error) {
	return buildProviders(name, cfg)
}

func buildOpenCodeProvider(cfg *manage_config.Service) *opencode.Provider {
	var key, mode string
	if cfg != nil {
		key, _ = cfg.GetAPIKey(context.Background(), governance.ProviderOpenCode)
		mode, _ = cfg.GetProviderMode(context.Background(), governance.ProviderOpenCode)
	}
	return opencode.NewWithConfig(key, mode)
}

func buildJunieProvider(cfg *manage_config.Service) *junie.Provider {
	var key string
	if cfg != nil {
		key, _ = cfg.GetAPIKey(context.Background(), governance.ProviderJunie)
	}
	return junie.NewWithConfig(key)
}

// lookPath resolves a binary in PATH. It is a package variable so tests can
// replace it to stay hermetic.
var lookPath = exec.LookPath

// availableModesForCLI returns the supported transport modes depending on
// whether the CLI binary is present.
func availableModesForCLI(hasCLI bool) []string {
	if hasCLI {
		return []string{"cli", "api"}
	}
	return []string{"api"}
}

// mcodeBinaryAvailable reports whether the mcode adapter can find its binary.
// It asks the adapter itself, so the runtime and the adapter agree: mcode is
// searched in PATH and in the standard installation folders of the home
// directory. It is a package variable so tests can replace it.
var mcodeBinaryAvailable = func() bool {
	_, err := mcode.New().ResolveBinary()
	return err == nil
}

// miniMaxByMode returns the MiniMax provider the effective transport mode asks
// for, or nil when that transport is not usable: the HTTP adapter in API mode
// with a key, or the mcode adapter registered under the name "minimax" in CLI
// mode with its binary installed.
func miniMaxByMode(cfg *manage_config.Service) run_flow.Provider {
	if cfg == nil {
		return nil
	}
	hasCLI := mcodeBinaryAvailable()
	saved, _ := cfg.GetProviderMode(context.Background(), governance.ProviderMiniMax)
	switch governance.EffectiveMode(saved, hasCLI, availableModesForCLI(hasCLI)) {
	case "api":
		if key, err := cfg.GetAPIKey(context.Background(), governance.ProviderMiniMax); err == nil && strings.TrimSpace(key) != "" {
			return minimax.NewProvider(key)
		}
	case "cli":
		if hasCLI {
			return &namedProvider{name: governance.ProviderMiniMax, inner: mcode.New()}
		}
	}
	return nil
}

// claudeByMode returns the Claude provider the effective transport mode asks
// for, or nil when that transport is not usable. In CLI mode the provider is
// built without the stored key, so the key never reaches the child process.
func claudeByMode(cfg *manage_config.Service) run_flow.Provider {
	if cfg == nil {
		return nil
	}
	_, err := lookPath(governance.CLIBinaryFor[governance.ProviderClaude])
	hasCLI := err == nil
	saved, _ := cfg.GetProviderMode(context.Background(), governance.ProviderClaude)
	switch governance.EffectiveMode(saved, hasCLI, availableModesForCLI(hasCLI)) {
	case "cli":
		if hasCLI {
			return claude.New()
		}
	case "api":
		if key, err := cfg.GetAPIKey(context.Background(), governance.ProviderClaude); err == nil && strings.TrimSpace(key) != "" {
			return claude.NewWithAPIKey(key)
		}
	}
	return nil
}

// BuildAvailableProviders attempts to build every provider that is usable:
// mock, antigravity, mcode (if installed), codex (if installed), opencode
// (if installed or API key configured), and any provider resolved according
// to its effective transport mode (minimax, claude) or API key (gemini).
// Unset mode machines default to CLI when installed, else API (S5).
func BuildAvailableProviders(cfg *manage_config.Service) []run_flow.Provider {
	providers := []run_flow.Provider{mock.New(), antigravity.New()}

	mcodeProv := mcode.New()
	if _, err := mcodeProv.ResolveBinary(); err == nil {
		providers = append(providers, mcodeProv)
	}

	codexProv := codex.New()
	if _, err := codexProv.ResolveBinary(); err == nil {
		providers = append(providers, codexProv)
	}

	openCodeProv := buildOpenCodeProvider(cfg)
	if _, err := openCodeProv.ResolveBinary(); err == nil || strings.TrimSpace(openCodeProv.APIKey) != "" {
		providers = append(providers, openCodeProv)
	}

	junieProv := buildJunieProvider(cfg)
	if _, err := junieProv.ResolveBinary(); err == nil || strings.TrimSpace(junieProv.APIKey) != "" {
		providers = append(providers, junieProv)
	}

	devinProv := devin.New()
	if _, err := devinProv.ResolveBinary(); err == nil {
		providers = append(providers, devinProv)
	}

	var ollamaMode string
	if cfg != nil {
		ollamaMode, _ = cfg.GetProviderMode(context.Background(), governance.ProviderOllama)
	}
	providers = append(providers, ollama.NewWithConfig(ollamaMode))

	if cfg != nil {
		// MiniMax and Claude: decided by the effective transport mode (S2, S3).
		if p := miniMaxByMode(cfg); p != nil {
			providers = append(providers, p)
		}
		if p := claudeByMode(cfg); p != nil {
			providers = append(providers, p)
		}

		if key, err := cfg.GetAPIKey(context.Background(), governance.ProviderGemini); err == nil && strings.TrimSpace(key) != "" {
			providers = append(providers, gemini.New(gemini.NewHTTPAPIStrategy(key)))
		}
	}

	return providers
}

// splitCSV is a tiny comma-splitter; we avoid importing strings just for
// Split to keep the cmd surface self-contained.
func splitCSV(s string) []string {
	var out []string
	current := ""
	for _, r := range s {
		if r == ',' {
			if current != "" {
				out = append(out, current)
			}
			current = ""
			continue
		}
		current += string(r)
	}
	if current != "" {
		out = append(out, current)
	}
	return out
}

// namedMock returns a Provider whose Name() returns the supplied alias.
// v0.1 wraps the in-process mock under arbitrary names so flows with
// several ProviderRef entries resolve during development.
func namedMock(name string) *namedProvider {
	return &namedProvider{name: name, inner: mock.New()}
}

// namedProvider is the shared alias wrapper used by both the mock and
// the Claude adapter. The wrapped inner Provider does the real I/O;
// the wrapper exists solely so flows with several provider_ref entries
// resolve cleanly when the CLI registers a single real adapter.
type namedProvider struct {
	name  string
	inner run_flow.Provider
}

var _ run_flow.ProviderCapabilityReporter = (*namedProvider)(nil)

var _ run_flow.WorkspaceReader = (*namedProvider)(nil)

func (p *namedProvider) Name() string { return p.name }

// ReadsWorkspace forwards the workspace fact of the wrapped adapter: the alias
// is a name, not a second adapter.
func (p *namedProvider) ReadsWorkspace() bool {
	return run_flow.ProviderReadsWorkspace(p.inner)
}

func (p *namedProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	return p.inner.Complete(ctx, req)
}

func (p *namedProvider) CountChangedLines(prev, curr string) int {
	return p.inner.CountChangedLines(prev, curr)
}

func (p *namedProvider) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.CapabilitiesOf(p.inner)
}

func warnUnsupportedLiveOutput(stderr io.Writer, providers []run_flow.Provider) {
	seen := make(map[string]struct{}, len(providers))
	for _, provider := range providers {
		if provider == nil || run_flow.CapabilitiesOf(provider).LiveOutput {
			continue
		}
		name := provider.Name()
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		_, _ = fmt.Fprintf(stderr, "warning: --live requested, but provider %q does not support live output for its selected transport; continuing without streamed output\n", name)
	}
}

// defaultDBPath returns the bbolt path honoured by `pandorx run` and the
// lineage commands. The PANDORX_DB env var overrides everything; otherwise
// the centralized project database is resolved from the workspace.
func defaultDBPath() string {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		return env
	}
	path, err := storage.ProjectDBPath("")
	if err != nil {
		return ".pandorx/pandorx.db"
	}
	return path
}

// marshalReceipt pretty-prints the receipt as JSON for human inspection.
// A future flag will toggle raw vs pretty; for now we always pretty-print.
func marshalReceipt(r orchestration.Receipt) ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// writeArtifacts writes the context artifacts of the run: the plan, the
// work and the review of the lineage that just ran, plus the board of the
// tree that indexes them.
//
// A failure here does not fail the run: the flow already ran and its
// receipt is already sealed. The warning goes to stderr, the paths that
// were written go to stdout, and the run continues.
func writeArtifacts(flowPath string, lineage *orchestration.Lineage) {
	store := artifacts.NewStore(artifacts.DefaultRoot(artifactWorkspace(flowPath)))
	paths, err := report.NewService(store).SaveLineage(context.Background(), lineage)
	for _, p := range paths {
		fmt.Println(p)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: the context artifacts were not written: %v\n", err)
	}
}

// artifactWorkspace returns the workspace of the run: the directory that
// holds the flow file, or the working directory when the run has none.
//
// The artifacts of the run live under pdd/ inside that workspace.
func artifactWorkspace(flowPath string) string {
	if flowPath == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "."
		}
		return wd
	}
	abs, err := filepath.Abs(flowPath)
	if err != nil {
		return filepath.Dir(flowPath)
	}
	return filepath.Dir(abs)
}
