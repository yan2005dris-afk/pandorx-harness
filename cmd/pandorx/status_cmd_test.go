package main

import (
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"strings"
	"testing"
	"time"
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
}

func TestStatusCommandShape(t *testing.T) {
	cmd := newStatusCmd()
	if cmd.Use != "status [<job_id|lineage_id>]" {
		t.Fatalf("use = %q", cmd.Use)
	}
	for _, flag := range []string{"json", "workspace"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Fatalf("missing --%s", flag)
		}
	}
	if err := cmd.Args(cmd, []string{"a", "b"}); err == nil {
		t.Fatal("at most one id")
	}
}

func delegationHeartbeat(lease time.Time, alive bool) *orchdelegation.JobHeartbeat {
	return &orchdelegation.JobHeartbeat{LeaseExpiresAt: lease, Alive: alive}
}
