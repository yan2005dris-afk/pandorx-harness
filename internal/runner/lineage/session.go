package lineage

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// SessionOwnerKind names the durable object that owns a provider session
// (ADR 0048 D2): a chat conversation or a lineage, never the process that
// runs it.
type SessionOwnerKind string

const (
	SessionOwnerChat    SessionOwnerKind = "chat"
	SessionOwnerLineage SessionOwnerKind = "lineage"
)

// SessionOwner is the durable owner of a provider session.
type SessionOwner struct {
	Kind SessionOwnerKind `json:"kind"`
	ID   string           `json:"id"`
}

// Validate enforces a known kind and a non-empty owner id.
func (o SessionOwner) Validate() error {
	switch o.Kind {
	case SessionOwnerChat, SessionOwnerLineage:
	default:
		return fmt.Errorf("provider session: owner kind %q is invalid", o.Kind)
	}
	if strings.TrimSpace(o.ID) == "" {
		return fmt.Errorf("provider session: owner id is required")
	}
	return nil
}

// ProviderSession is the durable identity of one provider session (ADR 0048
// D1): the opaque id the provider gave, the provider and model that opened
// it, the owner and the opening date. It travels additively in the payload of
// its owner; the legacy ProviderSessionID string keeps being read.
//
// An identity with only ID set is how a legacy handle is read: its owner is
// unknown until a successful turn adopts it (D3). Validate rejects that
// partial form: it is a reading, never a value to persist.
type ProviderSession struct {
	ID        string           `json:"id"`
	Provider  string           `json:"provider"`
	Model     string           `json:"model"`
	OwnerKind SessionOwnerKind `json:"owner_kind"`
	OwnerID   string           `json:"owner_id"`
	OpenedAt  time.Time        `json:"opened_at"`
}

// Owner returns the durable owner of the session.
func (s *ProviderSession) Owner() SessionOwner {
	if s == nil {
		return SessionOwner{}
	}
	return SessionOwner{Kind: s.OwnerKind, ID: s.OwnerID}
}

// HasOwner reports whether the identity was already adopted.
func (s *ProviderSession) HasOwner() bool {
	return s != nil && s.OwnerKind != "" && s.OwnerID != ""
}

// OwnedBy reports whether the session belongs to owner. An ownerless legacy
// handle belongs to nobody yet.
func (s *ProviderSession) OwnedBy(owner SessionOwner) bool {
	return s.HasOwner() && s.OwnerKind == owner.Kind && s.OwnerID == owner.ID
}

// Validate enforces a complete, persistable identity.
func (s ProviderSession) Validate() error {
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Provider) == "" || strings.TrimSpace(s.Model) == "" {
		return fmt.Errorf("provider session: id, provider and model are required")
	}
	if err := s.Owner().Validate(); err != nil {
		return err
	}
	if s.OpenedAt.IsZero() {
		return fmt.Errorf("provider session: opened_at is required")
	}
	return nil
}

// AdoptProviderSession resolves the identity of the session a successful turn
// used. existing is what the owner stored (a legacy handle reads as an
// identity with only its id); id is the handle the turn sent and answeredID
// is the id the provider answered with.
//
// It adopts an unknown-owner handle exactly once, sealing it with the
// provider, model and owner of that turn. It never rewrites an identity that
// already has an owner and never transfers it: presenting it for another
// owner is an error (ADR 0048 D2-D3). A failed turn never reaches this
// function, so it adopts nothing.
func AdoptProviderSession(existing *ProviderSession, id, answeredID string, owner SessionOwner, provider, model string, at time.Time) (*ProviderSession, error) {
	if err := owner.Validate(); err != nil {
		return nil, err
	}
	if existing.HasOwner() {
		if !existing.OwnedBy(owner) {
			return nil, fmt.Errorf("provider session %s belongs to %s %q, not %s %q",
				RedactProviderSessionID(existing.ID), existing.OwnerKind, existing.OwnerID, owner.Kind, owner.ID)
		}
		return existing, nil
	}
	used := strings.TrimSpace(id)
	if used == "" {
		used = strings.TrimSpace(answeredID)
	}
	if used == "" {
		return nil, nil
	}
	if existing != nil && existing.ID != "" && existing.ID != used {
		return nil, fmt.Errorf("provider session %s cannot be adopted as %s",
			RedactProviderSessionID(existing.ID), RedactProviderSessionID(used))
	}
	adopted := &ProviderSession{
		ID: used, Provider: strings.TrimSpace(provider), Model: strings.TrimSpace(model),
		OwnerKind: owner.Kind, OwnerID: owner.ID, OpenedAt: at.UTC(),
	}
	if err := adopted.Validate(); err != nil {
		return nil, err
	}
	return adopted, nil
}

// SessionCloseCause names why a provider session was closed (ADR 0048 D5).
type SessionCloseCause string

