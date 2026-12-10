package textutil_test

import (
	"reflect"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/textutil"
)

func TestSplitLines(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "empty string returns nil",
			input: "",
			want:  nil,
		},
		{
			name:  "single line without newline",
			input: "hello",
			want:  []string{"hello"},
		},
		{
			name:  "multiple lines with newlines",
			input: "line1\nline2\nline3",
			want:  []string{"line1", "line2", "line3"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := textutil.SplitLines(tc.input)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitLines(%q) = %#v, want %#v", tc.input, got, tc.want)
			}
		})
	}
}

func TestCountChangedLines(t *testing.T) {
	tests := []struct {
		name      string
		original  string
		corrected string
		want      int
	}{
		{
			name:      "identical non-empty strings return 0",
			original:  "line 1\nline 2",
			corrected: "line 1\nline 2",
			want:      0,
		},
		{
			name:      "identical empty strings return 0",
			original:  "",
			corrected: "",
			want:      0,
		},
		{
			name:      "only added lines",
			original:  "a\nb",
			corrected: "a\nb\nc\nd",
			want:      2,
		},
		{
			name:      "only removed lines",
			original:  "a\nb\nc\nd",
			corrected: "a\nb",
			want:      2,
		},
		{
			name:      "same-size edit (different lines)",
			original:  "alpha\nbeta",
			corrected: "alpha\ngamma",
			want:      2, // beta removed (+1), gamma added (+1) = 2
		},
		{
			name:      "empty original vs non-empty corrected",
			original:  "",
			corrected: "a\nb",
			want:      2,
		},
		{
			name:      "non-empty original vs empty corrected",
			original:  "a\nb",
			corrected: "",
			want:      2,
		},
		{
			name:      "repeated empty lines are not overcounted",
			original:  "a\n\n\nb",
			corrected: "a\nb",
			want:      0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := textutil.CountChangedLines(tc.original, tc.corrected)
			if got != tc.want {
				t.Fatalf("CountChangedLines(%q, %q) = %d, want %d", tc.original, tc.corrected, got, tc.want)
			}
		})
	}
}

func TestParseFindings(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		want    []orchestration.Finding
		wantErr string
	}{
		{
			name: "array surrounded by conversational text",
			output: `Here are the findings:
[
  {
    "id": "f_1234567890abcdef",
    "lens": "specs-contract",
    "location": "main.go:42",
    "severity": "major",
    "claim": "resource leak",
    "evidence_class": "direct",
    "causal_disposition": "introduced"
  }
]
Please address them.`,
			want: []orchestration.Finding{
				{
					ID:                "f_1234567890abcdef",
					Lens:              orchestration.LensSpecsContract,
					Location:          "main.go:42",
					Severity:          orchestration.SeverityMajor,
					Claim:             "resource leak",
					EvidenceClass:     orchestration.EvidenceClassDirect,
					CausalDisposition: orchestration.CausalIntroduced,
				},
			},
		},
		{
			name:   "empty JSON array",
			output: "No issues: []",
			want:   []orchestration.Finding{},
		},
		{
			name:    "no JSON array in text",
			output:  "everything looks good, no issues at all",
			wantErr: "no JSON array found in reviewer output",
		},
		{
			name:    "invalid JSON inside brackets",
			output:  "[not a json array]",
			wantErr: "invalid character",
		},
		{
			name: "prose brackets before a real array",
			output: `### [RISK-1 — HIGH] M3 breaks the public contract.

[{"id":"f_1234567890abcdef","location":"main.go:42","severity":"major","claim":"the contract breaks"}]`,
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "the contract breaks",
				},
			},
		},
		{
			name: "array inside a code fence",
			output: "Here they are:\n```json\n" +
				`[{"id":"f_1234567890abcdef","location":"main.go:42","severity":"major","claim":"resource leak"}]` +
				"\n```",
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "resource leak",
				},
			},
		},
		{
			name: "the answer does not rename the lens",
			output: `{"lens":"security-resilience"}` +
				`[{"id":"f_1234567890abcdef","location":"main.go:42","severity":"major","claim":"x"}]`,
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "x",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := textutil.ParseFindings(orchestration.LensSpecsContract, tc.output)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseFindings() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestParseFindingsForLenses(t *testing.T) {
	lenses := []orchestration.Lens{
		orchestration.LensSpecsContract,
		orchestration.LensSecurityResilience,
	}

	tests := []struct {
		name    string
		lenses  []orchestration.Lens
		output  string
		want    []orchestration.Finding
		wantErr string
	}{
		{
			name: "the answer names the lens of each finding",
			output: `[{"id":"f_1234567890abcdef","lens":"specs-contract","location":"main.go:42","severity":"major","claim":"a"},
			  {"id":"f_abcdef1234567890","lens":"security-resilience","location":"main.go:43","severity":"minor","claim":"b"}]`,
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "a",
				},
				{
					ID:       "f_abcdef1234567890",
					Lens:     orchestration.LensSecurityResilience,
					Location: "main.go:43",
					Severity: orchestration.SeverityMinor,
					Claim:    "b",
				},
			},
		},
		{
			name:   "a finding that names no lens belongs to the first lens",
			output: `[{"id":"f_1234567890abcdef","location":"main.go:42","severity":"major","claim":"a"}]`,
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "a",
				},
			},
		},
		{
			name:    "a finding that names a lens outside the pass is an error",
			output:  `[{"id":"f_1234567890abcdef","lens":"complexity-clarity","location":"main.go:42","severity":"major","claim":"a"}]`,
			wantErr: `finding names lens "complexity-clarity", which is not part of this review pass`,
		},
		{
			name:    "a finding that names an unparseable lens is an error",
			output:  `[{"id":"f_1234567890abcdef","lens":"not-a-lens","location":"main.go:42","severity":"major","claim":"a"}]`,
			wantErr: `finding names an unknown lens "not-a-lens"`,
		},
		{
			name:    "an empty lens set is an error",
			lenses:  []orchestration.Lens{},
			output:  `[{"id":"f_1234567890abcdef","location":"main.go:42","severity":"major","claim":"a"}]`,
			wantErr: "the lens set is empty",
		},
		{
			name:    "an output with no readable array is an error",
			output:  "everything looks good, no issues at all",
			wantErr: "no JSON array found in reviewer output",
		},
		{
			name:   "the lens name is case-insensitive and tolerates spaces",
			output: `[{"id":"f_1234567890abcdef","lens":"  SPECS-CONTRACT  ","location":"main.go:42","severity":"major","claim":"a"}]`,
			want: []orchestration.Finding{
				{
					ID:       "f_1234567890abcdef",
					Lens:     orchestration.LensSpecsContract,
					Location: "main.go:42",
					Severity: orchestration.SeverityMajor,
					Claim:    "a",
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set := tc.lenses
			if set == nil {
				set = lenses
			}
			got, err := textutil.ParseFindingsForLenses(set, tc.output)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseFindingsForLenses() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestWrapLensPrompt(t *testing.T) {
	prompt := textutil.WrapLensPrompt(orchestration.LensSecurityResilience, "package main\n\nfunc main() {}")
	if !strings.Contains(prompt, `You are running the "security-resilience" lens`) {
		t.Errorf("expected prompt to contain lens name, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Artifact:\npackage main\n\nfunc main() {}") {
		t.Errorf("expected prompt to contain artifact, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Respond with a JSON array of findings") {
		t.Errorf("expected prompt to contain format instructions, got:\n%s", prompt)
	}
}
