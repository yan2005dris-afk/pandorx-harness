package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func TestNativeFallbackHostHandoff(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)
	t.Setenv("HOME", t.TempDir())
	t.Setenv(run_flow.DelegatedRoleEnv, "")
	t.Setenv("PANDORX_DB", filepath.Join(workspace, "project.db"))
	t.Setenv("CODEX_THREAD_ID", "host-session")
	run := func(args []string, input any) (orchestration.NativeFallbackRecord, error) {
		t.Helper()
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		cmd := newDelegationCmd()
		output := new(bytes.Buffer)
		cmd.SetArgs(args)
		cmd.SetIn(bytes.NewReader(payload))
		cmd.SetOut(output)
		cmd.SetErr(output)
		err = cmd.Execute()
		var record orchestration.NativeFallbackRecord
		if err == nil && args[0] == "native-fallback" {
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
		}
		return record, err
	}

	begin := func(req orchestration.NativeFallbackRequest) (orchestration.NativeFallbackRecord, error) {
		return run([]string{"native-fallback", "begin"}, req)
	}
	req := orchestration.NativeFallbackRequest{
		Unit: "unit-1", Runtime: "codex", Capability: "spawn_agent",
		Cause: orchestration.NativeCauseUnavailable, Authorized: true,
		Task: "Inspect docs and report one result", Acceptance: []string{"return a file reference"},
	}
	if _, err := begin(req); err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("expected policy denial, got %v", err)
	}
	if _, err := run([]string{"allow", "--global", "--reason", "fixture"}, nil); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		change func(*orchestration.NativeFallbackRequest)
	}{
		{"unsupported host", func(r *orchestration.NativeFallbackRequest) { r.Runtime = "unknown" }},
		{"uncertain remote execution", func(r *orchestration.NativeFallbackRequest) { r.Cause = "timeout" }},
		{"MCP available", func(r *orchestration.NativeFallbackRequest) { r.Cause = "" }},
		{"child cannot start fallback", func(r *orchestration.NativeFallbackRequest) { r.Depth = 1 }},
		{"human approval missing", func(r *orchestration.NativeFallbackRequest) { r.Authorized = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := req
			tc.change(&input)
			if _, err := begin(input); err == nil {
				t.Fatal("unexpected reservation")
			}
		})
	}

	record, err := begin(req)
	if err != nil || record.State != orchestration.NativeReserved {
		t.Fatalf("reserve: %+v, %v", record, err)
	}
	second := req
	second.Unit = "unit-2"
	if _, err := begin(second); err == nil {
		t.Fatal("parallel fallback must be denied")
	}
	finish := func(state, agentID string) orchestration.NativeFallbackRecord {
		t.Helper()
		out, err := run([]string{"native-fallback", "finish"}, map[string]any{
			"id": record.ID, "state": state, "agent_id": agentID, "evidence": []string{"fixture output"},
		})
		if err != nil || out.State != state {
			t.Fatalf("finish: %+v, %v", out, err)
		}
		return out
	}
	finish(orchestration.NativeIndeterminate, "")
	if _, err := begin(second); err == nil {
		t.Fatal("an uncertain outcome must retain the active reservation")
	}
	finish(orchestration.NativeFailed, "fixture-agent")
	if _, err := begin(req); err == nil {
		t.Fatal("a failed fallback still consumes the attempt")
	}
	record, err = begin(second)
	if err != nil {
		t.Fatalf("next unit still blocked: %v", err)
	}
	out := finish(orchestration.NativeAwaitingReview, "fixture-agent")
	if out.AgentID != "fixture-agent" || len(out.Evidence) != 1 {
		t.Fatalf("missing host evidence: %+v", out)
	}
}

func TestNativeFallbackBeginRejectsDelegatedAgentBeforeOpeningDatabase(t *testing.T) {
	workspace := t.TempDir()
	t.Chdir(workspace)
	t.Setenv("HOME", t.TempDir())
	dbPath := filepath.Join(workspace, "project.db")
	t.Setenv("PANDORX_DB", dbPath)
	t.Setenv("CODEX_THREAD_ID", "host-session")
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "test fixture"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(run_flow.DelegatedRoleEnv, "implementer")
	payload, err := json.Marshal(orchestration.NativeFallbackRequest{
		Unit: "unit-1", Runtime: "codex", Capability: "spawn_agent",
		Cause: orchestration.NativeCauseUnavailable, Authorized: true, Depth: 0,
		Task: "Inspect docs and report one result", Acceptance: []string{"return a file reference"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := newDelegationCmd()
	output := new(bytes.Buffer)
	cmd.SetArgs([]string{"native-fallback", "begin"})
	cmd.SetIn(bytes.NewReader(payload))
	cmd.SetOut(output)
	cmd.SetErr(output)
	err = cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), `delegated role "implementer" cannot run this command`) {
		t.Fatalf("expected delegated-role rejection, got %v\n%s", err, output)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("rejected fallback opened the workspace database: stat error = %v", err)
	}
}
