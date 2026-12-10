package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mattn/go-isatty"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	store "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/relations"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// recordCommand reads one JSON request and writes one result. Global knowledge
// commands do not require access to a project database.
func recordCommand[I any](name, short string, projectScoped bool, run func(*cobra.Command, string, I) (any, error)) *cobra.Command {
	var input, workspace string
	cmd := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		var in I
		data, err := readJSONInput(cmd, input)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &in); err != nil {
			return fmt.Errorf("%s: JSON input: %w", name, err)
		}
		var dir string
		if projectScoped {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			dir = ws.Dir
		}
		result, err := run(cmd, dir, in)
		if err != nil {
			return err
		}
		return writeJSON(cmd, result)
	}}
	cmd.Flags().StringVar(&input, "from-json", "-", "JSON input file or - for stdin")
	if projectScoped {
		cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	}
	return cmd
}

func openRecordProject(dir string) (*sqlite.DB, error) {
	path, err := storage.ProjectDBPath(dir)
	if err != nil {
		return nil, err
	}
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		return nil, wrapStorageAccessError(path, err)
	}
	return db, nil
}

func wrapStorageAccessError(path string, err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "read-only file system") ||
		strings.Contains(msg, "unable to open database file") {
		return fmt.Errorf("%w\nHint: Pandorx could not access %s (possibly blocked by a workspace sandbox). "+
			"Grant write access to ~/.pandorx or set PANDORX_HOME to a writable directory inside your sandbox", err, path)
	}
	return err
}

