package relations

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanPDDIndexesMetadataWithoutBoardOrBodies(t *testing.T) {
	root := t.TempDir()
	writePDDFile(t, root, "pdd/tasks/feature.md", "# Feature: Search relations\n\n## Specs\nS1. Stable links\n\n## Tasks\n- [ ] T1: Define references\n")
	writePDDFile(t, root, "pdd/active/index-relations/plan.md", "# Plan — Index relations\n")
	writePDDFile(t, root, "pdd/archive/old-work/review.md", "# Review — Old work\n")
	writePDDFile(t, root, "pdd/board.md", "# Derived board\n")

	records, err := ScanPDD(root)
	if err != nil {
		t.Fatalf("ScanPDD() error = %v", err)
	}
	got := make(map[string]RecordSummary, len(records))
	for _, record := range records {
		got[record.Reference.Key()] = record
	}

	want := []Reference{
		{Scope: ScopeProject, Kind: KindPDDFeature, ID: "feature"},
		{Scope: ScopeProject, Kind: KindPDDSpec, ID: "feature#S1"},
		{Scope: ScopeProject, Kind: KindPDDTask, ID: "feature#T1"},
		{Scope: ScopeProject, Kind: KindPDDWorkItem, ID: "index-relations"},
		{Scope: ScopeProject, Kind: KindPDDPlan, ID: "index-relations"},
		{Scope: ScopeProject, Kind: KindPDDWorkItem, ID: "old-work"},
		{Scope: ScopeProject, Kind: KindPDDReview, ID: "old-work"},
	}
	for _, ref := range want {
		if _, ok := got[ref.Key()]; !ok {
			t.Errorf("missing indexed reference %s", ref.Key())
		}
	}
	if len(got) != len(want) {
		t.Fatalf("indexed %d records, want %d", len(got), len(want))
	}
	if got[Reference{Scope: ScopeProject, Kind: KindPDDPlan, ID: "index-relations"}.Key()].Path != "pdd/active/index-relations/plan.md" {
		t.Fatal("plan index path did not point to the source markdown")
	}
}

func TestScanPDDWorkItemReferenceSurvivesArchiveMove(t *testing.T) {
	root := t.TempDir()
	activePath := filepath.Join(root, "pdd", "active", "move-me", "plan.md")
	archivedPath := filepath.Join(root, "pdd", "archive", "move-me", "plan.md")
	writePDDFile(t, root, "pdd/active/move-me/plan.md", "# Plan — Move me\n")

	active, err := ScanPDD(root)
	if err != nil {
		t.Fatalf("ScanPDD(active) error = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(archivedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(activePath, archivedPath); err != nil {
		t.Fatal(err)
	}
	archived, err := ScanPDD(root)
	if err != nil {
		t.Fatalf("ScanPDD(archived) error = %v", err)
	}

	activeRefs := referenceKeys(active)
	archivedRefs := referenceKeys(archived)
	if len(activeRefs) != len(archivedRefs) {
		t.Fatalf("reference count changed after archive move: active=%v archived=%v", activeRefs, archivedRefs)
	}
	for key := range activeRefs {
		if !archivedRefs[key] {
			t.Errorf("reference %s changed after archive move", key)
		}
	}
	workItem := Reference{Scope: ScopeProject, Kind: KindPDDWorkItem, ID: "move-me"}
	for _, record := range archived {
		if record.Reference == workItem && record.Status != "archived" {
			t.Errorf("archived work item status = %q, want archived", record.Status)
		}
	}
}

func TestValidatePDDIndexRejectsInvalidPathsAndDuplicateReferences(t *testing.T) {
	ref := Reference{Scope: ScopeProject, Kind: KindPDDPlan, ID: "work-item"}
	tests := []struct {
		name    string
		records []RecordSummary
		wantErr bool
	}{
		{name: "valid relative path", records: []RecordSummary{{Reference: ref, Path: "pdd/active/work-item/plan.md"}}},
		{name: "empty path", records: []RecordSummary{{Reference: ref}}, wantErr: true},
		{name: "absolute path", records: []RecordSummary{{Reference: ref, Path: "/private/plan.md"}}, wantErr: true},
		{name: "nested path escape", records: []RecordSummary{{Reference: ref, Path: "pdd/../../private/plan.md"}}, wantErr: true},
		{name: "duplicate reference", records: []RecordSummary{{Reference: ref, Path: "pdd/active/work-item/plan.md"}, {Reference: ref, Path: "pdd/archive/work-item/plan.md"}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePDDIndex(tt.records)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidatePDDIndex() error = %v, wantErr=%t", err, tt.wantErr)
			}
		})
	}
}

func writePDDFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func referenceKeys(records []RecordSummary) map[string]bool {
	keys := make(map[string]bool, len(records))
	for _, record := range records {
		keys[record.Reference.Key()] = true
	}
	return keys
}
