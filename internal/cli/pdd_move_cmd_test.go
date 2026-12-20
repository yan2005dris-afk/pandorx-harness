package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPddMoveCmd(t *testing.T) {
	tests := []struct {
		name       string
		files      map[string]string
		slug       string
		column     string
		wantStatus string
		wantError  string
		wantSource string
		wantTarget string
	}{
		{
			name:       "moves a plan card and updates only its status",
			files:      map[string]string{"pdd/plan/demo.md": "# Demo\nStatus: plan\n\nKeep this text.\n"},
			slug:       "demo",
			column:     "progress",
			wantStatus: "progress",
			wantSource: "pdd/plan/demo.md",
			wantTarget: "pdd/progress/demo.md",
		},
		{
			name:       "uses done as the canonical archive status",
			files:      map[string]string{"pdd/review/demo.md": "# Demo\nStatus: review\n\nKeep this text.\n"},
			slug:       "demo",
			column:     "archive",
			wantStatus: "done",
			wantSource: "pdd/review/demo.md",
			wantTarget: "pdd/archive/demo.md",
		},
		{
			name:      "reports a missing slug",
			slug:      "missing",
			column:    "progress",
			wantError: "not found",
		},
		{
			name: "reports a duplicated slug",
			files: map[string]string{
				"pdd/plan/demo.md":     "# Demo\nStatus: plan\n",
				"pdd/progress/demo.md": "# Demo\nStatus: progress\n",
			},
			slug:      "demo",
			column:    "review",
			wantError: "multiple",
		},
		{
			name:      "rejects an invalid column",
			files:     map[string]string{"pdd/plan/demo.md": "# Demo\nStatus: plan\n"},
			slug:      "demo",
			column:    "active",
			wantError: "invalid column",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rootDir := t.TempDir()
			for path, content := range tt.files {
				writePDDTestFile(t, rootDir, path, content)
			}
			initPDDTestRepo(t, rootDir)

			out, err := executePDDTestCommand(t, rootDir, "pdd", "move", tt.slug, tt.column, "--expected-revision", "0")
			if tt.wantError != "" {
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), tt.wantError) {
					t.Fatalf("pdd move error = %v, want text %q (output: %s)", err, tt.wantError, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("pdd move: %v (output: %s)", err, out)
			}
			if !strings.Contains(out, "(Status: "+tt.wantStatus+",") {
				t.Errorf("pdd move output = %q, want canonical Status %q", out, tt.wantStatus)
			}

			if _, err := os.Stat(filepath.Join(rootDir, filepath.FromSlash(tt.wantSource))); !os.IsNotExist(err) {
				t.Fatalf("source still exists, stat error = %v", err)
			}
			content, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(tt.wantTarget)))
			if err != nil {
				t.Fatalf("read destination: %v", err)
			}
			if got, want := string(content), "# Demo\nStatus: "+tt.wantStatus+"\nRevision: 1\n\nKeep this text.\n"; got != want {
				t.Fatalf("destination content = %q, want %q", got, want)
			}
		})
	}
}

