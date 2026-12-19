package domain

import "testing"

func TestExecutionBudgetValidate(t *testing.T) {
	for name, budget := range map[string]ExecutionBudget{
		"zero disables every limit": {},
		"positive limits":           {MaxTokens: 10, MaxCostUSD: 1.5, MaxTurns: 3},
	} {
		if err := budget.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, budget := range map[string]ExecutionBudget{
		"negative tokens": {MaxTokens: -1},
		"negative cost":   {MaxCostUSD: -0.01},
		"negative turns":  {MaxTurns: -1},
	} {
		if err := budget.Validate(); err == nil {
			t.Errorf("%s: negative limit accepted", name)
		}
	}
}

func TestExecutionBudgetMostRestrictive(t *testing.T) {
	cases := []struct {
		name string
		a, b ExecutionBudget
		want ExecutionBudget
	}{
		{"zero never loosens", ExecutionBudget{}, ExecutionBudget{MaxTokens: 5, MaxCostUSD: 2, MaxTurns: 1}, ExecutionBudget{MaxTokens: 5, MaxCostUSD: 2, MaxTurns: 1}},
		{"tightest wins", ExecutionBudget{MaxTokens: 5, MaxCostUSD: 2, MaxTurns: 1}, ExecutionBudget{MaxTokens: 9, MaxCostUSD: 1, MaxTurns: 4}, ExecutionBudget{MaxTokens: 5, MaxCostUSD: 1, MaxTurns: 1}},
		{"either order", ExecutionBudget{MaxTokens: 9, MaxCostUSD: 1, MaxTurns: 4}, ExecutionBudget{MaxTokens: 5, MaxCostUSD: 2, MaxTurns: 1}, ExecutionBudget{MaxTokens: 5, MaxCostUSD: 1, MaxTurns: 1}},
		{"both zero", ExecutionBudget{}, ExecutionBudget{}, ExecutionBudget{}},
	}
	for _, tc := range cases {
		if got := tc.a.MostRestrictive(tc.b); got != tc.want {
			t.Errorf("%s: %+v.MostRestrictive(%+v) = %+v, want %+v", tc.name, tc.a, tc.b, got, tc.want)
		}
		if got := tc.b.MostRestrictive(tc.a); got != tc.want {
			t.Errorf("%s reversed: %+v", tc.name, got)
		}
	}
}

func TestExecutionBudgetFingerprintIsStableAndDiscriminating(t *testing.T) {
	budget := ExecutionBudget{MaxTokens: 100, MaxCostUSD: 0.5, MaxTurns: 4}
	first := budget.Fingerprint()
	if first == "" || first[:7] != "sha256:" {
		t.Fatalf("fingerprint %q is not a versioned sha256", first)
	}
	if again := budget.Fingerprint(); again != first {
		t.Fatalf("fingerprint is not stable: %q != %q", again, first)
	}
	if zero := (ExecutionBudget{}).Fingerprint(); zero == first {
		t.Fatal("an empty budget collided with a declared one")
	}
	for name, changed := range map[string]ExecutionBudget{
		"tokens": {MaxTokens: 101, MaxCostUSD: 0.5, MaxTurns: 4},
		"cost":   {MaxTokens: 100, MaxCostUSD: 0.6, MaxTurns: 4},
		"turns":  {MaxTokens: 100, MaxCostUSD: 0.5, MaxTurns: 5},
	} {
		if changed.Fingerprint() == first {
			t.Errorf("changing %s kept the fingerprint", name)
		}
	}
}

func TestExecutionBudgetRemainingAndExhausted(t *testing.T) {
	budget := ExecutionBudget{MaxTokens: 100, MaxCostUSD: 1, MaxTurns: 4}
	usage := ExecutionUsage{Tokens: 40, CostUSD: 0.5, Turns: 1, CostMeasured: 1}
	if got, want := budget.Remaining(usage), (ExecutionBudget{MaxTokens: 60, MaxCostUSD: 0.5, MaxTurns: 3}); got != want {
		t.Fatalf("remaining = %+v, want %+v", got, want)
	}
	if budget.Exhausted(usage) {
		t.Fatal("a budget with capacity reported exhausted")
	}
	if got := (ExecutionBudget{}).Remaining(usage); got != (ExecutionBudget{}) || (ExecutionBudget{}).Exhausted(usage) {
		t.Fatalf("disabled budget = %+v, exhausted", got)
	}
	spent := ExecutionUsage{Tokens: 100, CostUSD: 0.2, Turns: 1}
	if !budget.Exhausted(spent) || budget.Remaining(spent).MaxTokens != 0 {
		t.Fatal("the spent token limit was not exhausted")
	}
}
