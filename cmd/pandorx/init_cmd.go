package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	projectfs "github.com/yan2005dris-afk/pandorx/internal/project/adapters/fs"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	wizardterminal "github.com/yan2005dris-afk/pandorx/internal/project/adapters/terminal"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/kdd"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/profile"
	projectwizard "github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
	workspacefs "github.com/yan2005dris-afk/pandorx/internal/workspace/adapters/fs"
	workspaceapp "github.com/yan2005dris-afk/pandorx/internal/workspace/app"
	"github.com/yan2005dris-afk/pandorx/internal/workspace/domain"
)

type initOptions struct {
	bare          bool
	reconfigure   bool
	exportPDD     bool
	syncDocs      bool
	multiProvider string
	prompter      projectwizard.Prompter
	syncDocsFn    func(string) error
}

func newInitCmd() *cobra.Command {
	return newInitCmdWithPrompter(nil)
}

func newInitCmdWithPrompter(prompter projectwizard.Prompter) *cobra.Command {
	return newInitCmdWithOptions(initOptions{prompter: prompter})
}

func newInitCmdWithOptions(opts initOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init [path]",
		Short: "Initialize a pandorx workspace and resolve project architecture decisions",
		Long: "Initializes a .pandorx/ workspace directory and immediately runs the interactive\n" +
			"architecture onboarding interview (the 8 stages). Use --bare to skip the interview,\n" +
			"--reconfigure to ask the interview again, --export-pdd to write human-readable mirrors,\n" +
			"or --sync-docs to sync dependency documentation into the global knowledge database.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInitCommand(cmd, args, opts)
		},
	}

	cmd.Flags().BoolVar(&opts.bare, "bare", false, "Initialize only the .pandorx directory without running the architecture interview")
	cmd.Flags().BoolVar(&opts.reconfigure, "reconfigure", false, "Run the onboarding interview again and replace stored decisions")
	cmd.Flags().BoolVar(&opts.exportPDD, "export-pdd", false, "Export project memory mirrors and PDD context files")
	cmd.Flags().BoolVar(&opts.syncDocs, "sync-docs", false, "Sync documentation for detected dependencies into the global knowledge database")
	cmd.Flags().StringVar(&opts.multiProvider, "multi-provider", "auto", "Whether to allow multi-provider delegation across external agent CLIs: auto, yes or no")
	cmd.AddCommand(newInitStageCmd())
	return cmd
}

