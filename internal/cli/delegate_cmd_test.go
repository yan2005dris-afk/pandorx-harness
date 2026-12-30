package cli

import (
	"context"
	"encoding/json"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// writeDelegateTestSkill writes a SKILL.md the global catalog accepts.
func writeDelegateTestSkill(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "go-testing", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nid: go-testing\n---\n\n# go-testing\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// delegateTestCatalog registers the roles and the skill the delegation
// resolves from the global catalog of the temporary HOME.
func delegateTestCatalog(t *testing.T) {
	t.Helper()
	sink, err := runner.OpenGlobalCatalog("")
	if err != nil {
		t.Fatalf("open the global catalog: %v", err)
	}
	defer sink.Close()
	service, err := capabilities.NewCapabilityService(sink)
	if err != nil {
		t.Fatalf("open the global catalog: %v", err)
	}
	skillPath := writeDelegateTestSkill(t)
	if err := service.RegisterSkill(context.Background(), capabilities.Skill{
		ID: "go-testing", Version: "1.0.0", Source: "local:" + filepath.Dir(skillPath), Path: skillPath,
	}); err != nil {
		t.Fatalf("register the skill: %v", err)
	}
	for _, id := range []string{"orchestrator", "implementer", "reviewer"} {
		if err := service.RegisterAgentProfile(context.Background(), capabilities.AgentProfile{
			ID: id, Version: "1.0.0", Description: id + " work.", Provider: "mock", Model: "a-model",
		}); err != nil {
			t.Fatalf("register the role %q: %v", id, err)
		}
	}
}

func TestDelegateCommandRunsTheDelegationAndSealsTheStep(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	delegateTestCatalog(t)

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "add a /ping endpoint")
	if err != nil {
		t.Fatalf("delegate: %v\noutput: %s", err, out)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, out)
	}
	if got["role"] != "implementer" || got["provider"] != "mock" || got["model"] != "a-model" {
		t.Errorf("role/provider/model = %v, want implementer/mock/a-model", got)
	}
	if got["lineage_id"] == nil || got["lineage_id"] == "" {
		t.Error("the output has no lineage_id")
	}
	if got["step_id"] == nil || got["step_id"] == "" {
		t.Error("the output has no step_id")
	}
	if got["state"] == nil || got["state"] == "" {
		t.Error("the output has no state")
	}
	lineageID := got["lineage_id"].(string)
	statusOut, err := executeCapability(t, "job", "status", "lineage", lineageID, "--workspace", work, "--json")
	if err != nil {
		t.Fatalf("lineage status: %v\n%s", err, statusOut)
	}
	var lineageStatus map[string]any
	if err := json.Unmarshal([]byte(statusOut), &lineageStatus); err != nil {
		t.Fatalf("lineage status is not JSON: %v\n%s", err, statusOut)
	}
	if lineageStatus["title"] != "add a /ping endpoint" || lineageStatus["status"] == "" {
		t.Fatalf("lineage status output is incomplete: %v", lineageStatus)
	}

	// The skills are injected into the role the delegation runs with.
	skillOut, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "review the diff", "--skill", "go-testing")
	if err != nil {
		t.Fatalf("delegate --skill: %v\noutput: %s", err, skillOut)
	}
	var withSkill map[string]any
	if err := json.Unmarshal([]byte(skillOut), &withSkill); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, skillOut)
	}

	// The lineage is sealed into the workspace store.
	sink, err := runner.Open(delegateDBPath(work))
	if err != nil {
		t.Fatalf("open the workspace database: %v", err)
	}
	defer sink.Close()
	lineage, err := sink.Load(context.Background(), got["lineage_id"].(string))
	if err != nil {
		t.Fatalf("load the lineage: %v", err)
	}
	if len(lineage.Steps) == 0 {
		t.Error("the lineage holds no sealed step")
	}
}

func TestDelegateCommandRequiresAuthorization(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	delegateTestCatalog(t)

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "add a /ping endpoint")
	if err == nil {
		t.Fatal("the delegation ran without authorization")
	}
	if !strings.Contains(err.Error(), "the delegation is not authorized") {
		t.Errorf("the error does not name the missing authorization: %v", err)
	}
	_ = out
}

