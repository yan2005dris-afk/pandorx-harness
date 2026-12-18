package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RunState is the durable lifecycle state of an ExecutionRun. It is not the
// Job state: a run survives attempts, leases and human resumes (ADR 0040 D7).
type RunState string

const (
	RunStateAuthorized    RunState = "authorized"
	RunStateDispatched    RunState = "dispatched"
	RunStateRunning       RunState = "running"
	RunStatePaused        RunState = "paused"
	RunStateSucceeded     RunState = "succeeded"
	RunStateFailed        RunState = "failed"
	RunStateCancelled     RunState = "cancelled"
	RunStateExpired       RunState = "expired"
	RunStateIndeterminate RunState = "indeterminate"
)

// Valid reports whether s is one of the states fixed by ADR 0040 D7.
func (s RunState) Valid() bool {
	switch s {
	case RunStateAuthorized, RunStateDispatched, RunStateRunning, RunStatePaused,
		RunStateSucceeded, RunStateFailed, RunStateCancelled, RunStateExpired, RunStateIndeterminate:
		return true
	}
	return false
}

// TaskRepresentation names the store the frozen task content was read from.
type TaskRepresentation string

const (
	TaskRepresentationMarkdown TaskRepresentation = "markdown"
	TaskRepresentationSQLite   TaskRepresentation = "sqlite"
)

// FrozenTask is the task identity and content hash captured when the run was
// authorized. Dispatch never re-resolves it from mutable storage (ADR 0040 D2).
type FrozenTask struct {
	Slug           string
	Representation TaskRepresentation
	Revision       int64
	Status         string
	PlanHash       string
}

// AuthorizationBasis names the durable evidence that authorized a run.
type AuthorizationBasis string

const (
	// AuthorizationBasisApproval consumes an applied A35 approval whose task
	// revision matches the frozen one.
	AuthorizationBasisApproval AuthorizationBasis = "approval"
	// AuthorizationBasisLegacyTaskStatus is the explicit compatibility window
	// for tasks without refinement history; a human retires it.
	AuthorizationBasisLegacyTaskStatus AuthorizationBasis = "legacy_task_status"
)

// Authorization records the decision that authorized the run: the basis, the
// consumed approval and the delegation policy outcome (ADR 0040 D3).
type Authorization struct {
	Basis      AuthorizationBasis
	ApprovalID string
	Scope      string
	Source     string
	Reason     string
}

// RunReferences are opaque links to the existing execution identities. They
// imply no cardinality: each is filled as a fact is confirmed (ADR 0040 D1).
type RunReferences struct {
	JobID     string
	AttemptID string
	LineageID string
	StepID    string
}

// ExecutionRun is the durable, authorized execution of a frozen task revision.
type ExecutionRun struct {
	ID             string
	Task           FrozenTask
	Authorization  Authorization
	References     RunReferences
	IdempotencyKey string
	RequestHash    string
	State          RunState
	Generation     int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// NewRunID returns an opaque run identifier ("run_" + 128 random bits).
func NewRunID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "run_" + hex.EncodeToString(b[:]), nil
}

// ExecutionRequestHashVersion identifies the canonical run-request encoding.
// Any change to the fields or their meaning must bump it.
const ExecutionRequestHashVersion = "pandorx.execution.request/v1"

// CanonicalRequestHash returns the versioned SHA-256 of the frozen
// authorization. The idempotency key and the lifecycle fields are excluded, so
// a retry of the same authorization hashes equally and a different frozen task
// never collides with it (ADR 0040 D4).
func (r ExecutionRun) CanonicalRequestHash() (string, error) {
	if strings.TrimSpace(r.Task.Slug) == "" || strings.TrimSpace(r.Task.PlanHash) == "" {
		return "", errors.New("execution run: task slug and plan hash are required to hash the request")
	}
	payload, err := json.Marshal([]any{
		ExecutionRequestHashVersion,
		r.Task.Slug, string(r.Task.Representation), r.Task.Revision, r.Task.Status, r.Task.PlanHash,
		string(r.Authorization.Basis), r.Authorization.ApprovalID,
		r.Authorization.Scope, r.Authorization.Source, r.Authorization.Reason,
	})
	if err != nil {
		return "", fmt.Errorf("execution run: encode request hash: %w", err)
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Validate checks the fields every persisted run must carry.
func (r ExecutionRun) Validate() error {
	switch {
	case !strings.HasPrefix(r.ID, "run_") || len(r.ID) == len("run_"):
		return fmt.Errorf("execution run: invalid id %q", r.ID)
	case strings.TrimSpace(r.Task.Slug) == "":
		return fmt.Errorf("execution run %s: task slug is required", r.ID)
	case r.Task.Representation != TaskRepresentationMarkdown && r.Task.Representation != TaskRepresentationSQLite:
		return fmt.Errorf("execution run %s: invalid task representation %q", r.ID, r.Task.Representation)
	case r.Task.Revision < 0:
		return fmt.Errorf("execution run %s: task revision must be >= 0", r.ID)
	case strings.TrimSpace(r.Task.PlanHash) == "":
		return fmt.Errorf("execution run %s: plan hash is required", r.ID)
	case r.Authorization.Basis != AuthorizationBasisApproval && r.Authorization.Basis != AuthorizationBasisLegacyTaskStatus:
		return fmt.Errorf("execution run %s: invalid authorization basis %q", r.ID, r.Authorization.Basis)
	case r.Authorization.Basis == AuthorizationBasisApproval && strings.TrimSpace(r.Authorization.ApprovalID) == "":
		return fmt.Errorf("execution run %s: approval basis requires an approval id", r.ID)
	case r.Authorization.Basis == AuthorizationBasisLegacyTaskStatus && strings.TrimSpace(r.Authorization.Reason) == "":
		return fmt.Errorf("execution run %s: legacy basis requires a reason", r.ID)
	case strings.TrimSpace(r.IdempotencyKey) == "":
		return fmt.Errorf("execution run %s: idempotency key is required", r.ID)
	case strings.TrimSpace(r.RequestHash) == "":
		return fmt.Errorf("execution run %s: request hash is required", r.ID)
	case !r.State.Valid():
		return fmt.Errorf("execution run %s: invalid state %q", r.ID, r.State)
	case r.Generation < 0:
		return fmt.Errorf("execution run %s: generation must be >= 0", r.ID)
	}
	return nil
}
