package inspect

import (
	"reflect"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// TestDetectTechnologiesDeterministic pins sorted, deduplicated output.
func TestDetectTechnologiesDeterministic(t *testing.T) {
	deps := []string{"go.etcd.io/bbolt", "github.com/spf13/cobra", "go.etcd.io/bbolt", "  "}
	got := DetectTechnologies(deps)
	want := []string{"bbolt", "cobra"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectTechnologies = %v, want %v", got, want)
	}
}

// TestDetectTechnologiesUnknownLibrariesCarryTheirBasename pins the fallback:
// an unknown dependency still produces its basename.
func TestDetectTechnologiesUnknownLibrariesCarryTheirBasename(t *testing.T) {
	got := DetectTechnologies([]string{"github.com/example/custom-lib"})
	want := []string{"custom-lib"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectTechnologies = %v, want %v", got, want)
	}
}

// TestDetectTechnologiesEmptyIsNil pins no-input behavior.
func TestDetectTechnologiesEmptyIsNil(t *testing.T) {
	if got := DetectTechnologies(nil); len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

// TestTechnologiesFromInspectionBridgesEvidenceToBasenames pins the full
// bridge: raw evidence → clean identifiers.
func TestTechnologiesFromInspectionBridgesEvidenceToBasenames(t *testing.T) {
	inspection := &project.Inspection{Signals: []project.Signal{
		{Name: "persistence.embedded", Evidence: "go.mod: go.etcd.io/bbolt v1.5.0"},
		{Name: "entrypoint.cli", Evidence: "go.mod: github.com/spf13/cobra v1.10.1"},
	}}
	got := TechnologiesFromInspection(inspection)
	want := []string{"bbolt", "cobra"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TechnologiesFromInspection = %v, want %v", got, want)
	}
	if got := TechnologiesFromInspection(nil); len(got) != 0 {
		t.Fatalf("nil inspection = %v, want empty", got)
	}
}

// TestTechnologiesFromInspectionIncludesDependencies pins that raw
// dependency names from inspection.Dependencies are also extracted.
func TestTechnologiesFromInspectionIncludesDependencies(t *testing.T) {
	inspection := &project.Inspection{
		Signals: []project.Signal{},
		Dependencies: []string{
			"github.com/charmbracelet/bubbletea",
			"github.com/charmbracelet/lipgloss",
		},
	}
	got := TechnologiesFromInspection(inspection)
	want := []string{"bubbletea", "lipgloss"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TechnologiesFromInspection with Dependencies = %v, want %v", got, want)
	}
}

// TestTechnologiesFromDecisionsEmpty returns nil for nil/empty input.
func TestTechnologiesFromDecisionsEmpty(t *testing.T) {
	if got := TechnologiesFromDecisions(nil); len(got) != 0 {
		t.Fatalf("nil decisions = %v, want empty", got)
	}
	if got := TechnologiesFromDecisions([]*project.Decision{}); len(got) != 0 {
		t.Fatalf("empty decisions = %v, want empty", got)
	}
}

// TestTechnologiesFromDecisions extracts technologies from decision fields.
func TestTechnologiesFromDecisionsExtractsFromFields(t *testing.T) {
	decisions := []*project.Decision{
		{
			ID:            "stage:01",
			Stage:         project.StageSystemNature,
			Title:         "System Nature: CLI tool built with cobra and bubbletea",
			Content:       "The project uses cobra for CLI scaffolding and bubbletea for the terminal UI.",
			Justification: "User chose CLI because team is familiar with Go tooling.",
			Guardrails:    []string{"no-browser-automation"},
			Evidence:      []string{"go.mod: github.com/spf13/cobra v1.1.0"},
		},
		{
			ID:            "stage:02",
			Stage:         project.StageScopeMVP,
			Title:         "Scope MVP: SQLite for persistence",
			Content:       "Data is stored locally using SQLite embedded database.",
			Justification: "No backend infra needed for the MVP.",
			Guardrails:    []string{"no-migrations"},
			Evidence:      []string{"go.mod: github.com/mattn/go-sqlite3 v1.14.0"},
		},
	}

	got := TechnologiesFromDecisions(decisions)
	// From Decision 1: Title/Content → cobra, bubbletea; Evidence → cobra
	// From Decision 2: Title/Content → sqlite; Evidence → go-sqlite3
	// Expected (sorted alphabetically): bubbletea, cobra, go-sqlite3, sqlite
	want := []string{"bubbletea", "cobra", "go-sqlite3", "sqlite"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TechnologiesFromDecisions = %v, want %v", got, want)
	}
}

// TestKnownTechnologiesInMatchesVocabularyOnly pins the free-text extractor:
// known tokens on segment boundaries, unknown words never invented.
func TestKnownTechnologiesInMatchesVocabularyOnly(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"known library", "how to use cobra subcommands", []string{"cobra"}},
		{"module path", "go.etcd.io/bbolt deadlock", []string{"bbolt"}},
		{"unknown word is not a tech", "how to structure hexagonal architecture", nil},
		{"segment boundary", "preact is not react here", []string{"preact", "react"}},
		{"case insensitive", "Using BBOLT and Cobra together", []string{"bbolt", "cobra"}},
		{"empty", "   ", nil},
	}
	for _, tc := range cases {
		if got := KnownTechnologiesIn(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: KnownTechnologiesIn(%q) = %v, want %v", tc.name, tc.text, got, tc.want)
		}
	}
}