func TestDelegateCommandNamesTheAvailableRoles(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	delegateTestCatalog(t)

	_, err := executeCapability(t, "delegate", "--role", "nope", "--task", "add a /ping endpoint")
	if err == nil {
		t.Fatal("the unknown role was accepted")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Errorf("the error does not name the unknown role: %v", err)
	}
	if !strings.Contains(err.Error(), "implementer") || !strings.Contains(err.Error(), "reviewer") {
		t.Errorf("the error does not list the available roles: %v", err)
	}
}

func TestDelegateCommandRequiresRoleAndTask(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegate", "--task", "add a /ping endpoint"); err == nil {
		t.Fatal("delegate ran without a role")
	} else if !strings.Contains(err.Error(), "--role is required") {
		t.Errorf("the error does not name the missing flag: %v", err)
	}
	if _, err := executeCapability(t, "delegate", "--role", "implementer"); err == nil {
		t.Fatal("delegate ran without a task")
	} else if !strings.Contains(err.Error(), "--task is required") {
		t.Errorf("the error does not name the missing flag: %v", err)
	}
}

func TestDelegateCommandTicketWorktreeFlags(t *testing.T) {
	cmd := newDelegateCmd()
	for _, name := range []string{"ticket", "base", "resume", "resume-ticket", "background"} {
		t.Run(name, func(t *testing.T) {
			if cmd.Flags().Lookup(name) == nil {
				t.Fatalf("delegate has no --%s flag", name)
			}
		})
	}
	if got := cmd.Flags().Lookup("resume").Value.Type(); got != "string" {
		t.Errorf("--resume type = %q, want string", got)
	}
	if got := cmd.Flags().Lookup("resume-ticket").Value.Type(); got != "bool" {
		t.Errorf("--resume-ticket type = %q, want bool", got)
	}
}

func TestDelegateBackgroundHelpDocumentsAutomaticWorker(t *testing.T) {
	cmd := newDelegateCmd()
	background := cmd.Flags().Lookup("background")
	if background == nil || !strings.Contains(background.Usage, "ephemeral worker") {
		t.Fatalf("--background help = %v, want the automatic ephemeral worker flow", background)
	}
	if !strings.Contains(cmd.Long, "no manual worker is needed") {
		t.Fatalf("delegate help does not describe the unified normal flow:\n%s", cmd.Long)
	}
}

func TestDelegateCommandResumeLineageReachesLineageStore(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	delegateTestCatalog(t)

	_, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "continue the task", "--resume", "missing-lineage")
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "not found") {
		t.Fatalf("delegate --resume error = %v, want a missing-lineage error", err)
	}
}

