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
	"time"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/recall"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

func TestMemoryRememberCLIEnforcesCallerProvenanceAndReturnsLifecycle(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	inputPath := filepath.Join(t.TempDir(), "remember.json")
	if err := os.WriteFile(inputPath, []byte(`{"category":"decision","title":"Agent memory","content":"An agent declaration","source_url":"docs/source.md","provenance":"agent","state":"approved"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runProjectMemoryRememberCLI(t, false, "", "--workspace", workspace, "--from-json", inputPath)
	if err != nil {
		t.Fatalf("agent memory remember: %v", err)
	}
	var agentResult struct {
		State      project.MemoryState      `json:"state"`
		Provenance project.MemoryProvenance `json:"provenance"`
	}
	if err := json.Unmarshal([]byte(out), &agentResult); err != nil {
		t.Fatalf("decode agent result %q: %v", out, err)
	}
	if agentResult.State != project.MemoryStateApproved || agentResult.Provenance != project.MemoryProvenanceAgent {
		t.Fatalf("agent CLI result = (%q, %q), want (approved, agent)", agentResult.State, agentResult.Provenance)
	}
	repositoryJSON := filepath.Join(t.TempDir(), "repository.json")
	if err := os.WriteFile(repositoryJSON, []byte(`{"category":"convention","title":"Repository fact","content":"A repository convention","source_url":"internal/project/decision.go","provenance":"repository_evidence","state":"approved"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runProjectMemoryRememberCLI(t, false, "", "--workspace", workspace, "--from-json", repositoryJSON)
	if err != nil {
		t.Fatalf("repository evidence remember: %v", err)
	}
	var repositoryResult struct {
		State      project.MemoryState      `json:"state"`
		Provenance project.MemoryProvenance `json:"provenance"`
	}
	if err := json.Unmarshal([]byte(out), &repositoryResult); err != nil {
		t.Fatalf("decode repository result %q: %v", out, err)
	}
	if repositoryResult.State != project.MemoryStateApproved || repositoryResult.Provenance != project.MemoryProvenanceRepositoryEvidence {
		t.Fatalf("repository CLI result = (%q, %q), want (approved, repository_evidence)", repositoryResult.State, repositoryResult.Provenance)
	}

	humanJSON := filepath.Join(t.TempDir(), "human.json")
	if err := os.WriteFile(humanJSON, []byte(`{"category":"decision","title":"Human memory","content":"Explicit declaration","provenance":"human_confirmed"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runProjectMemoryRememberCLI(t, true, "", "--workspace", workspace, "--from-json", humanJSON); err == nil || !strings.Contains(err.Error(), "requires --confirm-human") || out != "" {
		t.Fatalf("human provenance without interactive confirmation: output=%q err=%v", out, err)
	}

	// The caller derives provenance only after a TTY-backed confirmation.
	if err := os.WriteFile(humanJSON, []byte(`{"category":"decision","title":"Human confirmed memory","content":"Explicit declaration"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = runProjectMemoryRememberCLI(t, true, "CONFIRMAR\n", "--workspace", workspace, "--from-json", humanJSON, "--confirm-human")
	if err != nil {
		t.Fatalf("confirmed human memory remember: %v", err)
	}
	var humanResult struct {
		State      project.MemoryState      `json:"state"`
		Provenance project.MemoryProvenance `json:"provenance"`
	}
	if err := json.Unmarshal([]byte(out), &humanResult); err != nil {
		t.Fatalf("decode human result %q: %v", out, err)
	}
	if humanResult.State != project.MemoryStateApproved || humanResult.Provenance != project.MemoryProvenanceHumanConfirmed {
		t.Fatalf("confirmed human CLI result = (%q, %q), want (approved, human_confirmed)", humanResult.State, humanResult.Provenance)
	}

	if out, err := runProjectMemoryRememberCLI(t, false, "CONFIRMAR\n", "--workspace", workspace, "--from-json", humanJSON, "--confirm-human"); err == nil || !strings.Contains(err.Error(), "interactive terminal") || out != "" {
		t.Fatalf("human confirmation without TTY: output=%q err=%v", out, err)
	}
}

func TestMemoryRememberCLICategoryApproval(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	for _, category := range []string{"decision", "convention", "proposal", "gotcha", "constraint", "history", "procedure", "custom", "other"} {
		t.Run(category, func(t *testing.T) {
			args := []string{"--workspace", workspace, "--category", category, "--title", category, "--content", "Project memory", "--source-url", "AGENTS.md"}
			out, err := runProjectMemoryRememberCLI(t, false, "", args...)
			if category == "custom" || category == "other" {
				var approval struct {
					Code     string   `json:"result_code"`
					Stored   bool     `json:"stored"`
					Category string   `json:"category"`
					Accepted []string `json:"accepted_categories"`
				}
				if decodeErr := json.Unmarshal([]byte(out), &approval); decodeErr != nil || err == nil ||
					approval.Code != "category_approval_required" || approval.Stored ||
					approval.Category != category || len(approval.Accepted) != 7 {
					t.Fatalf("approval response = %s, error = %v, decode error = %v", out, err, decodeErr)
				}
				out, err = runProjectMemoryRememberCLI(t, false, "", append(args, "--allow-other")...)
			}
			var result struct {
				Stored     bool   `json:"stored"`
				Updated    bool   `json:"updated"`
				State      string `json:"state"`
				Provenance string `json:"provenance"`
			}
			if decodeErr := json.Unmarshal([]byte(out), &result); decodeErr != nil || err != nil ||
				!result.Stored || result.Updated || result.State != "approved" || result.Provenance != "agent" {
				t.Fatalf("remember response = %s, error = %v, decode error = %v", out, err, decodeErr)
			}
			db, err := openRecordProject(workspace)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			decision, err := projectsqlite.NewProjectRepositorySQLite(db).GetDecision(context.Background(), category)
			if err != nil {
				t.Fatal(err)
			}
			wantCategory := project.Category(category)
			if category == "custom" {
				wantCategory = project.CategoryOther
			}
			if decision.Category != wantCategory || decision.State != project.MemoryStateApproved ||
				decision.Provenance != project.MemoryProvenanceAgent {
				t.Fatalf("persisted memory = (%q, %q, %q)", decision.Category, decision.State, decision.Provenance)
			}

		})
	}
}

func TestMemoryRememberCLIStructuredGotcha(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	args := []string{"--workspace", workspace, "--from-json", "-"}
	const content = `{"symptom":"startup fails","root_cause":"driver registration missing","fix":"register the postgres driver","verification":"startup succeeds","prevention":"cover startup in regression tests"}`

	for _, test := range []struct {
		name, category, content, wantError string
	}{
		{"wrong category", "decision", content, "supported only for gotcha"},
		{"misspelled field", "gotcha", `{"symptm":"startup fails"}`, `unknown gotcha field "symptm"`},
		{"invalid field type", "gotcha", `{"symptom":null}`, "content.symptom must be a string"},
		{"missing fix", "gotcha", `{"symptom":"startup fails","root_cause":"driver missing"}`, "content.fix is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := `{"category":"` + test.category + `","title":"Driver registration","source_url":"AGENTS.md","content":` + test.content + `}`
			out, err := runProjectMemoryRememberCLI(t, false, input, args...)
			if err == nil || !strings.Contains(err.Error(), test.wantError) || out != "" {
				t.Fatalf("remember output = %q, error = %v, want %q", out, err, test.wantError)
			}
		})
	}

	// The legacy risk alias normalizes before the category check.
	input := `{"category":"risk","title":"Driver registration","source_url":"AGENTS.md","content":` + content + `}`
	out, err := runProjectMemoryRememberCLI(t, false, input, args...)
	var result struct {
		Stored  bool   `json:"stored"`
		Updated bool   `json:"updated"`
		ID      string `json:"id"`
	}
	if decodeErr := json.Unmarshal([]byte(out), &result); decodeErr != nil || err != nil || !result.Stored || result.Updated {
		t.Fatalf("remember output = %q, error = %v, decode error = %v", out, err, decodeErr)
	}
	db, err := openRecordProject(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	decision, err := projectsqlite.NewProjectRepositorySQLite(db).GetDecision(context.Background(), result.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := project.GotchaContent{
		Symptom: "startup fails", RootCause: "driver registration missing", Fix: "register the postgres driver",
		Verification: "startup succeeds", Prevention: "cover startup in regression tests",
	}
	if decision.GotchaContent == nil || *decision.GotchaContent != want {
		t.Fatalf("stored gotcha fields = %+v, want %+v", decision.GotchaContent, want)
	}
	if decision.Category != project.CategoryGotcha || decision.State != project.MemoryStateApproved ||
		!strings.Contains(decision.Content, "**Root cause**\n\ndriver registration missing") ||
		!strings.Contains(decision.Content, "**Verification**\n\nstartup succeeds") {
		t.Fatalf("stored gotcha content = %+v", decision)
	}
	source := projectsqlite.NewSearchSource(db)
	recalled, err := recall.NewService(search.NewMemorySearchService(), source, nil).
		Recall(context.Background(), "regression tests", 1000, recall.Options{})
	if err != nil || len(recalled.Used) != 1 || recalled.Used[0].ID != result.ID ||
		!strings.Contains(recalled.Context, "cover startup in regression tests") {
		t.Fatalf("structured gotcha recall = %+v, error = %v", recalled, err)
	}

}

func runProjectMemoryRememberCLI(t *testing.T, tty bool, inputLine string, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd()
	memory := mustFind(root, "memory")
	memory.RemoveCommand(mustFind(root, "memory", "remember"))
	memory.AddCommand(projectMemoryRecordCommandWithTTY("remember", "Store project memory", func(io.Reader, io.Writer) bool { return tty }))
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader(inputLine))
	root.SetArgs(append([]string{"memory", "remember"}, args...))
	err := root.Execute()
	return stdout.String(), err
}

func TestMemorySearchCmd(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, ".pandorx", "pandorx.db")

	sink, err := orchsqlite.Open(dbFile)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	repo := projectsqlite.NewProjectRepositorySQLite(sink.DB())
	ctx := context.Background()

	// Seed decision
	err = repo.PutDecision(ctx, &project.Decision{
		ID:        "stage:04",
		Title:     "PostgreSQL Database Selection",
		Category:  project.CategoryDecision,
		Content:   "We selected PostgreSQL for ACID transactional consistency.",
		Source:    project.ProvenanceUser,
		CreatedAt: time.Now(),
		Stage:     project.StageDataArchitecture,
	})
	if err != nil {
		t.Fatalf("put decision: %v", err)
	}
	sink.Close()

	cmd := newMemoryCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"search", "PostgreSQL", "--db", dbFile, "--json"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("cmd execute: %v", err)
	}

	var envelope struct {
		Results []search.Result `json:"results"`
		Count   int             `json:"count"`
	}
	if err := json.Unmarshal(buf.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal json: %v, raw output: %s", err, buf.String())
	}

	results := envelope.Results
	if len(results) == 0 {
		t.Fatalf("expected search results, got 0")
	}
	if envelope.Count != len(results) {
		t.Fatalf("count = %d, results = %d", envelope.Count, len(results))
	}
	if results[0].Document.ID != "stage:04" {
		t.Errorf("expected first result to be stage:04, got %s", results[0].Document.ID)
	}
}

func TestAgentCommandsRejectInvalidExplicitWorkspace(t *testing.T) {
	for _, args := range [][]string{
		{"memory", "search", "fixture", "--json"},
		{"delegate", "--role", "implementer", "--task", "fixture"},
	} {
		t.Run(args[0], func(t *testing.T) {
			root := newRootCmd()
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(new(bytes.Buffer))
			missing := filepath.Join(t.TempDir(), "missing")
			root.SetArgs(append(args, "--workspace", missing))
			err := root.Execute()
			if err == nil || !strings.Contains(err.Error(), missing) || out.Len() != 0 {
				t.Fatalf("expected workspace error and empty stdout, got %v and %q", err, out.String())
			}
		})
	}
}

func TestMemorySearchIsolatesExplicitWorkspace(t *testing.T) {
	globalHome(t)
	selected, other := t.TempDir(), t.TempDir()
	t.Chdir(other)
	t.Setenv("PANDORX_WORKSPACE", other)
	for _, fixture := range []struct{ dir, label string }{{selected, "selected"}, {other, "other"}} {
		db, err := storage.ProjectDBPath(fixture.dir)
		if err != nil {
			t.Fatal(err)
		}
		sink, err := orchsqlite.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		err = projectsqlite.NewProjectRepositorySQLite(sink.DB()).PutDecision(t.Context(), &project.Decision{
			ID: "stage:04", Title: "PostgreSQL " + fixture.label, Category: project.CategoryDecision,
			Content: "PostgreSQL fixture", Source: project.ProvenanceUser, CreatedAt: time.Now(), Stage: project.StageDataArchitecture,
		})
		sink.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	out, err := executeCapability(t, "memory", "search", "PostgreSQL", "--json", "--workspace", selected)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Results []search.Result `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal(err)
	}
	hits := envelope.Results
	if len(hits) != 1 || hits[0].Document.Title != "PostgreSQL selected" {
		t.Fatalf("unexpected results: %s", out)
	}
}