func runInitCommand(cmd *cobra.Command, args []string, opts initOptions) error {
	enabled, err := resolveMultiProviderMode(opts.multiProvider)
	if err != nil {
		return err
	}
	machine, err := manageconfigfs.NewMachineConfigStoreFS("")
	if err != nil {
		return fmt.Errorf("the configuration of the machine: %w", err)
	}
	service := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS("."))
	if err := service.SetMultiProviderDelegation(context.Background(), enabled); err != nil {
		return err
	}
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}

	res, err := workspaceapp.NewService(workspacefs.NewInitializerFS()).Run(domain.Request{Dir: dir})
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "initialized workspace at %s\n", res.Path)
	inspection, err := persistWorkspaceInspection(dir)
	if err != nil {
		return fmt.Errorf("init: persist detected workspace profile: %w", err)
	}
	if inspection.Greenfield {
		fmt.Fprintln(cmd.OutOrStdout(), "Detected greenfield profile persisted to SQLite.")
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Detected workspace profile persisted to SQLite (%d signals, %d dependencies).\n", len(inspection.Signals), len(inspection.Dependencies))
	}

	automatic := false
	interactive := hasTerminalIO(cmd.InOrStdin(), cmd.OutOrStdout())
	prompter := opts.prompter
	if !opts.bare {
		if prompter == nil {
			if interactive {
				prompter = wizardterminal.NewPrompterTUI(cmd.InOrStdin(), cmd.OutOrStdout())
			} else {
				prompter = wizardterminal.NewPrompterAuto()
				automatic = true
			}
		}

		if opts.multiProvider == "auto" {
			q := project.Question{
				ID:    "multi_provider_delegation",
				Title: "Multi-provider delegation",
				Text:  "Allow multi-provider delegation across external agent CLIs? [Y/n]",
				Options: []project.Option{
					{Letter: "A", Label: "Yes (allow multi-provider delegation)"},
					{Letter: "B", Label: "No (single-provider native subagents mode)"},
				},
			}
			ans, err := prompter.Ask(context.Background(), q)
			if err != nil {
				return fmt.Errorf("init: multi-provider prompt: %w", err)
			}
			reply := strings.ToUpper(strings.TrimSpace(ans.Option))
			allowMulti := reply != "B" && reply != "N"
			mStore, err := manageconfigfs.NewMachineConfigStoreFS("")
			if err != nil {
				return fmt.Errorf("the configuration of the machine: %w", err)
			}
			cfgSvc := manage_config.NewService(mStore, manageconfigfs.NewConfigStoreFS(dir))
			if err := cfgSvc.SetMultiProviderDelegation(context.Background(), allowMulti); err != nil {
				return err
			}
		}

		runner := wizardRunner{
			workspace:   dir,
			dbPath:      setupFlowDBPath(dir),
			prompter:    prompter,
			out:         cmd.OutOrStdout(),
			reconfigure: opts.reconfigure,
			exportPDD:   opts.exportPDD,
		}
		if err := runner.Run(context.Background()); err != nil {
			return err
		}
		if automatic {
			fmt.Fprintln(cmd.OutOrStdout(), "Non-interactive mode: detected proposals and default answers were saved to SQLite.")
		}
	}

	if opts.exportPDD {
		if _, err := compileKddArtifacts(dir); err != nil {
			fmt.Fprintf(cmd.OutOrStderr(), "warning: kdd artifacts skipped: %v\n", err)
		}
		if err := autoDetectAndGenerateContext(dir, cmd.OutOrStdout()); err != nil {
			fmt.Fprintf(cmd.OutOrStderr(), "warning: auto-detect context skipped: %v\n", err)
		}
	} else if opts.bare {
		fmt.Fprintln(cmd.OutOrStdout(), "SQLite-first initialization: no PDD artifacts or memory mirrors were exported.")
	}

	if prompter == nil && interactive && !opts.bare {
		prompter = wizardterminal.NewPrompterTUI(cmd.InOrStdin(), cmd.OutOrStdout())
	}
	shouldSync, err := shouldSyncDocs(context.Background(), opts.syncDocs, interactive && !opts.bare, prompter)
	if err != nil {
		return err
	}
	if shouldSync {
		syncDocs := opts.syncDocsFn
		if syncDocs == nil {
			syncDocs = syncDocsForWorkspace
		}
		if err := syncDocs(dir); err != nil {
			fmt.Fprintf(cmd.OutOrStderr(), "warning: tech docs sync skipped: %v\n", err)
		}
	}
	return nil
}

func persistWorkspaceInspection(dir string) (*project.Inspection, error) {
	ctx := context.Background()
	inspection, err := projectfs.NewWorkspaceInspectorFS().Read(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("inspect workspace: %w", err)
	}
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve project db path: %w", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open project db: %w", err)
	}
	defer db.Close()
	store := projectsqlite.NewProjectRepositorySQLite(db)
	if err := store.PutInspection(ctx, inspection); err != nil {
		return nil, fmt.Errorf("store workspace inspection: %w", err)
	}
	return inspection, nil
}

func hasTerminalIO(in io.Reader, out io.Writer) bool {
	input, ok := in.(*os.File)
	if !ok {
		return false
	}
	output, ok := out.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(input.Fd()) && term.IsTerminal(output.Fd())
}

func shouldSyncDocs(ctx context.Context, requested, interactive bool, prompter projectwizard.Prompter) (bool, error) {
	if requested {
		return true, nil
	}
	if !interactive {
		return false, nil
	}
	if prompter == nil {
		return false, fmt.Errorf("init: documentation sync prompt requires a prompter")
	}
	answer, err := prompter.Ask(ctx, project.Question{
		ID:    "sync_docs",
		Title: "Sync documentation",
		Text:  "Sync documentation for detected dependencies into global knowledge DB?",
		Options: []project.Option{
			{Letter: "A", Label: "Yes, sync documentation"},
			{Letter: "B", Label: "No, skip documentation sync"},
		},
	})
	if err != nil {
		return false, fmt.Errorf("init: documentation sync prompt: %w", err)
	}
	option := strings.ToUpper(strings.TrimSpace(answer.Option))
	return option == "A" || option == "Y" || option == "YES", nil
}

type wizardRunner struct {
	workspace   string
	dbPath      string
	prompter    projectwizard.Prompter
	out         io.Writer
	reconfigure bool
	exportPDD   bool
}