func rememberProject(cmd *cobra.Command, dir string, in knowledge.RememberProjectInput) (any, error) {
	db, err := openRecordProject(dir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	result, err := knowledge.NewService(store.NewKnowledgeStoreSQLite(nil, db)).RememberProject(cmd.Context(), in)
	if err != nil {
		return nil, err
	}
	_, mirrorErr := regenerateProjectMemoryViews(cmd.Context(), dir, db)
	reportMemoryViewFailure(cmd.ErrOrStderr(), mirrorErr)
	return result, nil
}

// projectMemoryRecordCommand is the only CLI entry point that can authorize
// human_confirmed provenance. JSON cannot assert it: an explicit flag, a
// separate JSON file, real interactive stdin/stderr, and an exact confirmation
// are all required. Ordinary capture preserves its original provenance.
func projectMemoryRecordCommand(name, short string) *cobra.Command {
	return projectMemoryRecordCommandWithTTY(name, short, terminalStreamsConnected)
}

const projectMemoryRememberLong = `Store a structured project-memory declaration in the project SQLite database
(~/.pandorx/projects/<name>/pandorx.db, or $PANDORX_HOME/projects/<name>/pandorx.db).

JSON schema (--from-json <file|->):
  Required:
    category    string   decision, convention, proposal, gotcha, constraint, history, procedure (or a supported alias)
    title       string   short summary of the declaration
    content     string or gotcha object   full explanation / rationale
    source_url  string   reference URL, file path, ADR, or commit (required unless human_confirmed)
  Optional:
    provenance  string   agent (default), repository_evidence, or human_confirmed (requires --confirm-human + TTY)

For a gotcha object, provide symptom, root_cause and fix as strings.
Optional fields are verification and prevention. Pandorx preserves those fields
and renders searchable text. Direct --content continues to accept plain text.

Recognized categories are approved when saved. If the CLI returns
category_approval_required, ask the user before saving the entry as other.
After approval, retry the same declaration with --allow-other.

You can also pass --category, --title, --content, and --source-url directly instead of JSON.
In sandboxed environments where ~/.pandorx is read-only, set PANDORX_HOME to a writable directory.`

const projectMemoryRememberExample = `  # From stdin JSON:
  pandorx memory remember --from-json - <<'EOF'
  {
    "category": "decision",
    "title": "Use pure-Go SQLite",
    "content": "All builds and tests run with CGO_ENABLED=0 using modernc.org/sqlite.",
    "source_url": "AGENTS.md"
  }
  EOF

  # Using direct CLI flags:
  pandorx memory remember \
    --category decision \
    --title "Use pure-Go SQLite" \
    --content "All builds and tests run with CGO_ENABLED=0." \
    --source-url "AGENTS.md"`

const knowledgeRememberLong = `Store shared technical knowledge in the global Pandorx knowledge database
(~/.pandorx/knowledge/pandorx.db, or $PANDORX_HOME/knowledge/pandorx.db).

JSON schema (--from-json <file|->):
  Required:
    category    string   e.g. gotcha, pattern, doc, reference
    title       string   short summary of the technical finding
    content     string   verified technical details
    source_url  string   verified primary source URL (required)
  Optional:
    technology  string   library, framework, or tool name
    version     string   relevant tool/library version`

const knowledgeRememberExample = `  pandorx knowledge remember --from-json - <<'EOF'
  {
    "category": "gotcha",
    "technology": "modernc.org/sqlite",
    "title": "Serialize concurrent writes per workspace",
    "content": "SQLite requires serialized writes under CGO_ENABLED=0 to avoid SQLITE_BUSY.",
    "source_url": "https://pkg.go.dev/modernc.org/sqlite"
  }
  EOF`

func projectMemoryRecordCommandWithTTY(name, short string, isTTY func(io.Reader, io.Writer) bool) *cobra.Command {
	var input, workspace string
	var category, title, content, sourceURL string
	var confirmHuman, allowOther bool
	cmd := &cobra.Command{
		Use:     name,
		Short:   short,
		Long:    projectMemoryRememberLong,
		Example: projectMemoryRememberExample,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var in knowledge.RememberProjectInput
			directFlags := cmd.Flags().Changed("category") ||
				cmd.Flags().Changed("title") ||
				cmd.Flags().Changed("content") ||
				cmd.Flags().Changed("source-url")

			if directFlags && cmd.Flags().Changed("from-json") {
				return fmt.Errorf("%s: cannot combine --from-json with direct field flags (--category/--title/--content/--source-url)", name)
			}

			if directFlags {
				in.Category = category
				in.Title = title
				in.Content = content
				in.SourceURL = sourceURL
			} else {
				data, err := readJSONInput(cmd, input)
				if err != nil {
					return err
				}
				if err := json.Unmarshal(data, &in); err != nil {
					return fmt.Errorf("%s: JSON input: %w", name, err)
				}
			}

			if in.Provenance == project.MemoryProvenanceHumanConfirmed && !confirmHuman {
				return fmt.Errorf("%s: provenance human_confirmed requires --confirm-human and interactive confirmation", name)
			}
			if confirmHuman {
				if !directFlags && input == "-" {
					return fmt.Errorf("%s: --confirm-human requires --from-json to read from a file so stdin remains interactive", name)
				}
				if in.Provenance != "" && in.Provenance != project.MemoryProvenanceHumanConfirmed {
					return fmt.Errorf("%s: --confirm-human conflicts with provenance %q", name, in.Provenance)
				}
				if !isTTY(cmd.InOrStdin(), cmd.ErrOrStderr()) {
					return fmt.Errorf("%s: --confirm-human requires an interactive terminal", name)
				}
				if _, err := fmt.Fprint(cmd.ErrOrStderr(), "This will store the declaration as approved with human_confirmed provenance. Type CONFIRMAR to continue: "); err != nil {
					return fmt.Errorf("%s: write confirmation prompt: %w", name, err)
				}
				answer, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && err != io.EOF {
					return fmt.Errorf("%s: read human confirmation: %w", name, err)
				}
				if strings.TrimSpace(answer) != "CONFIRMAR" {
					return fmt.Errorf("%s: human confirmation was not provided", name)
				}
				in.Provenance = project.MemoryProvenanceHumanConfirmed
			}
			in.AllowOther = allowOther
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			result, err := rememberProject(cmd, ws.Dir, in)
			if err != nil {
				var required *knowledge.ProjectCategoryApprovalRequired
				if errors.As(err, &required) {
					response := struct {
						Code   string `json:"result_code"`
						Stored bool   `json:"stored"`
						*knowledge.ProjectCategoryApprovalRequired
					}{"category_approval_required", false, required}
					if writeErr := writeJSON(cmd, response); writeErr != nil {
						return writeErr
					}
				}
				return err
			}
			return writeJSON(cmd, result)
		},
	}
	cmd.Flags().StringVar(&input, "from-json", "-", "JSON input file or - for stdin")
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().StringVar(&category, "category", "", "memory category (e.g. decision, consideration, invariant)")
	cmd.Flags().StringVar(&title, "title", "", "short title for the project memory")
	cmd.Flags().StringVar(&content, "content", "", "detailed content/rationale for the project memory")
	cmd.Flags().StringVar(&sourceURL, "source-url", "", "source URL, file path, or ADR reference")
	cmd.Flags().BoolVar(&confirmHuman, "confirm-human", false, "interactively confirm human provenance and approved state")
	cmd.Flags().BoolVar(&allowOther, "allow-other", false, "save an unrecognized category as other after the user approves the entry")
	return cmd
}

