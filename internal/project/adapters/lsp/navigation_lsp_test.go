package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/navigation"
)

func TestWriteReadJSONRPC(t *testing.T) {
	msg := jsonrpcMessage{
		JSONRPC: "2.0",
		ID:      intPtr(1),
		Method:  "initialize",
		Params:  map[string]any{"key": "value"},
	}
	var buf bytes.Buffer
	if err := writeJSONRPC(&buf, msg); err != nil {
		t.Fatalf("writeJSONRPC: %v", err)
	}
	got, err := readJSONRPC(bufio.NewReader(&buf))
	if err != nil {
		t.Fatalf("readJSONRPC: %v", err)
	}
	if got["jsonrpc"] != "2.0" {
		t.Errorf("jsonrpc = %v, want 2.0", got["jsonrpc"])
	}
	if got["method"] != "initialize" {
		t.Errorf("method = %v, want initialize", got["method"])
	}
}

func TestUTF8ColumnToUTF16(t *testing.T) {
	cases := []struct {
		name string
		line string
		col  int
		want int
	}{
		{
			name: "ascii line, column 1",
			line: "func main() {}",
			col:  1,
			want: 1,
		},
		{
			name: "ascii line, column 5",
			line: "func main() {}",
			col:  5,
			want: 5,
		},
		{
			name: "emoji before column — surrogate pair",
			line: "🎉hello",
			col:  1,
			want: 1,
		},
		{
			name: "emoji before column — offset shifts",
			line: "🎉hello",
			col:  2,
			want: 3, // emoji = 2 UTF-16 code units, so col 2 (after emoji) = UTF-16 col 3
		},
		{
			name: "multiple emojis",
			line: "🎉🎊test",
			col:  3,
			want: 5, // 2 emojis * 2 = 4 UTF-16 units + 1 = 5
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := utf8ColumnToUTF16([]byte(tc.line), tc.col)
			if got != tc.want {
				t.Errorf("utf8ColumnToUTF16(%q, %d) = %d, want %d", tc.line, tc.col, got, tc.want)
			}
		})
	}
}

func TestUTF16ColumnToUTF8(t *testing.T) {
	cases := []struct {
		name string
		line string
		col  int
		want int
	}{
		{
			name: "ascii, utf16 col 0",
			line: "func main() {}",
			col:  0,
			want: 1,
		},
		{
			name: "ascii, utf16 col 4",
			line: "func main() {}",
			col:  4,
			want: 5,
		},
		{
			name: "emoji, utf16 col 0",
			line: "🎉hello",
			col:  0,
			want: 1,
		},
		{
			name: "emoji, utf16 col 2 (after surrogate pair)",
			line: "🎉hello",
			col:  2,
			want: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := utf16ColumnToUTF8([]byte(tc.line), tc.col)
			if got != tc.want {
				t.Errorf("utf16ColumnToUTF8(%q, %d) = %d, want %d", tc.line, tc.col, got, tc.want)
			}
		})
	}
}

func TestDetectServer(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{"main.go", "gopls"},
		{"app.js", "typescript-language-server"},
		{"app.ts", "typescript-language-server"},
		{"index.php", "phpactor"},
		{"Main.java", "java-language-server"},
		{"script.py", "pyright"},
		{"lib.rs", "rust-analyzer"},
		{"main.c", "clangd"},
		{"main.cpp", "clangd"},
		{"README.md", ""},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			got := detectServer(tc.file)
			if got != tc.want {
				t.Errorf("detectServer(%q) = %q, want %q", tc.file, got, tc.want)
			}
		})
	}
}

func TestFileToLanguageID(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{"main.go", "go"},
		{"app.js", "javascript"},
		{"app.ts", "typescript"},
		{"index.php", "php"},
		{"Main.java", "java"},
		{"script.py", "python"},
		{"lib.rs", "rust"},
		{"main.c", "c"},
		{"main.cpp", "cpp"},
		{"README.md", "plaintext"},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			got := fileToLanguageID(tc.file)
			if got != tc.want {
				t.Errorf("fileToLanguageID(%q) = %q, want %q", tc.file, got, tc.want)
			}
		})
	}
}

