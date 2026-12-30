package delegation

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

type workspaceFilesOS struct{}

func (workspaceFilesOS) Lstat(path string) (fs.FileInfo, error) { return os.Lstat(path) }
func (workspaceFilesOS) ReadFile(path string) ([]byte, error)   { return os.ReadFile(path) }
func (workspaceFilesOS) Stat(path string) (fs.FileInfo, error)  { return os.Stat(path) }

// TestProjectContextSectionWithBothFiles verifies that when both
// pdd/context/project-context.md and AGENTS.md exist, the section
// references both files.
func TestProjectContextSectionWithBothFiles(t *testing.T) {
	dir := t.TempDir()
	// Create pdd/context/project-context.md
	ctxDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("create context dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "project-context.md"), []byte("# Project Context"), 0o644); err != nil {
		t.Fatalf("write project-context.md: %v", err)
	}
	// Create AGENTS.md
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	section := projectContextSection(workspaceFilesOS{}, dir)
	if section == "" {
		t.Fatal("expected a non-empty context section")
	}
	if !strings.Contains(section, "pdd/context/project-context.md") {
		t.Errorf("section does not reference project-context.md:\n%s", section)
	}
	if !strings.Contains(section, "AGENTS.md") {
		t.Errorf("section does not reference AGENTS.md:\n%s", section)
	}
	if !strings.Contains(section, "Project Context & Guardrails") {
		t.Errorf("section does not carry the guardrails header:\n%s", section)
	}
}

// TestProjectContextSectionWithOnlyProjectContext verifies that when only
// pdd/context/project-context.md exists, the section references only that file.
func TestProjectContextSectionWithOnlyProjectContext(t *testing.T) {
	dir := t.TempDir()
	ctxDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("create context dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "project-context.md"), []byte("# Project Context"), 0o644); err != nil {
		t.Fatalf("write project-context.md: %v", err)
	}

	section := projectContextSection(workspaceFilesOS{}, dir)
	if section == "" {
		t.Fatal("expected a non-empty context section")
	}
	if !strings.Contains(section, "pdd/context/project-context.md") {
		t.Errorf("section does not reference project-context.md:\n%s", section)
	}
	if strings.Contains(section, "AGENTS.md") {
		t.Errorf("section should not reference AGENTS.md when it does not exist:\n%s", section)
	}
}

// TestProjectContextSectionWithOnlyAgentsMd verifies that when only
// AGENTS.md exists, the section references only that file.
func TestProjectContextSectionWithOnlyAgentsMd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	section := projectContextSection(workspaceFilesOS{}, dir)
	if section == "" {
		t.Fatal("expected a non-empty context section")
	}
	if strings.Contains(section, "project-context.md") {
		t.Errorf("section should not reference project-context.md when it does not exist:\n%s", section)
	}
	if !strings.Contains(section, "AGENTS.md") {
		t.Errorf("section does not reference AGENTS.md:\n%s", section)
	}
}

// TestProjectContextSectionEmptyWhenNoFiles verifies that the section
// degrades cleanly when neither file exists.
func TestProjectContextSectionEmptyWhenNoFiles(t *testing.T) {
	dir := t.TempDir()
	section := projectContextSection(workspaceFilesOS{}, dir)
	if section != "" {
		t.Errorf("expected an empty section, got:\n%s", section)
	}
}

// TestProjectContextSectionEmptyWhenWorkspaceDirEmpty verifies that an
// empty workspace directory returns an empty section.
func TestProjectContextSectionEmptyWhenWorkspaceDirEmpty(t *testing.T) {
	section := projectContextSection(workspaceFilesOS{}, "")
	if section != "" {
		t.Errorf("expected an empty section, got:\n%s", section)
	}
}

