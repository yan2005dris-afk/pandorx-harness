package lsp

import (
	"context"
	"encoding/json"
	"testing"
)

func TestSymbolsLSPDocumentSymbolsAndLookup(t *testing.T) {
	t.Run("parses textDocument/documentSymbol for non-Go files", func(t *testing.T) {
		adapter := &SymbolsLSP{
			WorkspaceRoot: "/repo",
			Call: func(_ context.Context, method string, _ any) (json.RawMessage, error) {
				if method != "textDocument/documentSymbol" {
					t.Fatalf("unexpected method: %s", method)
				}
				return json.RawMessage(`[
					{"name":"greet","detail":"(name: string): string","kind":12,"range":{"start":{"line":2,"character":0},"end":{"line":5,"character":1}}},
					{"name":"UserService","kind":5,"range":{"start":{"line":7,"character":0},"end":{"line":20,"character":1}}}
				]`), nil
			},
		}

		entries, err := adapter.DocumentSymbols(context.Background(), "/repo", "src/app.ts")
		if err != nil {
			t.Fatalf("DocumentSymbols: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("expected 2 entries, got %d", len(entries))
		}
		if entries[0].SymbolName != "greet" || entries[0].Kind != "func" || entries[0].StartLine != 3 {
			t.Fatalf("unexpected first entry: %+v", entries[0])
		}
		if entries[1].SymbolName != "UserService" || entries[1].Kind != "class" || entries[1].StartLine != 8 {
			t.Fatalf("unexpected second entry: %+v", entries[1])
		}
	})

	t.Run("parses workspace/symbol and filters by kind", func(t *testing.T) {
		adapter := &SymbolsLSP{
			WorkspaceRoot: "/repo",
			Call: func(_ context.Context, method string, _ any) (json.RawMessage, error) {
				if method != "workspace/symbol" {
					t.Fatalf("unexpected method: %s", method)
				}
				return json.RawMessage(`[
					{"name":"AuthService","kind":5,"location":{"uri":"file:///repo/src/auth.ts","range":{"start":{"line":9,"character":0},"end":{"line":30,"character":1}}}},
					{"name":"authenticate","kind":12,"location":{"uri":"file:///repo/src/auth.ts","range":{"start":{"line":12,"character":2},"end":{"line":18,"character":3}}}}
				]`), nil
			},
		}

		entries, err := adapter.LookupSymbols(context.Background(), "Auth", "class")
		if err != nil {
			t.Fatalf("LookupSymbols: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("expected 1 filtered entry, got %d", len(entries))
		}
		if entries[0].SymbolName != "AuthService" || entries[0].FilePath != "src/auth.ts" || entries[0].StartLine != 10 {
			t.Fatalf("unexpected entry: %+v", entries[0])
		}
	})
}