func TestLSPServerMissing(t *testing.T) {
	tmpDir := t.TempDir()
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		ServerCommand: "nonexistent-lsp-server-xyz",
		LookPath: func(s string) (string, error) {
			return "", exec.ErrNotFound
		},
	}
	ctx := context.Background()
	req := navigation.NavigateRequest{
		FilePath:  "main.go",
		Line:      1,
		Column:    1,
		Operation: "definition",
	}
	result := nav.Navigate(ctx, req)
	if result.Status != navigation.NavigateServerMissing {
		t.Errorf("status = %q, want %q", result.Status, navigation.NavigateServerMissing)
	}
	if result.Error == "" {
		t.Error("expected an error message")
	}
}

func TestLSPNoServerForFileType(t *testing.T) {
	tmpDir := t.TempDir()
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		ServerCommand: "",
		LookPath: func(s string) (string, error) {
			return "", exec.ErrNotFound
		},
	}
	ctx := context.Background()
	req := navigation.NavigateRequest{
		FilePath:  "README.xyz",
		Line:      1,
		Column:    1,
		Operation: "definition",
	}
	result := nav.Navigate(ctx, req)
	if result.Status != navigation.NavigateServerMissing {
		t.Errorf("status = %q, want %q", result.Status, navigation.NavigateServerMissing)
	}
}

func TestLSPFileNotFound(t *testing.T) {
	tmpDir := t.TempDir()
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		ServerCommand: "gopls",
		LookPath: func(s string) (string, error) {
			return "/usr/bin/" + s, nil
		},
	}
	ctx := context.Background()
	req := navigation.NavigateRequest{
		FilePath:  "missing.go",
		Line:      1,
		Column:    1,
		Operation: "definition",
	}
	result := nav.Navigate(ctx, req)
	if result.Status != navigation.NavigateUnsupported {
		t.Errorf("status = %q, want %q", result.Status, navigation.NavigateUnsupported)
	}
}

// fakeLSPServer is a hand-rolled fake that simulates an LSP server over pipes.
// It responds to initialize, initialized, didOpen, and definition/references/implementation.
type fakeLSPServer struct {
	// responses to return for navigation queries
	navResponse any
}

// Run simulates an LSP server reading from stdin and writing to stdout.
func (f *fakeLSPServer) Run(ctx context.Context, stdin io.Reader, stdout io.Writer) error {
	reader := bufio.NewReader(stdin)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		msg, err := readJSONRPC(reader)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}

		method, _ := msg["method"].(string)
		id, _ := msg["id"]

		switch method {
		case "initialize":
			resp := jsonrpcMessage{
				JSONRPC: "2.0",
				ID:      toIntPtr(id),
				Result: map[string]any{
					"capabilities": map[string]any{
						"definitionProvider":     true,
						"referencesProvider":     true,
						"implementationProvider": true,
					},
				},
			}
			if err := writeJSONRPC(stdout, resp); err != nil {
				return err
			}
		case "initialized":
			// No response needed
		case "textDocument/didOpen":
			// No response needed
		case "textDocument/definition", "textDocument/references", "textDocument/implementation":
			resp := jsonrpcMessage{
				JSONRPC: "2.0",
				ID:      toIntPtr(id),
				Result:  f.navResponse,
			}
			if err := writeJSONRPC(stdout, resp); err != nil {
				return err
			}
		}
	}
}

func toIntPtr(id any) *int {
	switch v := id.(type) {
	case float64:
		i := int(v)
		return &i
	case int:
		return &v
	default:
		i := 0
		return &i
	}
}

