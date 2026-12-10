package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

const retiredMCPServerImportPath = "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/mcpserver"

func TestCommandsDoNotCallMCPDelegate(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller() could not locate the test source")
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(source), "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		mcpNames := map[string]bool{}
		for _, imported := range file.Imports {
			importPath, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				t.Fatalf("unquote import %s: %v", imported.Path.Value, err)
			}
			if importPath != retiredMCPServerImportPath {
				continue
			}
			name := filepath.Base(importPath)
			if imported.Name != nil {
				name = imported.Name.Name
			}
			mcpNames[name] = true
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Delegate" {
				return true
			}
			pkg, ok := selector.X.(*ast.Ident)
			if ok && mcpNames[pkg.Name] {
				t.Errorf("%s calls the MCP adapter's Delegate instead of the use case", path)
			}
			return true
		})
	}
}

// TestTheCLIDoesNotImportTheMCPAdapter keeps the CLI independent of MCP transport code.
func TestTheCLIDoesNotImportTheMCPAdapter(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller() could not locate the test source")
	}
	cmdDir := filepath.Dir(source)
	cliDir := filepath.Join(cmdDir, "..", "..", "internal", "orchestration", "adapters", "cli")
	allowed := map[string]bool{"delegation_architecture_test.go": true}
	for _, dir := range []string{cmdDir, cliDir} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if allowed[filepath.Base(path)] {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			for _, imported := range file.Imports {
				if p, _ := strconv.Unquote(imported.Path.Value); p == retiredMCPServerImportPath {
					t.Errorf("%s imports the MCP adapter; use the delegation package", path)
				}
			}
		}
	}
}