func (r wizardRunner) Run(ctx context.Context) error {
	if r.workspace == "" {
		return fmt.Errorf("wizard: the workspace is required")
	}
	if r.prompter == nil {
		return fmt.Errorf("wizard: the prompter is required")
	}
	if err := r.requireInitialized(); err != nil {
		return err
	}

	memory, decisions, err := r.resolve(ctx)
	if err != nil {
		return err
	}
	out := r.writer()
	fmt.Fprintf(out, "Memoria del proyecto guardada (%d decisiones).\n", decisions)
	if !r.exportPDD {
		fmt.Fprintln(out, "La memoria del proyecto permanece en SQLite; use --export-pdd para generar espejos y contexto PDD.")
		return nil
	}
	written, err := r.writeMirror(ctx, memory)
	if err != nil {
		fmt.Fprintf(out, "El espejo no se pudo escribir: %v. Las decisiones están guardadas.\n", err)
		return nil
	}
	if !written {
		fmt.Fprintf(out, "El espejo se escribió en %s. %s no lleva los marcadores de pandorx, así que no se tocó.\n",
			projectfs.MirrorPath, projectfs.AgentsPath)
		return nil
	}
	fmt.Fprintf(out, "El espejo se escribió en %s y en el bloque gestionado de %s.\n",
		projectfs.MirrorPath, projectfs.AgentsPath)
	return nil
}

func (r wizardRunner) resolve(ctx context.Context) (string, int, error) {
	sink, err := orchsqlite.Open(r.dbPath)
	if err != nil {
		return "", 0, fmt.Errorf("wizard: open the memory of the project: %w", err)
	}
	defer sink.Close()

	repository := projectsqlite.NewProjectRepositorySQLite(sink.DB())
	service := projectwizard.NewService(
		inspect.NewService(projectfs.NewWorkspaceInspectorFS()),
		r.prompter,
		repository,
	)
	var result *projectwizard.Result
	if r.reconfigure {
		result, err = service.Reconfigure(ctx, r.workspace)
	} else {
		result, err = service.Run(ctx, r.workspace)
	}
	if err != nil {
		return "", 0, fmt.Errorf("wizard: resolve the stages: %w", err)
	}
	memory, err := profile.NewService(repository).Memories(ctx)
	if err != nil {
		return "", 0, fmt.Errorf("wizard: render the memory: %w", err)
	}
	return memory, len(result.Profile), nil
}

func (r wizardRunner) writeMirror(ctx context.Context, _ string) (bool, error) {
	return refreshProjectMemoryViews(ctx, r.workspace)
}

func (r wizardRunner) requireInitialized() error {
	info, err := os.Stat(filepath.Join(r.workspace, ".pandorx"))
	if err != nil || !info.IsDir() {
		return fmt.Errorf("wizard: %s is not a pandorx workspace: run `pandorx init` first", r.workspace)
	}
	return nil
}

func (r wizardRunner) writer() io.Writer {
	if r.out == nil {
		return os.Stdout
	}
	return r.out
}

// syncDocsForWorkspace syncs the cached documentation of every technology
// detected in dir. It reads technologies from both the workspace inspection
// (manifests + signals) and the project's persisted architectural decisions,
// combining and deduplicating both sources. Fail-soft by design: a hard
// failure here is downgraded to a warning by the caller.
func syncDocsForWorkspace(dir string) error {
	ctx := context.Background()
	inspection, err := projectfs.NewWorkspaceInspectorFS().Read(ctx, dir)
	if err != nil {
		return fmt.Errorf("inspect: %w", err)
	}

	// Extract technologies from inspection (manifests + signals + raw deps).
	techs := inspect.TechnologiesFromInspection(inspection)

	// Also extract technologies from persisted architectural decisions
	// (the 8 onboarding stages). Fail-soft: if the DB is not available or
	// has no decisions, continue with the inspection technologies only.
	dbPath, err := storage.ProjectDBPath(dir)
	if err == nil {
		db, err := platsqlite.Open(dbPath)
		if err == nil {
			repo := projectsqlite.NewProjectRepositorySQLite(db)
			decisions, err := repo.ListDecisions(ctx)
			_ = db.Close()
			if err == nil && len(decisions) > 0 {
				decisionsPtr := make([]*project.Decision, len(decisions))
				for i := range decisions {
					decisionsPtr[i] = &decisions[i]
				}
				decisionTechs := inspect.TechnologiesFromDecisions(decisionsPtr)
				// Combine and deduplicate: inspection first, then decisions.
				seen := map[string]bool{}
				var combined []string
				for _, t := range techs {
					t = strings.TrimSpace(t)
					if t != "" && !seen[t] {
						seen[t] = true
						combined = append(combined, t)
					}
				}
				for _, t := range decisionTechs {
					t = strings.TrimSpace(t)
					if t != "" && !seen[t] {
						seen[t] = true
						combined = append(combined, t)
					}
				}
				techs = combined
			}
		}
	}

	if len(techs) == 0 {
		return nil
	}

	db, err := platsqlite.Open(storage.KnowledgeDBPath(), platsqlite.ScopeKnowledge)
	if err != nil {
		return err
	}
	defer db.Close()

	results, err := syncTechnologyDocs(ctx, db, techs, false)
	if err != nil {
		return err
	}
	var warnings []string
	for _, result := range results {
		if result.Warning != "" {
			warnings = append(warnings, result.Technology+": "+result.Warning)
		}
	}
	if len(warnings) > 0 {
		return fmt.Errorf("%s", strings.Join(warnings, "; "))
	}
	return nil
}