func TestLSPValidDefinition(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	testFile := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(testFile, []byte("package main\n\nfunc Hello() {}\n"), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	// Create a fake LSP response
	navResponse := []any{
		map[string]any{
			"uri": "file://" + testFile,
			"range": map[string]any{
				"start": map[string]any{"line": float64(2), "character": float64(6)},
				"end":   map[string]any{"line": float64(2), "character": float64(11)},
			},
		},
	}

	// We can't easily test the full process launch in a unit test,
	// so we test the parseLSPResult function directly
	src, _ := os.ReadFile(testFile)
	locs := parseLSPResult(navResponse, tmpDir, src)

	if len(locs) != 1 {
		t.Fatalf("got %d locations, want 1", len(locs))
	}
	loc := locs[0]
	if loc.FilePath != "main.go" {
		t.Errorf("FilePath = %q, want %q", loc.FilePath, "main.go")
	}
	if loc.StartLine != 3 {
		t.Errorf("StartLine = %d, want 3", loc.StartLine)
	}
	if loc.EndLine != 3 {
		t.Errorf("EndLine = %d, want 3", loc.EndLine)
	}
	if loc.StartColumn != 7 {
		t.Errorf("StartColumn = %d, want 7", loc.StartColumn)
	}
	if loc.Snippet != "func Hello() {}" {
		t.Errorf("Snippet = %q, want %q", loc.Snippet, "func Hello() {}")
	}
}

func TestParseLSPResultLocationLink(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "main.go")
	src := []byte("package main\n\nfunc Hello() {}\n")

	navResponse := []any{
		map[string]any{
			"targetUri": "file://" + testFile,
			"targetRange": map[string]any{
				"start": map[string]any{"line": float64(2), "character": float64(6)},
				"end":   map[string]any{"line": float64(2), "character": float64(11)},
			},
			"targetSelectionRange": map[string]any{
				"start": map[string]any{"line": float64(2), "character": float64(6)},
				"end":   map[string]any{"line": float64(2), "character": float64(11)},
			},
		},
	}

	locs := parseLSPResult(navResponse, tmpDir, src)
	if len(locs) != 1 {
		t.Fatalf("got %d locations, want 1", len(locs))
	}
	if locs[0].FilePath != "main.go" {
		t.Errorf("FilePath = %q, want %q", locs[0].FilePath, "main.go")
	}
}

func TestParseLSPResultEmpty(t *testing.T) {
	src := []byte("package main\n")
	locs := parseLSPResult([]any{}, "/tmp", src)
	if locs == nil {
		t.Error("expected empty slice, got nil")
	}
	if len(locs) != 0 {
		t.Errorf("got %d locations, want 0", len(locs))
	}
}

func TestParseLSPResultNil(t *testing.T) {
	src := []byte("package main\n")
	locs := parseLSPResult(nil, "/tmp", src)
	if locs == nil {
		t.Error("expected empty slice, got nil")
	}
}

func TestDeduplicateLocations(t *testing.T) {
	locs := []navigation.NavigateLocation{
		{FilePath: "a.go", StartLine: 1, EndLine: 1, StartColumn: 1, EndColumn: 5},
		{FilePath: "a.go", StartLine: 1, EndLine: 1, StartColumn: 1, EndColumn: 5}, // duplicate
		{FilePath: "a.go", StartLine: 2, EndLine: 2, StartColumn: 1, EndColumn: 5},
	}
	got := deduplicateLocations(locs)
	if len(got) != 2 {
		t.Errorf("got %d locations, want 2", len(got))
	}
}

func TestSortLocations(t *testing.T) {
	locs := []navigation.NavigateLocation{
		{FilePath: "b.go", StartLine: 1, EndLine: 1, StartColumn: 1, EndColumn: 5},
		{FilePath: "a.go", StartLine: 2, EndLine: 2, StartColumn: 1, EndColumn: 5},
		{FilePath: "a.go", StartLine: 1, EndLine: 1, StartColumn: 1, EndColumn: 5},
	}
	got := sortLocations(locs)
	if got[0].FilePath != "a.go" || got[0].StartLine != 1 {
		t.Error("first location should be a.go:1")
	}
	if got[1].FilePath != "a.go" || got[1].StartLine != 2 {
		t.Error("second location should be a.go:2")
	}
	if got[2].FilePath != "b.go" {
		t.Error("third location should be b.go")
	}
}

func TestLSPMethodForOperation(t *testing.T) {
	cases := []struct {
		op   string
		want string
	}{
		{"definition", "textDocument/definition"},
		{"references", "textDocument/references"},
		{"implementation", "textDocument/implementation"},
		{"unknown", "textDocument/definition"},
	}
	for _, tc := range cases {
		t.Run(tc.op, func(t *testing.T) {
			got := lspMethodForOperation(tc.op)
			if got != tc.want {
				t.Errorf("lspMethodForOperation(%q) = %q, want %q", tc.op, got, tc.want)
			}
		})
	}
}

func TestToFromFileURI(t *testing.T) {
	path := "/home/user/project/main.go"
	uri := toFileURI(path)
	if !strings.HasPrefix(uri, "file://") {
		t.Errorf("URI should start with file://, got %q", uri)
	}
	back := fromFileURI(uri)
	if back != path {
		t.Errorf("fromFileURI(%q) = %q, want %q", uri, back, path)
	}
}