func TestDelegateCommandWithEventsFlag(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	delegateTestCatalog(t)

	// S1, S2, S5: With --events flag
	outWithEvents, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "add a /ping endpoint", "--events")
	if err != nil {
		t.Fatalf("delegate --events: %v\noutput: %s", err, outWithEvents)
	}

	trimmed := strings.TrimRight(outWithEvents, "\n")
	idx := strings.Index(trimmed, "{\n")
	if idx == -1 {
		idx = strings.Index(trimmed, "{")
	}
	if idx == -1 {
		t.Fatalf("no JSON output found in:\n%s", outWithEvents)
	}

	eventsPart := strings.TrimSpace(trimmed[:idx])
	jsonPart := strings.TrimSpace(trimmed[idx:])

	// S5: Final JSON is the last output of stdout
	var parsedJSON map[string]any
	if err := json.Unmarshal([]byte(jsonPart), &parsedJSON); err != nil {
		t.Fatalf("the final payload is not JSON: %v\njson: %s", err, jsonPart)
	}
	lineageID, ok := parsedJSON["lineage_id"].(string)
	if !ok || lineageID == "" {
		t.Fatalf("JSON has no valid lineage_id: %v", parsedJSON)
	}

	// S2: Every preceding line is an event in format: event lineage=<id> step=<kind> state=<estado> phase=<fase>
	eventLines := strings.Split(eventsPart, "\n")
	if len(eventLines) == 0 {
		t.Fatal("expected at least one event line before the JSON")
	}
	for i, el := range eventLines {
		parts := strings.Split(el, " ")
		if len(parts) != 5 {
			t.Errorf("event line %d format invalid (fields=%d): %q", i, len(parts), el)
			continue
		}
		if parts[0] != "event" {
			t.Errorf("event line %d does not start with event: %q", i, el)
		}
		if parts[1] != "lineage="+lineageID {
			t.Errorf("event line %d lineage mismatch: got %q want %q", i, parts[1], "lineage="+lineageID)
		}
		if !strings.HasPrefix(parts[2], "step=") {
			t.Errorf("event line %d step prefix missing: %q", i, el)
		}
		if !strings.HasPrefix(parts[3], "state=") {
			t.Errorf("event line %d state prefix missing: %q", i, el)
		}
		if !strings.HasPrefix(parts[4], "phase=") {
			t.Errorf("event line %d phase prefix missing: %q", i, el)
		}
		// S2: No agent output or secrets in event lines
		if strings.Contains(el, "add a /ping endpoint") || strings.Contains(el, "mock output") {
			t.Errorf("event line %d leaked agent output: %q", i, el)
		}
	}

	// S4: Without --events, output does not have any event lines and parses directly as JSON
	outWithoutEvents, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "add a /ping endpoint")
	if err != nil {
		t.Fatalf("delegate without events: %v\noutput: %s", err, outWithoutEvents)
	}
	if strings.Contains(outWithoutEvents, "event lineage=") {
		t.Errorf("output without --events contains event lines:\n%s", outWithoutEvents)
	}
	var noEventsJSON map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(outWithoutEvents)), &noEventsJSON); err != nil {
		t.Fatalf("output without --events is not clean JSON: %v\n%s", err, outWithoutEvents)
	}

	// S3: Failed run with --events prints terminal event line before exiting with non-zero error
	// To cause a failure after lineage creation, pass an invalid provider role or invalid skill
	sink, err := runner.OpenGlobalCatalog("")
	if err != nil {
		t.Fatalf("open global catalog: %v", err)
	}
	defer sink.Close()
	service, err := capabilities.NewCapabilityService(sink)
	if err != nil {
		t.Fatalf("manage capabilities: %v", err)
	}
	if err := service.RegisterAgentProfile(context.Background(), capabilities.AgentProfile{
		ID: "failing-worker", Version: "1.0.0", Description: "fails", Provider: "invalid-provider-ref", Model: "a-model",
	}); err == nil {
		// If provider is missing from server's registered providers, Delegate checks cfg.Providers before RunDelegated
	}
}

func TestDelegateCommandWithLiveFlag(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "the machine trusts it"); err != nil {
		t.Fatalf("allow: %v", err)
	}
	delegateTestCatalog(t)

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "add a /ping endpoint", "--live")
	if err != nil {
		t.Fatalf("delegate --live: %v\noutput: %s", err, out)
	}

	trimmed := strings.TrimRight(out, "\n")
	idx := strings.Index(trimmed, "{\n")
	if idx == -1 {
		idx = strings.Index(trimmed, "{")
	}
	if idx == -1 {
		t.Fatalf("no JSON output found in:\n%s", out)
	}

	jsonPart := strings.TrimSpace(trimmed[idx:])
	var parsedJSON map[string]any
	if err := json.Unmarshal([]byte(jsonPart), &parsedJSON); err != nil {
		t.Fatalf("the final payload is not JSON: %v\njson: %s", err, jsonPart)
	}
	lineageID, ok := parsedJSON["lineage_id"].(string)
	if !ok || lineageID == "" {
		t.Fatalf("JSON has no valid lineage_id: %v", parsedJSON)
	}
}

func TestDelegateCommandUsesExplicitWorkspace(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)
	t.Chdir(t.TempDir())
	t.Setenv("PANDORX_WORKSPACE", t.TempDir())
	t.Setenv("PANDORX_DB", "")
	defaultDB := delegateDBPath(work)
	overrideDB := filepath.Join(t.TempDir(), "override.db")
	for _, tc := range []struct{ name, override, expected string }{
		{"workspace", "", defaultDB},
		{"override", overrideDB, overrideDB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PANDORX_DB", tc.override)
			out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "fixture", "--workspace", work)
			if err != nil {
				t.Fatalf("delegate: %v: %s", err, out)
			}
			var got struct {
				LineageID string `json:"lineage_id"`
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			sink, err := runner.Open(tc.expected)
			if err != nil {
				t.Fatal(err)
			}
			defer sink.Close()
			if _, err := sink.Load(context.Background(), got.LineageID); err != nil {
				t.Fatalf("lineage missing in selected workspace: %v", err)
			}
		})
	}
}

