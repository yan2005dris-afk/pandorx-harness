package project

import (
	"context"
	"strings"
	"testing"
)

// stubReader returns a fixed profile.
type profileStubReader struct {
	stages []Decision
	state  *ProjectState
	err    error
}

func (s profileStubReader) ListStages(_ context.Context) ([]Decision, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.stages, nil
}

func (s profileStubReader) GetState(_ context.Context) (*ProjectState, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.state, nil
}

func decision(stage Stage, title string, source Provenance, evidence ...string) Decision {
	return Decision{
		ID:       "stage:01",
		Category: CategoryDecision,
		Stage:    stage,
		Title:    title,
		Source:   source,
		Evidence: evidence,
	}
}

func TestAgentContextTellsTheAgentTheseAreInvariants(t *testing.T) {
	service := NewProfileService(profileStubReader{stages: []Decision{
		decision(StageSystemNature, "Full-stack application", ProvenanceConfirmed, "go.mod: wails"),
	}})
	text, err := service.AgentContext(context.Background())
	if err != nil {
		t.Fatalf("AgentContext: %v", err)
	}
	if !strings.Contains(text, "invariants") {
		t.Fatalf("the context does not say what the decisions are:\n%s", text)
	}
	if !strings.Contains(text, "Full-stack application") {
		t.Fatalf("the context does not carry the answer:\n%s", text)
	}
	if !strings.Contains(text, "Confirmed by the human") {
		t.Fatalf("the context does not carry the provenance:\n%s", text)
	}
	if !strings.Contains(text, "go.mod: wails") {
		t.Fatalf("the context does not carry the evidence:\n%s", text)
	}
}

func TestAgentContextDistinguishesTheProvenances(t *testing.T) {
	service := NewProfileService(profileStubReader{stages: []Decision{
		decision(StageScopeMVP, "Internal tool", ProvenanceUser),
		decision(StageDataArchitecture, "Relational", ProvenanceDerived, "go.mod: gorm"),
	}})
	text, err := service.AgentContext(context.Background())
	if err != nil {
		t.Fatalf("AgentContext: %v", err)
	}
	if !strings.Contains(text, "Stated by the human") {
		t.Fatalf("the context does not mark the stated decision:\n%s", text)
	}
	if !strings.Contains(text, "Read from the repository") {
		t.Fatalf("the context does not mark the derived decision:\n%s", text)
	}
}

func TestAgentContextIsEmptyWithoutAProfile(t *testing.T) {
	service := NewProfileService(profileStubReader{})
	text, err := service.AgentContext(context.Background())
	if err != nil {
		t.Fatalf("AgentContext: %v", err)
	}
	if text != "" {
		t.Fatalf("expected an empty context, got:\n%s", text)
	}
}

func TestAgentContextReportsTheUnresolvedStages(t *testing.T) {
	service := NewProfileService(profileStubReader{stages: []Decision{
		decision(StageSystemNature, "Full-stack application", ProvenanceUser),
	}})
	text, err := service.AgentContext(context.Background())
	if err != nil {
		t.Fatalf("AgentContext: %v", err)
	}
	if !strings.Contains(text, "still unresolved") {
		t.Fatalf("the context does not report the open stages:\n%s", text)
	}
	if !strings.Contains(text, string(StageObservability)) {
		t.Fatalf("the context does not name the open stages:\n%s", text)
	}
}

func TestMemoriesRendersTheDecisions(t *testing.T) {
	service := NewProfileService(profileStubReader{
		stages: []Decision{
			decision(StageSystemNature, "Full-stack application", ProvenanceConfirmed, "go.mod: wails"),
		},
		state: &ProjectState{Phase: "implementation", Summary: "the login flow is half done"},
	})
	text, err := service.Memories(context.Background())
	if err != nil {
		t.Fatalf("Memories: %v", err)
	}
	if !strings.Contains(text, "# Project memory") {
		t.Fatalf("the mirror has no title:\n%s", text)
	}
	if !strings.Contains(text, "Full-stack application") {
		t.Fatalf("the mirror does not carry the decision:\n%s", text)
	}
	if !strings.Contains(text, "the login flow is half done") {
		t.Fatalf("the mirror does not carry the state:\n%s", text)
	}
}

