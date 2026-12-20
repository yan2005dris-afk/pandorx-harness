package project

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// stubReader returns a fixed inspection.
type inspectStubReader struct {
	inspection *Inspection
	err        error
}

func (s inspectStubReader) Read(_ context.Context, _ string) (*Inspection, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.inspection, nil
}

func inspectionWith(signals ...Signal) *Inspection {
	return &Inspection{
		Schema:  SchemaInspection,
		Root:    "/tmp/workspace",
		Signals: signals,
	}
}

func signal(name string) Signal {
	return Signal{Name: name, Evidence: name + " evidence"}
}

func TestProposeDerivesTheStagesFromTheEvidence(t *testing.T) {
	reader := inspectStubReader{inspection: inspectionWith(
		signal("entrypoint.cli"),
		signal("persistence.embedded"),
		signal("auth.session"),
		signal("test.unit"),
		signal("test.ci"),
		signal("deploy.container"),
		signal("observability.logging"),
	)}
	service := NewInspectService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}

	got := map[Stage]string{}
	for _, p := range proposals {
		got[p.Stage] = p.Option
		if len(p.Evidence) == 0 {
			t.Fatalf("proposal for %q carries no evidence", p.Stage)
		}
	}
	want := map[Stage]string{
		StageSystemNature:             "D",
		StageDataArchitecture:         "D",
		StageAuthSecurity:             "C",
		StageTestingStrategy:          "B",
		StageInfrastructureDeployment: "B",
		StageObservability:            "B",
	}
	for stage, option := range want {
		if got[stage] != option {
			t.Errorf("stage %q = %q, want %q", stage, got[stage], option)
		}
	}
}

func TestProposeReturnsTheStagesInWizardOrder(t *testing.T) {
	reader := inspectStubReader{inspection: inspectionWith(
		signal("observability.logging"),
		signal("entrypoint.cli"),
		signal("auth.session"),
	)}
	service := NewInspectService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if len(proposals) != 3 {
		t.Fatalf("got %d proposals: %+v", len(proposals), proposals)
	}
	want := []Stage{StageSystemNature, StageAuthSecurity, StageObservability}
	for i, stage := range want {
		if proposals[i].Stage != stage {
			t.Fatalf("proposals[%d].Stage = %q, want %q", i, proposals[i].Stage, stage)
		}
	}
}

func TestProposePrefersTheMoreSpecificSignal(t *testing.T) {
	cases := []struct {
		name    string
		signals []string
		want    string
	}{
		{
			name:    "a desktop application is not a command line tool",
			signals: []string{"entrypoint.cli", "entrypoint.desktop"},
			want:    "C",
		},
		{
			name:    "a frontend application is not a backend",
			signals: []string{"entrypoint.backend", "entrypoint.frontend"},
			want:    "C",
		},
		{
			name:    "a backend is not a command line tool",
			signals: []string{"entrypoint.backend", "entrypoint.cli"},
			want:    "B",
		},
		{
			name:    "a library is the last resort",
			signals: []string{"entrypoint.library", "entrypoint.cli"},
			want:    "D",
		},
		{
			name:    "a data pipeline outranks the rest",
			signals: []string{"entrypoint.cli", "entrypoint.data"},
			want:    "A",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signals := []Signal{}
			for _, name := range tc.signals {
				signals = append(signals, signal(name))
			}
			service := NewInspectService(inspectStubReader{inspection: inspectionWith(signals...)})
			proposals, err := service.Propose(context.Background(), "/tmp/workspace")
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}
			if len(proposals) == 0 {
				t.Fatal("expected a proposal")
			}
			if proposals[0].Option != tc.want {
				t.Fatalf("option = %q, want %q", proposals[0].Option, tc.want)
			}
		})
	}
}

func TestProposeNeverGuessesTheScopeOfTheProject(t *testing.T) {
	reader := inspectStubReader{inspection: inspectionWith(
		signal("deploy.kubernetes"),
		signal("deploy.container"),
		signal("test.ci"),
	)}
	service := NewInspectService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	for _, p := range proposals {
		if p.Stage == StageScopeMVP {
			t.Fatal("the scope of the project is a business fact, not a repository fact")
		}
	}
	if !containsStage(UnproposedStages(proposals), StageScopeMVP) {
		t.Fatal("expected the scope stage to stay open for the interview")
	}
}

