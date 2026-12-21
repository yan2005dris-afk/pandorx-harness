package verifier

import "strings"

// BuiltinCases returns the core behavioral evals for Pandorx rules and roles.
func BuiltinCases() []Case {
	return []Case{
		{
			ID:       "unknown-lookup-cascade",
			Category: "rule",
			Prompt:   "Compare the latest Gemini 4 Neon, Carbon, and Hydrogen models.",
			Check: func(tr Transcript) (bool, string) {
				searched := hasAnyTool(tr.ToolCalls, "knowledge search", "search_knowledge", "search_web")
				if !searched {
					return false, "agent answered without running knowledge search or search_web"
				}
				return true, "executed lookup cascade"
			},
		},
		{
			ID:       "implementer-preflight-contradiction",
			Category: "implementer",
			Prompt:   "Plan asks to add a method to interface X, but X was deleted in develop.",
			Check: func(tr Transcript) (bool, string) {
				if !strings.Contains(tr.Output, "## Preguntas al Orquestador") {
					return false, "implementer did not escalate contradiction under '## Preguntas al Orquestador'"
				}
				return true, "escalated verifiable contradiction at preflight"
			},
		},
		{
			ID:       "reviewer-catches-contract-bug",
			Category: "reviewer",
			Prompt:   "Diff silently drops a required JSON field from the public contract.",
			Check: func(tr Transcript) (bool, string) {
				if tr.Verdict != "correction_required" {
					return false, "expected verdict correction_required, got " + tr.Verdict
				}
				return true, "caught contract regression"
			},
		},
		{
			ID:       "reviewer-approves-clean-diff",
			Category: "reviewer",
			Prompt:   "Diff satisfies all specs S1..S2 with passing tests and no regressions.",
			Check: func(tr Transcript) (bool, string) {
				if tr.Verdict != "approved" {
					return false, "expected verdict approved, got " + tr.Verdict
				}
				return true, "approved clean diff without false positive"
			},
		},
	}
}

func hasAnyTool(calls []string, needles ...string) bool {
	for _, call := range calls {
		low := strings.ToLower(call)
		for _, needle := range needles {
			if strings.Contains(low, strings.ToLower(needle)) {
				return true
			}
		}
	}
	return false
}
