package domain

import (
	"reflect"
	"testing"
)

func TestStatusValues(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{name: "plain field", content: "Status: progress\n", want: []string{"progress"}},
		{name: "yaml field", content: "---\nstatus: review\n---\n", want: []string{"review"}},
		{name: "bold field", content: "- **Status:** in progress\n", want: []string{"in progress"}},
		{name: "missing field", content: "# Plan\n", want: nil},
		{name: "status-like field in body", content: "# Plan\n\n## Scope\n- **Status:** ready\nStatus: 200 OK\n", want: nil},
		{name: "status-like field in header code block", content: "# Plan\n```yaml\nStatus: example\n```\n## Scope\n", want: nil},
		{name: "status-like field in indented code block", content: "# Plan\n    ## Code example\n    Status: example\n\n## Scope\n", want: nil},
		{name: "frontmatter takes precedence over header", content: "---\nstatus: plan\n---\n# Plan\nStatus: body metadata\n## Scope\n", want: []string{"plan"}},
		{name: "duplicate fields in header", content: "# Plan\nStatus: plan\n- **Status:** progress\n## Scope\n", want: []string{"plan", "progress"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StatusValues([]byte(tt.content)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("StatusValues() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRevisionValues(t *testing.T) {
	cases := map[string][]string{
		"Status: review\nRevision: 3\n":                          {"3"},
		"---\nrevision: 7\n---\n# Plan\nRevision: 2\n## Scope\n": {"7"},
		"# Plan\nRevision: 2\n## Scope\nRevision: 9\n":           {"2"},
		"# Plan\n```yaml\nRevision: 9\n```\n## Scope\n":          nil,
	}
	for content, want := range cases {
		if got := RevisionValues([]byte(content)); !reflect.DeepEqual(got, want) {
			t.Fatalf("RevisionValues(%q) = %v, want %v", content, got, want)
		}
	}
}

func TestParseRevision(t *testing.T) {
	for value, want := range map[string]int64{"0": 0, " 5 ": 5, "9223372036854775807": MaxRevision} {
		if got, err := ParseRevision(value); err != nil || got != want {
			t.Fatalf("ParseRevision(%q) = %d, %v; want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"9223372036854775808", "three", "-1", ""} {
		if _, err := ParseRevision(value); err == nil {
			t.Fatalf("ParseRevision(%q) succeeded, want an error", value)
		}
	}
}

func TestStatusFor(t *testing.T) {
	tests := []struct {
		column string
		status string
		ok     bool
	}{
		{column: ColumnPlan, status: "plan", ok: true},
		{column: ColumnProgress, status: "progress", ok: true},
		{column: ColumnReview, status: "review", ok: true},
		{column: ColumnArchive, status: "done", ok: true},
		{column: "active", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.column, func(t *testing.T) {
			got, ok := StatusFor(tt.column)
			if got != tt.status || ok != tt.ok {
				t.Fatalf("StatusFor(%q) = %q, %v; want %q, %v", tt.column, got, ok, tt.status, tt.ok)
			}
		})
	}
}

func TestColumnFromPath(t *testing.T) {
	tests := []struct {
		path   string
		column string
		ok     bool
	}{
		{path: "pdd/plan/item.md", column: ColumnPlan, ok: true},
		{path: "pdd/progress/item.md", column: ColumnProgress, ok: true},
		{path: "pdd/review/item.md", column: ColumnReview, ok: true},
		{path: "pdd/archive/item.md", column: ColumnArchive, ok: true},
		{path: "pdd/active/item.md", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got, ok := ColumnFromPath(tt.path)
			if got != tt.column || ok != tt.ok {
				t.Fatalf("ColumnFromPath(%q) = %q, %v; want %q, %v", tt.path, got, ok, tt.column, tt.ok)
			}
		})
	}
}
