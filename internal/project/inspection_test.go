package project

import (
	"strings"
	"testing"
)

func TestInspectionValidate(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Inspection)
		wantErr string
	}{
		{name: "valid", mutate: func(*Inspection) {}},
		{name: "missing root", mutate: func(i *Inspection) { i.Root = "" }, wantErr: "root is required"},
		{
			name:    "unsupported schema",
			mutate:  func(i *Inspection) { i.Schema = "pandorx.repository_inspection/v9" },
			wantErr: "unsupported schema",
		},
		{
			name:    "signal without a name",
			mutate:  func(i *Inspection) { i.Signals = []Signal{{Evidence: "x"}} },
			wantErr: "signal name is required",
		},
		{
			name:    "signal without evidence",
			mutate:  func(i *Inspection) { i.Signals = []Signal{{Name: "x"}} },
			wantErr: "must carry its evidence",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i := &Inspection{
				Schema:  SchemaInspection,
				Root:    "/tmp/workspace",
				Signals: []Signal{{Name: "entrypoint.cli", Evidence: "go.mod: cobra"}},
			}
			tc.mutate(i)
			err := i.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestInspectionHasAndEvidenceFor(t *testing.T) {
	i := &Inspection{
		Root: "/tmp/workspace",
		Signals: []Signal{
			{Name: "entrypoint.cli", Evidence: "go.mod: github.com/spf13/cobra v1.10.1"},
			{Name: "test.unit", Evidence: "3 unit test file(s) found"},
		},
	}
	if !i.Has("entrypoint.cli") {
		t.Fatal("expected entrypoint.cli")
	}
	if i.Has("entrypoint.library") {
		t.Fatal("did not expect entrypoint.library")
	}
	evidence := i.EvidenceFor("entrypoint.cli")
	if len(evidence) != 1 || !strings.Contains(evidence[0], "cobra") {
		t.Fatalf("evidence = %v", evidence)
	}
	if len(i.EvidenceFor("nothing")) != 0 {
		t.Fatal("expected no evidence for an absent signal")
	}
}

func TestInspectionNamesAreSortedAndUnique(t *testing.T) {
	i := &Inspection{
		Root: "/tmp/workspace",
		Signals: []Signal{
			{Name: "test.unit", Evidence: "a"},
			{Name: "entrypoint.cli", Evidence: "b"},
			{Name: "test.unit", Evidence: "c"},
		},
	}
	names := i.Names()
	if len(names) != 2 {
		t.Fatalf("names = %v", names)
	}
	if names[0] != "entrypoint.cli" || names[1] != "test.unit" {
		t.Fatalf("names = %v", names)
	}
}

func TestStageProposalValidate(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*StageProposal)
		wantErr string
	}{
		{name: "valid", mutate: func(*StageProposal) {}},
		{name: "missing stage", mutate: func(p *StageProposal) { p.Stage = "" }, wantErr: "stage is required"},
		{name: "missing option", mutate: func(p *StageProposal) { p.Option = "" }, wantErr: "option is required"},
		{name: "missing label", mutate: func(p *StageProposal) { p.Label = "" }, wantErr: "label is required"},
		{
			name:    "missing evidence",
			mutate:  func(p *StageProposal) { p.Evidence = nil },
			wantErr: "must carry its evidence",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &StageProposal{
				Stage:    StageSystemNature,
				Option:   "D",
				Label:    "CLI tool / developer utility.",
				Evidence: []string{"go.mod: github.com/spf13/cobra v1.10.1"},
			}
			tc.mutate(p)
			err := p.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q, got %v", tc.wantErr, err)
			}
		})
	}
}
