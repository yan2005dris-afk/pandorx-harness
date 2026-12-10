package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

func TestMemoryReviewCLIIsStableAndVersionScoped(t *testing.T) {
	workspace := t.TempDir()
	seedLifecycleMemories(t, workspace)
	out, err := executeMemoryLifecycleCLI(t, false, "", "review", "--pending", "--workspace", workspace)
	if err != nil {
		t.Fatalf("review pending: %v", err)
	}
	var pending struct {
		Memories []project.Decision `json:"memories"`
		Count    int                `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &pending); err != nil {
		t.Fatalf("decode pending output %q: %v", out, err)
	}
	if pending.Count != 2 || len(pending.Memories) != 2 || pending.Memories[0].ID != "pending-a" || pending.Memories[1].ID != "pending-z" {
		t.Fatalf("pending review order = %#v", pending)
	}
	out, err = executeMemoryLifecycleCLI(t, false, "", "review", "--migrated", "--version", "2", "--workspace", workspace)
	if err != nil {
		t.Fatalf("review migrated: %v", err)
	}
	var migrated struct {
		Memories []struct {
			ID                  string           `json:"id"`
			OriginalCategory    project.Category `json:"original_category"`
			ProvisionalCategory project.Category `json:"provisional_category"`
			MigrationVersion    int              `json:"migration_version"`
		} `json:"memories"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &migrated); err != nil {
		t.Fatalf("decode migrated output %q: %v", out, err)
	}
	if migrated.Count != 2 || len(migrated.Memories) != 2 || migrated.Memories[0].ID != "legacy-a" || migrated.Memories[1].ID != "legacy-z" {
		t.Fatalf("migrated review order = %#v", migrated)
	}
	if migrated.Memories[0].OriginalCategory != "pattern" || migrated.Memories[0].ProvisionalCategory != project.CategoryConvention || migrated.Memories[0].MigrationVersion != 2 {
		t.Fatalf("migrated review projection = %#v", migrated.Memories[0])
	}
}

func TestMemoryConfirmAndReclassifyRequireInteractiveConfirmation(t *testing.T) {
	workspace := t.TempDir()
	seedLifecycleMemories(t, workspace)
	if out, err := executeMemoryLifecycleCLI(t, false, "CONFIRMAR\n", "confirm", "pending-a", "--workspace", workspace); err == nil || !strings.Contains(err.Error(), "interactive terminal") || out != "" {
		t.Fatalf("confirm without TTY: output=%q err=%v", out, err)
	}
	if out, err := executeMemoryLifecycleCLI(t, false, "CONFIRMAR\n", "reclassify", "legacy-a", "--category", "decision", "--reason", "human review", "--workspace", workspace); err == nil || !strings.Contains(err.Error(), "interactive terminal") || out != "" {
		t.Fatalf("reclassify without TTY: output=%q err=%v", out, err)
	}
	out, err := executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "confirm", "pending-a", "--workspace", workspace)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if !strings.Contains(out, `"state": "approved"`) || !strings.Contains(out, `"provenance": "human_confirmed"`) {
		t.Fatalf("confirm output = %s", out)
	}
	// Reclassification without --confirm resolves the category review while
	// preserving deprecated state; only the explicit flag reactivates it.
	out, err = executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "reclassify", "deprecated-rule", "--category", "convention", "--reason", "reviewed but still deprecated", "--workspace", workspace)
	if err != nil {
		t.Fatalf("reclassify without --confirm: %v", err)
	}
	if !strings.Contains(out, `"state": "deprecated"`) || !strings.Contains(out, `"provenance": "agent"`) {
		t.Fatalf("reclassify without --confirm changed lifecycle state: %s", out)
	}
	out, err = executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "reclassify", "deprecated-rule", "--category", "convention", "--reason", "human reviewed and restored", "--confirm", "--workspace", workspace)
	if err != nil {
		t.Fatalf("reclassify --confirm: %v", err)
	}
	var reclassified struct {
		Decision struct {
			State        project.MemoryState `json:"state"`
			NeedsReview  bool                `json:"needs_review"`
			ReviewedBy   string              `json:"reviewed_by"`
			ReviewedAt   *string             `json:"reviewed_at"`
			ReviewReason string              `json:"review_reason"`
		} `json:"decision"`
		PreviousCategory project.Category `json:"previous_category"`
		NewCategory      project.Category `json:"new_category"`
	}
	if err := json.Unmarshal([]byte(out), &reclassified); err != nil {
		t.Fatalf("decode reclassify output %q: %v", out, err)
	}
	if reclassified.Decision.State != project.MemoryStateApproved || reclassified.Decision.NeedsReview || reclassified.Decision.ReviewedBy == "" || reclassified.Decision.ReviewedAt == nil || reclassified.Decision.ReviewReason == "" {
		t.Fatalf("reclassify audit/state = %#v", reclassified)
	}
	if reclassified.PreviousCategory != project.CategoryConvention || reclassified.NewCategory != project.CategoryConvention {
		t.Fatalf("reclassify categories = %#v", reclassified)
	}
}

