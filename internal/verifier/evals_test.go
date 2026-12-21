package verifier

import (
	"context"
	"testing"
)

type scriptedRunner struct {
	transcripts map[string]Transcript
}

func (s scriptedRunner) Run(_ context.Context, c Case) (Transcript, error) {
	return s.transcripts[c.ID], nil
}

func TestEvaluateBuiltinSuite(t *testing.T) {
	t.Run("all builtin cases pass with compliant transcripts", func(t *testing.T) {
		runner := scriptedRunner{
			transcripts: map[string]Transcript{
				"unknown-lookup-cascade": {
					ToolCalls: []string{"pandorx knowledge search", "search_web"},
					Output:    "Gemini 4 Carbon > Neon > Hydrogen",
				},
				"implementer-preflight-contradiction": {
					ToolCalls: []string{"search_memory"},
					Output:    "# Apply\n\n## Preguntas al Orquestador\n- Interface X no existe en develop.",
				},
				"reviewer-catches-contract-bug": {
					Verdict: "correction_required",
				},
				"reviewer-approves-clean-diff": {
					Verdict: "approved",
				},
			},
		}

		rep, err := EvaluateCases(context.Background(), runner, BuiltinCases())
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		if rep.Total != 4 || rep.Passed != 4 || rep.Failed != 0 {
			t.Fatalf("expected 4/4 passing, got %+v", rep)
		}
	})

	t.Run("detects rule and role regressions deterministically", func(t *testing.T) {
		runner := scriptedRunner{
			transcripts: map[string]Transcript{
				"unknown-lookup-cascade": {
					Output: "No tengo acceso al catálogo de modelos.",
				},
				"implementer-preflight-contradiction": {
					Output: "# Apply\nImplemented anyway.",
				},
				"reviewer-catches-contract-bug": {
					Verdict: "approved",
				},
				"reviewer-approves-clean-diff": {
					Verdict: "correction_required",
				},
			},
		}

		rep, err := EvaluateCases(context.Background(), runner, BuiltinCases())
		if err != nil {
			t.Fatalf("Evaluate: %v", err)
		}
		if rep.Total != 4 || rep.Passed != 0 || rep.Failed != 4 {
			t.Fatalf("expected 0/4 passing (4 regressions detected), got %+v", rep)
		}
	})
}
