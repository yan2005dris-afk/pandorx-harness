package gates

import (
	"context"
	"testing"
)

func TestDiffGate_FileProtection(t *testing.T) {
	protectedDiff := `diff --git a/docs/tesis/intro.md b/docs/tesis/intro.md
index abc1234..def5678 100644
--- a/docs/tesis/intro.md
+++ b/docs/tesis/intro.md
@@ -1,3 +1,4 @@
 # Introduction
 This is the thesis.
+Modified content.
diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
index 1234567..abcdefg 100644
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1,3 +1,5 @@
 package pkg
+
+func NewHandler() {}
`

	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: protectedDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail due to protected file modification")
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "file-protection" && v.File == "docs/tesis/intro.md" {
			found = true
			if v.Severity != SeverityError {
				t.Errorf("expected SeverityError, got %q", v.Severity)
			}
		}
	}
	if !found {
		t.Error("expected file-protection violation for docs/tesis/intro.md")
	}
}

func TestDiffGate_GitPathProtection(t *testing.T) {
	gitDiff := `diff --git a/.git/config b/.git/config
index abc1234..def5678 100644
--- a/.git/config
+++ b/.git/config
@@ -1,2 +1,3 @@
 [core]
 	bare = false
+	newsetting = true
`

	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{".git/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: gitDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "file-protection" && v.File == ".git/config" {
			found = true
		}
	}
	if !found {
		t.Error("expected file-protection violation for .git/config")
	}
}

func TestDiffGate_SafeDiff(t *testing.T) {
	safeDiff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
index 1234567..abcdefg 100644
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1,3 +1,5 @@
 package pkg
+
+func NewHandler() {}
`

	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: safeDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass for safe diff")
	}
	if len(report.Violations) > 0 {
		t.Errorf("expected no violations, got %d", len(report.Violations))
	}
}

func TestDiffGate_ScopeBloat_AddedLines(t *testing.T) {
	bigDiff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
index 1234567..abcdefg 100644
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1,3 +1,20 @@
 package pkg
+func A() {}
+func B() {}
+func C() {}
+func D() {}
+func E() {}
+func F() {}
+func G() {}
+func H() {}
+func I() {}
+func J() {}
+func K() {}
+func L() {}
+func M() {}
+func N() {}
+func O() {}
+func P() {}
+func Q() {}
+func R() {}
+func S() {}
+func T() {}
`

	gate := NewDiffGate(DiffGateConfig{
		MaxAddedLines: 10,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: bigDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "scope-bloat" && v.Severity == SeverityWarning {
			found = true
		}
	}
	if !found {
		t.Error("expected scope-bloat violation for added lines")
	}
}

func TestDiffGate_ScopeBloat_TotalChanges(t *testing.T) {
	totalDiff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
index 1234567..abcdefg 100644
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1,10 +1,5 @@
 package pkg
-func Old1() {}
-func Old2() {}
-func Old3() {}
-func Old4() {}
-func Old5() {}
+func New1() {}
+func New2() {}
+func New3() {}
`

	gate := NewDiffGate(DiffGateConfig{
		MaxTotalChanges: 5,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: totalDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	found := false
	for _, v := range report.Violations {
		if v.Rule == "scope-bloat" {
			found = true
		}
	}
	if !found {
		t.Error("expected scope-bloat violation for total changes")
	}
}

func TestDiffGate_TargetFiles_Protection(t *testing.T) {
	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/", ".github/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetFiles,
		Files: []string{
			"internal/pkg/handler.go",
			"docs/tesis/intro.md",
			".git/config",
			"README.md",
		},
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}

	// Should have 2 violations: docs/tesis/intro.md and .git/config
	if len(report.Violations) != 2 {
		t.Errorf("expected 2 violations, got %d", len(report.Violations))
	}
	for _, v := range report.Violations {
		if v.Severity != SeverityError {
			t.Errorf("expected SeverityError, got %q", v.Severity)
		}
	}
}

func TestDiffGate_TargetFiles_AllSafe(t *testing.T) {
	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType: TargetFiles,
		Files: []string{
			"internal/pkg/handler.go",
			"cmd/pandorx/main.go",
			"README.md",
		},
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
}

func TestDiffGate_EmptyDiff(t *testing.T) {
	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths:  []string{"docs/tesis/"},
		MaxAddedLines:   10,
		MaxTotalChanges: 20,
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: "",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass for empty diff")
	}
}

func TestDiffGate_MultipleProtectedPaths(t *testing.T) {
	multiDiff := `diff --git a/docs/tesis/ch1.md b/docs/tesis/ch1.md
index abc..def 100644
--- a/docs/tesis/ch1.md
+++ b/docs/tesis/ch1.md
@@ -1 +1,2 @@
 Chapter 1
+New paragraph
diff --git a/.github/workflows/ci.yml b/.github/workflows/ci.yml
index 123..456 100644
--- a/.github/workflows/ci.yml
+++ b/.github/workflows/ci.yml
@@ -1 +1,2 @@
 name: CI
+new_step: true
diff --git a/.git/HEAD b/.git/HEAD
index abc..def 100644
--- a/.git/HEAD
+++ b/.git/HEAD
@@ -1 +1 @@
-ref: refs/heads/main
+ref: refs/heads/feature
`

	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/", ".github/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: multiDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}

	// Count violations per protected path
	protectionViolations := 0
	for _, v := range report.Violations {
		if v.Rule == "file-protection" {
			protectionViolations++
		}
	}
	if protectionViolations != 3 {
		t.Errorf("expected 3 file-protection violations, got %d", protectionViolations)
	}
}

func TestDiffGate_CheckProtectedFiles(t *testing.T) {
	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
	})
	violations := gate.CheckProtectedFiles([]string{
		"internal/pkg/handler.go",
		"docs/tesis/intro.md",
		"docs/tesis/chapter2.md",
		".git/config",
		"README.md",
	})

	if len(violations) != 3 {
		t.Errorf("expected 3 violations, got %d", len(violations))
	}
	for _, v := range violations {
		if v.Severity != SeverityError {
			t.Errorf("expected SeverityError, got %q", v.Severity)
		}
	}
}

func TestDiffGate_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/"},
	})
	report, err := gate.Verify(ctx, Target{
		TargetType:  TargetDiff,
		DiffContent: "some diff content",
	})
	// Cancellation may or may not be detected depending on timing
	if report == nil && err == nil {
		t.Error("expected either report or error")
	}
}

func TestDiffGate_DurationTracked(t *testing.T) {
	diff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1 +1,2 @@
 package pkg
+func New() {}
`
	gate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/"},
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: diff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Duration == 0 {
		t.Error("expected duration to be tracked")
	}
}

func TestDiffGate_NoScopeLimits(t *testing.T) {
	bigDiff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1 +1,100 @@
 package pkg
+func A() {}
+func B() {}
+func C() {}
+func D() {}
+func E() {}
+func F() {}
+func G() {}
+func H() {}
+func I() {}
+func J() {}
+func K() {}
+func L() {}
+func M() {}
+func N() {}
+func O() {}
+func P() {}
+func Q() {}
+func R() {}
+func S() {}
+func T() {}
+func U() {}
+func V() {}
+func W() {}
+func X() {}
+func Y() {}
+func Z() {}
`
	gate := NewDiffGate(DiffGateConfig{
		// No scope limits set
	})
	report, err := gate.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: bigDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass when no scope limits are set")
	}
	for _, v := range report.Violations {
		if v.Rule == "scope-bloat" {
			t.Error("expected no scope-bloat violations when limits are 0")
		}
	}
}
