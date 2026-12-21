package verifier

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = gatesScrubGitEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

func gatesScrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}

func initGitRepo(t *testing.T) string {
	t.Helper()
	gatesClearGitEnvForTest(t)
	if exec.Command("git", "version").Run() != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	gitIn(t, root, "git", "init")
	gitIn(t, root, "git", "config", "user.email", "t@example.com")
	gitIn(t, root, "git", "config", "user.name", "T")
	gitIn(t, root, "git", "commit", "-q", "--allow-empty", "-m", "init")
	return root
}

func gatesClearGitEnvForTest(t *testing.T) {
	t.Helper()
	var keys []string
	for _, e := range os.Environ() {
		key := e[:strings.IndexByte(e, '=')]
		if strings.HasPrefix(key, "GIT_") {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		_ = os.Unsetenv(key)
	}
}

func writeFile(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAuthoredChangedLines(t *testing.T) {
	ctx := context.Background()

	t.Run("counts added and deleted lines of tracked changes", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "a.go", "line1\nline2\nline3\n")
		gitIn(t, root, "git", "add", "a.go")
		gitIn(t, root, "git", "commit", "-q", "-m", "add a.go")
		// Replace line2 with an edited version: 1 added + 1 deleted = 2.
		writeFile(t, root, "a.go", "line1\nline2-edited\nline3\n")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 2 {
			t.Fatalf("expected 2 changed lines (1 added + 1 deleted), got %d", n)
		}
	})

	t.Run("ignores binary numstat entries", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "bin.bin", "\x00\x01\x02binary")
		gitIn(t, root, "git", "add", "bin.bin")
		gitIn(t, root, "git", "commit", "-q", "-m", "add bin.bin")
		// Modify the binary file: git diff --numstat reports "- -" for it.
		writeFile(t, root, "bin.bin", "\x00\x01\x02\x03binary-modified")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 0 {
			t.Fatalf("expected 0 (binary entry ignored), got %d", n)
		}
	})

	t.Run("counts added lines of untracked files", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "new.go", "one\ntwo\nthree\n")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 3 {
			t.Fatalf("expected 3 added lines for untracked new.go, got %d", n)
		}
	})

	t.Run("empty workspace is zero", func(t *testing.T) {
		root := initGitRepo(t)
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 0 {
			t.Fatalf("expected 0, got %d", n)
		}
	})

	t.Run("ignores modified pandorx plan.md under pdd/active", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "pdd/active/x/plan.md", "v1\n")
		gitIn(t, root, "git", "add", "pdd/active/x/plan.md")
		gitIn(t, root, "git", "commit", "-q", "-m", "add plan")
		// Modify the plan: numstat would report added+deleted lines, but it
		// must be ignored because it is harness output under pdd/active/.
		writeFile(t, root, "pdd/active/x/plan.md", "v1\nv2\nv3\nv4\nv5\n")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 0 {
			t.Fatalf("expected 0 (pandorx plan ignored), got %d", n)
		}
	})

	t.Run("ignores untracked pandorx apply.md under pdd/active", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "pdd/active/x/apply.md", "one\ntwo\nthree\nfour\nfive\n")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 0 {
			t.Fatalf("expected 0 (pandorx apply ignored), got %d", n)
		}
	})

	t.Run("counts untracked internal/foo/bar.go", func(t *testing.T) {
		root := initGitRepo(t)
		writeFile(t, root, "internal/foo/bar.go", "one\ntwo\nthree\n")
		n, err := AuthoredChangedLines(ctx, root)
		if err != nil {
			t.Fatalf("AuthoredChangedLines: %v", err)
		}
		if n != 3 {
			t.Fatalf("expected 3 added lines for untracked internal/foo/bar.go, got %d", n)
		}
	})
}

func TestCountLines(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("empty content is zero", func(t *testing.T) {
		writeFile("empty.go", "")
		n, err := countLines(filepath.Join(dir, "empty.go"))
		if err != nil {
			t.Fatalf("countLines: %v", err)
		}
		if n != 0 {
			t.Fatalf("expected 0 for empty file, got %d", n)
		}
	})

	t.Run("trailing newline counts only newlines", func(t *testing.T) {
		writeFile("nl.go", "a\nb\n")
		n, err := countLines(filepath.Join(dir, "nl.go"))
		if err != nil {
			t.Fatalf("countLines: %v", err)
		}
		if n != 2 {
			t.Fatalf("expected 2 for 'a\\nb\\n', got %d", n)
		}
	})

	t.Run("no trailing newline still counts the last line", func(t *testing.T) {
		writeFile("nonl.go", "a\nb")
		n, err := countLines(filepath.Join(dir, "nonl.go"))
		if err != nil {
			t.Fatalf("countLines: %v", err)
		}
		if n != 2 {
			t.Fatalf("expected 2 for 'a\\nb', got %d", n)
		}
	})
}

func TestVerifyDiffBudget(t *testing.T) {
	t.Run("Under budget passes", func(t *testing.T) {
		if err := VerifyDiffBudget(250, 400, false); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("Over budget without stacked PR fails closed", func(t *testing.T) {
		err := VerifyDiffBudget(450, 400, false)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		budgetErr, ok := err.(*DiffBudgetExceededError)
		if !ok {
			t.Fatalf("expected *DiffBudgetExceededError, got %T", err)
		}
		if budgetErr.ChangedLines != 450 || budgetErr.MaxBudget != 400 {
			t.Errorf("unexpected error fields: lines=%d budget=%d", budgetErr.ChangedLines, budgetErr.MaxBudget)
		}
		if !strings.Contains(err.Error(), "450") {
			t.Errorf("error string should contain changed lines, got %q", err.Error())
		}
	})

	t.Run("Over budget with stacked PR passes", func(t *testing.T) {
		if err := VerifyDiffBudget(600, 400, true); err != nil {
			t.Fatalf("expected no error when stacked strategy is declared, got %v", err)
		}
	})

	t.Run("Default max budget applied when maxBudget <= 0", func(t *testing.T) {
		err := VerifyDiffBudget(401, 0, false)
		if err == nil {
			t.Fatal("expected error for lines > DefaultMaxDiffBudget, got nil")
		}
		if budgetErr, ok := err.(*DiffBudgetExceededError); !ok || budgetErr.MaxBudget != DefaultMaxDiffBudget {
			t.Fatalf("expected default max budget %d, got %v", DefaultMaxDiffBudget, err)
		}
	})
}
