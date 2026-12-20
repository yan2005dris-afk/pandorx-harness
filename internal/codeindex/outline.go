package codeindex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DocumentSymbolProvider resolves top-level symbols for non-Go source files (e.g., via LSP).
type DocumentSymbolProvider interface {
	DocumentSymbols(ctx context.Context, workspaceRoot, relPath string) ([]SymbolEntry, error)
}

const (
	outlineDefaultResults = 20
	outlineMaxResults     = 100
	outlineDefaultBytes   = 8192
	outlineMaxBytes       = 32768
)

type OutlineResult struct {
	Truncated bool          `json:"truncated" jsonschema:"whether symbols were omitted by the output budget"`
	FilePath  string        `json:"file_path" jsonschema:"the file analyzed"`
	Symbols   []SymbolEntry `json:"symbols" jsonschema:"top-level symbols in the file"`
	Count     int           `json:"count" jsonschema:"number of symbols"`
}

// Outline returns the bounded AST projection of a Go file inside the workspace.
func Outline(wp, filePath string, resultLimit, byteLimit int) (OutlineResult, error) {
	return OutlineWithFallback(context.Background(), wp, filePath, resultLimit, byteLimit, nil)
}

// OutlineWithFallback returns the bounded symbol outline of a workspace file.
// Go files use the native go/ast fast path; non-Go files delegate to fallback when provided.
func OutlineWithFallback(ctx context.Context, wp, filePath string, resultLimit, byteLimit int, fallback DocumentSymbolProvider) (OutlineResult, error) {
	if strings.TrimSpace(wp) == "" {
		return OutlineResult{}, fmt.Errorf("code_outline: workspace directory is required")
	}
	if strings.TrimSpace(filePath) == "" {
		return OutlineResult{}, fmt.Errorf("code_outline: file_path is required")
	}
	isGo := strings.HasSuffix(filePath, ".go")
	if !isGo && fallback == nil {
		return OutlineResult{}, fmt.Errorf("code_outline: file %q is not a Go source file", filePath)
	}

	// Normalize and validate the path
	clean, err := NormalizeSymbolPath(filePath)
	if err != nil {
		return OutlineResult{}, fmt.Errorf("code_outline: %w", err)
	}

	workspace, err := os.OpenRoot(wp)
	if err != nil {
		return OutlineResult{}, fmt.Errorf("code_outline: open workspace: %w", err)
	}
	defer workspace.Close()
	file, err := workspace.Open(filepath.FromSlash(clean))
	if err != nil {
		if os.IsNotExist(err) {
			return OutlineResult{}, fmt.Errorf("code_outline: file %q does not exist", filePath)
		}
		return OutlineResult{}, fmt.Errorf("code_outline: read %q: %w", filePath, err)
	}

	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxSourceFileSize+1))
	if err != nil {
		return OutlineResult{}, fmt.Errorf("code_outline: read %q: %w", filePath, err)
	}
	if int64(len(data)) > MaxSourceFileSize {
		return OutlineResult{}, fmt.Errorf("code_outline: file %q exceeds max size (%d bytes)", filePath, MaxSourceFileSize)
	}

	var entries []SymbolEntry
	if isGo {
		entries, _, err = ExtractGoSymbols(clean, data)
		if err != nil {
			return OutlineResult{}, fmt.Errorf("code_outline: parse %q: %w", filePath, err)
		}
	} else {
		entries, err = fallback.DocumentSymbols(ctx, wp, clean)
		if err != nil {
			return OutlineResult{}, fmt.Errorf("code_outline: lsp %q: %w", filePath, err)
		}
	}
	if entries == nil {
		entries = []SymbolEntry{}
	}

	maxResults := resultLimit
	if maxResults <= 0 {
		maxResults = outlineDefaultResults
	}
	maxBytes := byteLimit
	if maxBytes <= 0 {
		maxBytes = outlineDefaultBytes
	}
	maxBytes = min(maxBytes, outlineMaxBytes)
	count := min(len(entries), maxResults, outlineMaxResults)
	out := OutlineResult{FilePath: clean}
	var payload []byte
	for {
		out.Symbols = entries[:count]
		out.Count = count
		out.Truncated = count < len(entries)
		payload, err = json.Marshal(out)
		if err != nil {
			return OutlineResult{}, fmt.Errorf("code_outline: marshal: %w", err)
		}
		if len(payload) <= maxBytes {
			break
		}
		if count == 0 {
			return OutlineResult{}, fmt.Errorf("code_outline: max_bytes too small for response metadata")
		}
		count--
	}
	return out, nil
}

// NormalizeSymbolPath validates and normalizes a relative file path, preventing traversal.
func NormalizeSymbolPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("path is empty")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("absolute path %q is not allowed", raw)
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	if slash == "." || slash == ".." || strings.HasPrefix(slash, "../") {
		return "", fmt.Errorf("path %q escapes workspace root", raw)
	}
	return slash, nil
}
