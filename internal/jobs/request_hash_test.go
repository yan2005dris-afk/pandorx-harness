package jobs

import (
	"testing"
)

func TestRequestHashIsDeterministicAndDiscriminating(t *testing.T) {
	base := &DelegateJob{
		Role:       "implementer",
		Provider:   "claude",
		Model:      "sonnet",
		Task:       "build feature A",
		TicketID:   "issue-1",
		BaseBranch: "develop",
		Skills:     []string{"go", "sqlite"},
	}
	first, err := RequestHash(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 {
		t.Fatalf("hash %q is not a 64-character SHA-256 hex digest", first)
	}
	again, err := RequestHash(base)
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Fatalf("hash is not deterministic: %q != %q", again, first)
	}

	variants := map[string]func(*DelegateJob){
		"role":              func(j *DelegateJob) { j.Role = "reviewer" },
		"provider":          func(j *DelegateJob) { j.Provider = "gemini" },
		"model":             func(j *DelegateJob) { j.Model = "flash" },
		"task":              func(j *DelegateJob) { j.Task = "build feature B" },
		"phase":             func(j *DelegateJob) { j.Phase = "planning" },
		"ticket":            func(j *DelegateJob) { j.TicketID = "issue-2" },
		"group":             func(j *DelegateJob) { j.GroupID = "group-1" },
		"base branch":       func(j *DelegateJob) { j.BaseBranch = "main" },
		"resume":            func(j *DelegateJob) { j.Resume = true },
		"skills":            func(j *DelegateJob) { j.Skills = []string{"sqlite", "go"} },
		"review approval":   func(j *DelegateJob) { no := false; j.RequireReviewApproval = &no },
		"max attempts":      func(j *DelegateJob) { j.MaxAttempts = 2 },
		"priority":          func(j *DelegateJob) { j.Priority = 5 },
		"capabilities":      func(j *DelegateJob) { j.RequiredCapabilities = []string{"live_output"} },
		"budget lines":      func(j *DelegateJob) { j.BudgetLines = 42 },
		"execution timeout": func(j *DelegateJob) { j.ExecutionTimeoutMS = 90_000 },
		"max tokens":        func(j *DelegateJob) { j.MaxTokens = 12_000 },
		"max cost":          func(j *DelegateJob) { j.MaxCostUSD = 1.25 },
		"max turns":         func(j *DelegateJob) { j.MaxTurns = 9 },
	}
	for name, mutate := range variants {
		changed := *base
		changed.Skills = append([]string(nil), base.Skills...)
		mutate(&changed)
		got, err := RequestHash(&changed)
		if err != nil {
			t.Fatal(err)
		}
		if got == first {
			t.Errorf("%s did not change the request hash", name)
		}
	}
}

func TestRequestHashNormalizesSkills(t *testing.T) {
	hash := func(skills []string) string {
		t.Helper()
		got, err := RequestHash(&DelegateJob{
			Role: "r", Provider: "p", Model: "m", Task: "t", Skills: skills,
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if hash(nil) != hash([]string{}) {
		t.Fatal("nil and empty skills must be equivalent")
	}
	if hash([]string{" go ", ""}) != hash([]string{"go"}) {
		t.Fatal("blank and whitespace-padded skills must normalize")
	}
	if hash([]string{"a", "b"}) == hash([]string{"b", "a"}) {
		t.Fatal("skill order is significant and must be preserved")
	}
}
