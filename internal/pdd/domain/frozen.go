package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// FrozenTask is the task snapshot captured when an execution is authorized:
// which store was read, which revision, and the hash of the exact content.
type FrozenTask struct {
	Slug           string         `json:"slug"`
	Representation Representation `json:"representation"`
	Revision       int64          `json:"revision"`
	Status         string         `json:"status"`
	PlanHash       string         `json:"plan_hash"`
}

// FrozenTaskHashVersion identifies the canonical task-content encoding.
const FrozenTaskHashVersion = "pandorx.pdd.task/v1"

// TaskContentHash returns the versioned SHA-256 of the task content.
func TaskContentHash(content []byte) string {
	sum := sha256.Sum256(append([]byte(FrozenTaskHashVersion+"\n"), content...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Drift compares a fresh read with the snapshot. Revision is reported before
// content: a newer revision explains a different hash, while equal revisions
// with different hashes are an edited document that kept its counter.
func (f FrozenTask) Drift(current FrozenTask) error {
	switch {
	case f.Slug != current.Slug:
		return &ContentDriftError{Slug: f.Slug, FrozenHash: f.PlanHash, CurrentHash: current.PlanHash}
	case f.Representation != current.Representation, f.Revision != current.Revision:
		return &RevisionDriftError{Slug: f.Slug, Frozen: f.Revision, Current: current.Revision}
	case f.PlanHash != current.PlanHash:
		return &ContentDriftError{Slug: f.Slug, FrozenHash: f.PlanHash, CurrentHash: current.PlanHash}
	}
	return nil
}

// Task read and drift errors: absence, ambiguity, column divergence and drift.
var (
	ErrTaskAbsent    = errors.New("PDD task not found")
	ErrTaskAmbiguous = errors.New("PDD task has more than one living document")
	ErrTaskDivergent = errors.New("PDD task document diverges from its column")
	ErrTaskDrift     = errors.New("PDD task drifted from the frozen snapshot")
)

// RevisionDriftError reports a task at another revision, or read from another
// representation with its own counter (ADR 0033 D3).
type RevisionDriftError struct {
	Slug            string
	Frozen, Current int64
}

func (e *RevisionDriftError) Error() string {
	return fmt.Sprintf("PDD task %q drifted: frozen revision %d, current %d; authorize the new revision explicitly", e.Slug, e.Frozen, e.Current)
}

func (e *RevisionDriftError) Unwrap() error { return ErrTaskDrift }

// ContentDriftError reports edited content under the frozen revision.
type ContentDriftError struct {
	Slug                    string
	FrozenHash, CurrentHash string
}

func (e *ContentDriftError) Error() string {
	return fmt.Sprintf("PDD task %q drifted: frozen content %s, current %s; authorize the new content explicitly", e.Slug, e.FrozenHash, e.CurrentHash)
}

func (e *ContentDriftError) Unwrap() error { return ErrTaskDrift }