func TestMemoryDiscardRequiresReasonAndUpdatesState(t *testing.T) {
	workspace := t.TempDir()
	seedLifecycleMemories(t, workspace)
	if out, err := executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "discard", "old-rule", "--workspace", workspace); err == nil || !strings.Contains(err.Error(), "--reason is required") || out != "" {
		t.Fatalf("discard without reason: output=%q err=%v", out, err)
	}
	out, err := executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "discard", "old-rule", "--reason", "not adopted", "--workspace", workspace)
	if err != nil {
		t.Fatalf("discard: %v", err)
	}
	if !strings.Contains(out, `"state": "rejected"`) || !strings.Contains(out, "not adopted") {
		t.Fatalf("discard output = %s", out)
	}
}

func TestMemorySupersedeCLIStoresLinkedProposedReplacement(t *testing.T) {
	workspace := t.TempDir()
	seedLifecycleMemories(t, workspace)
	replacementPath := filepath.Join(t.TempDir(), "replacement.json")
	if err := os.WriteFile(replacementPath, []byte(`{"category":"decision","title":"Replacement","content":"Use staged rollout","source_url":"docs/deploy.md","provenance":"agent","state":"approved"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := executeMemoryLifecycleCLI(t, true, "CONFIRMAR\n", "supersede", "old-rule", "--reason", "deployment policy changed", "--replacement-json", replacementPath, "--workspace", workspace)
	if err != nil {
		t.Fatalf("supersede: %v", err)
	}
	if !strings.Contains(out, `"superseded_by": "old-rule-v2"`) || !strings.Contains(out, `"version": 2`) || !strings.Contains(out, `"state": "proposed"`) {
		t.Fatalf("supersede output = %s", out)
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		t.Fatal(err)
	}
	sink, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	repo := projectsqlite.NewProjectRepositorySQLite(sink.DB())
	old, err := repo.GetDecision(context.Background(), "old-rule")
	if err != nil {
		t.Fatal(err)
	}
	newVersion, err := repo.GetDecision(context.Background(), "old-rule-v2")
	if err != nil {
		t.Fatal(err)
	}
	if old.State != project.MemoryStateSuperseded || old.SupersededBy != newVersion.ID || newVersion.State != project.MemoryStateProposed {
		t.Fatalf("persisted supersede chain = old:%#v new:%#v", old, newVersion)
	}
}

func seedLifecycleMemories(t *testing.T, workspace string) {
	t.Helper()
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		t.Fatal(err)
	}
	sink, err := orchsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	repo := projectsqlite.NewProjectRepositorySQLite(sink.DB())
	fixtures := []project.Decision{
		{ID: "pending-z", Category: project.CategoryProposal, Title: "Pending z", Content: "idea", Source: project.ProvenanceUser, State: project.MemoryStateProposed},
		{ID: "pending-a", Category: project.CategoryProposal, Title: "Pending a", Content: "idea", Source: project.ProvenanceUser, State: project.MemoryStateProposed},
		{ID: "legacy-z", Category: project.CategoryConvention, OriginalCategory: "pattern", Title: "Legacy z", Content: "rule", Source: project.ProvenanceUser, State: project.MemoryStateApproved, NeedsReview: true, MigrationVersion: 2},
		{ID: "legacy-a", Category: project.CategoryConvention, OriginalCategory: "pattern", Title: "Legacy a", Content: "rule", Source: project.ProvenanceUser, State: project.MemoryStateApproved, NeedsReview: true, MigrationVersion: 2},
		{ID: "legacy-v3", Category: project.CategoryConvention, OriginalCategory: "pattern", Title: "Legacy v3", Content: "rule", Source: project.ProvenanceUser, State: project.MemoryStateApproved, NeedsReview: true, MigrationVersion: 3},
		{ID: "deprecated-rule", Category: project.CategoryGotcha, Title: "Deprecated rule", Content: "old", Source: project.ProvenanceUser, Provenance: project.MemoryProvenanceAgent, State: project.MemoryStateDeprecated},
		{ID: "old-rule", Category: project.CategoryDecision, Title: "Old rule", Content: "old", Source: project.ProvenanceUser, State: project.MemoryStateApproved},
	}
	for i := range fixtures {
		if err := repo.PutDecision(context.Background(), &fixtures[i]); err != nil {
			t.Fatalf("seed %s: %v", fixtures[i].ID, err)
		}
	}
}

func executeMemoryLifecycleCLI(t *testing.T, tty bool, inputLine string, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	memory := mustFind(root, "memory")
	for _, name := range []string{"review", "confirm", "discard", "deprecate", "supersede", "reclassify"} {
		memory.RemoveCommand(mustFind(root, "memory", name))
	}
	memory.AddCommand(newMemoryReviewCmd())
	memory.AddCommand(newMemoryLifecycleCommandsWithTTY(func(io.Reader, io.Writer) bool { return tty })...)
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(inputLine))
	root.SetArgs(append([]string{"memory"}, args...))
	err := root.Execute()
	return stdout.String(), err
}
