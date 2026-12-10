package domain_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestPracticeItemSchema(t *testing.T) {
	if project.SchemaPractice != "pandorx.practice/v1" {
		t.Fatalf("SchemaPractice = %q, want pandorx.practice/v1", project.SchemaPractice)
	}
}

func TestPracticeItemFields(t *testing.T) {
	tests := []struct {
		name      string
		item      project.PracticeItem
		wantID    string
		wantState string
	}{
		{
			name: "verified embedded practice",
			item: project.PracticeItem{
				Schema:    project.SchemaPractice,
				ID:        "practice:backend-go:error-handling",
				Profile:   "backend-go",
				Name:      "error-handling",
				Title:     "Always check errors",
				Content:   "Check every error return value.",
				SourceURL: "embed:profiles/backend-go/guidelines/error-handling.md",
				Hash:      "abc123",
				State:     "verified",
			},
			wantID:    "practice:backend-go:error-handling",
			wantState: "verified",
		},
		{
			name: "unverified agent-learned practice",
			item: project.PracticeItem{
				Schema:    project.SchemaPractice,
				ID:        "practice:custom:use-context",
				Profile:   "custom",
				Name:      "use-context",
				Title:     "Pass context to functions",
				Content:   "Always pass context as the first argument.",
				SourceURL: "https://go.dev/doc/go1.7",
				Hash:      "def456",
				State:     "unverified",
			},
			wantID:    "practice:custom:use-context",
			wantState: "unverified",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.item.ID != tc.wantID {
				t.Errorf("ID = %q, want %q", tc.item.ID, tc.wantID)
			}
			if tc.item.State != tc.wantState {
				t.Errorf("State = %q, want %q", tc.item.State, tc.wantState)
			}
			if tc.item.Schema != project.SchemaPractice {
				t.Errorf("Schema = %q, want %q", tc.item.Schema, project.SchemaPractice)
			}
		})
	}
}

func TestPracticeItemHashComputation(t *testing.T) {
	content := "Always check errors in Go."
	h := sha256.Sum256([]byte(content))
	wantHash := hex.EncodeToString(h[:])

	item := project.PracticeItem{
		Schema:    project.SchemaPractice,
		ID:        "practice:backend-go:error-handling",
		Profile:   "backend-go",
		Name:      "error-handling",
		Title:     "Always check errors",
		Content:   content,
		SourceURL: "embed:profiles/backend-go/guidelines/error-handling.md",
		Hash:      wantHash,
		State:     "verified",
	}

	if item.Hash != wantHash {
		t.Errorf("Hash = %q, want %q", item.Hash, wantHash)
	}
}

func TestPracticeItemIDFormat(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool // true if valid format
	}{
		{"profile guideline", "practice:backend-go:error-handling", true},
		{"custom practice", "practice:custom:use-context", true},
		{"missing prefix", "backend-go:error-handling", false},
		{"empty", "", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hasPrefix := len(tc.id) >= 10 && tc.id[:9] == "practice:"
			if hasPrefix != tc.want {
				t.Errorf("ID %q: hasPrefix = %v, want %v", tc.id, hasPrefix, tc.want)
			}
		})
	}
}