// TestDelegatePromptInjectsProjectContext verifies that delegatePrompt
// appends the project context section when the files are present.
func TestDelegatePromptInjectsProjectContext(t *testing.T) {
	dir := t.TempDir()
	ctxDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("create context dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "project-context.md"), []byte("# Project Context"), 0o644); err != nil {
		t.Fatalf("write project-context.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	profile := capabilities.AgentProfile{
		ID:          "implementer",
		Description: "Implementation work.",
	}
	prompt := delegatePrompt(profile, "add a /ping endpoint", "", dir, workspaceFilesOS{})

	if !strings.Contains(prompt, "Project Context & Guardrails") {
		t.Errorf("prompt does not inject project context:\n%s", prompt)
	}
	if !strings.Contains(prompt, "pdd/context/project-context.md") {
		t.Errorf("prompt does not reference project-context.md:\n%s", prompt)
	}
	if !strings.Contains(prompt, "AGENTS.md") {
		t.Errorf("prompt does not reference AGENTS.md:\n%s", prompt)
	}
}

func TestDelegatePromptReferencesNestedAgentsForTaskPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("root rules"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(dir, "internal", "capabilities")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "AGENTS.md"), []byte("nested rules"), 0o644); err != nil {
		t.Fatal(err)
	}

	prompt := delegatePrompt(capabilities.AgentProfile{ID: "implementer"}, "Update internal/capabilities/import_skill.go", "", dir, workspaceFilesOS{})
	if !strings.Contains(prompt, "`AGENTS.md`") || !strings.Contains(prompt, "`internal/capabilities/AGENTS.md`") {
		t.Fatalf("prompt did not reference root and nested AGENTS.md files:\n%s", prompt)
	}
	if strings.Contains(prompt, "root rules") || strings.Contains(prompt, "nested rules") {
		t.Fatalf("prompt embedded AGENTS.md contents instead of references:\n%s", prompt)
	}
}

// TestDelegatePromptDegradesWhenNoContextFiles verifies that delegatePrompt
// works correctly when no context files are present.
func TestDelegatePromptDegradesWhenNoContextFiles(t *testing.T) {
	dir := t.TempDir()

	profile := capabilities.AgentProfile{
		ID:          "implementer",
		Description: "Implementation work.",
	}
	prompt := delegatePrompt(profile, "add a /ping endpoint", "", dir, workspaceFilesOS{})

	if strings.Contains(prompt, "Project Context & Guardrails") {
		t.Errorf("prompt should not inject context when files are absent:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Implementation work.") {
		t.Errorf("prompt should still carry the profile description:\n%s", prompt)
	}
	if !strings.Contains(prompt, "add a /ping endpoint") {
		t.Errorf("prompt should still carry the task:\n%s", prompt)
	}
}

// TestDelegateReviewPromptInjectsProjectContext verifies that the review
// prompt includes project context references when the reviewer can read
// the workspace and context files are present.
func TestDelegateReviewPromptInjectsProjectContext(t *testing.T) {
	dir := t.TempDir()
	ctxDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("create context dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "project-context.md"), []byte("# Project Context"), 0o644); err != nil {
		t.Fatalf("write project-context.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	prompt := delegateReviewPrompt("", true, dir, workspaceFilesOS{}, true)

	if !strings.Contains(prompt, "Project Context & Guardrails") {
		t.Errorf("review prompt does not inject project context:\n%s", prompt)
	}
	if !strings.Contains(prompt, "pdd/context/project-context.md") {
		t.Errorf("review prompt does not reference project-context.md:\n%s", prompt)
	}
	if !strings.Contains(prompt, "AGENTS.md") {
		t.Errorf("review prompt does not reference AGENTS.md:\n%s", prompt)
	}
	if !strings.Contains(prompt, "project-specific invariants") {
		t.Errorf("review prompt should mention evaluating compliance:\n%s", prompt)
	}
}

// TestDelegateReviewPromptNoContextForNonWorkspaceReader verifies that
// the review prompt does not inject project context when the reviewer
// cannot read the workspace (non-tool provider).
func TestDelegateReviewPromptNoContextForNonWorkspaceReader(t *testing.T) {
	dir := t.TempDir()
	ctxDir := filepath.Join(dir, "pdd", "context")
	if err := os.MkdirAll(ctxDir, 0o755); err != nil {
		t.Fatalf("create context dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "project-context.md"), []byte("# Project Context"), 0o644); err != nil {
		t.Fatalf("write project-context.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# AGENTS"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	prompt := delegateReviewPrompt("", true, dir, workspaceFilesOS{}, false)

	if strings.Contains(prompt, "Project Context & Guardrails") {
		t.Errorf("review prompt should not inject context for non-workspace readers:\n%s", prompt)
	}
}

// TestDelegateReviewPromptDegradesWhenNoContextFiles verifies that the
// review prompt works correctly when no context files are present.
func TestDelegateReviewPromptDegradesWhenNoContextFiles(t *testing.T) {
	dir := t.TempDir()

	prompt := delegateReviewPrompt("ticket.md", true, dir, workspaceFilesOS{}, true)

	if strings.Contains(prompt, "Project Context & Guardrails") {
		t.Errorf("review prompt should not inject context when files are absent:\n%s", prompt)
	}
	if !strings.Contains(prompt, "ticket.md") {
		t.Errorf("review prompt should still carry the ticket path:\n%s", prompt)
	}
}