const (
	// SessionCloseRequested: the owner closed it on purpose.
	SessionCloseRequested SessionCloseCause = "requested"
	// SessionCloseCleared: the conversation was cleared.
	SessionCloseCleared SessionCloseCause = "cleared"
	// SessionCloseDeleted: the conversation was deleted.
	SessionCloseDeleted SessionCloseCause = "deleted"
	// SessionCloseExpired: the provider no longer knows it.
	SessionCloseExpired SessionCloseCause = "expired"
	// SessionCloseReplaced: a successful turn answered with another id.
	SessionCloseReplaced SessionCloseCause = "replaced"
	// SessionCloseOrphaned: reconciliation closed it because its owner is
	// terminal or absent and it can never resume.
	SessionCloseOrphaned SessionCloseCause = "orphaned"
)

// MaxProviderSessionTombstones bounds the closure ledger an owner stores: the
// newest closures are kept and the oldest are dropped.
const MaxProviderSessionTombstones = 16

// ProviderSessionTombstone is the durable record of one closed provider
// session (ADR 0048 D5): the opaque id, the identity that opened it, when it
// was closed and why. It is a ledger entry, never a resumable handle.
type ProviderSessionTombstone struct {
	ID        string            `json:"id"`
	Provider  string            `json:"provider,omitempty"`
	Model     string            `json:"model,omitempty"`
	OwnerKind SessionOwnerKind  `json:"owner_kind,omitempty"`
	OwnerID   string            `json:"owner_id,omitempty"`
	ClosedAt  time.Time         `json:"closed_at"`
	Cause     SessionCloseCause `json:"cause"`
}

// NewProviderSessionTombstone builds the record of closing id for owner, with
// the provider and model of active when they are known.
func NewProviderSessionTombstone(owner SessionOwner, id string, active *ProviderSession, cause SessionCloseCause, at time.Time) ProviderSessionTombstone {
	tomb := ProviderSessionTombstone{
		ID: strings.TrimSpace(id), OwnerKind: owner.Kind, OwnerID: owner.ID,
		ClosedAt: at.UTC(), Cause: cause,
	}
	if active != nil {
		tomb.Provider, tomb.Model = active.Provider, active.Model
	}
	return tomb
}

// AppendProviderSessionTombstone adds closed to the bounded ledger. A handle
// that already has a tombstone is a no-op: closing twice never duplicates it
// (ADR 0048 D5).
func AppendProviderSessionTombstone(ledger []ProviderSessionTombstone, closed ProviderSessionTombstone) ([]ProviderSessionTombstone, bool) {
	if strings.TrimSpace(closed.ID) == "" {
		return ledger, false
	}
	for _, existing := range ledger {
		if existing.ID == closed.ID && existing.OwnerKind == closed.OwnerKind && existing.OwnerID == closed.OwnerID {
			return ledger, false
		}
	}
	ledger = append(ledger, closed)
	if len(ledger) > MaxProviderSessionTombstones {
		ledger = append([]ProviderSessionTombstone(nil), ledger[len(ledger)-MaxProviderSessionTombstones:]...)
	}
	return ledger, true
}

// ProviderSessionTombstoned reports whether id already has a tombstone in the
// ledger of owner.
func ProviderSessionTombstoned(ledger []ProviderSessionTombstone, owner SessionOwner, id string) bool {
	for _, tomb := range ledger {
		if tomb.ID == id && tomb.OwnerKind == owner.Kind && tomb.OwnerID == owner.ID {
			return true
		}
	}
	return false
}

// RedactProviderSessionID shortens an opaque provider handle for logs and
// reports: a short prefix is enough to correlate two mentions and never
// enough to print it whole (ADR 0013). A short handle is hidden completely.
func RedactProviderSessionID(id string) string {
	runes := []rune(strings.TrimSpace(id))
	if len(runes) == 0 {
		return ""
	}
	const keep = 4
	if len(runes) <= keep*2 {
		return "…"
	}
	return string(runes[:keep]) + "…"
}

// Typed session failures (ADR 0048 D7). Callers decide with errors.Is and
// never by matching the message: an untyped failure is read as unavailable
// (transient) and keeps the handle.
var (
	// ErrSessionExpired: the provider no longer knows the session.
	ErrSessionExpired = errors.New("provider session expired")
	// ErrSessionClosed: the harness closed the session (tombstone).
	ErrSessionClosed = errors.New("provider session closed")
	// ErrSessionForeign: another owner, provider or model.
	ErrSessionForeign = errors.New("provider session is foreign")
	// ErrSessionUnavailable: transient; the handle is not retired.
	ErrSessionUnavailable = errors.New("provider session unavailable")
)

// SessionError is a typed session failure with the identity that was
// presented. It unwraps to one of the sentinels above, and it never prints the
// handle whole (ADR 0013, 0048 D7/S10).
type SessionError struct {
	Kind     error
	ID       string
	Owner    SessionOwner
	Provider string
	Model    string
	Reason   string
}

