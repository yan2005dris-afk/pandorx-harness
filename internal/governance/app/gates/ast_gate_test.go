package gates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// writeTempGoFile creates a temporary Go file with the given content and returns the path.
func writeTempGoFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

func TestASTGate_CyclomaticComplexity(t *testing.T) {
	tmpDir := t.TempDir()

	// Simple function: complexity = 1
	simpleFunc := `package testpkg
func Simple() int {
	return 42
}
`
	writeTempGoFile(t, tmpDir, "simple.go", simpleFunc)

	// Complex function: if + for + && + || = 1 + 4 = 5
	complexFunc := `package testpkg
func Complex(x int, y int) string {
	if x > 0 && y > 0 {
		for i := 0; i < x; i++ {
			if i%2 == 0 || i > 10 {
				return "found"
			}
		}
	}
	return "not found"
}
`
	writeTempGoFile(t, tmpDir, "complex.go", complexFunc)

	t.Run("simple function passes threshold 10", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			MaxCyclomaticComplexity: 10,
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if !report.Passed {
			t.Error("expected report to pass")
		}
		if len(report.Violations) > 0 {
			t.Errorf("expected no violations, got %d", len(report.Violations))
		}
	})

	t.Run("complex function exceeds threshold 3", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			MaxCyclomaticComplexity: 3,
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		// Complexity of Complex() is 6 (base 1 + if + && + for + if + || = 6).
		// 6 <= 3*2 so it's a warning, not an error. Report should still pass.
		if !report.Passed {
			t.Error("expected report to pass (only warnings)")
		}
		found := false
		for _, v := range report.Violations {
			if v.Rule == "cyclomatic-complexity" && v.File == filepath.Join(tmpDir, "complex.go") {
				found = true
				if v.Severity != SeverityWarning {
					t.Errorf("expected SeverityWarning, got %q", v.Severity)
				}
			}
		}
		if !found {
			t.Error("expected cyclomatic-complexity violation for complex.go")
		}
	})

	t.Run("complex function fails with threshold 2", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			MaxCyclomaticComplexity: 2,
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		// Complexity 6 > 2*2=4, so it's an error
		if report.Passed {
			t.Error("expected report to fail")
		}
		found := false
		for _, v := range report.Violations {
			if v.Rule == "cyclomatic-complexity" && v.File == filepath.Join(tmpDir, "complex.go") {
				found = true
				if v.Severity != SeverityError {
					t.Errorf("expected SeverityError, got %q", v.Severity)
				}
			}
		}
		if !found {
			t.Error("expected cyclomatic-complexity violation for complex.go")
		}
	})

	t.Run("no complexity check when threshold is zero", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			MaxCyclomaticComplexity: 0,
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if !report.Passed {
			t.Error("expected report to pass")
		}
		for _, v := range report.Violations {
			if v.Rule == "cyclomatic-complexity" {
				t.Error("expected no complexity violations when threshold is 0")
			}
		}
	})
}

func TestASTGate_ForbiddenImports(t *testing.T) {
	tmpDir := t.TempDir()

	forbiddenImportCode := `package testpkg

import (
	"fmt"
	"github.com/gorilla/mux"
	"net/http"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	fmt.Println(mux.NewRouter())
}
`
	writeTempGoFile(t, tmpDir, "handler.go", forbiddenImportCode)

	t.Run("detects forbidden import", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			ForbiddenImports: []string{"github.com/gorilla/mux"},
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if report.Passed {
			t.Error("expected report to fail")
		}
		found := false
		for _, v := range report.Violations {
			if v.Rule == "forbidden-import" {
				found = true
				if v.Severity != SeverityError {
					t.Errorf("expected SeverityError, got %q", v.Severity)
				}
			}
		}
		if !found {
			t.Error("expected forbidden-import violation")
		}
	})

	t.Run("allowed import overrides forbidden", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{
			ForbiddenImports: []string{"github.com/gorilla/mux"},
			AllowedImports:   []string{"github.com/gorilla/mux"},
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if !report.Passed {
			t.Error("expected report to pass when import is whitelisted")
		}
		for _, v := range report.Violations {
			if v.Rule == "forbidden-import" {
				t.Error("expected no forbidden-import violations when whitelisted")
			}
		}
	})

	t.Run("prefix matching catches sub-packages", func(t *testing.T) {
		subPkgCode := `package testpkg2

import (
	"github.com/gorilla/mux/session"
)

func Init(s *session.Session) {}
`
		writeTempGoFile(t, tmpDir, "session.go", subPkgCode)

		gate := NewASTGate(ASTGateConfig{
			ForbiddenImports: []string{"github.com/gorilla/mux"},
		})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		found := false
		for _, v := range report.Violations {
			if v.Rule == "forbidden-import" && v.File == filepath.Join(tmpDir, "session.go") {
				found = true
			}
		}
		if !found {
			t.Error("expected forbidden-import violation for sub-package")
		}
	})

	t.Run("no forbidden imports config means no checks", func(t *testing.T) {
		gate := NewASTGate(ASTGateConfig{})
		report, err := gate.Verify(context.Background(), Target{
			TargetType: TargetAST,
			Path:       tmpDir,
		})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		for _, v := range report.Violations {
			if v.Rule == "forbidden-import" {
				t.Error("expected no forbidden-import violations when config is empty")
			}
		}
	})
}

