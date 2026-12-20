package lineage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPRDiffAgainstStackBase(t *testing.T) {
	dir := initGitRepo(t)
	root := strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))
	commitFile := func(name, content string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "git", "add", "--", name)
		gitIn(t, dir, "git", "commit", "-m", name)
		return strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))
	}
	parent := commitFile("parent.md", strings.Repeat("parent\n", 800))
	head := commitFile("child_test.go", strings.Repeat("// child\n", 600))
	binaryHead := commitFile("asset.bin", "\x00binary")
	gitIn(t, dir, "git", "mv", "child_test.go", "renamed_test.go")
	gitIn(t, dir, "git", "commit", "-m", "rename")
	renamed := strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))
	reduced := commitFile("renamed_test.go", strings.Repeat("// child\n", 99))
	gitIn(t, dir, "git", "checkout", "--detach", parent)
	retargeted := commitFile("develop.md", strings.Repeat("independent\n", 200))
	gitIn(t, dir, "git", "checkout", "--orphan", "unrelated")
	gitIn(t, dir, "git", "commit", "-m", "independent history")
	unrelated := strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))

	for _, tc := range []struct {
		name, base, head string
		lines, binary    int
		over             bool
	}{
		{"exact limit", parent, head, 600, 0, false},
		{"retargeted base with independent changes", retargeted, head, 600, 0, false},
		{"includes parent against develop", root, head, 1400, 0, true},
		{"binary and rename", parent, renamed, 600, 1, false},
		{"pure rename", binaryHead, renamed, 0, 0, false},
		{"deletions", renamed, reduced, 501, 0, false},
		{"retargeted child", renamed, reduced, 501, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff, err := MeasurePRDiff(context.Background(), dir, tc.base, tc.head)
			if err != nil {
				t.Fatal(err)
			}
			if diff.Additions+diff.Deletions != tc.lines || len(diff.BinaryFiles) != tc.binary || (diff.CheckLimit() != nil) != tc.over {
				t.Fatalf("unexpected diff: %+v", diff)
			}
		})
	}
	if _, err := MeasurePRDiff(context.Background(), dir, unrelated, head); err == nil {
		t.Fatal("expected a missing merge base error")
	}
	if _, err := MeasurePRDiff(context.Background(), dir, "--all", head); err == nil {
		t.Fatal("expected an invalid base error")
	}
}

func TestCheckPRDiffLimit(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		additions, deletions int
		warns, rejects       bool
	}{
		{"recommended", 200, 200, false, false},
		{"above recommendation", 200, 201, true, false},
		{"at the maximum", 300, 300, true, false},
		{"above maximum", 300, 301, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			diff := PRDiff{Additions: tc.additions, Deletions: tc.deletions}
			if got := diff.Warning() != ""; got != tc.warns {
				t.Errorf("warning = %v, want %v", got, tc.warns)
			}
			if got := diff.CheckLimit() != nil; got != tc.rejects {
				t.Errorf("rejection = %v, want %v", got, tc.rejects)
			}
		})
	}
}

func TestMeasurePRDiffExcludesPnpmLockfileFromLimit(t *testing.T) {
	const lockPath = "frontend/pnpm-lock.yaml"
	lockfile := strings.Repeat("package: entry\n", 802)
	code := strings.Repeat("package main\n", 601)
	smallCode := strings.Repeat("package main\n", 40)

	for _, tc := range []struct {
		name          string
		files         map[string]string
		counted       int
		excludedFiles int
		excludedLines int
		rejects       bool
	}{
		{
			name:          "large pnpm lockfile with small source change",
			files:         map[string]string{lockPath: lockfile, "main.go": smallCode},
			counted:       40,
			excludedFiles: 1,
			excludedLines: 802,
		},
		{
			name:    "large source change still fails",
			files:   map[string]string{"main.go": code},
			counted: 601,
			rejects: true,
		},
		{
			name:          "large source and lockfile still fail",
			files:         map[string]string{lockPath: lockfile, "main.go": code},
			counted:       601,
			excludedFiles: 1,
			excludedLines: 802,
			rejects:       true,
		},
		{
			name:    "npm lockfile remains counted",
			files:   map[string]string{"frontend/package-lock.json": lockfile},
			counted: 802,
			rejects: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := initGitRepo(t)
			base := strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))
			for name, content := range tc.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			gitIn(t, dir, "git", "add", "--all")
			gitIn(t, dir, "git", "commit", "-m", "fixture")
			head := strings.TrimSpace(gitIn(t, dir, "git", "rev-parse", "HEAD"))

			diff, err := MeasurePRDiff(context.Background(), dir, base, head)
			if err != nil {
				t.Fatal(err)
			}
			if got := diff.Additions + diff.Deletions; got != tc.counted {
				t.Errorf("counted lines = %d, want %d", got, tc.counted)
			}
			if len(diff.ExcludedFiles) != tc.excludedFiles {
				t.Fatalf("excluded files = %+v, want %d file(s)", diff.ExcludedFiles, tc.excludedFiles)
			}
			if tc.excludedFiles > 0 {
				file := diff.ExcludedFiles[0]
				if file.Path != lockPath || file.Additions+file.Deletions != tc.excludedLines {
					t.Errorf("excluded file = %+v, want %q with %d lines", file, lockPath, tc.excludedLines)
				}
			}
			if got := diff.CheckLimit() != nil; got != tc.rejects {
				t.Errorf("rejected = %v, want %v (diff %+v)", got, tc.rejects, diff)
			}
		})
	}
}
