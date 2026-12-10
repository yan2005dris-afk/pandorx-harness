package run_flow_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestSelectReviewStrategy(t *testing.T) {
	tests := []struct {
		name    string
		profile run_flow.ReviewProfile
		want    run_flow.ReviewStrategy
	}{
		{
			name:    "small change is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1},
			want:    run_flow.ReviewStrategyConsolidated,
		},
		{
			name:    "exactly at the changed lines limit is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: run_flow.ConsolidatedMaxChangedLines, FilesTouched: 1},
			want:    run_flow.ReviewStrategyConsolidated,
		},
		{
			name:    "one line above the changed lines limit is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: run_flow.ConsolidatedMaxChangedLines + 1, FilesTouched: 1},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "exactly at the files limit is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: run_flow.ConsolidatedMaxFiles},
			want:    run_flow.ReviewStrategyConsolidated,
		},
		{
			name:    "one file above the files limit is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: run_flow.ConsolidatedMaxFiles + 1},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "architecture sensitive change is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, ArchitectureSensitive: true},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "undeclared risk is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, Risk: ""},
			want:    run_flow.ReviewStrategyConsolidated,
		},
		{
			name:    "low risk is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, Risk: orchestration.RiskLevelLow},
			want:    run_flow.ReviewStrategyConsolidated,
		},
		{
			name:    "medium risk is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, Risk: orchestration.RiskLevelMedium},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "high risk is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, Risk: orchestration.RiskLevelHigh},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "critical risk is parallel",
			profile: run_flow.ReviewProfile{ChangedLines: 10, FilesTouched: 1, Risk: orchestration.RiskLevelCritical},
			want:    run_flow.ReviewStrategyParallel,
		},
		{
			name:    "zero change is consolidated",
			profile: run_flow.ReviewProfile{ChangedLines: 0, FilesTouched: 0},
			want:    run_flow.ReviewStrategyConsolidated,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run_flow.SelectReviewStrategy(tt.profile)
			if got != tt.want {
				t.Fatalf("SelectReviewStrategy(%+v) = %q, want %q", tt.profile, got, tt.want)
			}
		})
	}
}

func TestParseReviewStrategy(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    run_flow.ReviewStrategy
		wantErr bool
	}{
		{name: "consolidated", input: "consolidated", want: run_flow.ReviewStrategyConsolidated},
		{name: "parallel", input: "parallel", want: run_flow.ReviewStrategyParallel},
		{name: "consolidated uppercase", input: "CONSOLIDATED", want: run_flow.ReviewStrategyConsolidated},
		{name: "parallel mixed case", input: "Parallel", want: run_flow.ReviewStrategyParallel},
		{name: "surrounding spaces", input: "  consolidated  ", want: run_flow.ReviewStrategyConsolidated},
		{name: "empty is an error", input: "", wantErr: true},
		{name: "unknown name is an error", input: "fanout", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := run_flow.ParseReviewStrategy(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseReviewStrategy(%q) expected an error, got %q", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseReviewStrategy(%q): unexpected error %v", tt.input, err)
			}
			if got != tt.want {
				t.Fatalf("ParseReviewStrategy(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsArchitectureSensitivePath(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "bounded context pure types", path: "internal/orchestration/domain/lineage.go", want: true},
		{name: "shared state machine", path: "internal/shared/domain/state.go", want: true},
		{name: "dependency surface go.mod", path: "go.mod", want: true},
		{name: "dependency surface go.sum", path: "go.sum", want: true},
		{name: "storage schema", path: "internal/adapters/sqlite/schema.sql", want: true},
		{name: "architectural decisions", path: "docs/decisions/0024-pandorx-native-review-lenses.md", want: true},
		{name: "ordinary service file", path: "internal/orchestration/run_flow/service.go", want: false},
		{name: "plural domains is not a domain segment", path: "internal/domains/x.go", want: false},
		{name: "windows style path", path: "internal\\shared\\domain\\state.go", want: true},
		{name: "leading dot slash", path: "./internal/shared/domain/state.go", want: true},
		{name: "empty path", path: "", want: false},
		{name: "go.mod in a subdirectory is not the root surface", path: "tools/go.mod", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run_flow.IsArchitectureSensitivePath(tt.path)
			if got != tt.want {
				t.Fatalf("IsArchitectureSensitivePath(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestExtractChangedFiles(t *testing.T) {
	tests := []struct {
		name   string
		report string
		want   []string
	}{
		{
			name: "archivos section returns paths in order",
			report: `# Apply — task
## Specs cubiertas
- S1 ok
## Archivos
- internal/orchestration/run_flow/service.go
- internal/orchestration/run_flow/types.go
## Verificación
go test ./...
`,
			want: []string{
				"internal/orchestration/run_flow/service.go",
				"internal/orchestration/run_flow/types.go",
			},
		},
		{
			name: "heading with trailing colon works",
			report: `## Archivos:
- a.go
- b.go
`,
			want: []string{"a.go", "b.go"},
		},
		{
			name: "heading is case insensitive",
			report: `## ARCHIVOS
- a.go
`,
			want: []string{"a.go"},
		},
		{
			name: "report without the section returns an empty slice",
			report: `# Apply — task
## Specs cubiertas
- S1 ok
## Verificación
go test ./...
`,
			want: []string{},
		},
		{
			name: "bullet markers and bare paths are accepted",
			report: `## Archivos
- a.go
* b.go
+ c.go
d.go
`,
			want: []string{"a.go", "b.go", "c.go", "d.go"},
		},
		{
			name: "duplicates are dropped",
			report: `## Archivos
- a.go
- b.go
- a.go
`,
			want: []string{"a.go", "b.go"},
		},
		{
			name: "a heading inside the section ends it",
			report: `## Archivos
- a.go
## Verificación
- not-a-file.go
`,
			want: []string{"a.go"},
		},
		{
			name:   "backticks are stripped",
			report: "## Archivos\n- `internal/a.go`\n- \"internal/b.go\"\n",
			want:   []string{"internal/a.go", "\"internal/b.go\""},
		},
		{
			name: "empty lines and bare bullets are ignored",
			report: `## Archivos

- a.go

-
`,
			want: []string{"a.go"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run_flow.ExtractChangedFiles(tt.report)
			if len(got) != len(tt.want) {
				t.Fatalf("ExtractChangedFiles() = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("ExtractChangedFiles()[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestCountReportLines(t *testing.T) {
	tests := []struct {
		name   string
		report string
		want   int
	}{
		{name: "empty string", report: "", want: 0},
		{name: "only blank lines", report: "\n\n\n", want: 0},
		{name: "lines with only spaces are not counted", report: "   \n\t\n", want: 0},
		{name: "content lines are counted", report: "one\ntwo\nthree", want: 3},
		{name: "blank lines between content are skipped", report: "one\n\n\ntwo\n", want: 2},
		{name: "trimmed whitespace only line is skipped", report: "  \nreal\n", want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run_flow.CountReportLines(tt.report)
			if got != tt.want {
				t.Fatalf("CountReportLines(%q) = %d, want %d", tt.report, got, tt.want)
			}
		})
	}
}
