package codeindex

import (
	"context"
	"fmt"
	"strings"
)

type LookupResult struct {
	Results []SymbolEntry `json:"results" jsonschema:"matched symbols"`
	Count   int           `json:"count" jsonschema:"number of results"`
}

// SymbolLookup reads matching symbols from the project index.
type SymbolLookup interface {
	LookupSymbols(context.Context, string, string) ([]SymbolEntry, error)
}

// Lookup returns a stable result shape, including when the index is empty.
func Lookup(ctx context.Context, index SymbolLookup, name, kind string) (LookupResult, error) {
	return LookupWithFallback(ctx, index, nil, name, kind)
}

// LookupWithFallback queries the primary symbol index first and falls back to
// a secondary provider (e.g., LSP workspace/symbol) when primary returns no hits.
func LookupWithFallback(ctx context.Context, index, fallback SymbolLookup, name, kind string) (LookupResult, error) {
	if strings.TrimSpace(name) == "" {
		return LookupResult{}, fmt.Errorf("lookup_symbol: symbol query is required")
	}
	hits, err := index.LookupSymbols(ctx, name, kind)
	if err != nil {
		return LookupResult{}, fmt.Errorf("lookup_symbol: %w", err)
	}
	if len(hits) == 0 && fallback != nil {
		hits, err = fallback.LookupSymbols(ctx, name, kind)
		if err != nil {
			return LookupResult{}, fmt.Errorf("lookup_symbol: fallback: %w", err)
		}
	}
	if hits == nil {
		hits = []SymbolEntry{}
	}
	return LookupResult{Results: hits, Count: len(hits)}, nil
}
