package domain

import (
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// SessionReconcileReason names why an active provider handle is an orphan:
// its owner can no longer resume it (ADR 0048, A45 WU4).
type SessionReconcileReason string

const (
	// SessionOrphanNoMessages: a chat conversation keeps a handle but has no
	// persisted message (the case R8 reports).
	SessionOrphanNoMessages SessionReconcileReason = "no_messages"
	// SessionOrphanOwnerAbsent: the durable owner of the handle is gone.
	SessionOrphanOwnerAbsent SessionReconcileReason = "owner_absent"
	// SessionOrphanOwnerTerminal: the lineage reached a terminal state.
	SessionOrphanOwnerTerminal SessionReconcileReason = "owner_terminal"
	// SessionOrphanJobTerminal: the Job of the lineage is terminal.
	SessionOrphanJobTerminal SessionReconcileReason = "job_terminal"
	// SessionOrphanJobAbsent: no Job references the lineage (never had one or
	// its history was pruned).
	SessionOrphanJobAbsent SessionReconcileReason = "job_absent"
)

// SessionReconcileCandidate is one active provider handle with the durable
// facts of its owner, filled by the caller from its stores: the decision is
// pure, so every reader shares it and no live process is consulted.
type SessionReconcileCandidate struct {
	Owner       SessionOwner
	Session     *ProviderSession
	OwnerExists bool
	// OwnerState is the persisted state of the owner (a lineage state; empty
	// for chat, whose conversation has no terminal state).
	OwnerState string
	// Messages is the number of messages persisted for a chat conversation.
	Messages int
	// JobID and JobState identify the newest Job of the lineage, if any;
	// JobTerminal reports whether every Job of the lineage is terminal.
	JobID       string
	JobState    string
	JobTerminal bool
}

// OrphanReason decides whether the candidate is an orphan and why: only when
// its owner cannot resume it anymore. It never decides on provider or model:
// those are verified when resuming (ADR 0048 D4).
func (c SessionReconcileCandidate) OrphanReason() (SessionReconcileReason, bool) {
	if !c.OwnerExists {
		return SessionOrphanOwnerAbsent, true
	}
	switch c.Owner.Kind {
	case SessionOwnerChat:
		if c.Messages == 0 {
			return SessionOrphanNoMessages, true
		}
	case SessionOwnerLineage:
		if sdomain.State(c.OwnerState).Terminal() {
			return SessionOrphanOwnerTerminal, true
		}
		if c.JobID == "" {
			return SessionOrphanJobAbsent, true
		}
		if c.JobTerminal {
			return SessionOrphanJobTerminal, true
		}
	}
	return "", false
}

// ChatProviderSessionWithoutMessages reports whether a conversation keeps an
// active provider handle that no persisted message backs. It is the detection
// R8 reports and the reconcile command closes, so both read the same rule.
func ChatProviderSessionWithoutMessages(s *ProviderSession, messages int) bool {
	return s != nil && s.ID != "" && messages == 0
}
