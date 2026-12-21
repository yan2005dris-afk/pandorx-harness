package runner

import (
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func TestDistillTestOutput_SuccessCondensed(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 42; i++ {
		fmt.Fprintf(&b, "=== RUN   TestUnit%d\n--- PASS: TestUnit%d (0.01s)\n", i, i)
	}
	b.WriteString("PASS\nok  \tgithub.com/yan2005dris-afk/pandorx/internal/foo\t2.3s\n")

	got := DistillTestOutput(b.String(), 0)
	if strings.Count(strings.TrimSpace(got), "\n") != 0 {
		t.Fatalf("expected single condensed line on exitCode 0, got:\n%s", got)
	}
	if !strings.Contains(got, "PASS") || !strings.Contains(got, "42") {
		t.Fatalf("expected summary to mention PASS and 42 tests, got %q", got)
	}
}

func TestDistillTestOutput_FailureExtractsWindow(t *testing.T) {
	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d: passing noise", i))
	}
	lines[25] = "--- FAIL: TestSomethingBroken (0.02s)"
	lines[26] = "    foo_test.go:42: Error: expected 1, got 2"

	raw := strings.Join(lines, "\n")
	got := DistillTestOutput(raw, 1)

	if !strings.Contains(got, "--- FAIL: TestSomethingBroken") {
		t.Fatalf("expected failure marker in output, got:\n%s", got)
	}
	// Should include 10 lines before index 25 (index 15 -> line-16) and 10 lines after index 26 (index 36 -> line-37)
	if !strings.Contains(got, "line-16:") {
		t.Errorf("expected 10 lines before failure (line-16), got:\n%s", got)
	}
	if !strings.Contains(got, "line-37:") {
		t.Errorf("expected 10 lines after failure (line-37), got:\n%s", got)
	}
	if strings.Contains(got, "line-01:") || strings.Contains(got, "line-50:") {
		t.Errorf("expected distant noise lines (line-01, line-50) to be pruned, got:\n%s", got)
	}
}

func TestDistillDiffOutput_PrunesLockfilesAndTruncates(t *testing.T) {
	rawDiff := strings.Join([]string{
		"diff --git a/pnpm-lock.yaml b/pnpm-lock.yaml",
		"index 1111111..2222222 100644",
		"--- a/pnpm-lock.yaml",
		"+++ b/pnpm-lock.yaml",
		"@@ -1,3 +1,4 @@",
		"+lockline1",
		"+lockline2",
		"+lockline3",
		"-oldlock1",
		"diff --git a/main.go b/main.go",
		"index 3333333..4444444 100644",
		"--- a/main.go",
		"+++ b/main.go",
		"@@ -1,2 +1,10 @@",
		"+line1",
		"+line2",
		"+line3",
		"+line4",
		"+line5",
		"+line6",
	}, "\n")

	got := DistillDiffOutput(rawDiff, 5)
	if !strings.Contains(got, "[pnpm-lock.yaml]: Lockfile updated (+3/-1 lines). Diff omitted for context efficiency.") {
		t.Fatalf("expected lockfile summary line, got:\n%s", got)
	}
	if strings.Contains(got, "+lockline1") {
		t.Fatalf("expected pnpm-lock.yaml body to be omitted, got:\n%s", got)
	}
	if !strings.Contains(got, "diff --git a/main.go b/main.go") {
		t.Fatalf("expected main.go diff header preserved, got:\n%s", got)
	}
	if !strings.Contains(got, "truncated") {
		t.Fatalf("expected main.go diff to be truncated at maxLinesPerFile=5, got:\n%s", got)
	}
}

func TestPropertyDistillDiffNeverExpandsLockfileBody(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		added := rapid.IntRange(1, 25).Draw(rt, "added")
		removed := rapid.IntRange(1, 25).Draw(rt, "removed")

		var b strings.Builder
		b.WriteString("diff --git a/go.sum b/go.sum\n--- a/go.sum\n+++ b/go.sum\n@@ -1,1 +1,1 @@\n")
		for i := 0; i < added; i++ {
			b.WriteString("+secret_hash_added_line\n")
		}
		for i := 0; i < removed; i++ {
			b.WriteString("-secret_hash_removed_line\n")
		}

		got := DistillDiffOutput(b.String(), 100)
		if strings.Contains(got, "secret_hash_") {
			rt.Fatalf("lockfile body leaked into distilled diff: %s", got)
		}
		wantSummary := fmt.Sprintf("[go.sum]: Lockfile updated (+%d/-%d lines). Diff omitted for context efficiency.", added, removed)
		if !strings.Contains(got, wantSummary) {
			rt.Fatalf("got %q, want summary %q", got, wantSummary)
		}
	})
}
