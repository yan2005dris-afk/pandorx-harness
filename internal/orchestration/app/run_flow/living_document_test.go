package run_flow

import (
	"os"
	"testing"
)

// S1 (deterministic-hook-governance): resolveLivingDocument returns the first
// living document path that exists for the given slug.
func TestResolveLivingDocument(t *testing.T) {
	tmp := t.TempDir()

	// Create pdd/active/<slug>.md
	activeDir := tmp + "/pdd/active"
	if err := os.MkdirAll(activeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(activeDir+"/my-task.md", []byte("plan"), 0644); err != nil {
		t.Fatal(err)
	}

	got := resolveLivingDocument(tmp, "my-task")
	if got != "pdd/active/my-task.md" {
		t.Errorf("resolveLivingDocument() = %q, want pdd/active/my-task.md", got)
	}
}

// S1: resolveLivingDocument checks progress column when active is missing.
func TestResolveLivingDocument_Progress(t *testing.T) {
	tmp := t.TempDir()

	progressDir := tmp + "/pdd/progress"
	if err := os.MkdirAll(progressDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(progressDir+"/my-task.md", []byte("plan"), 0644); err != nil {
		t.Fatal(err)
	}

	got := resolveLivingDocument(tmp, "my-task")
	if got != "pdd/progress/my-task.md" {
		t.Errorf("resolveLivingDocument() = %q, want pdd/progress/my-task.md", got)
	}
}

// S1: resolveLivingDocument checks plan column when active and progress are missing.
func TestResolveLivingDocument_Plan(t *testing.T) {
	tmp := t.TempDir()

	planDir := tmp + "/pdd/plan"
	if err := os.MkdirAll(planDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planDir+"/my-task.md", []byte("plan"), 0644); err != nil {
		t.Fatal(err)
	}

	got := resolveLivingDocument(tmp, "my-task")
	if got != "pdd/plan/my-task.md" {
		t.Errorf("resolveLivingDocument() = %q, want pdd/plan/my-task.md", got)
	}
}

// S1: resolveLivingDocument returns empty string when no living document exists.
func TestResolveLivingDocument_NotFound(t *testing.T) {
	tmp := t.TempDir()

	got := resolveLivingDocument(tmp, "nonexistent")
	if got != "" {
		t.Errorf("resolveLivingDocument() = %q, want empty string", got)
	}
}

// S1: resolveLivingDocument returns empty string when workspace is empty.
func TestResolveLivingDocument_EmptyWorkspace(t *testing.T) {
	got := resolveLivingDocument("", "my-task")
	if got != "" {
		t.Errorf("resolveLivingDocument() = %q, want empty string for empty workspace", got)
	}
}

func TestResolveLivingDocument_PrefersCanonicalColumnToLegacy(t *testing.T) {
	tmp := t.TempDir()
	for _, relative := range []string{
		"pdd/active/my-task.md",
		"pdd/review/my-task.md",
	} {
		path := tmp + "/" + relative
		if err := os.MkdirAll(tmp+"/"+relative[:len(relative)-len("my-task.md")], 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("item"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := resolveLivingDocument(tmp, "my-task"); got != "pdd/review/my-task.md" {
		t.Fatalf("resolveLivingDocument() = %q, want pdd/review/my-task.md", got)
	}
}

// S1: canonicalDecisionSourceURL prefers living document over legacy path.
func TestCanonicalDecisionSourceURL_LivingDocument(t *testing.T) {
	tmp := t.TempDir()

	// Create living document at pdd/active/<slug>.md
	activeDir := tmp + "/pdd/active"
	if err := os.MkdirAll(activeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(activeDir+"/my-task.md", []byte("plan"), 0644); err != nil {
		t.Fatal(err)
	}

	req := RunFlowRequest{
		WorkspaceDir:  tmp,
		LearningsSlug: "my-task",
	}

	got := canonicalDecisionSourceURL(req, "", "", false)
	if got != "pdd/active/my-task.md" {
		t.Errorf("canonicalDecisionSourceURL() = %q, want pdd/active/my-task.md", got)
	}
}

// S1: canonicalDecisionSourceURL falls back to legacy path when no living document exists.
func TestCanonicalDecisionSourceURL_LegacyFallback(t *testing.T) {
	tmp := t.TempDir()

	req := RunFlowRequest{
		WorkspaceDir:  tmp,
		LearningsSlug: "my-task",
	}

	got := canonicalDecisionSourceURL(req, "", "", false)
	if got != "pdd/active/my-task/apply.md" {
		t.Errorf("canonicalDecisionSourceURL() = %q, want pdd/active/my-task/apply.md", got)
	}

	// Plan variant falls back to plan.md
	gotPlan := canonicalDecisionSourceURL(req, "", "", true)
	if gotPlan != "pdd/active/my-task/plan.md" {
		t.Errorf("canonicalDecisionSourceURL(isPlan=true) = %q, want pdd/active/my-task/plan.md", gotPlan)
	}
}
