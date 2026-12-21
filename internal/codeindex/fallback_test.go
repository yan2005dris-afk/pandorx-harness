package codeindex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type fakeDocSymbolProvider struct {
	entries []SymbolEntry
	err     error
	called  bool
}

func (f *fakeDocSymbolProvider) DocumentSymbols(_ context.Context, _, _ string) ([]SymbolEntry, error) {
	f.called = true
	return f.entries, f.err
}

type fakeSymbolLookup struct {
	entries []SymbolEntry
	err     error
	called  bool
}

func (f *fakeSymbolLookup) LookupSymbols(_ context.Context, _, _ string) ([]SymbolEntry, error) {
	f.called = true
	return f.entries, f.err
}

func TestOutlineWithFallback(t *testing.T) {
	t.Run("non-go file uses fallback provider with budget", func(t *testing.T) {
		dir := t.TempDir()
		tsFile := filepath.Join(dir, "app.ts")
		if err := os.WriteFile(tsFile, []byte("export function greet() {}\n"), 0o600); err != nil {
			t.Fatalf("write ts file: %v", err)
		}

		fb := &fakeDocSymbolProvider{
			entries: []SymbolEntry{
				{FilePath: "app.ts", SymbolName: "greet", Kind: "func", Signature: "function greet()", StartLine: 1, EndLine: 1},
			},
		}

		out, err := OutlineWithFallback(context.Background(), dir, "app.ts", 20, 8192, fb)
		if err != nil {
			t.Fatalf("OutlineWithFallback: %v", err)
		}
		if !fb.called {
			t.Fatal("expected fallback provider to be called for .ts file")
		}
		if out.Count != 1 || out.Symbols[0].SymbolName != "greet" {
			t.Fatalf("unexpected outline result: %+v", out)
		}
	})

	t.Run("go file uses native go/ast fast path without calling fallback", func(t *testing.T) {
		dir := t.TempDir()
		goFile := filepath.Join(dir, "main.go")
		if err := os.WriteFile(goFile, []byte("package main\nfunc Hello() {}\n"), 0o600); err != nil {
			t.Fatalf("write go file: %v", err)
		}

		fb := &fakeDocSymbolProvider{}
		out, err := OutlineWithFallback(context.Background(), dir, "main.go", 20, 8192, fb)
		if err != nil {
			t.Fatalf("OutlineWithFallback: %v", err)
		}
		if fb.called {
			t.Fatal("expected native go/ast path without calling fallback")
		}
		if out.Count != 1 || out.Symbols[0].SymbolName != "Hello" {
			t.Fatalf("unexpected outline result: %+v", out)
		}
	})

	t.Run("non-go file without fallback returns error", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := OutlineWithFallback(context.Background(), dir, "app.py", 20, 8192, nil); err == nil {
			t.Fatal("expected error for non-Go file when fallback is nil")
		}
	})
}

func TestLookupWithFallback(t *testing.T) {
	t.Run("uses fallback when primary index is empty", func(t *testing.T) {
		primary := &fakeSymbolLookup{entries: []SymbolEntry{}}
		fb := &fakeSymbolLookup{
			entries: []SymbolEntry{
				{FilePath: "src/service.ts", SymbolName: "AuthService", Kind: "class", StartLine: 10, EndLine: 40},
			},
		}

		res, err := LookupWithFallback(context.Background(), primary, fb, "AuthService", "")
		if err != nil {
			t.Fatalf("LookupWithFallback: %v", err)
		}
		if !primary.called || !fb.called {
			t.Fatalf("expected both primary (%v) and fallback (%v) to be called", primary.called, fb.called)
		}
		if res.Count != 1 || res.Results[0].SymbolName != "AuthService" {
			t.Fatalf("unexpected lookup result: %+v", res)
		}
	})

	t.Run("skips fallback when primary index has hits", func(t *testing.T) {
		primary := &fakeSymbolLookup{
			entries: []SymbolEntry{
				{FilePath: "internal/auth.go", SymbolName: "AuthService", Kind: "struct", StartLine: 5, EndLine: 12},
			},
		}
		fb := &fakeSymbolLookup{}

		res, err := LookupWithFallback(context.Background(), primary, fb, "AuthService", "")
		if err != nil {
			t.Fatalf("LookupWithFallback: %v", err)
		}
		if fb.called {
			t.Fatal("expected fallback not to be called when primary index returned hits")
		}
		if res.Count != 1 {
			t.Fatalf("expected 1 hit, got %d", res.Count)
		}
	})
}
