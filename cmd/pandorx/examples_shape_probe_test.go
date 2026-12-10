package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// S4: the shipped example loads, declares the five native lenses, and
// teaches the finding shape the domain accepts.
func TestProbeTheShippedExampleTeachesAnAcceptedFinding(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "hybrid-flow", "plan.yaml"))
	if err != nil {
		t.Fatalf("read the example: %v", err)
	}
	spec, err := orchestration.ParseFlowSpec(raw)
	if err != nil {
		t.Fatalf("the example does not load: %v", err)
	}
	var reviewer *orchestration.StepSpec
	for i := range spec.Steps {
		if spec.Steps[i].Role == "reviewer" {
			reviewer = &spec.Steps[i]
		}
	}
	if reviewer == nil {
		t.Fatal("the example has no reviewer step")
	}
	if len(reviewer.Lenses) != 5 {
		t.Fatalf("the reviewer declares %d lenses (%v), want the five lenses", len(reviewer.Lenses), reviewer.Lenses)
	}
	// The example must declare every native lens of ADR 0024.
	for _, lens := range orchestration.NativeLenses() {
		found := false
		for _, declared := range reviewer.Lenses {
			if declared == string(lens) {
				found = true
			}
		}
		if !found {
			t.Errorf("the reviewer does not declare the lens %q", lens)
		}
	}
	// The severities the prompt offers must be the severities of the orchestration.
	for _, severity := range []string{"info", "minor", "major", "critical"} {
		if _, err := orchestration.ParseSeverity(severity); err != nil {
			t.Errorf("the prompt offers the invalid severity %q: %v", severity, err)
		}
	}
	// The shape the prompt teaches must be a shape the domain accepts.
	template := reviewer.PromptTemplate
	for _, lens := range orchestration.NativeLenses() {
		for _, severity := range []string{"info", "minor", "major", "critical"} {
			body := strings.NewReplacer(
				"{{lens}}", string(lens),
				"f_<16 hex chars>", "f_0123456789abcdef",
				"<path>:<line>", "internal/project/domain/worklog.go:42",
				"info|minor|major|critical", severity,
				"<one sentence>", "the work log entry loses its status",
			).Replace(template)
			start := strings.Index(body, "[")
			end := strings.LastIndex(body, "]")
			if start < 0 || end < start {
				t.Fatalf("the prompt has no JSON array: %q", body)
			}
			var findings []orchestration.Finding
			if err := json.Unmarshal([]byte(body[start:end+1]), &findings); err != nil {
				t.Fatalf("the shape the prompt teaches does not unmarshal: %v", err)
			}
			if len(findings) != 1 {
				t.Fatalf("the shape yields %d findings, want one", len(findings))
			}
			if err := findings[0].Validate(); err != nil {
				t.Errorf("the finding the prompt teaches is rejected: %v", err)
			}
		}
	}
}
