package domain_test

import (
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestSessionReconcileReason proves the shared orphan rule: a handle is only
// an orphan when its owner cannot resume it, and the reason names exactly why.
func TestSessionReconcileReason(t *testing.T) {
	handle := &orchestration.ProviderSession{ID: "session-1"}
	chatOwner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: "cs_1"}
	lineageOwner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: "lin-1"}

	tests := []struct {
		name       string
		candidate  orchestration.SessionReconcileCandidate
		wantReason orchestration.SessionReconcileReason
		wantOrphan bool
	}{
		{
			name:       "chat handle without a persisted message",
			candidate:  orchestration.SessionReconcileCandidate{Owner: chatOwner, Session: handle, OwnerExists: true, Messages: 0},
			wantReason: orchestration.SessionOrphanNoMessages, wantOrphan: true,
		},
		{
			name:      "chat handle with a message",
			candidate: orchestration.SessionReconcileCandidate{Owner: chatOwner, Session: handle, OwnerExists: true, Messages: 1},
		},
		{
			name:       "owner row is gone",
			candidate:  orchestration.SessionReconcileCandidate{Owner: chatOwner, OwnerExists: false},
			wantReason: orchestration.SessionOrphanOwnerAbsent, wantOrphan: true,
		},
		{
			name: "terminal lineage wins over a live job",
			candidate: orchestration.SessionReconcileCandidate{
				Owner: lineageOwner, Session: handle, OwnerExists: true, OwnerState: "approved",
				JobID: "job-1", JobState: "running",
			},
			wantReason: orchestration.SessionOrphanOwnerTerminal, wantOrphan: true,
		},
		{
			name: "lineage without a job",
			candidate: orchestration.SessionReconcileCandidate{
				Owner: lineageOwner, Session: handle, OwnerExists: true, OwnerState: "implementing",
			},
			wantReason: orchestration.SessionOrphanJobAbsent, wantOrphan: true,
		},
		{
			name: "lineage whose job is terminal",
			candidate: orchestration.SessionReconcileCandidate{
				Owner: lineageOwner, Session: handle, OwnerExists: true, OwnerState: "implementing",
				JobID: "job-1", JobState: "failed", JobTerminal: true,
			},
			wantReason: orchestration.SessionOrphanJobTerminal, wantOrphan: true,
		},
		{
			name: "lineage with a live job",
			candidate: orchestration.SessionReconcileCandidate{
				Owner: lineageOwner, Session: handle, OwnerExists: true, OwnerState: "implementing",
				JobID: "job-1", JobState: "running",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reason, orphan := tc.candidate.OrphanReason()
			if orphan != tc.wantOrphan || reason != tc.wantReason {
				t.Fatalf("OrphanReason() = (%q, %t), want (%q, %t)", reason, orphan, tc.wantReason, tc.wantOrphan)
			}
		})
	}
}

// TestChatProviderSessionWithoutMessages proves the rule R8 and reconcile
// share: only an active handle with no message behind it is reported.
func TestChatProviderSessionWithoutMessages(t *testing.T) {
	handle := &orchestration.ProviderSession{ID: "prov-1"}
	tests := []struct {
		name     string
		session  *orchestration.ProviderSession
		messages int
		want     bool
	}{
		{name: "no handle", session: nil, messages: 0},
		{name: "empty handle", session: &orchestration.ProviderSession{}, messages: 0},
		{name: "handle without messages", session: handle, messages: 0, want: true},
		{name: "handle with messages", session: handle, messages: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := orchestration.ChatProviderSessionWithoutMessages(tc.session, tc.messages); got != tc.want {
				t.Fatalf("ChatProviderSessionWithoutMessages() = %t, want %t", got, tc.want)
			}
		})
	}
}
