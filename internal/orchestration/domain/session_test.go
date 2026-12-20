package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func completeSession(id string, owner SessionOwner) *ProviderSession {
	return &ProviderSession{
		ID: id, Provider: "claude", Model: "opus",
		OwnerKind: owner.Kind, OwnerID: owner.ID,
		OpenedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestProviderSessionValidateRequiresCompleteIdentity(t *testing.T) {
	complete := *completeSession("session-1", SessionOwner{Kind: SessionOwnerChat, ID: "cs_1"})
	if err := complete.Validate(); err != nil {
		t.Fatalf("complete identity: %v", err)
	}
	mutations := map[string]func(*ProviderSession){
		"id":         func(s *ProviderSession) { s.ID = "" },
		"provider":   func(s *ProviderSession) { s.Provider = "" },
		"model":      func(s *ProviderSession) { s.Model = "" },
		"owner kind": func(s *ProviderSession) { s.OwnerKind = "" },
		"owner id":   func(s *ProviderSession) { s.OwnerID = "" },
		"opened at":  func(s *ProviderSession) { s.OpenedAt = time.Time{} },
	}
	for name, mutate := range mutations {
		s := complete
		mutate(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestAdoptProviderSessionIsOneTime(t *testing.T) {
	owner := SessionOwner{Kind: SessionOwnerChat, ID: "cs_1"}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	adopted, err := AdoptProviderSession(&ProviderSession{ID: "session-1"}, "session-1", "", owner, "claude", "opus", at)
	if err != nil {
		t.Fatal(err)
	}
	if adopted == nil || !adopted.OwnedBy(owner) || adopted.Provider != "claude" || !adopted.OpenedAt.Equal(at) {
		t.Fatalf("adopted = %+v", adopted)
	}
	again, err := AdoptProviderSession(adopted, "session-1", "", owner, "other", "other", at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if again != adopted {
		t.Fatal("a second adoption rewrote the identity")
	}
}

func TestAdoptProviderSessionNeverTransfers(t *testing.T) {
	session := completeSession("session-1", SessionOwner{Kind: SessionOwnerLineage, ID: "lin-1"})
	other := SessionOwner{Kind: SessionOwnerLineage, ID: "lin-2"}
	if _, err := AdoptProviderSession(session, "session-1", "", other, "claude", "opus", time.Now().UTC()); err == nil {
		t.Fatal("the identity was transferred to another owner")
	}
}

func TestRedactProviderSessionID(t *testing.T) {
	const id = "provider-session-1"
	redacted := RedactProviderSessionID(id)
	if redacted == id || strings.Contains(redacted, id) {
		t.Fatalf("redacted = %q, want the handle hidden", redacted)
	}
	if !strings.HasPrefix(redacted, "prov") {
		t.Fatalf("redacted = %q, want a correlatable prefix", redacted)
	}
}

func TestStepSealIgnoresProviderSession(t *testing.T) {
	step := mkStep(t, "lin-1", "", 0, StepKindOrchestrator)
	identity := step.Identity
	step.ProviderSession = completeSession("session-1", SessionOwner{Kind: SessionOwnerLineage, ID: "lin-1"})
	if err := step.Verify(); err != nil {
		t.Fatalf("a step with a session identity no longer verifies: %v", err)
	}
	if step.Identity != identity {
		t.Fatal("the session identity changed the seal")
	}
}

func TestLineageAdoptsStepSessionOnce(t *testing.T) {
	l := NewLineage("lin-1", "f", "task")
	first := mkStep(t, l.ID, "", 0, StepKindOrchestrator)
	first.ProviderSessionID = "session-1"
	if err := l.AppendStep(first); err != nil {
		t.Fatal(err)
	}
	if first.ProviderSession == nil || first.ProviderSession.OwnerKind != SessionOwnerLineage || first.ProviderSession.OwnerID != l.ID {
		t.Fatalf("first step session = %+v", first.ProviderSession)
	}

	second := mkStep(t, l.ID, first.StepID, 1, StepKindImplementer)
	second.ProviderSessionID = "session-1"
	second.StartedAt = first.ProviderSession.OpenedAt.Add(time.Hour)
	if err := l.AppendStep(second); err != nil {
		t.Fatal(err)
	}
	if second.ProviderSession != first.ProviderSession {
		t.Fatal("a resumed step re-stamped the adopted identity")
	}

	if rev := l.RecordPlanRevision(first.StepID, first.OutputHash, "session-1"); l.PlanRevisions[rev-1].ProviderSession != first.ProviderSession {
		t.Fatal("the plan revision did not inherit the step identity")
	}
}

// TestResolveProviderSessionVerifiesOwnerProviderAndModel is the table of
// ADR 0048 D4: only the owner's own handle, opened by the same provider and
// model, is resumed.
func TestResolveProviderSessionVerifiesOwnerProviderAndModel(t *testing.T) {
	owner := SessionOwner{Kind: SessionOwnerChat, ID: "cs_1"}
	owned := completeSession("session-1", owner)

	tests := []struct {
		name      string
		stored    *ProviderSession
		ref       ProviderRef
		resumable bool
		wantID    string
		wantErr   error
	}{
		{name: "first turn opens", stored: nil, resumable: true},
		{name: "matching identity resumes", stored: owned, resumable: true, wantID: "session-1"},
		{name: "legacy ownerless resumes once", stored: &ProviderSession{ID: "legacy-1"}, resumable: true, wantID: "legacy-1"},
		{name: "another owner", stored: completeSession("session-1", SessionOwner{Kind: SessionOwnerLineage, ID: "lin-1"}), resumable: true, wantErr: ErrSessionForeign},
		{name: "another provider", stored: owned, ref: ProviderRef{Provider: "minimax", Model: "opus"}, resumable: true, wantErr: ErrSessionForeign},
		{name: "another model", stored: owned, ref: ProviderRef{Provider: "claude", Model: "sonnet"}, resumable: true, wantErr: ErrSessionForeign},
		{name: "owner closed", stored: owned, wantErr: ErrSessionClosed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ref := test.ref
			if ref.Provider == "" {
				ref = ProviderRef{Provider: "claude", Model: "opus"}
			}
			id, err := ResolveProviderSession(owner, ref, test.stored, test.resumable)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
				var sessionErr *SessionError
				if !errors.As(err, &sessionErr) {
					t.Fatalf("error %v is not a SessionError", err)
				}
				return
			}
			if err != nil || id != test.wantID {
				t.Fatalf("ResolveProviderSession = (%q, %v), want (%q, nil)", id, err, test.wantID)
			}
		})
	}
}

// TestSessionErrorsAreTyped pins that each failure is distinguishable with
// errors.Is and that only expired/closed retire the handle (ADR 0048 D7).
func TestSessionErrorsAreTyped(t *testing.T) {
	kinds := []error{ErrSessionExpired, ErrSessionClosed, ErrSessionForeign, ErrSessionUnavailable}
	for i, kind := range kinds {
		for j, other := range kinds {
			if got := errors.Is(&SessionError{Kind: kind}, other); got != (i == j) {
				t.Errorf("errors.Is(%v, %v) = %v", kind, other, got)
			}
		}
	}
	retires := map[error]bool{
		ErrSessionExpired: true, ErrSessionClosed: true,
		ErrSessionForeign: false, ErrSessionUnavailable: false,
	}
	for kind, want := range retires {
		if got := RetireProviderSession(&SessionError{Kind: kind}); got != want {
			t.Errorf("RetireProviderSession(%v) = %v, want %v", kind, got, want)
		}
	}
	if RetireProviderSession(errors.New("connection reset")) || RetireProviderSession(nil) {
		t.Error("an untyped or absent failure retired the handle")
	}
}
