package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/navigation"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/symbols"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type recordingNavigator struct{ request navigation.NavigateRequest }

func (n *recordingNavigator) Navigate(_ context.Context, req navigation.NavigateRequest) navigation.NavigateResult {
	n.request = req
	return navigation.NavigateResult{Status: navigation.NavigateOK, Locations: []navigation.NavigateLocation{{FilePath: "target.go", StartLine: 5}}}
}
func TestCodeNavigateUsesSelectedWorkspaceAndCloses(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_WORKSPACE", t.TempDir())
	for _, operation := range []string{"definition", "references", "implementation"} {
		t.Run(operation, func(t *testing.T) {
			closed := false
			stub := &recordingNavigator{}
			cmd := newCodeCmd(func(dir string) (navigation.Navigator, func()) {
				expected, err := filepath.EvalSymlinks(workspace)
				if err != nil || dir != expected {
					t.Fatalf("workspace %q; expected %q: %v", dir, expected, err)
				}
				return stub, func() { closed = true }
			})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs([]string{"navigate", operation, "fixture.go", "--workspace", workspace, "--line", "3", "--column", "2", "--max-results", "7"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			var got navigation.NavigateResult
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Status != navigation.NavigateOK || len(got.Locations) != 1 || !closed {
				t.Fatalf("result=%s closed=%t err=%v", out.String(), closed, err)
			}
			if stub.request.FilePath != "fixture.go" || stub.request.Operation != operation || stub.request.Line != 3 || stub.request.Column != 2 || stub.request.MaxResults != 7 {
				t.Fatalf("request=%+v", stub.request)
			}
		})
	}
}
func TestCodeLookupUsesPersistentIndexAndKind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "symbols.db")
	t.Setenv("PANDORX_DB", path)
	db, err := sqlite.Open(path, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewSymbolsRepositorySQLite(db)
	err = repo.ReplaceFileSymbols(t.Context(), "fixture.go", "hash", []symbols.SymbolEntry{{SymbolName: "Basalt", Kind: "func", StartLine: 3}, {SymbolName: "BasaltType", Kind: "struct"}})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	cmd := NewCodeCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"lookup", "Basalt", "--kind", "func"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Results []symbols.SymbolEntry
		Count   int
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Count != 1 || len(got.Results) != 1 || got.Results[0].StartLine != 3 {
		t.Fatalf("result=%s err=%v", out.String(), err)
	}
}
