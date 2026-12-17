package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestPDDReadAndList(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, "pdd", "progress")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ticket.md"), []byte("# Fixture ticket\n\nStatus: progress\n\n## 8. Evidencia (TDD)\npassed\n## 9. Veredicto y cierre\napproved\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := executeCapability(t, "pdd", "list", "--workspace", work)
	var items []artifacts.WorkItemRef
	if err != nil || json.Unmarshal([]byte(out), &items) != nil || len(items) != 1 || items[0].Slug != "ticket" {
		t.Fatalf("%s: %v", out, err)
	}
	out, err = executeCapability(t, "pdd", "read", "ticket", "--workspace", work)
	var item artifacts.WorkItemContent
	if err != nil || json.Unmarshal([]byte(out), &item) != nil || !strings.Contains(item.Plan, "Fixture ticket") || item.Apply != "passed" || item.Review != "approved" {
		t.Fatalf("%s: %v", out, err)
	}
}
func TestPDDNextHandoff(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	delegateTestCatalog(t)
	sink, err := orchsqlite.Open(delegateDBPath(work))
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewProjectRepositorySQLite(sink.DB())
	_, err = repo.AppendWorkEntry(t.Context(), &project.WorkLogEntry{ID: "fixture", Kind: project.WorkKindTask, Title: "Fixture", Role: "implementer", Status: project.WorkStatusOpen})
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	next := []string{"pdd", "next", "--role", "implementer", "--workspace", work}
	if _, err := executeCapability(t, next...); err == nil {
		t.Fatal("expected denied")
	}
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ticket", "reason"} {
		out, err := executeCapability(t, next...)
		var got map[string]json.RawMessage
		if err != nil || json.Unmarshal([]byte(out), &got) != nil || got[key] == nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
}

func TestPDDScaffoldAndSearchKanban(t *testing.T) {
	work := t.TempDir()
	_, err := executeCapability(t, "plan", "scaffold", "--root", work, "--slug", "kanban-check", "--title", "Kanban check")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(work, "pdd", "plan", "kanban-check.md")
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n## Tasks\n\n- [ ] T2: Fixture checkpoint\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, err := executeCapability(t, "search", "tasks", "checkpoint", "--workspace", work)
	if err != nil || !strings.Contains(out, "Fixture checkpoint") {
		t.Fatalf("%s: %v", out, err)
	}
}
