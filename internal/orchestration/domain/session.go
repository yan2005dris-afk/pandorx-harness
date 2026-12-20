package domain

import (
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