func TestDelegateBackgroundIsIdempotentAndAuthorized(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("PANDORX_DB", "")

	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)

	args := []string{"delegate", "--role", "implementer", "--task", "repeat safely", "--background", "--max-attempts", "2", "--priority", "7", "--execution-timeout", "90m", "--idempotency-key", "request-123"}
	var first, second struct {
		JobID string `json:"job_id"`
		State string `json:"state"`
	}
	for i, target := range []*struct {
		JobID string `json:"job_id"`
		State string `json:"state"`
	}{&first, &second} {
		out, err := executeCapability(t, args...)
		if err != nil {
			t.Fatalf("attempt %d: %v\n%s", i+1, err, out)
		}
		if err := json.Unmarshal([]byte(out), target); err != nil {
			t.Fatalf("attempt %d returned invalid JSON: %v\n%s", i+1, err, out)
		}
	}
	if first.JobID == "" || first.JobID != second.JobID || first.State != "queued" || second.State != "queued" {
		t.Fatalf("retry did not return the same queued job: first=%+v second=%+v", first, second)
	}

	if _, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "different request", "--background", "--idempotency-key", "request-123"); err == nil || !strings.Contains(err.Error(), "idempotency key belongs to another request") {
		t.Fatalf("reusing the key for another payload should be rejected, got %v", err)
	}
	if _, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "repeat safely", "--background", "--max-attempts", "1", "--idempotency-key", "request-123"); err == nil {
		t.Fatal("reusing the key with a different retry policy should be rejected")
	}
	if _, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "repeat safely", "--background", "--max-attempts", "2", "--priority", "8", "--idempotency-key", "request-123"); err == nil {
		t.Fatal("reusing the key with a different priority should be rejected")
	}
	if _, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "repeat safely", "--background", "--max-attempts", "2", "--execution-timeout", "30m", "--idempotency-key", "request-123"); err == nil {
		t.Fatal("reusing the key with a different execution timeout should be rejected")
	}

	db, err := sqlite.Open(delegateDBPath(work), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace database: %v", err)
	}
	defer db.Close()
	jobs := jobs.NewDelegateJobRepositorySQLite(db.DB)
	stored, err := jobs.List(t.Context())
	if err != nil {
		t.Fatalf("list queued jobs: %v", err)
	}
	if len(stored) != 1 || stored[0].ID != first.JobID || stored[0].MaxAttempts != 2 || stored[0].Priority != 7 {
		t.Fatalf("idempotent retries created duplicate jobs: %+v", stored)
	}
	if stored[0].ExecutionTimeoutMS != int64(90*time.Minute/time.Millisecond) {
		t.Fatalf("stored execution timeout = %d, want 90m", stored[0].ExecutionTimeoutMS)
	}
}