func TestMemoriesSaysWhenNothingIsResolved(t *testing.T) {
	service := NewProfileService(profileStubReader{})
	text, err := service.Memories(context.Background())
	if err != nil {
		t.Fatalf("Memories: %v", err)
	}
	if !strings.Contains(text, "No decision has been resolved yet") {
		t.Fatalf("the mirror does not say it is empty:\n%s", text)
	}
}

func TestAgentContextPropagatesTheReaderError(t *testing.T) {
	service := NewProfileService(profileStubReader{err: context.DeadlineExceeded})
	if _, err := service.AgentContext(context.Background()); err == nil {
		t.Fatal("expected the reader error to propagate")
	}
}

func TestAgentContextRequiresAReader(t *testing.T) {
	service := NewProfileService(nil)
	if _, err := service.AgentContext(context.Background()); err == nil {
		t.Fatal("expected a missing reader to be rejected")
	}
}

// TestAgentContextRendersGuardrailsIntactAndPreservesCount covers S3 and S4
// for the AGENTS.md profile mirror: a guardrail containing commas is rendered
// as a single bullet without splitting, and the number of guardrail bullets
// matches the number of registered guardrails.
func TestAgentContextRendersGuardrailsIntactAndPreservesCount(t *testing.T) {
	tests := []struct {
		name               string
		guardrails         []string
		wantBullets        []string
		forbiddenFragments []string
	}{
		{
			name: "S3: single guardrail with comma renders as one intact bullet",
			guardrails: []string{
				"primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
			wantBullets: []string{
				"- primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
			forbiddenFragments: []string{
				"\n- y después",
				"\n-  y después",
			},
		},
		{
			name: "S4: multiple guardrails with commas render one bullet per guardrail",
			guardrails: []string{
				"primero se mide con métricas de latencia y tasa de error, y después se decide",
				"nunca exponer la base de datos directamente, ni siquiera en lecturas internas",
				"toda migración debe ser reversible, probada en local y documentada",
			},
			wantBullets: []string{
				"- primero se mide con métricas de latencia y tasa de error, y después se decide",
				"- nunca exponer la base de datos directamente, ni siquiera en lecturas internas",
				"- toda migración debe ser reversible, probada en local y documentada",
			},
			forbiddenFragments: []string{
				"\n- y después",
				"\n-  y después",
				"\n- ni siquiera",
				"\n-  ni siquiera",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := decision(StageScopeMVP, "MVP acotado", ProvenanceUser)
			d.Guardrails = tt.guardrails

			service := NewProfileService(profileStubReader{stages: []Decision{d}})
			text, err := service.AgentContext(context.Background())
			if err != nil {
				t.Fatalf("AgentContext: %v", err)
			}

			for _, want := range tt.wantBullets {
				if !strings.Contains(text, want) {
					t.Errorf("expected bullet %q in AgentContext:\n%s", want, text)
				}
			}
			for _, forbidden := range tt.forbiddenFragments {
				if strings.Contains(text, forbidden) {
					t.Errorf("unexpected split bullet %q in AgentContext:\n%s", forbidden, text)
				}
			}

			gotCount := countGuardrailBulletsInAgentContext(text)
			if gotCount != len(tt.guardrails) {
				t.Errorf("guardrail bullet count = %d, want %d\ncontext:\n%s",
					gotCount, len(tt.guardrails), text)
			}
		})
	}
}

// countGuardrailBulletsInAgentContext counts the "- " bullets immediately
// following the "Guardrails para la IA (restricciones vinculantes):" header.
func countGuardrailBulletsInAgentContext(text string) int {
	const header = "Guardrails para la IA (restricciones vinculantes):"
	idx := strings.Index(text, header)
	if idx < 0 {
		return 0
	}
	rest := text[idx+len(header):]
	lines := strings.Split(rest, "\n")
	count := 0
	for _, line := range lines {
		if line == "" {
			if count > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "- ") {
			count++
		} else {
			break
		}
	}
	return count
}