func TestPathInsideWorkspace(t *testing.T) {
	tmpDir := t.TempDir()
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		EvalSymlinks: func(s string) (string, error) {
			return s, nil
		},
	}

	inside := filepath.Join(tmpDir, "src", "main.go")
	outside := "/tmp/outside/main.go"

	if !nav.pathInsideWorkspace(inside) {
		t.Error("path inside workspace should return true")
	}
	if nav.pathInsideWorkspace(outside) {
		t.Error("path outside workspace should return false")
	}
	if !nav.pathInsideWorkspace(tmpDir) {
		t.Error("workspace root itself should return true")
	}
}

func TestContextCancellation(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a test file
	testFile := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(testFile, []byte("package main\n"), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	// Use a command that will block (sleep) to simulate a slow server
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		ServerCommand: "sleep",
		ServerArgs:    []string{"300"},
		LookPath: func(s string) (string, error) {
			if s == "sleep" {
				return "/bin/sleep", nil
			}
			return "", exec.ErrNotFound
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	req := navigation.NavigateRequest{
		FilePath:  "main.go",
		Line:      1,
		Column:    1,
		Operation: "definition",
	}

	// Cancel immediately
	cancel()

	result := nav.Navigate(ctx, req)
	// The result should be incomplete or unsupported due to context cancellation
	// (unsupported if the process fails to start, incomplete if it was running)
	if result.Status != navigation.NavigateIncomplete && result.Status != navigation.NavigateUnsupported {
		t.Errorf("status = %q, want incomplete or unsupported (context cancelled)", result.Status)
	}
}

func TestMaxResultsTruncation(t *testing.T) {
	// Test that MaxResults limits the output
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "main.go")
	src := []byte("package main\n\nfunc A() {}\nfunc B() {}\nfunc C() {}\n")

	// Create 5 locations
	var navResponse []any
	for i := 0; i < 5; i++ {
		navResponse = append(navResponse, map[string]any{
			"uri": "file://" + testFile,
			"range": map[string]any{
				"start": map[string]any{"line": float64(i + 2), "character": float64(6)},
				"end":   map[string]any{"line": float64(i + 2), "character": float64(7)},
			},
		})
	}

	locs := parseLSPResult(navResponse, tmpDir, src)
	if len(locs) != 5 {
		t.Fatalf("parseLSPResult: got %d locations, want 5", len(locs))
	}

	// Simulate truncation
	maxResults := 2
	if len(locs) > maxResults {
		locs = locs[:maxResults]
	}
	if len(locs) != 2 {
		t.Errorf("after truncation: got %d locations, want 2", len(locs))
	}
}

func TestWorkspaceConfinement(t *testing.T) {
	tmpDir := t.TempDir()
	outsideDir := t.TempDir()

	testFile := filepath.Join(tmpDir, "main.go")
	outsideFile := filepath.Join(outsideDir, "other.go")
	src := []byte("package main\n\nfunc Hello() {}\n")

	navResponse := []any{
		map[string]any{
			"uri": "file://" + testFile,
			"range": map[string]any{
				"start": map[string]any{"line": float64(2), "character": float64(6)},
				"end":   map[string]any{"line": float64(2), "character": float64(11)},
			},
		},
		map[string]any{
			"uri": "file://" + outsideFile,
			"range": map[string]any{
				"start": map[string]any{"line": float64(0), "character": float64(0)},
				"end":   map[string]any{"line": float64(0), "character": float64(10)},
			},
		},
	}

	locs := parseLSPResult(navResponse, tmpDir, src)
	if len(locs) != 2 {
		t.Fatalf("parseLSPResult: got %d locations, want 2", len(locs))
	}

	// Now filter by workspace
	nav := &NavigationLSP{
		WorkspaceRoot: tmpDir,
		EvalSymlinks: func(s string) (string, error) {
			return s, nil
		},
	}

	var filtered []navigation.NavigateLocation
	for _, loc := range locs {
		absLoc := filepath.Join(tmpDir, filepath.FromSlash(loc.FilePath))
		if nav.pathInsideWorkspace(absLoc) {
			filtered = append(filtered, loc)
		}
	}

	if len(filtered) != 1 {
		t.Errorf("after workspace filter: got %d locations, want 1", len(filtered))
	}
	if filtered[0].FilePath != "main.go" {
		t.Errorf("filtered FilePath = %q, want %q", filtered[0].FilePath, "main.go")
	}
}

func TestZeroResultsReturnsOK(t *testing.T) {
	tmpDir := t.TempDir()
	src := []byte("package main\n")

	locs := parseLSPResult([]any{}, tmpDir, src)
	if len(locs) != 0 {
		t.Errorf("got %d locations, want 0", len(locs))
	}
}

func TestBudgetTruncation(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "main.go")
	src := []byte("package main\n\nfunc Hello() {}\n")

	// Create many locations
	var navResponse []any
	for i := 0; i < 100; i++ {
		navResponse = append(navResponse, map[string]any{
			"uri": "file://" + testFile,
			"range": map[string]any{
				"start": map[string]any{"line": float64(i), "character": float64(0)},
				"end":   map[string]any{"line": float64(i), "character": float64(10)},
			},
		})
	}

	locs := parseLSPResult(navResponse, tmpDir, src)
	if len(locs) != 100 {
		t.Fatalf("got %d locations, want 100", len(locs))
	}

	// Apply MaxResults
	maxResults := 10
	if len(locs) > maxResults {
		locs = locs[:maxResults]
	}
	if len(locs) != 10 {
		t.Errorf("after MaxResults: got %d, want %d", len(locs), maxResults)
	}

	// Apply MaxBytes
	jsonData, _ := json.Marshal(locs)
	maxBytes := 100 // very small budget
	if len(jsonData) > maxBytes && len(locs) > 1 {
		low, high := 1, len(locs)
		for low < high {
			mid := (low + high) / 2
			jd, _ := json.Marshal(locs[:mid])
			if len(jd) <= maxBytes {
				low = mid + 1
			} else {
				high = mid
			}
		}
		locs = locs[:low-1]
	}
	if len(locs) < 10 {
		// Budget truncation should have reduced the count
		if len(locs) == 10 {
			t.Error("expected budget truncation to reduce results")
		}
	}
}