func knowledgeRememberCommand(name, short string) *cobra.Command {
	cmd := recordCommand(name, short, false, rememberKnowledge)
	cmd.Long = knowledgeRememberLong
	cmd.Example = knowledgeRememberExample
	return cmd
}

func terminalStreamsConnected(input io.Reader, output io.Writer) bool {
	inFile, inputOK := input.(*os.File)
	outFile, outputOK := output.(*os.File)
	return inputOK && outputOK &&
		(isatty.IsTerminal(inFile.Fd()) || isatty.IsCygwinTerminal(inFile.Fd())) &&
		(isatty.IsTerminal(outFile.Fd()) || isatty.IsCygwinTerminal(outFile.Fd()))
}

func rememberKnowledge(cmd *cobra.Command, _ string, in knowledge.RememberKnowledgeInput) (any, error) {
	path := storage.KnowledgeDBPath()
	db, err := sqlite.Open(path, sqlite.ScopeKnowledge)
	if err != nil {
		return nil, wrapStorageAccessError(path, err)
	}
	defer db.Close()
	return knowledge.NewService(store.NewKnowledgeStoreSQLite(db, nil)).RememberKnowledge(cmd.Context(), in)
}

func relationCommand[I any](name, short string, run func(*cobra.Command, *relations.Service, I) (any, error)) *cobra.Command {
	return recordCommand(name, short, true, func(cmd *cobra.Command, dir string, in I) (any, error) {
		pdb, err := openRecordProject(dir)
		if err != nil {
			return nil, err
		}
		defer pdb.Close()
		kdb, err := sqlite.Open(storage.KnowledgeDBPath(), sqlite.ScopeKnowledge)
		if err != nil {
			return nil, err
		}
		defer kdb.Close()
		svc := relations.NewService(store.NewRelationRepositorySQLite(pdb, kdb))
		if err := svc.SyncPDD(cmd.Context(), dir); err != nil {
			return nil, err
		}
		return run(cmd, svc, in)
	})
}

func createRelation(cmd *cobra.Command, svc *relations.Service, in relations.Relation) (any, error) {
	in.Provenance = relations.ProvenanceAgent
	rel, err := svc.Create(cmd.Context(), in)
	return map[string]any{"relation": rel}, err
}

type relatedRequest struct {
	Reference relations.Reference `json:"reference"`
	Direction relations.Direction `json:"direction"`
	Limit     int                 `json:"limit"`
}

func relatedRecords(cmd *cobra.Command, svc *relations.Service, in relatedRequest) (any, error) {
	if in.Direction == "" {
		in.Direction = relations.DirectionBoth
	}
	records, err := svc.Related(cmd.Context(), in.Reference, in.Direction, in.Limit)
	return map[string]any{"records": records, "count": len(records)}, err
}

func catalogReportCommand[T any](name, short string, report func(context.Context, *orchdelegation.Config) (T, error)) *cobra.Command {
	var workspace string
	cmd := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			cfg, closeConfig, err := commandDelegationConfig(cmd, ws.Dir, "pandorx "+name)
			if err != nil {
				return err
			}
			defer closeConfig()
			result, err := report(cmd.Context(), &cfg)
			if err != nil {
				return err
			}
			return writeJSON(cmd, result)
		}}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	return cmd
}