func TestPddMoveCmdSameColumn(t *testing.T) {
	rootDir := t.TempDir()
	writePDDTestFile(t, rootDir, "pdd/progress/demo.md", "# Demo\nStatus: active\n\nKeep this text.\n")
	initPDDTestRepo(t, rootDir)

	output, err := executePDDTestCommand(t, rootDir, "pdd", "move", "demo", "progress", "--expected-revision", "0")
	if err != nil {
		t.Fatalf("pdd move: %v (output: %s)", err, output)
	}
	if !strings.Contains(output, "already in pdd/progress/") {
		t.Fatalf("output = %q, want an already-in-column message", output)
	}
	content, err := os.ReadFile(filepath.Join(rootDir, "pdd/progress/demo.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(content), "# Demo\nStatus: progress\nRevision: 1\n\nKeep this text.\n"; got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestPddMoveCmdSilencesCobraErrorOutput(t *testing.T) {
	rootDir := t.TempDir()
	initPDDTestRepo(t, rootDir)

	output, err := executePDDTestCommand(t, rootDir, "pdd", "move", "missing", "progress")
	if err == nil {
		t.Fatal("pdd move error = nil, want missing-item error")
	}
	if strings.Contains(output, "pdd move:") {
		t.Fatalf("Cobra printed the move error before the CLI wrapper: %q", output)
	}
}

func TestPddMovePreservesStatusLikeBodyText(t *testing.T) {
	rootDir := t.TempDir()
	content := "---\nstatus: plan\n---\n\n# Plan\n- **Status:** ready\n\n## Example\n```http\nStatus: 200 OK\n```\n"
	want := "---\nstatus: progress\nrevision: 1\n---\n\n# Plan\n- **Status:** ready\n\n## Example\n```http\nStatus: 200 OK\n```\n"
	writePDDTestFile(t, rootDir, "pdd/plan/a.md", content)
	initPDDTestRepo(t, rootDir)

	if output, err := executePDDTestCommand(t, rootDir, "pdd", "move", "a", "progress", "--expected-revision", "0"); err != nil {
		t.Fatalf("pdd move: %v (output: %s)", err, output)
	}
	got, err := os.ReadFile(filepath.Join(rootDir, "pdd/progress/a.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("moved document = %q, want %q", got, want)
	}
}

func TestPddMoveRejectsDuplicateHeaderStatusWithoutChangingFile(t *testing.T) {
	rootDir := t.TempDir()
	content := "# Plan\nStatus: plan\n- **Status:** ready\n## Body\nKeep this.\n"
	writePDDTestFile(t, rootDir, "pdd/plan/a.md", content)
	initPDDTestRepo(t, rootDir)

	if output, err := executePDDTestCommand(t, rootDir, "pdd", "move", "a", "progress", "--expected-revision", "0"); err == nil || !strings.Contains(err.Error(), "2 Status fields") {
		t.Fatalf("pdd move error = %v, want duplicate Status error (output: %s)", err, output)
	}
	got, err := os.ReadFile(filepath.Join(rootDir, "pdd/plan/a.md"))
	if err != nil {
		t.Fatalf("source file was changed or moved: %v", err)
	}
	if string(got) != content {
		t.Fatalf("source content = %q, want unchanged %q", got, content)
	}
	if _, err := os.Stat(filepath.Join(rootDir, "pdd/progress/a.md")); !os.IsNotExist(err) {
		t.Fatalf("destination exists after rejected move, stat error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootDir, "pdd/progress")); !os.IsNotExist(err) {
		t.Fatalf("destination column was created after rejected move, stat error = %v", err)
	}
}

func executePDDTestCommand(t *testing.T, rootDir string, args ...string) (string, error) {
	t.Helper()
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	args = append(args, "--workspace="+rootDir)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func writePDDTestFile(t *testing.T, rootDir, relativePath, content string) {
	t.Helper()
	path := filepath.Join(rootDir, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func unsetGitEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX"} {
		val, had := os.LookupEnv(key)
		if !had {
			continue
		}
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
		t.Cleanup(func() { _ = os.Setenv(key, val) })
	}
}

func initPDDTestRepo(t *testing.T, rootDir string) {
	t.Helper()
	unsetGitEnv(t)
	runPDDTestGit(t, rootDir, "init", "-q", "-b", "develop")
	runPDDTestGit(t, rootDir, "config", "user.name", "PDD test")
	runPDDTestGit(t, rootDir, "config", "user.email", "pdd-test@example.com")
	runPDDTestGit(t, rootDir, "add", ".")
	runPDDTestGit(t, rootDir, "commit", "-q", "--allow-empty", "-m", "seed workspace")
}

func runPDDTestGit(t *testing.T, rootDir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", rootDir}, args...)...)
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "GIT_") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
}