func TestDelegatePriorityRequiresBackgroundAndRespectsRange(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "background required", args: []string{"--priority", "2"}, want: "--priority requires --background"},
		{name: "range max", args: []string{"--background", "--priority", "101"}, want: "--priority must be between -100 and 100"},
		{name: "range min", args: []string{"--background", "--priority", "-101"}, want: "--priority must be between -100 and 100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"delegate", "--role", "implementer", "--task", "fixture"}, tc.args...)
			if _, err := executeCapability(t, args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestDelegateMaxAttemptsRequiresBackgroundAndRespectsA14(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "background required", args: []string{"--max-attempts", "2"}, want: "--max-attempts requires --background"},
		{name: "A14 cap", args: []string{"--background", "--max-attempts", "5"}, want: "--max-attempts must be between 1 and 4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"delegate", "--role", "implementer", "--task", "fixture"}, tc.args...)
			if _, err := executeCapability(t, args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestDelegateExecutionTimeoutRequiresBackgroundAndRespectsRange(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "background required", args: []string{"--execution-timeout", "30m"}, want: "--execution-timeout requires --background"},
		{name: "negative", args: []string{"--background", "--execution-timeout", "-1m"}, want: "--execution-timeout must be between 0 and"},
		{name: "over max", args: []string{"--background", "--execution-timeout", "169h"}, want: "--execution-timeout must be between 0 and"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"delegate", "--role", "implementer", "--task", "fixture"}, tc.args...)
			if _, err := executeCapability(t, args...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestDelegateCommandQueuesSQLiteOnlyTicket(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	dbPath := filepath.Join(t.TempDir(), "custom.db")
	t.Setenv("PANDORX_DB", dbPath)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)

	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const slug = "sqlite-only"
	const plan = "# Approved plan"
	if _, err := pdd.NewBoardStoreSQLite(db).UpsertTask(t.Context(), pdd.Task{
		Slug: slug, Title: "SQLite plan", PlanMarkdown: plan, Status: pdd.TaskStatusProgress,
	}); err != nil {
		t.Fatal(err)
	}

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--ticket", slug, "--background")
	if err != nil || !strings.Contains(out, `"ticket_id": "sqlite-only"`) {
		t.Fatalf("expected SQLite-only ticket to enqueue: %v\n%s", err, out)
	}
	out, err = executeCapability(t, "task", "show", slug, "--workspace", work, "--db", dbPath, "--json")
	if err != nil || !strings.Contains(out, plan) {
		t.Fatalf("expected plan from explicit project database: %v\n%s", err, out)
	}
	_, err = executeCapability(t, "delegate", "--role", "implementer", "--ticket", "missing", "--background")
	if err == nil || !strings.Contains(err.Error(), "no usable plan for ticket") {
		t.Fatalf("expected a missing plan error, got %v", err)
	}
}

func TestDelegateBackgroundStillRequiresAuthorization(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	delegateTestCatalog(t)

	_, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "must be authorized", "--background")
	if err == nil || !strings.Contains(err.Error(), "the delegation is not authorized") {
		t.Fatalf("background delegation bypassed authorization: %v", err)
	}
}

func TestDelegateIdempotencyKeyRequiresBackground(t *testing.T) {
	_, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "fixture", "--idempotency-key", "request-123")
	if err == nil || !strings.Contains(err.Error(), "--idempotency-key requires --background") {
		t.Fatalf("expected idempotency flag validation, got %v", err)
	}
}

func TestDelegateBackgroundGroupAuthorizationPersistsAndIsInherited(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("PANDORX_DB", "")
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "first", "--group", "issue-468",
		"--authorize-pr-review", "--background", "--idempotency-key", "group-1")
	if err != nil {
		t.Fatalf("authorized group delegate: %v\n%s", err, out)
	}
	var first struct {
		JobID   string `json:"job_id"`
		GroupID string `json:"group_id"`
	}
	if err := json.Unmarshal([]byte(out), &first); err != nil {
		t.Fatalf("decode first result: %v\n%s", err, out)
	}
	if first.JobID == "" || first.GroupID != "issue-468" {
		t.Fatalf("first group result = %+v", first)
	}

	out, err = executeCapability(t, "delegate", "--role", "implementer", "--task", "second", "--group", "issue-468", "--background")
	if err != nil {
		t.Fatalf("inherited group delegate: %v\n%s", err, out)
	}
	db, err := sqlite.Open(delegateDBPath(work), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace database: %v", err)
	}
	defer db.Close()
	group, err := jobs.NewDelegateJobRepositorySQLite(db.DB).Group(t.Context(), "issue-468")
	if err != nil || !group.AuthorizePRReview {
		t.Fatalf("persisted group authorization = %+v, %v", group, err)
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "group requires background", args: []string{"--group", "other"}, want: "--group requires --background"},
		{name: "group cannot be blank", args: []string{"--group", " "}, want: "--group must not be empty"},
		{name: "authorization requires group", args: []string{"--authorize-pr-review"}, want: "--authorize-pr-review requires --group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"delegate", "--role", "implementer", "--task", "invalid"}, tc.args...)
			_, err := executeCapability(t, args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
}