func TestASTGate_TargetFiles(t *testing.T) {
	tmpDir := t.TempDir()

	code := `package testpkg

import (
	"github.com/restricted/pkg"
)

func DoIt() {
	if true && false || true {
		for i := 0; i < 10; i++ {
			switch i {
			case 1:
			case 2:
			}
		}
	}
	_ = pkg.Version
}
`
	path := writeTempGoFile(t, tmpDir, "target.go", code)

	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 3,
		ForbiddenImports:        []string{"github.com/restricted/pkg"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetFiles,
		Files:      []string{path},
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}

	hasComplexity := false
	hasForbidden := false
	for _, v := range report.Violations {
		if v.Rule == "cyclomatic-complexity" {
			hasComplexity = true
		}
		if v.Rule == "forbidden-import" {
			hasForbidden = true
		}
	}
	if !hasComplexity {
		t.Error("expected cyclomatic-complexity violation")
	}
	if !hasForbidden {
		t.Error("expected forbidden-import violation")
	}
}

func TestASTGate_TargetFiles_ParseError(t *testing.T) {
	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 10,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetFiles,
		Files:      []string{"/nonexistent/path/file.go"},
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail on parse error")
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "parse-error" {
			found = true
		}
	}
	if !found {
		t.Error("expected parse-error violation")
	}
}

func TestASTGate_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	tmpDir := t.TempDir()
	code := `package testpkg
func F() {}
`
	writeTempGoFile(t, tmpDir, "ok.go", code)

	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 10,
	})
	report, err := gate.Verify(ctx, Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	// Cancellation may or may not be detected depending on timing;
	// we just ensure it doesn't crash.
	if report == nil && err == nil {
		t.Error("expected either report or error")
	}
}

func TestASTGate_SwitchComplexity(t *testing.T) {
	tmpDir := t.TempDir()

	switchCode := `package testpkg

func SwitchFunc(x int) string {
	switch x {
	case 1:
		return "one"
	case 2:
		return "two"
	case 3:
		return "three"
	default:
		return "other"
	}
}
`
	writeTempGoFile(t, tmpDir, "switch.go", switchCode)

	// Base 1 + 4 case clauses (including default) = 5
	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 4,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	// Complexity 5 > 4 but 5 <= 4*2=8, so it's a warning
	if !report.Passed {
		t.Error("expected report to pass (only warnings)")
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "cyclomatic-complexity" {
			found = true
			if v.Severity != SeverityWarning {
				t.Errorf("expected SeverityWarning, got %q", v.Severity)
			}
		}
	}
	if !found {
		t.Error("expected cyclomatic-complexity violation for switch")
	}
}

func TestASTGate_SelectComplexity(t *testing.T) {
	tmpDir := t.TempDir()

	selectCode := `package testpkg

import "context"

func SelectFunc(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-make(chan int):
	default:
	}
}
`
	writeTempGoFile(t, tmpDir, "select.go", selectCode)

	// Base 1 + 2 CommClause = 3 (default is a CaseClause, not CommClause)
	// Actually: 2 CommClause + 1 CaseClause(default) = 3 + base 1 = 4
	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 2,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	// Complexity 4 > 2 but 4 <= 2*2=4, so it's a warning
	if !report.Passed {
		t.Error("expected report to pass (only warnings)")
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "cyclomatic-complexity" {
			found = true
		}
	}
	if !found {
		t.Error("expected cyclomatic-complexity violation for select")
	}
}

func TestASTGate_DurationTracked(t *testing.T) {
	tmpDir := t.TempDir()
	code := `package testpkg
func F() {}
`
	writeTempGoFile(t, tmpDir, "ok.go", code)

	gate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 10,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Duration == 0 {
		t.Error("expected duration to be tracked")
	}
}
