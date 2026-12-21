package delegation

import (
	"context"
	"strings"
	"testing"
	"time"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// TestTaskStatus_LineageCompleted verifica un linaje local aprobado.
func TestTaskStatus_LineageCompleted(t *testing.T) {
	sink := newMemorySink()
	sink.Save(context.Background(), &orchdomain.Lineage{
		ID:     "lin_001",
		Task:   "Implement /ping endpoint",
		State:  state.StateApproved,
		Status: orchdomain.StatusApproved,
		Steps: []*orchdomain.StepRecord{
			{StepID: "step_1", Kind: orchdomain.StepKindImplementer, Output: "wrote hello.go"},
		},
	})

	cfg := DelegationConfig{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
		Sink:  sink,
	}

	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "lineage", TaskID: "lin_001"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != "completed" {
		t.Errorf("status = %q, want completed", out.Status)
	}
	if out.Title != "Implement /ping endpoint" {
		t.Errorf("title = %q, want Implement /ping endpoint", out.Title)
	}
	if len(out.Artifacts) == 0 {
		t.Errorf("expected artifacts, got none")
	}
	if out.CurrentStep != nil {
		t.Errorf("expected current_step to be nil, got %+v", out.CurrentStep)
	}
	if len(out.Steps) != 1 || out.Steps[0].StepID != "step_1" || out.Steps[0].Kind != "implementer" {
		t.Errorf("expected sealed step in steps, got %+v", out.Steps)
	}
}

// TestTaskStatus_LineageInProgress verifica un linaje local en implementación.
func TestTaskStatus_LineageInProgress(t *testing.T) {
	sink := newMemorySink()
	lin := &orchdomain.Lineage{
		ID:     "lin_002",
		Task:   "Refactor auth module",
		State:  state.StateImplementing,
		Status: orchdomain.StatusInProgress,
	}
	lin.SetCurrentStep("s_curr", orchdomain.StepKindImplementer, "", time.Now().UTC())
	sink.Save(context.Background(), lin)

	cfg := DelegationConfig{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
		Sink:  sink,
	}

	out, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "lineage", TaskID: "lin_002"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Status != "in_progress" {
		t.Errorf("status = %q, want in_progress", out.Status)
	}
	if out.CurrentStep == nil {
		t.Fatal("expected current_step to be present")
	}
	if out.CurrentStep.StepID != "s_curr" || out.CurrentStep.Kind != "implementer" {
		t.Errorf("unexpected current_step: %+v", out.CurrentStep)
	}
}

// TestTaskStatus_LineageNotFound verifica que un linaje inexistente devuelve error.
func TestTaskStatus_LineageNotFound(t *testing.T) {
	sink := newMemorySink()
	cfg := DelegationConfig{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
		Sink:  sink,
	}

	_, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "lineage", TaskID: "lin_missing"})
	if err == nil {
		t.Fatal("expected an error for a missing lineage, got none")
	}
	if !strings.Contains(err.Error(), "no lineage") {
		t.Errorf("error should mention no lineage: %q", err.Error())
	}
}

// TestTaskStatus_UnknownProvider rechaza proveedores desconocidos.
func TestTaskStatus_UnknownProvider(t *testing.T) {
	cfg := DelegationConfig{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
	}

	_, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "unknown", TaskID: "x"})
	if err == nil {
		t.Fatal("expected an error for an unknown provider, got none")
	}
	if !strings.Contains(err.Error(), "unknown source") {
		t.Errorf("error should mention unknown source: %q", err.Error())
	}
}

// TestTaskStatus_MissingParams rechaza parámetros vacíos.
func TestTaskStatus_MissingParams(t *testing.T) {
	cfg := DelegationConfig{
		Addr:  "127.0.0.1:0",
		Token: probeToken,
	}

	if _, err := taskStatus(context.Background(), cfg, TaskStatusInput{}); err == nil {
		t.Fatal("expected an error for empty input, got none")
	}
	if _, err := taskStatus(context.Background(), cfg, TaskStatusInput{Source: "lineage"}); err == nil {
		t.Fatal("expected an error for missing task_id, got none")
	}
	if _, err := taskStatus(context.Background(), cfg, TaskStatusInput{TaskID: "x"}); err == nil {
		t.Fatal("expected an error for missing provider, got none")
	}
}