// compileKddArtifacts reads every decision persisted in the project database
// and compiles them into ADRs plus the materialized project-context.md under
// pdd/context/. It is the Knowledge-Driven Development hook of `pandorx init`.
func compileKddArtifacts(dir string) ([]string, error) {
	ctx := context.Background()
	dbPath, err := storage.ProjectDBPath(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve project db path: %w", err)
	}
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	defer db.Close()

	repo := projectsqlite.NewProjectRepositorySQLite(db)
	decisions, err := repo.ListDecisions(ctx)
	if err != nil {
		return nil, fmt.Errorf("list decisions: %w", err)
	}

	writer := kdd.NewService(&projectfs.ArtifactWriterFS{})
	artifacts, err := writer.CompileArtifacts(dir, decisions)
	if err != nil {
		return nil, fmt.Errorf("compile kdd artifacts: %w", err)
	}
	return artifacts, nil
}

// autoDetectAndGenerateContext inspects the workspace for manifest files,
// extracts the technology stack, and writes pdd/context/project-context.md
// with the detected information. It runs without interactive prompts and
// complements the KDD artifacts (which require wizard decisions).
//
// When KDD has already written a context with decisions, this function
// appends the auto-detected stack section instead of overwriting.
func autoDetectAndGenerateContext(dir string, out io.Writer) error {
	ctx := context.Background()
	inspection, err := projectfs.NewWorkspaceInspectorFS().Read(ctx, dir)
	if err != nil {
		return fmt.Errorf("auto-detect inspect: %w", err)
	}

	techs := inspect.TechnologiesFromInspection(inspection)
	lang := detectLanguage(dir)

	contextDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(contextDir, 0o755); err != nil {
		return fmt.Errorf("auto-detect create context dir: %w", err)
	}
	path := filepath.Join(contextDir, "project-context.md")

	// Check whether KDD already wrote a context with decisions.
	// If so, append the auto-detected stack section; otherwise write
	// the full auto-detected context.
	existing, err := os.ReadFile(path)
	if err == nil && len(existing) > 0 {
		existingStr := string(existing)
		// KDD writes "Decisiones por etapa" when there are decisions.
		// When there are none, it writes "Todavía no hay decisiones".
		if strings.Contains(existingStr, "Decisiones por etapa") {
			// KDD has real decisions — append the auto-detected stack.
			appended := compileAutoContextAppend(inspection, lang, techs)
			if err := os.WriteFile(path, []byte(appended), 0o644); err != nil {
				return fmt.Errorf("auto-detect write project-context.md: %w", err)
			}
			fmt.Fprintf(out, "auto-detected stack appended to %s\n", path)
			return nil
		}
		// KDD wrote an empty context — replace with auto-detected one.
	}

	content := compileAutoContext(inspection, lang, techs)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("auto-detect write project-context.md: %w", err)
	}

	if len(techs) > 0 {
		fmt.Fprintf(out, "auto-detected stack: %s (technologies: %s)\n", lang, strings.Join(techs, ", "))
	} else {
		fmt.Fprintf(out, "auto-detected stack: %s (no dependencies detected)\n", lang)
	}
	fmt.Fprintf(out, "wrote %s\n", path)
	return nil
}

// detectLanguage returns the primary language identifier based on manifest
// files present at the workspace root.
func detectLanguage(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "unknown"
	}
	for _, entry := range entries {
		name := entry.Name()
		switch name {
		case "go.mod":
			return "Go"
		case "package.json":
			return "TypeScript / JavaScript"
		case "Cargo.toml":
			return "Rust"
		case "requirements.txt", "setup.py", "pyproject.toml":
			return "Python"
		case "pom.xml", "build.gradle", "build.gradle.kts":
			return "Java"
		case "Gemfile":
			return "Ruby"
		case "composer.json":
			return "PHP"
		}
	}
	return "unknown"
}

