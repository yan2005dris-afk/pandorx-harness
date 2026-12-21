package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/codeindex"
)

// SymbolRPC executes an LSP JSON-RPC method against a language server and returns the raw JSON result.
type SymbolRPC func(ctx context.Context, method string, params any) (json.RawMessage, error)

// SymbolsLSP adapts LSP textDocument/documentSymbol and workspace/symbol responses
// to the project symbols ports for non-Go languages.
type SymbolsLSP struct {
	WorkspaceRoot string
	Call          SymbolRPC
}

var (
	_ codeindex.DocumentSymbolProvider = (*SymbolsLSP)(nil)
	_ codeindex.SymbolLookup           = (*SymbolsLSP)(nil)
)

type symbolPos struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type symbolRange struct {
	Start symbolPos `json:"start"`
	End   symbolPos `json:"end"`
}

type symbolLocation struct {
	URI   string      `json:"uri"`
	Range symbolRange `json:"range"`
}

type lspDocumentSymbol struct {
	Name           string              `json:"name"`
	Detail         string              `json:"detail"`
	Kind           int                 `json:"kind"`
	Range          symbolRange         `json:"range"`
	SelectionRange symbolRange         `json:"selectionRange"`
	Children       []lspDocumentSymbol `json:"children"`
	Location       *symbolLocation     `json:"location"`
}

// DocumentSymbols queries textDocument/documentSymbol for a workspace-relative file.
func (s *SymbolsLSP) DocumentSymbols(ctx context.Context, workspaceRoot, relPath string) ([]codeindex.SymbolEntry, error) {
	if s == nil || s.Call == nil {
		return nil, fmt.Errorf("lsp symbols: RPC transport is not configured")
	}
	root := workspaceRoot
	if strings.TrimSpace(root) == "" {
		root = s.WorkspaceRoot
	}
	absPath := filepath.Join(root, filepath.FromSlash(relPath))
	uri := "file://" + filepath.ToSlash(absPath)

	raw, err := s.Call(ctx, "textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	})
	if err != nil {
		return nil, err
	}
	return parseDocumentSymbols(raw, relPath)
}

// LookupSymbols queries workspace/symbol for matching symbols across non-Go files.
func (s *SymbolsLSP) LookupSymbols(ctx context.Context, query, kind string) ([]codeindex.SymbolEntry, error) {
	if s == nil || s.Call == nil {
		return nil, fmt.Errorf("lsp symbols: RPC transport is not configured")
	}
	raw, err := s.Call(ctx, "workspace/symbol", map[string]any{
		"query": query,
	})
	if err != nil {
		return nil, err
	}
	entries, err := parseWorkspaceSymbols(raw, s.WorkspaceRoot)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(kind) == "" {
		return entries, nil
	}
	filtered := make([]codeindex.SymbolEntry, 0, len(entries))
	for _, e := range entries {
		if strings.EqualFold(e.Kind, kind) {
			filtered = append(filtered, e)
		}
	}
	return filtered, nil
}

func parseDocumentSymbols(raw json.RawMessage, relPath string) ([]codeindex.SymbolEntry, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []codeindex.SymbolEntry{}, nil
	}
	var items []lspDocumentSymbol
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode documentSymbol response: %w", err)
	}
	out := make([]codeindex.SymbolEntry, 0, len(items))
	for _, it := range items {
		r := it.Range
		if it.Location != nil {
			r = it.Location.Range
		}
		sig := it.Name
		if strings.TrimSpace(it.Detail) != "" {
			sig = it.Name + " " + strings.TrimSpace(it.Detail)
		}
		out = append(out, codeindex.SymbolEntry{
			FilePath:   relPath,
			SymbolName: it.Name,
			Kind:       lspSymbolKindName(it.Kind),
			Signature:  sig,
			StartLine:  r.Start.Line + 1,
			EndLine:    r.End.Line + 1,
		})
	}
	return out, nil
}

func parseWorkspaceSymbols(raw json.RawMessage, workspaceRoot string) ([]codeindex.SymbolEntry, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []codeindex.SymbolEntry{}, nil
	}
	var items []lspDocumentSymbol
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode workspace/symbol response: %w", err)
	}
	out := make([]codeindex.SymbolEntry, 0, len(items))
	for _, it := range items {
		relPath := ""
		var r symbolRange
		if it.Location != nil {
			r = it.Location.Range
			relPath = uriToWorkspaceRel(it.Location.URI, workspaceRoot)
		}
		out = append(out, codeindex.SymbolEntry{
			FilePath:   relPath,
			SymbolName: it.Name,
			Kind:       lspSymbolKindName(it.Kind),
			Signature:  it.Name,
			StartLine:  r.Start.Line + 1,
			EndLine:    r.End.Line + 1,
		})
	}
	return out, nil
}

func uriToWorkspaceRel(rawURI, workspaceRoot string) string {
	u, err := url.Parse(rawURI)
	if err != nil || u.Scheme != "file" {
		return rawURI
	}
	if strings.TrimSpace(workspaceRoot) == "" {
		return filepath.ToSlash(u.Path)
	}
	rel, err := filepath.Rel(workspaceRoot, u.Path)
	if err != nil {
		return filepath.ToSlash(u.Path)
	}
	return filepath.ToSlash(rel)
}

func lspSymbolKindName(kind int) string {
	switch kind {
	case 5:
		return "class"
	case 6:
		return "method"
	case 11:
		return "interface"
	case 12:
		return "func"
	case 14:
		return "const"
	case 23:
		return "struct"
	default:
		return "symbol"
	}
}
