package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestSkillLearnIndexesLocalSkillAndRecordsMemory(t *testing.T) {
	globalHome(t)
	workspace := t.TempDir()
	t.Chdir(workspace)
	input := filepath.Join(t.TempDir(), "learning.json")
	run := func(in learnedSkillInput, args ...string) (string, error) {
		t.Helper()
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(input, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return executeCapability(t, append([]string{"capability", "skill", "learn", "--workspace", workspace, "--from-json", input}, args...)...)
	}
	in := learnedSkillInput{
		ID: "queue-check", Version: "1.0.0", Description: "Verify worker queues",
		Procedure: "Run the queue regression twice and compare the resulting job IDs.",
		Rationale: "One retry previously duplicated jobs.", Evidence: "The queue regression passed twice with the same job ID.",
		SourceURL: "docs/queue.md",
	}
	for range 2 {
		out, err := run(in)
		if err != nil {
			t.Fatalf("learn: %v\n%s", err, out)
		}
		var result struct{ Skill governance.Skill }
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile(result.Skill.Path)
		if err != nil || !strings.Contains(string(body), in.Procedure) {
			t.Fatalf("skill body: %v\n%s", err, body)
		}
	}
	out, err := executeCapability(t, "memory", "search", "queue-check", "--workspace", workspace, "--json")
	if err != nil || !strings.Contains(out, "queue-check") {
		t.Fatalf("search memory: %v\n%s", err, out)
	}
	in.Procedure += " Inspect the job group too."
	if _, err := run(in); err == nil {
		t.Fatal("an existing version was overwritten")
	}
	in.Version, in.Replace = "1.1.0", "1.0.0"
	if out, err := run(in); err != nil {
		t.Fatalf("replace: %v\n%s", err, out)
	}
	in.ID, in.Description, in.Draft, in.Evidence = "queue-draft", "Alternative queue approach", true, ""
	if out, err := run(in); err != nil {
		t.Fatalf("record draft: %v\n%s", err, out)
	}
	if out, err := executeCapability(t, "capability", "skill", "list"); err != nil || strings.Contains(out, "queue-draft") || !strings.Contains(out, "1.1.0") {
		t.Fatalf("verify local catalog: %v\n%s", err, out)
	}
	if _, err := run(in, "--global"); err == nil {
		t.Fatal("skill learn accepted global publication")
	}
}