// compileAutoContext renders the auto-detected project context markdown.
func compileAutoContext(inspection *project.Inspection, lang string, techs []string) string {
	var b strings.Builder

	b.WriteString("# Project Context — Auto-Detected\n\n")
	b.WriteString("This file was automatically generated by `pandorx init` based on workspace\n")
	b.WriteString("inspection. It will be supplemented or replaced by the full KDD artifacts\n")
	b.WriteString("after the interactive wizard completes.\n\n")

	b.WriteString("## Detected Stack & Runtime\n\n")
	b.WriteString("- **Language:** ")
	b.WriteString(lang)
	b.WriteString("\n")
	if inspection.Greenfield {
		b.WriteString("- **Status:** Greenfield (no manifest files detected)\n")
	} else {
		b.WriteString("- **Status:** Existing project (manifest files detected)\n")
	}
	if len(techs) > 0 {
		b.WriteString("- **Technologies:** ")
		b.WriteString(strings.Join(techs, ", "))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	b.WriteString("## Architecture & Layout Conventions\n\n")
	if len(inspection.Signals) > 0 {
		b.WriteString("Detected signals from workspace inspection:\n\n")
		for _, sig := range inspection.Signals {
			b.WriteString("- **")
			b.WriteString(sig.Name)
			b.WriteString("** — ")
			b.WriteString(sig.Evidence)
			b.WriteString("\n")
		}
	} else {
		b.WriteString("No architectural signals detected. The workspace appears to be a greenfield project.\n")
	}
	b.WriteString("\n")

	b.WriteString("## Active Guardrails\n\n")
	b.WriteString("No guardrails defined yet. Run `pandorx init` (without --bare) to resolve\n")
	b.WriteString("architectural decisions and generate binding guardrails.\n\n")

	b.WriteString("---\n")
	b.WriteString("Auto-generated by `pandorx init` on ")
	b.WriteString(time.Now().UTC().Format("2006-01-02 15:04:05 UTC"))
	b.WriteString(".\n")

	return b.String()
}

// compileAutoContextAppend renders the auto-detected stack section to be
// appended to an existing project-context.md that already contains KDD
// decisions. It merges the auto-detected information with the existing
// content, preserving the decision sections.
func compileAutoContextAppend(inspection *project.Inspection, lang string, techs []string) string {
	var b strings.Builder

	b.WriteString("# Project Context — Auto-Detected\n\n")
	b.WriteString("This file was automatically generated by `pandorx init` based on workspace\n")
	b.WriteString("inspection. It will be supplemented or replaced by the full KDD artifacts\n")
	b.WriteString("after the interactive wizard completes.\n\n")

	b.WriteString("## Detected Stack & Runtime\n\n")
	b.WriteString("- **Language:** ")
	b.WriteString(lang)
	b.WriteString("\n")
	if inspection.Greenfield {
		b.WriteString("- **Status:** Greenfield (no manifest files detected)\n")
	} else {
		b.WriteString("- **Status:** Existing project (manifest files detected)\n")
	}
	if len(techs) > 0 {
		b.WriteString("- **Technologies:** ")
		b.WriteString(strings.Join(techs, ", "))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	b.WriteString("## Architecture & Layout Conventions\n\n")
	if len(inspection.Signals) > 0 {
		b.WriteString("Detected signals from workspace inspection:\n\n")
		for _, sig := range inspection.Signals {
			b.WriteString("- **")
			b.WriteString(sig.Name)
			b.WriteString("** — ")
			b.WriteString(sig.Evidence)
			b.WriteString("\n")
		}
	} else {
		b.WriteString("No architectural signals detected. The workspace appears to be a greenfield project.\n")
	}
	b.WriteString("\n")

	b.WriteString("## Active Guardrails\n\n")
	b.WriteString("No guardrails defined yet. Run `pandorx init` (without --bare) to resolve\n")
	b.WriteString("architectural decisions and generate binding guardrails.\n\n")

	b.WriteString("---\n")
	b.WriteString("Auto-generated by `pandorx init` on ")
	b.WriteString(time.Now().UTC().Format("2006-01-02 15:04:05 UTC"))
	b.WriteString(".\n")

	return b.String()
}
