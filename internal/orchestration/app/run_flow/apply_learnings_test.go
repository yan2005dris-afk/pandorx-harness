package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

type fakeLearningsSink struct {
	findings []project.CommunityFinding
	err      error
}

func (f *fakeLearningsSink) PutFinding(ctx context.Context, finding project.CommunityFinding) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.findings = append(f.findings, finding)
	return false, nil
}

func TestExtractApplyLearnings(t *testing.T) {
	tests := []struct {
		name       string
		output     string
		wantFound  bool
		wantSubstr string
	}{
		{
			name: "output contains ## Aprendizajes",
			output: `# Apply — test-task
## Specs cubiertas
- S1 ok
## Archivos
- file.go
## Verificación
go test ./...
## Aprendizajes
SQLite in WAL mode requires busy_timeout pragma for concurrent readers.
`,
			wantFound:  true,
			wantSubstr: "SQLite in WAL mode requires busy_timeout",
		},
		{
			name: "output contains ## Aprendizajes with colon",
			output: `## Specs cubiertas
- S1
## Archivos
- a.go
## Verificación
all pass
## Aprendizajes:
Remember to use context.WithCancel.
`,
			wantFound:  true,
			wantSubstr: "Remember to use context.WithCancel.",
		},
		{
			name: "output without ## Aprendizajes",
			output: `## Specs cubiertas
- S1
## Archivos
- a.go
## Verificación
all pass
`,
			wantFound: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			learnings, found := run_flow.ExtractApplyLearnings(tc.output)
			if found != tc.wantFound {
				t.Fatalf("expected found=%v, got %v", tc.wantFound, found)
			}
			if tc.wantFound && !strings.Contains(learnings, tc.wantSubstr) {
				t.Errorf("expected learnings to contain %q, got %q", tc.wantSubstr, learnings)
			}
		})
	}
}

func TestPersistApplyLearnings(t *testing.T) {
	ctx := context.Background()
	sink := &fakeLearningsSink{}

	outputWithLearnings := `## Specs cubiertas
- S1
## Archivos
- a.go
## Verificación
all pass
## Aprendizajes
Always check for nil pointers in response callbacks.
`

	err := run_flow.PersistApplyLearnings(ctx, sink, "feature-x", outputWithLearnings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sink.findings) != 1 {
		t.Fatalf("expected 1 finding stored, got %d", len(sink.findings))
	}
	if !strings.Contains(sink.findings[0].Solution, "Always check for nil pointers") {
		t.Errorf("stored finding solution = %q", sink.findings[0].Solution)
	}
	if sink.findings[0].SourceURL != "pdd/active/feature-x/apply.md" {
		t.Errorf("stored finding SourceURL = %q, want pdd/active/feature-x/apply.md", sink.findings[0].SourceURL)
	}

	// Output without learnings should not fail or store anything
	sinkNoLearnings := &fakeLearningsSink{}
	outputNoLearnings := `## Specs cubiertas
- S1
## Archivos
- a.go
## Verificación
all pass
`
	err = run_flow.PersistApplyLearnings(ctx, sinkNoLearnings, "feature-y", outputNoLearnings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sinkNoLearnings.findings) != 0 {
		t.Fatalf("expected 0 findings stored when learnings absent, got %d", len(sinkNoLearnings.findings))
	}
}

func TestPersistApplyLearningsRequiresASlug(t *testing.T) {
	sink := &fakeLearningsSink{}
	output := "## Aprendizajes\nA learning that belongs to no work item."

	err := run_flow.PersistApplyLearnings(context.Background(), sink, "", output)
	if err == nil {
		t.Fatal("expected an error without a work item slug, got nil")
	}
	if !strings.Contains(err.Error(), "slug is required") {
		t.Fatalf("expected the error to name the missing slug, got %q", err.Error())
	}
	if len(sink.findings) != 0 {
		t.Fatalf("expected nothing stored without a slug, got %d", len(sink.findings))
	}
}

func TestPersistApplyLearningsCapsTheContent(t *testing.T) {
	sink := &fakeLearningsSink{}
	output := "## Aprendizajes\n" + strings.Repeat("a", run_flow.MaxApplyLearningsSize+1)

	err := run_flow.PersistApplyLearnings(context.Background(), sink, "feature-z", output)
	if err == nil {
		t.Fatal("expected an error for oversized learnings, got nil")
	}
	if !strings.Contains(err.Error(), "exceed the maximum allowed size") {
		t.Fatalf("expected the error to name the size cap, got %q", err.Error())
	}
	if len(sink.findings) != 0 {
		t.Fatalf("expected nothing stored for oversized learnings, got %d", len(sink.findings))
	}
}

func TestPersistApplyLearningsReportsTheSinkFailure(t *testing.T) {
	sink := &fakeLearningsSink{err: errors.New("knowledge db is locked")}
	output := "## Aprendizajes\nA learning the sink cannot store."

	err := run_flow.PersistApplyLearnings(context.Background(), sink, "feature-w", output)
	if err == nil {
		t.Fatal("expected the sink failure to be reported, got nil")
	}
	if !strings.Contains(err.Error(), "knowledge db is locked") {
		t.Fatalf("expected the error to carry the sink failure, got %q", err.Error())
	}
}