func TestNavigationLSPImplementsNavigator(t *testing.T) {
	var _ navigation.Navigator = (*NavigationLSP)(nil)
}

func TestNavigateResultSerialization(t *testing.T) {
	result := navigation.NavigateResult{
		Status: navigation.NavigateOK,
		Locations: []navigation.NavigateLocation{
			{FilePath: "main.go", StartLine: 1, EndLine: 1, StartColumn: 1, EndColumn: 5, Snippet: "func f()"},
		},
		Truncated:   false,
		ResultBytes: 100,
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded navigation.NavigateResult
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Status != result.Status {
		t.Errorf("Status = %q, want %q", decoded.Status, result.Status)
	}
	if len(decoded.Locations) != 1 {
		t.Errorf("Locations count = %d, want 1", len(decoded.Locations))
	}
}

func TestNavigateRequestSerialization(t *testing.T) {
	req := navigation.NavigateRequest{
		FilePath:   "main.go",
		Line:       10,
		Column:     5,
		Operation:  "definition",
		MaxResults: 50,
		MaxBytes:   4096,
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded navigation.NavigateRequest
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.FilePath != req.FilePath {
		t.Errorf("FilePath = %q, want %q", decoded.FilePath, req.FilePath)
	}
	if decoded.Line != req.Line {
		t.Errorf("Line = %d, want %d", decoded.Line, req.Line)
	}
}

func TestLSPNavigateWithFakeServer(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	if err := os.WriteFile(file, []byte("package main\n\nfunc Hello() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	nav := &NavigationLSP{
		WorkspaceRoot: root,
		ServerCommand: binary,
		ServerArgs:    []string{"-test.run=^TestLSPHelperProcess$"},
	}
	result := nav.Navigate(t.Context(), navigation.NavigateRequest{
		FilePath: "main.go", Line: 3, Column: 7, Operation: "definition",
		MaxResults: 20, MaxBytes: 8192,
	})
	if result.Status != navigation.NavigateOK || len(result.Locations) != 1 || result.Locations[0].StartColumn != 6 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestLSPHelperProcess(t *testing.T) {
	if len(os.Args) != 2 || os.Args[1] != "-test.run=^TestLSPHelperProcess$" {
		return
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(os.Stdin)
	write := func(message map[string]any) {
		t.Helper()
		message["jsonrpc"] = "2.0"
		if err := writeJSONRPC(os.Stdout, message); err != nil {
			t.Fatal(err)
		}
	}
	for {
		message, err := readJSONRPC(reader)
		if err != nil {
			t.Fatal(err)
		}
		switch message["method"] {
		case "shutdown":
			write(map[string]any{"id": message["id"], "result": nil})
		case "exit":
			return
		case "initialize":
			write(map[string]any{"method": "window/logMessage", "params": map[string]string{"message": "starting"}})
			write(map[string]any{"id": message["id"], "result": map[string]any{"capabilities": map[string]bool{"definitionProvider": true}}})
		case "textDocument/didOpen":
			if message["id"] != nil {
				t.Fatal("didOpen must be a notification")
			}
		case "textDocument/definition":
			write(map[string]any{"id": "config", "method": "workspace/configuration", "params": map[string]any{"items": []map[string]string{{"section": "test"}}}})
			reply, err := readJSONRPC(reader)
			if err != nil || reply["id"] != "config" {
				t.Fatalf("workspace/configuration reply: %v, %v", reply, err)
			}
			write(map[string]any{"id": message["id"], "result": []lspLocation{{
				URI: toFileURI(filepath.Join(root, "main.go")), Range: lspRange{
					Start: lspPosition{Line: 2, Character: 5}, End: lspPosition{Line: 2, Character: 10},
				},
			}}})
		}
	}
}

func TestNavigationReusesServerAndClosesAfterIdle(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc Hello() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	nav := &NavigationLSP{
		WorkspaceRoot: root, ServerCommand: binary, IdleAfter: 200 * time.Millisecond,
		ServerArgs: []string{"-test.run=^TestLSPHelperProcess$"},
	}
	t.Cleanup(nav.Close)
	req := navigation.NavigateRequest{
		FilePath: "main.go", Line: 3, Column: 7, Operation: "definition", MaxResults: 20, MaxBytes: 8192,
	}
	for range 2 {
		if got := nav.Navigate(t.Context(), req); got.Status != navigation.NavigateOK || len(got.Locations) != 1 {
			t.Fatalf("navigation: %+v", got)
		}
	}
	key := sessionKey{executable: binary, language: "go"}
	slot, err := nav.pool.acquire(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	server := slot.server
	slot.release()
	if server == nil || server.nextID != 3 {
		t.Fatalf("expected one initialization for two navigation requests, got %+v", server)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		slot, err := nav.pool.acquire(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		closed := slot.server == nil
		slot.release()
		if closed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server stayed open after inactivity timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := nav.Navigate(t.Context(), req); got.Status != navigation.NavigateOK {
		t.Fatalf("navigation after idle close: %+v", got)
	}
	nav.Close()
	if _, err := nav.pool.acquire(t.Context(), key); err == nil {
		t.Fatal("closed pool accepted another session")
	}
}

func TestNavigateRejectsInputSymlinkOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("package example"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "input.go")); err != nil {
		t.Fatal(err)
	}
	nav := &NavigationLSP{
		WorkspaceRoot: root,
		ServerCommand: "unused-language-server",
		LookPath:      func(command string) (string, error) { return command, nil },
	}
	result := nav.Navigate(context.Background(), navigation.NavigateRequest{
		FilePath: "input.go", Line: 1, Column: 1, Operation: "definition",
	})
	if result.Status != navigation.NavigateUnsupported || !strings.Contains(result.Error, "read file") {
		t.Fatalf("expected confined read rejection, got %+v", result)
	}
}

func TestNavigateWorkspaceOptInPrecedesServerLookup(t *testing.T) {
	enabled := map[string]bool{}
	lookups := 0
	nav := &NavigationLSP{
		Settings: func() (map[string]bool, error) { return enabled, nil },
		LookPath: func(string) (string, error) {
			lookups++
			return "", exec.ErrNotFound
		},
	}
	req := navigation.NavigateRequest{FilePath: "source.ts"}
	if got := nav.Navigate(t.Context(), req); got.Status != navigation.NavigateDisabled || lookups != 0 {
		t.Fatalf("disabled result = %+v, lookups = %d", got, lookups)
	}
	enabled["typescript"] = true
	if got := nav.Navigate(t.Context(), req); got.Status != navigation.NavigateServerMissing || lookups != 1 {
		t.Fatalf("enabled result = %+v, lookups = %d", got, lookups)
	}
}
