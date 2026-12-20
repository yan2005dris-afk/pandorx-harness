package run_flow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// ownedSession builds a durable identity for a session opened by owner.
func ownedSession(id, provider, model string, owner orchestration.SessionOwner) *orchestration.ProviderSession {
	return &orchestration.ProviderSession{
		ID: id, Provider: provider, Model: model,
		OwnerKind: owner.Kind, OwnerID: owner.ID,
		OpenedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

// TestResumeSessionPathVerifiesTheHandleBeforeSendingIt is the table of ADR
// 0048 D4 at the shared decision: a handle of another owner, provider or model
// is never handed to the adapter, a closed owner is refused, a provider
// without continuity replays the history and a legacy handle still resumes.
func TestResumeSessionPathVerifiesTheHandleBeforeSendingIt(t *testing.T) {
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: "lin-1"}
	history := []run_flow.Turn{{Role: "user", Content: "hola"}}
	stored := ownedSession("session-1", "claude", "opus", owner)

	tests := []struct {
		name         string
		stored       *orchestration.ProviderSession
		ref          orchestration.ProviderRef
		resumable    bool
		noContinuity bool
		wantID       string
		wantHistory  bool
		wantErr      error
	}{
		{name: "matching identity resumes", stored: stored, resumable: true, wantID: "session-1"},
		{name: "another provider", stored: stored, ref: orchestration.ProviderRef{Provider: "minimax", Model: "opus"}, resumable: true, wantErr: orchestration.ErrSessionForeign},
		{name: "another model", stored: stored, ref: orchestration.ProviderRef{Provider: "claude", Model: "sonnet"}, resumable: true, wantErr: orchestration.ErrSessionForeign},
		{name: "another owner", stored: ownedSession("session-1", "claude", "opus", orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: "cs_1"}), resumable: true, wantErr: orchestration.ErrSessionForeign},
		{name: "closed owner", stored: stored, wantErr: orchestration.ErrSessionClosed},
		{name: "legacy ownerless resumes", stored: &orchestration.ProviderSession{ID: "legacy-1"}, resumable: true, wantID: "legacy-1"},
		{name: "no continuity replays", stored: stored, resumable: true, noContinuity: true, wantHistory: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider := &scriptedProvider{name: "mock"}
			if test.noContinuity {
				provider.capabilities = &run_flow.ProviderCapabilitySet{}
			}
			ref := test.ref
			if ref.Provider == "" {
				ref = orchestration.ProviderRef{Provider: "claude", Model: "opus"}
			}
			path, err := run_flow.ResumeSessionPath(provider, owner, ref, test.stored, test.resumable, history)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
				if path.SessionID != "" || len(path.History) != 0 {
					t.Fatalf("path = %+v, want nothing sent after a refusal", path)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResumeSessionPath: %v", err)
			}
			if path.SessionID != test.wantID {
				t.Errorf("SessionID = %q, want %q", path.SessionID, test.wantID)
			}
			if test.wantHistory && (len(path.History) != len(history) || path.SessionID != "") {
				t.Errorf("path = %+v, want the history and no session", path)
			}
		})
	}
}

// TestReviewLineageNeverResumesAnotherProvidersSession covers a real route: a
// lens step sealed by claude/opus is not resumed by a reviewer running
// mock/none, and the adapter is never called with that handle.
func TestReviewLineageNeverResumesAnotherProvidersSession(t *testing.T) {
	lineage := lineageWithWork(t)
	lineage.RegisterLenses(orchestration.NativeLenses())
	lens := &orchestration.StepRecord{
		Schema: orchestration.SchemaStepRecord, StepID: "s_lens", LineageID: lineage.ID,
		ParentStepID: "s_impl", Sequence: 1, Kind: orchestration.StepKindLens,
		Lens: orchestration.LensSpecsContract, Provider: "claude", Model: "opus",
		StartedAt: time.Now().UTC(), ProviderSessionID: "lens-session-1", Output: "[]",
	}
	if err := lineage.AppendStep(lens); err != nil {
		t.Fatalf("append lens step: %v", err)
	}

	provider := &scriptedProvider{name: "mock"}
	_, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage: lineage, Sink: newMemorySink(), Provider: provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if !errors.Is(err, orchestration.ErrSessionForeign) {
		t.Fatalf("ReviewLineage error = %v, want %v", err, orchestration.ErrSessionForeign)
	}
	if provider.CallCount() != 0 {
		t.Errorf("the adapter ran %d times, want 0: the handle is foreign", provider.CallCount())
	}
}
