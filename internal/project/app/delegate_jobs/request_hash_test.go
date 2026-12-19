package delegate_jobs

import (
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func TestRequestHashIsDeterministicAndDiscriminating(t *testing.T) {
	base := &project.DelegateJob{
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

	variants := map[string]func(*project.DelegateJob){
		"role":              func(j *project.DelegateJob) { j.Role = "reviewer" },
		"provider":          func(j *project.DelegateJob) { j.Provider = "gemini" },
		"model":             func(j *project.DelegateJob) { j.Model = "flash" },
		"task":              func(j *project.DelegateJob) { j.Task = "build feature B" },
		"phase":             func(j *project.DelegateJob) { j.Phase = "planning" },
		"ticket":            func(j *project.DelegateJob) { j.TicketID = "issue-2" },
		"group":             func(j *project.DelegateJob) { j.GroupID = "group-1" },
		"base branch":       func(j *project.DelegateJob) { j.BaseBranch = "main" },
		"resume":            func(j *project.DelegateJob) { j.Resume = true },
		"skills":            func(j *project.DelegateJob) { j.Skills = []string{"sqlite", "go"} },
		"review approval":   func(j *project.DelegateJob) { no := false; j.RequireReviewApproval = &no },
		"max attempts":      func(j *project.DelegateJob) { j.MaxAttempts = 2 },
		"priority":          func(j *project.DelegateJob) { j.Priority = 5 },
		"capabilities":      func(j *project.DelegateJob) { j.RequiredCapabilities = []string{"live_output"} },
		"budget lines":      func(j *project.DelegateJob) { j.BudgetLines = 42 },
		"execution timeout": func(j *project.DelegateJob) { j.ExecutionTimeoutMS = 90_000 },
		"max tokens":        func(j *project.DelegateJob) { j.MaxTokens = 12_000 },
		"max cost":          func(j *project.DelegateJob) { j.MaxCostUSD = 1.25 },
		"max turns":         func(j *project.DelegateJob) { j.MaxTurns = 9 },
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
		got, err := RequestHash(&project.DelegateJob{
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
