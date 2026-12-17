package main

import (
	"strings"
	"testing"
	"time"

	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
)

func TestRenderUnifiedStatus(t *testing.T) {
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	written := now.Add(-12 * time.Second)
	out := renderTaskStatus(orchdelegation.TaskStatusOutput{
		JobID: "job-1", Status: "running", Role: "implementer", Provider: "junie", Model: "gpt-6-luna",
		ProgressPhase: "running", LastActivity: "▸ go test ./...", LastActivityAt: &written,
		Heartbeat: delegationHeartbeat(now.Add(10*time.Minute), true), LineageID: "lin_9", Review: "approved",
	}, now)
	for _, want := range []string{
		"job-1", "running", "implementer", "junie/gpt-6-luna",
		"vivo", "hace 12s", "▸ go test ./...", "lin_9", "approved",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("status misses %q:\n%s", want, out)
		}
	}
	if prefixed := renderTaskStatus(orchdelegation.TaskStatusOutput{JobID: "j", Status: "done", Role: "implementer",
		Provider: "junie", Model: "junie/junie-lite"}, now); !strings.Contains(prefixed, "implementer · junie/junie-lite)") {
		t.Fatalf("a model that names its provider must not repeat it:\n%s", prefixed)
	}
	dead := renderTaskStatus(orchdelegation.TaskStatusOutput{JobID: "job-2", Status: "running",
		Heartbeat: delegationHeartbeat(now.Add(-time.Minute), false)}, now)
	if !strings.Contains(dead, "sin latido") {
		t.Fatalf("an expired lease must say so:\n%s", dead)
	}
	cancelled := renderTaskStatus(orchdelegation.TaskStatusOutput{JobID: "job-3", Status: "cancelled",
		CancelReason: "human_requested: deploy freeze"}, now)
	if !strings.Contains(cancelled, "motivo de cancelación: human_requested: deploy freeze") {
		t.Fatalf("a cancelled job must show its motive:\n%s", cancelled)
	}
}

func TestRenderStatusCheckpointEventIncludesCursorStateCauseAndQuestion(t *testing.T) {
	text := renderStatusCheckpointEvent(statusCheckpointEvent{
		JobID: "job-1", Cursor: 42, FromState: "running", State: "needs_input",
		Actor: "worker", CauseCode: "needs_input", Question: "Choose a target",
	})
	if !strings.Contains(text, "job-1  #42 running -> needs_input") || !strings.Contains(text, "actor=worker") ||
		!strings.Contains(text, "cause=needs_input") || !strings.Contains(text, "pregunta pendiente: Choose a target") {
		t.Fatalf("checkpoint text is incomplete:\n%s", text)
	}
}

func TestStatusCommandShape(t *testing.T) {
	cmd := newStatusCmd()
	if cmd.Use != "status [<job_id|lineage_id>]" {
		t.Fatalf("use = %q", cmd.Use)
	}
	for _, flag := range []string{"json", "workspace", "watch", "follow-checkpoints", "after"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("missing --%s", flag)
		}
	}
	if err := cmd.Args(cmd, []string{"a", "b"}); err == nil {
		t.Fatal("at most one id")
	}
}

func TestStatusFollowCheckpointFlagValidation(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"job-1", "--follow-checkpoints"}, "--follow-checkpoints requires --watch"},
		{[]string{"job-1", "--watch", "--after", "1"}, "--after requires --follow-checkpoints"},
		{[]string{"lineage-1", "--watch", "--follow-checkpoints"}, "requires a job id"},
		{[]string{"job-1", "--watch", "--follow-checkpoints", "--after", "-1"}, "cursor must not be negative"},
	} {
		cmd := newStatusCmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("args %v: error = %v, want %q", tc.args, err, tc.want)
		}
	}
}

func delegationHeartbeat(lease time.Time, alive bool) *orchdelegation.JobHeartbeat {
	return &orchdelegation.JobHeartbeat{LeaseExpiresAt: lease, Alive: alive}
}
