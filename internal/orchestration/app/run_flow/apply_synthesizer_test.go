package run_flow

import (
	"context"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestSynthesizeApplyMD(t *testing.T) {
	planContent := `# Plan
## 3. Specs numeradas
- S1: Endpoint /ping
- S2: Healthcheck details
## 7. Archivos afectados
- internal/api/ping.go
`

	input := ApplySynthesisInput{
		Task:        "Add /ping endpoint",
		PlanContent: planContent,
		ModifiedFiles: []string{
			"internal/api/ping.go",
			"internal/api/ping_test.go",
		},
		TestRecords: []TestExecutionRecord{
			{
				Command:  "go test ./internal/api/...",
				Output:   "PASS\nok internal/api 0.05s",
				ExitCode: 0,
			},
		},
		RawImplementerOutput: "I implemented the ping handler and tests successfully.",
	}

	synthesized := SynthesizeApplyMD(input)

	missing := validateApplyMDSections(synthesized)
	if len(missing) > 0 {
		t.Fatalf("synthesized apply.md is missing required sections: %v", missing)
	}

	// Specs render as plain bullets; the implementer output does not mark
	// any spec as done, so neither S1 nor S2 gets a coverage marker.
	if !strings.Contains(synthesized, "- S1\n") || !strings.Contains(synthesized, "- S2\n") {
		t.Errorf("specs S1, S2 not rendered as plain bullets:\n%s", synthesized)
	}
	if strings.Contains(synthesized, "✅") {
		t.Errorf("no spec should be marked covered without a done marker:\n%s", synthesized)
	}

	if !strings.Contains(synthesized, "`internal/api/ping.go`") || !strings.Contains(synthesized, "`internal/api/ping_test.go`") {
		t.Errorf("modified files not found in output:\n%s", synthesized)
	}

	if !strings.Contains(synthesized, "go test ./internal/api/...") || !strings.Contains(synthesized, "PASS") {
		t.Errorf("test execution output not found in output:\n%s", synthesized)
	}

	// The real implementer output is preserved inside the synthesized doc.
	if !strings.Contains(synthesized, "I implemented the ping handler and tests successfully.") {
		t.Errorf("raw implementer output not preserved:\n%s", synthesized)
	}
}

func TestSynthesizeApplyMDNoTestRecords(t *testing.T) {
	planContent := `# Plan
## 3. Specs numeradas
- S1: Endpoint /ping
`
	input := ApplySynthesisInput{
		Task:                 "Add /ping endpoint",
		PlanContent:          planContent,
		ModifiedFiles:        []string{"internal/api/ping.go"},
		TestRecords:          nil,
		RawImplementerOutput: "implemented the handler.",
	}

	synthesized := SynthesizeApplyMD(input)

	// No fabricated test command.
	if strings.Contains(synthesized, "go test ./...") {
		t.Errorf("synthesized apply.md must not invent a test command:\n%s", synthesized)
	}
	if strings.Contains(synthesized, "sintetizado por Pandorx harness") {
		t.Errorf("synthesized apply.md must not claim fabricated verification:\n%s", synthesized)
	}
	if !strings.Contains(synthesized, "No verification was captured by the harness") {
		t.Errorf("expected 'no verification captured' line when no records:\n%s", synthesized)
	}
}

func TestSynthesizeApplyMDMarksOnlyDoneSpecs(t *testing.T) {
	planContent := `# Plan
## 3. Specs numeradas
- S1: Endpoint /ping
- S2: Healthcheck details
`
	input := ApplySynthesisInput{
		Task:          "Add /ping endpoint",
		PlanContent:   planContent,
		ModifiedFiles: []string{"internal/api/ping.go"},
		TestRecords:   nil,
		// Only S1 is explicitly marked as done in the implementer output.
		RawImplementerOutput: "## Specs cubiertas\n- S1 ✅\n- S2 pendiente\n\n## Archivos\n- internal/api/ping.go\n\n## Verificación\n- no tests\n",
	}

	synthesized := SynthesizeApplyMD(input)

	if !strings.Contains(synthesized, "- S1 ✅") {
		t.Errorf("expected S1 marked covered:\n%s", synthesized)
	}
	if strings.Contains(synthesized, "- S2 ✅") {
		t.Errorf("expected S2 NOT marked covered:\n%s", synthesized)
	}
}

func TestSpecIsCoveredWholeToken(t *testing.T) {
	// S1 marked as done must not cause S10 (which merely contains "S1" as a
	// prefix) to be marked covered.
	planContent := `# Plan
## 3. Specs numeradas
- S1: Endpoint /ping
- S10: A different spec
`
	input := ApplySynthesisInput{
		Task:                 "Add /ping endpoint",
		PlanContent:          planContent,
		ModifiedFiles:        []string{"internal/api/ping.go"},
		TestRecords:          nil,
		RawImplementerOutput: "## Specs cubiertas\n- S1 ✅\n\n## Archivos\n- internal/api/ping.go\n\n## Verificación\n- no tests\n",
	}

	synthesized := SynthesizeApplyMD(input)

	if !strings.Contains(synthesized, "- S1 ✅") {
		t.Errorf("expected S1 marked covered:\n%s", synthesized)
	}
	if strings.Contains(synthesized, "- S10 ✅") {
		t.Errorf("expected S10 NOT marked covered just because S1 is marked:\n%s", synthesized)
	}
	// S10 should render as a plain bullet without a marker.
	if !strings.Contains(synthesized, "- S10\n") {
		t.Errorf("expected S10 rendered as plain bullet:\n%s", synthesized)
	}
}

func TestApplyMDOrSynthesizeReportsGitError(t *testing.T) {
	// Workspace is not a git repo, so GitDiffFiles fails. The fallback must
	// still build the document and surface the git error instead of silently
	// swallowing it.
	resp := ProviderResponse{Output: "just some implementation text without sections"}
	out := applyMDOrSynthesize(context.Background(), RunFlowRequest{
		Task:         "task",
		WorkspaceDir: "/nonexistent-dir-that-is-not-a-git-repo",
	}, &orchestration.Lineage{}, resp)

	if !strings.Contains(out.Output, "## Harness fallback") {
		t.Errorf("expected harness fallback section: %s", out.Output)
	}
	if !strings.Contains(out.Output, "git status could not be read") {
		t.Errorf("expected git error stated in fallback section: %s", out.Output)
	}
	// Real implementer output preserved.
	if !strings.Contains(out.Output, "just some implementation text without sections") {
		t.Errorf("expected real implementer output preserved: %s", out.Output)
	}
}

func TestSynthesizeApplyMDPreservesVerificationEvidence(t *testing.T) {
	for _, test := range []struct {
		state  string
		result string
	}{
		{"passed", "exit 0, PASS"},
		{"failed", "exit 1, assertion mismatch"},
		{"not_run", "explicitly skipped"},
		{"inconclusive", "job failed before any steps, logs unavailable"},
		{"inconclusive", "job executed, result reported but logs unavailable"},
	} {
		t.Run(test.result, func(t *testing.T) {
			entry := "- S1 | required | CI gate | " + test.state + " | " + test.result + " | https://example.com/jobs/1"
			output := SynthesizeApplyMD(ApplySynthesisInput{
				RawImplementerOutput: "## Specs cubiertas\n- S1\n\n## Verificación:\n" + entry + "\n\n## Decisiones\nUnrelated text",
			})
			if !strings.Contains(output, entry) || strings.Contains(strings.Split(output, "## Decisiones")[0], "Unrelated text") {
				t.Fatalf("verification section was not preserved independently:\n%s", output)
			}
		})
	}
}
