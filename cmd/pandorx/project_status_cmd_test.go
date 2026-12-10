package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

func TestProjectStatusJSONForUninitializedWorkspace(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PANDORX_HOME", filepath.Join(t.TempDir(), "pandorx-home"))
	t.Chdir(workspace)

	out, err := executeCapability(t, "project", "status", "--json")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var got projectStatus
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, out)
	}
	if got.Schema != projectStatusSchema || got.WorkItems == nil || got.Jobs == nil {
		t.Fatalf("status JSON missing schema or stable empty arrays: %+v", got)
	}
	if got.Workspace.Initialized {
		t.Fatal("new workspace reported initialized")
	}
	if _, err := os.Stat(got.Workspace.DatabasePath); !os.IsNotExist(err) {
		t.Fatalf("status created local database: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".pandorx")); !os.IsNotExist(err) {
		t.Fatalf("status created workspace config directory: %v", err)
	}
}

func TestProjectStatusReadsJobsAndDoesNotModifyDatabase(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	storageRoot := filepath.Join(t.TempDir(), "pandorx-home")
	t.Setenv("PANDORX_HOME", storageRoot)
	dbPath, err := storage.ProjectDBPath(workspace)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	created := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	if err := repo.Enqueue(t.Context(), &project.DelegateJob{ID: "job-running", Role: "implementer", Provider: "codex", Model: "gpt-test", Task: "run tests", State: string(project.DelegateJobQueued), CreatedAt: created}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)

	out, err := executeCapability(t, "project", "status", "--json")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var got projectStatus
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, out)
	}
	if !got.Workspace.Initialized || len(got.Jobs) != 1 {
		t.Fatalf("status missing DB/job data: %+v", got)
	}
	if got.Jobs[0].ID != "job-running" || got.Jobs[0].Role != "implementer" || got.Jobs[0].Model != "gpt-test" || got.Jobs[0].State != string(project.DelegateJobQueued) {
		t.Fatalf("unexpected job summary: %+v", got.Jobs[0])
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("project status modified database bytes")
	}
}

func TestProjectStatusHumanOutputHasFourSections(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PANDORX_HOME", filepath.Join(t.TempDir(), "pandorx-home"))
	t.Chdir(workspace)
	out, err := executeCapability(t, "project", "status")
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"Work items:", "Jobs:", "Roles:", "Workspace:", "initialized: false"} {
		if !strings.Contains(out, section) {
			t.Errorf("human output missing %q:\n%s", section, out)
		}
	}
}

func TestProjectStatusIncludesRoleProviders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PANDORX_HOME", filepath.Join(t.TempDir(), "pandorx-home"))
	cfgStore, err := govfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatal(err)
	}
	cfg := governance.NewConfig()
	cfg.RoleAssignments = governance.RoleAssignments{
		OrchestratorModel:  governance.DefaultOrchestratorModel,
		ImplementerModel:   governance.DefaultImplementerModel,
		ReviewerModel:      governance.DefaultReviewerModel,
		AllowModelOverride: true,
	}
	if err := cfgStore.Save(cfg); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	t.Chdir(workspace)
	out, err := executeCapability(t, "project", "status", "--json")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	var got projectStatus
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, out)
	}
	wantProvider := func(modelID string) string {
		for _, model := range governance.DefaultModelCatalog() {
			if model.ID == modelID {
				return model.Provider
			}
		}
		return ""
	}
	providers := []struct{ role, got, model string }{
		{"orchestrator", got.Roles.OrchestratorProvider, got.Roles.OrchestratorModel},
		{"implementer", got.Roles.ImplementerProvider, got.Roles.ImplementerModel},
		{"reviewer", got.Roles.ReviewerProvider, got.Roles.ReviewerModel},
	}
	for _, provider := range providers {
		if want := wantProvider(provider.model); provider.got != want || want == "" {
			t.Errorf("%s provider = %q, want %q for model %q", provider.role, provider.got, want, provider.model)
		}
	}
	if !got.Roles.AllowModelOverride {
		t.Fatal("dynamic model override setting was not included")
	}
}
