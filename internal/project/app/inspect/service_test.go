package inspect

import (
	"context"
	"errors"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// stubReader returns a fixed inspection.
type stubReader struct {
	inspection *project.Inspection
	err        error
}

func (s stubReader) Read(_ context.Context, _ string) (*project.Inspection, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.inspection, nil
}

func inspectionWith(signals ...project.Signal) *project.Inspection {
	return &project.Inspection{
		Schema:  project.SchemaInspection,
		Root:    "/tmp/workspace",
		Signals: signals,
	}
}

func signal(name string) project.Signal {
	return project.Signal{Name: name, Evidence: name + " evidence"}
}

func TestProposeDerivesTheStagesFromTheEvidence(t *testing.T) {
	reader := stubReader{inspection: inspectionWith(
		signal("entrypoint.cli"),
		signal("persistence.embedded"),
		signal("auth.session"),
		signal("test.unit"),
		signal("test.ci"),
		signal("deploy.container"),
		signal("observability.logging"),
	)}
	service := NewService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}

	got := map[project.Stage]string{}
	for _, p := range proposals {
		got[p.Stage] = p.Option
		if len(p.Evidence) == 0 {
			t.Fatalf("proposal for %q carries no evidence", p.Stage)
		}
	}
	want := map[project.Stage]string{
		project.StageSystemNature:             "D",
		project.StageDataArchitecture:         "D",
		project.StageAuthSecurity:             "C",
		project.StageTestingStrategy:          "B",
		project.StageInfrastructureDeployment: "B",
		project.StageObservability:            "B",
	}
	for stage, option := range want {
		if got[stage] != option {
			t.Errorf("stage %q = %q, want %q", stage, got[stage], option)
		}
	}
}

func TestProposeReturnsTheStagesInWizardOrder(t *testing.T) {
	reader := stubReader{inspection: inspectionWith(
		signal("observability.logging"),
		signal("entrypoint.cli"),
		signal("auth.session"),
	)}
	service := NewService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if len(proposals) != 3 {
		t.Fatalf("got %d proposals: %+v", len(proposals), proposals)
	}
	want := []project.Stage{project.StageSystemNature, project.StageAuthSecurity, project.StageObservability}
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
			signals := []project.Signal{}
			for _, name := range tc.signals {
				signals = append(signals, signal(name))
			}
			service := NewService(stubReader{inspection: inspectionWith(signals...)})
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
	reader := stubReader{inspection: inspectionWith(
		signal("deploy.kubernetes"),
		signal("deploy.container"),
		signal("test.ci"),
	)}
	service := NewService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	for _, p := range proposals {
		if p.Stage == project.StageScopeMVP {
			t.Fatal("the scope of the project is a business fact, not a repository fact")
		}
	}
	if !containsStage(UnproposedStages(proposals), project.StageScopeMVP) {
		t.Fatal("expected the scope stage to stay open for the interview")
	}
}

func TestProposeLeavesAStageOpenWithoutEvidence(t *testing.T) {
	service := NewService(stubReader{inspection: inspectionWith(signal("entrypoint.cli"))})
	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("got %d proposals: %+v", len(proposals), proposals)
	}
	unproposed := UnproposedStages(proposals)
	if len(unproposed) != len(project.Stages)-1 {
		t.Fatalf("got %d unproposed stages: %v", len(unproposed), unproposed)
	}
	if containsStage(unproposed, project.StageSystemNature) {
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
			signals := []project.Signal{}
			for _, name := range tc.signals {
				signals = append(signals, signal(name))
			}
			service := NewService(stubReader{inspection: inspectionWith(signals...)})
			proposals, err := service.Propose(context.Background(), "/tmp/workspace")
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}
			found := ""
			for _, p := range proposals {
				if p.Stage == project.StageTestingStrategy {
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
	reader := stubReader{inspection: inspectionWith(
		project.Signal{Name: "test.unit", Evidence: "3 unit test file(s) found in the workspace"},
		project.Signal{Name: "test.ci", Evidence: ".github/workflows/ci.yml: CI pipeline definition"},
	)}
	service := NewService(reader)

	proposals, err := service.Propose(context.Background(), "/tmp/workspace")
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	for _, p := range proposals {
		if p.Stage != project.StageTestingStrategy {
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
	reader := stubReader{inspection: &project.Inspection{
		Schema:  project.SchemaInspection,
		Root:    "/tmp/workspace",
		Signals: []project.Signal{{Name: "entrypoint.cli"}},
	}}
	service := NewService(reader)
	if _, err := service.Propose(context.Background(), "/tmp/workspace"); err == nil {
		t.Fatal("expected a signal without evidence to be rejected")
	}
}

func TestInspectPropagatesTheReaderError(t *testing.T) {
	service := NewService(stubReader{err: errors.New("boom")})
	if _, err := service.Inspect(context.Background(), "/tmp/workspace"); err == nil {
		t.Fatal("expected the reader error to propagate")
	}
}

func TestInspectRequiresADirectory(t *testing.T) {
	service := NewService(stubReader{inspection: inspectionWith()})
	if _, err := service.Inspect(context.Background(), ""); err == nil {
		t.Fatal("expected an empty directory to be rejected")
	}
}

func containsStage(stages []project.Stage, target project.Stage) bool {
	for _, stage := range stages {
		if stage == target {
			return true
		}
	}
	return false
}
