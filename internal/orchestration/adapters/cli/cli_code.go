package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/lsp"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/navigation"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/symbols"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func NewCodeCmd() *cobra.Command {
	return newCodeCmd(func(dir string) (navigation.Navigator, func()) {
		adapter := &lsp.NavigationLSP{WorkspaceRoot: dir, Settings: configService(dir).NavigationSettings, IdleAfter: lsp.IdleTimeout}
		return adapter, adapter.Close
	})
}

func newCodeCmd(openNavigator func(string) (navigation.Navigator, func())) *cobra.Command {
	var workspace, kind string
	group := &cobra.Command{Use: "code", Short: "Inspect symbols and navigate workspace code"}
	group.PersistentFlags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then cwd)")
	lookup := &cobra.Command{Use: "lookup SYMBOL", Short: "Search the workspace symbol index by name", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(args[0]) == "" {
				return fmt.Errorf("symbol query is required")
			}
			ws, err := resolveWorkspace(workspace)
			if err != nil {
				return err
			}
			path, err := resolveDBPath("", ws.Dir)
			if err != nil {
				return err
			}
			out := symbols.LookupResult{Results: []symbols.SymbolEntry{}}
			db, err := sqlite.OpenReadOnly(path)
			if err == nil {
				defer db.Close()
				var indexed bool
				if err := db.QueryRowContext(cmd.Context(), "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='workspace_symbols')").Scan(&indexed); err != nil {
					return err
				}
				if indexed {
					out, err = symbols.Lookup(cmd.Context(), projectsqlite.NewSymbolsRepositorySQLite(db), args[0], kind)
					if err != nil {
						return err
					}
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		}}
	lookup.Flags().StringVar(&kind, "kind", "", "filter by symbol kind")
	var maxSymbols, maxBytes int
	outline := &cobra.Command{Use: "outline FILE", Short: "Read the bounded Go AST outline", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := resolveWorkspace(workspace)
			if err != nil {
				return err
			}
			out, err := symbols.Outline(ws.Dir, args[0], maxSymbols, maxBytes)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		}}
	outline.Flags().IntVar(&maxSymbols, "max-results", 20, "symbol count limit (maximum 100)")
	outline.Flags().IntVar(&maxBytes, "max-bytes", 8192, "JSON byte limit (maximum 32768)")
	var req navigation.NavigateRequest
	navigate := &cobra.Command{Use: "navigate OPERATION FILE", Short: "Resolve definition, references or implementation via LSP", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := resolveWorkspace(workspace)
			if err != nil {
				return err
			}
			req.Operation, req.FilePath = args[0], args[1]
			navigator, closeNav := openNavigator(ws.Dir)
			defer closeNav()
			out := navigation.NewService(navigator).Navigate(cmd.Context(), req)
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		}}
	navigate.Flags().IntVar(&req.Line, "line", 0, "1-based line")
	navigate.Flags().IntVar(&req.Column, "column", 0, "1-based Unicode code point column")
	navigate.MarkFlagRequired("line")
	navigate.MarkFlagRequired("column")
	navigate.Flags().IntVar(&req.MaxResults, "max-results", 20, "location count limit (maximum 100)")
	navigate.Flags().IntVar(&req.MaxBytes, "max-bytes", 8192, "locations JSON byte limit (maximum 32768)")
	group.AddCommand(lookup, outline, navigate)
	return group
}
