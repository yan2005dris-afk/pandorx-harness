package gates

import (
	"strings"
	"testing"
)

func TestExtractDeclaredFiles(t *testing.T) {
	planWithList := `# Plan

## 1. Descripción y alcance
Desc.

## 2. Dependencias previas
None.

## 3. Specs numeradas
- S1: Spec 1

## 4. Contrato de entrada
Input.

## 5. Contrato de salida
Output.

## 6. Seguridad y resiliencia
Sec.

## 7. Archivos afectados
- ` + "`internal/orchestration/scope_gate.go`" + `: gate logic
- ` + "`internal/orchestration/scope_gate_test.go`" + `: tests
- cmd/pandorx/main.go
`

	files := ExtractDeclaredFiles(planWithList)
	expected := []string{
		"cmd/pandorx/main.go",
		"internal/orchestration/scope_gate.go",
		"internal/orchestration/scope_gate_test.go",
	}

	if len(files) != len(expected) {
		t.Fatalf("expected %d files, got %d: %v", len(expected), len(files), files)
	}
	for i, f := range expected {
		if files[i] != f {
			t.Errorf("at index %d: expected %q, got %q", i, f, files[i])
		}
	}
}

func TestExtractDeclaredFilesTable(t *testing.T) {
	planWithTable := `# Plan

## 1. Descripción y alcance
Desc.

## 2. Dependencias previas
None.

## 3. Specs numeradas
- S1: Spec 1

## 4. Contrato de entrada
Input.

## 5. Contrato de salida
Output.

## 6. Seguridad y resiliencia
Sec.

## 7. Archivos afectados

| # | Archivo | Cambio |
|---|---|---|
| 1 | ` + "`internal/shared/domain/state.go`" + ` | add states |
| 2 | ` + "`internal/chat/service.go`" + ` | adapt |
`

	files := ExtractDeclaredFiles(planWithTable)
	expected := []string{
		"internal/chat/service.go",
		"internal/shared/domain/state.go",
	}

	if len(files) != len(expected) {
		t.Fatalf("expected %d files, got %d: %v", len(expected), len(files), files)
	}
	for i, f := range expected {
		if files[i] != f {
			t.Errorf("at index %d: expected %q, got %q", i, f, files[i])
		}
	}
}

func TestVerifyFileBoundariesDirectoryAndGlob(t *testing.T) {
	t.Run("Directory without trailing slash authorizes files under it", func(t *testing.T) {
		declared := []string{"internal/foo"}
		if err := VerifyFileBoundaries(declared, []string{"internal/foo/bar.go"}); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("Directory with trailing slash authorizes files under it", func(t *testing.T) {
		declared := []string{"internal/bar/"}
		if err := VerifyFileBoundaries(declared, []string{"internal/bar/baz.go"}); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("Glob internal/** authorizes nested files", func(t *testing.T) {
		declared := []string{"internal/**"}
		if err := VerifyFileBoundaries(declared, []string{"internal/a/b.go"}); err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("Glob internal/*.go authorizes direct .go files only", func(t *testing.T) {
		declared := []string{"internal/*.go"}
		if err := VerifyFileBoundaries(declared, []string{"internal/x.go"}); err != nil {
			t.Fatalf("expected no error for internal/x.go, got: %v", err)
		}
		if err := VerifyFileBoundaries(declared, []string{"internal/sub/x.go"}); err == nil {
			t.Fatal("expected error for internal/sub/x.go (glob does not cross directory boundary), got nil")
		}
	})

	t.Run("Directory does not authorize similarly-named sibling", func(t *testing.T) {
		declared := []string{"internal/foo"}
		err := VerifyFileBoundaries(declared, []string{"internal/foobar.go"})
		if err == nil {
			t.Fatal("expected error for internal/foobar.go (not under internal/foo), got nil")
		}
		scopeErr, ok := err.(*ScopeViolationError)
		if !ok {
			t.Fatalf("expected *ScopeViolationError, got %T", err)
		}
		if len(scopeErr.UnauthorizedFiles) != 1 || scopeErr.UnauthorizedFiles[0] != "internal/foobar.go" {
			t.Errorf("expected [internal/foobar.go], got %v", scopeErr.UnauthorizedFiles)
		}
	})

	t.Run("Exact file authorizes only itself", func(t *testing.T) {
		declared := []string{"cmd/pandorx/main.go"}
		if err := VerifyFileBoundaries(declared, []string{"cmd/pandorx/main.go"}); err != nil {
			t.Fatalf("expected no error for exact file, got: %v", err)
		}
		if err := VerifyFileBoundaries(declared, []string{"cmd/pandorx/main.go.bak"}); err == nil {
			t.Fatal("expected error for non-declared file, got nil")
		}
	})

	t.Run("Ignored files still skipped even when not declared", func(t *testing.T) {
		declared := []string{"cmd/pandorx/main.go"}
		err := VerifyFileBoundaries(declared, []string{".pandorx/x", "pdd/active/t/apply.md"})
		if err != nil {
			t.Fatalf("expected no error for ignored files, got: %v", err)
		}
	})

	t.Run("pdd/board.md is no longer an ignored path", func(t *testing.T) {
		declared := []string{"cmd/pandorx/main.go"}
		if err := VerifyFileBoundaries(declared, []string{"pdd/board.md"}); err == nil {
			t.Fatal("expected error: pdd/board.md was retired and must not be implicitly allowed")
		}
	})
}

func TestVerifyFileBoundaries(t *testing.T) {
	declared := []string{
		"internal/orchestration/scope_gate.go",
		"internal/orchestration/scope_gate_test.go",
	}

	t.Run("Authorized files pass", func(t *testing.T) {
		modified := []string{
			"internal/orchestration/scope_gate.go",
			".pandorx/worktrees/job-1.patch",
			"pdd/active/my-task/apply.md",
		}
		err := VerifyFileBoundaries(declared, modified)
		if err != nil {
			t.Fatalf("expected no error, got: %v", err)
		}
	})

	t.Run("Unauthorized file fails closed", func(t *testing.T) {
		modified := []string{
			"internal/orchestration/scope_gate.go",
			"cmd/pandorx/main.go", // unauthorized
		}
		err := VerifyFileBoundaries(declared, modified)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		scopeErr, ok := err.(*ScopeViolationError)
		if !ok {
			t.Fatalf("expected *ScopeViolationError, got %T", err)
		}
		if len(scopeErr.UnauthorizedFiles) != 1 || scopeErr.UnauthorizedFiles[0] != "cmd/pandorx/main.go" {
			t.Errorf("expected [cmd/pandorx/main.go], got %v", scopeErr.UnauthorizedFiles)
		}
		if !strings.Contains(err.Error(), "cmd/pandorx/main.go") {
			t.Errorf("error string should contain unauthorized file, got %q", err.Error())
		}
	})
}
