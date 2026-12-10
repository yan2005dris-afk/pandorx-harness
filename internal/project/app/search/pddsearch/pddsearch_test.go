package pddsearch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchTasksAndSpecs_Integration(t *testing.T) {
	tmpDir := t.TempDir()

	taskContent := `# Spec: Test Feature

Issue: #999
Feature: test-feature

## Specs

S1. Core Parser: Parse markdown tasks properly.
S2. CLI Integration: Expose search CLI command.

## Tasks

- [x] T1: Implement parser (S1)
- [ ] T2: Add CLI command (S2)
`
	taskFile := filepath.Join(tmpDir, "pdd", "tasks", "test-feature.md")
	if err := os.MkdirAll(filepath.Dir(taskFile), 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(taskFile, []byte(taskContent), 0644); err != nil {
		t.Fatalf("write file failed: %v", err)
	}

	// Change working directory to tmpDir during test
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir failed: %v", err)
	}

	// Test SearchTasks
	tasks, err := SearchTasks(SearchTaskOptions{})
	if err != nil {
		t.Fatalf("SearchTasks failed: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if tasks[0].ID != "T1" || tasks[0].Status != "completed" {
		t.Errorf("expected T1 completed, got %+v", tasks[0])
	}
	if tasks[1].ID != "T2" || tasks[1].Status != "pending" {
		t.Errorf("expected T2 pending, got %+v", tasks[1])
	}

	// Filter by status pending
	pendingTasks, err := SearchTasks(SearchTaskOptions{Status: "pending"})
	if err != nil || len(pendingTasks) != 1 || pendingTasks[0].ID != "T2" {
		t.Errorf("expected 1 pending task T2, got %+v (err: %v)", pendingTasks, err)
	}

	// Test SearchSpecs
	specs, err := SearchSpecs(SearchSpecOptions{})
	if err != nil {
		t.Fatalf("SearchSpecs failed: %v", err)
	}
	if len(specs) != 2 {
		t.Fatalf("expected 2 specs, got %d", len(specs))
	}
	if specs[0].SpecRef != "S1" || specs[1].SpecRef != "S2" {
		t.Errorf("unexpected specs: %+v", specs)
	}
}