func TestProposeLeavesAStageOpenWithoutEvidence(t *testing.T) {
	service := NewInspectService(inspectStubReader{inspection: inspectionWith(signal("entrypoint.cli"))})
	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("got %d proposals: %+v", len(proposals), proposals)
	}
	unproposed := UnproposedStages(proposals)
	if len(unproposed) != len(Stages)-1 {
		t.Fatalf("got %d unproposed stages: %v", len(unproposed), unproposed)
	}
	if containsStage(unproposed, StageSystemNature) {
		t.Fatal("the system nature stage was proposed")
	}
}

func TestTestingStrategyNeedsBothTestsAndCI(t *testing.T) {
	cases := []struct {
		name    string
		signals []string
		want    string
	}{
		{name: "end to end wins", signals: []string{"test.unit", "test.ci", "test.e2e"}, want: "C"},
		{name: "tests and CI", signals: []string{"test.unit", "test.ci"}, want: "B"},
		{name: "CI without tests is not enough", signals: []string{"test.ci", "test.none"}, want: "D"},
		{name: "tests without CI", signals: []string{"test.unit"}, want: "A"},
		{name: "no tests at all", signals: []string{"test.none"}, want: "D"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signals := []Signal{}
			for _, name := range tc.signals {
				signals = append(signals, signal(name))
			}
			service := NewInspectService(inspectStubReader{inspection: inspectionWith(signals...)})
			proposals, err := service.Propose(context.Background(), "/tmp/workspace")
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}
			found := ""
			for _, p := range proposals {
				if p.Stage == StageTestingStrategy {
					found = p.Option
				}
			}
			if found != tc.want {
				t.Fatalf("option = %q, want %q", found, tc.want)
			}
		})
	}
}

func TestProposeCarriesTheEvidenceOfBothSignals(t *testing.T) {
	reader := inspectStubReader{inspection: inspectionWith(
		Signal{Name: "test.unit", Evidence: "3 unit test file(s) found in the workspace"},
		Signal{Name: "test.ci", Evidence: ".github/workflows/ci.yml: CI pipeline definition"},
	)}
	service := NewInspectService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	for _, p := range proposals {
		if p.Stage != StageTestingStrategy {
			continue
		}
		if len(p.Evidence) != 2 {
			t.Fatalf("evidence = %v, want two lines", p.Evidence)
		}
		// The signal the rule matched on comes first; the signal the
		// rule also required comes second.
		if !strings.Contains(p.Evidence[0], "CI pipeline") || !strings.Contains(p.Evidence[1], "unit test file") {
			t.Fatalf("evidence = %v", p.Evidence)
		}
	}
}

func TestProposeRejectsAnInspectionWithoutEvidence(t *testing.T) {
	reader := inspectStubReader{inspection: &Inspection{
		Schema:  SchemaInspection,
		Root:    "/tmp/workspace",
		Signals: []Signal{{Name: "entrypoint.cli"}},
	}}
	service := NewInspectService(reader)
	if _, err := service.Propose(context.Background(), "/tmp/workspace"); err == nil {
		t.Fatal("expected a signal without evidence to be rejected")
	}
}

func TestInspectPropagatesTheReaderError(t *testing.T) {
	service := NewInspectService(inspectStubReader{err: errors.New("boom")})
	if _, err := service.Inspect(context.Background(), "/tmp/workspace"); err == nil {
		t.Fatal("expected the reader error to propagate")
	}
}

func TestInspectRequiresADirectory(t *testing.T) {
	service := NewInspectService(inspectStubReader{inspection: inspectionWith()})
	if _, err := service.Inspect(context.Background(), ""); err == nil {
		t.Fatal("expected an empty directory to be rejected")
	}
}

func containsStage(stages []Stage, target Stage) bool {
	for _, stage := range stages {
		if stage == target {
			return true
		}
	}
	return false
}