// Error names the failure, the redacted handle and what was presented.
func (e *SessionError) Error() string {
	msg := e.Kind.Error()
	if e.ID != "" {
		msg += " " + e.ID
	}
	if e.Owner.ID != "" {
		msg += fmt.Sprintf(" for %s %q", e.Owner.Kind, e.Owner.ID)
	}
	if e.Provider != "" || e.Model != "" {
		msg += fmt.Sprintf(" (want %s/%s)", e.Provider, e.Model)
	}
	if e.Reason != "" {
		msg += ": " + e.Reason
	}
	return msg
}

// Unwrap exposes the sentinel so errors.Is classifies the failure.
func (e *SessionError) Unwrap() error { return e.Kind }

// ResolveProviderSession decides the handle one turn may send, or the typed
// error that forbids sending it (ADR 0048 D4). stored is the durable identity
// the owner saved, ref the provider and model of the step and ownerResumable
// whether the owner still exists and is not closed.
//
// A nil or empty identity is the first turn: the provider opens the session.
// A legacy handle without owner, provider or model cannot be verified; it is
// returned and adopted after a successful turn (D3). Anything else must match
// the owner and the provider/model pair: it never resumes by resemblance and
// never falls back to a new session in silence.
func ResolveProviderSession(owner SessionOwner, ref ProviderRef, stored *ProviderSession, ownerResumable bool) (string, error) {
	if stored == nil || strings.TrimSpace(stored.ID) == "" {
		return "", nil
	}
	fail := func(kind error, reason string) (string, error) {
		return "", &SessionError{
			Kind: kind, ID: RedactProviderSessionID(stored.ID),
			Owner: owner, Provider: ref.Provider, Model: ref.Model, Reason: reason,
		}
	}
	if !ownerResumable {
		return fail(ErrSessionClosed, "the owner is absent or no longer resumable")
	}
	if stored.HasOwner() && !stored.OwnedBy(owner) {
		return fail(ErrSessionForeign, fmt.Sprintf("it belongs to %s %q", stored.OwnerKind, stored.OwnerID))
	}
	if stored.Provider != "" && stored.Provider != ref.Provider {
		return fail(ErrSessionForeign, fmt.Sprintf("it was opened by provider %q", stored.Provider))
	}
	if stored.Model != "" && stored.Model != ref.Model {
		return fail(ErrSessionForeign, fmt.Sprintf("it was opened by model %q", stored.Model))
	}
	return stored.ID, nil
}

// RetireProviderSession reports whether a failed turn retires the stored
// handle: a session the provider no longer knows or one already closed is
// retired; a foreign or unavailable failure keeps it (ADR 0048 D7), so a
// transient failure or a temporarily changed model never destroys it.
func RetireProviderSession(err error) bool {
	return errors.Is(err, ErrSessionExpired) || errors.Is(err, ErrSessionClosed)
}

// adoptProviderSessionLocked seals the identity of the provider session a
// successful step used, reusing the one already recorded for the same opaque
// id: a handle is adopted once per lineage and a resume never re-stamps it.
// Caller must hold l.mu.
func (l *Lineage) adoptProviderSessionLocked(s *StepRecord) error {
	id := strings.TrimSpace(s.ProviderSessionID)
	if id == "" {
		return nil
	}
	adopted, err := AdoptProviderSession(l.providerSessionByIDLocked(id), id, "",
		SessionOwner{Kind: SessionOwnerLineage, ID: l.ID}, s.Provider, s.Model, s.StartedAt)
	if err != nil {
		return err
	}
	s.ProviderSession = adopted
	return nil
}

// providerSessionByIDLocked looks up the identity already recorded for id in
// the sealed steps. Caller must hold l.mu.
func (l *Lineage) providerSessionByIDLocked(id string) *ProviderSession {
	for i := len(l.Steps) - 1; i >= 0; i-- {
		if s := l.Steps[i].ProviderSession; s != nil && s.ID == id {
			return s
		}
	}
	return nil
}

// CloseProviderSession retires the session id of this lineage: it appends a
// tombstone and reports whether a new one was recorded. Closing an unknown or
// already closed handle is a no-op, never an error (ADR 0048 D5). The steps
// are not touched: the ledger is additive and stays outside the seal.
func (l *Lineage) CloseProviderSession(id string, cause SessionCloseCause, at time.Time) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closeProviderSessionLocked(id, cause, at)
}

// closeProviderSessionLocked is CloseProviderSession for a caller that
// already holds l.mu.
func (l *Lineage) closeProviderSessionLocked(id string, cause SessionCloseCause, at time.Time) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	owner := SessionOwner{Kind: SessionOwnerLineage, ID: l.ID}
	ledger, closed := AppendProviderSessionTombstone(l.ClosedProviderSessions,
		NewProviderSessionTombstone(owner, id, l.providerSessionByIDLocked(id), cause, at))
	if closed {
		l.ClosedProviderSessions = ledger
	}
	return closed
}

// ProviderSessionClosed reports whether id was retired for this lineage.
func (l *Lineage) ProviderSessionClosed(id string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return ProviderSessionTombstoned(l.ClosedProviderSessions,
		SessionOwner{Kind: SessionOwnerLineage, ID: l.ID}, id)
}
