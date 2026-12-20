package project

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// workRolePattern is the shape of the role an entry names: the identifiers
// the catalog uses for its roles.
var workRolePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$`)

// SchemaWorkLogEntry is the JSON schema identifier of a persisted
// WorkLogEntry.
const SchemaWorkLogEntry = "pandorx.work_log_entry/v1"

// WorkKind classifies a unit of work. The kind is what a later session
// filters on when it looks for the work it has to continue.
type WorkKind string

const (
	// WorkKindTask is a feature or fix being implemented.
	WorkKindTask WorkKind = "task"
	// WorkKindDecision is a choice taken during the work.
	WorkKindDecision WorkKind = "decision"
	// WorkKindPlan is a plan for work not started yet.
	WorkKindPlan WorkKind = "plan"
	// WorkKindChange is a change applied to the repository.
	WorkKindChange WorkKind = "change"
	// WorkKindBlocker is something that stopped the work.
	WorkKindBlocker WorkKind = "blocker"
	// WorkKindNote is context worth keeping without an action attached.
	WorkKindNote WorkKind = "note"
	// WorkKindHandoff records that a ticket was handed out to someone. It
	// is not a unit of work: it is the record of the delivery, and it is
	// what tells a ticket apart from an ordinary dependency.
	WorkKindHandoff WorkKind = "handoff"
)

// WorkStatus tells whether the work is still open.
type WorkStatus string

const (
	// WorkStatusOpen means the work is planned but not started.
	WorkStatusOpen WorkStatus = "open"
	// WorkStatusInProgress means the work is under way.
	WorkStatusInProgress WorkStatus = "in_progress"
	// WorkStatusDone means the work finished.
	WorkStatusDone WorkStatus = "done"
	// WorkStatusBlocked means the work stopped on something.
	WorkStatusBlocked WorkStatus = "blocked"
)

// WorkContract is the interface of a unit of work: what it takes and what it
// produces, declared before anything runs.
//
// The references are never copies. The artifact that defines them belongs to
// the project, and a copy would drift from it. This is what lets the work be
// split: a task that declares its contract can be created before anything
// runs, and the task that waits for it can be planned against the contract
// instead of against a pasted prompt.
type WorkContract struct {
	// Artifact names the contract artifact of the project that defines the
	// interface, for example the path of the API contract.
	Artifact string `json:"artifact,omitempty"`

	// Input names what the work takes.
	Input string `json:"input,omitempty"`

	// Output names what the work produces.
	Output string `json:"output,omitempty"`
}

// Validate reports whether the contract declares an interface.
func (c WorkContract) Validate() error {
	for name, value := range map[string]string{"artifact": c.Artifact, "input": c.Input, "output": c.Output} {
		if strings.TrimSpace(value) != value {
			return fmt.Errorf("work contract: the %s has surrounding whitespace", name)
		}
	}
	if c.Input == "" && c.Output == "" {
		return fmt.Errorf("work contract: a contract declares an input or an output")
	}
	return nil
}

// NewWorkLogEntryID returns a unique identifier for an entry of the work log.
//
// The identifier only has to be unique inside one log, so random bytes are
// enough, and the prefix says what it is.
func NewWorkLogEntryID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("wl_%d", time.Now().UnixNano())
	}
	return "wl_" + hex.EncodeToString(b[:])
}

// WorkLogEntry is one unit of work recorded in the project. The log is
// append-only: an entry is never rewritten and never deleted, so the history
// of the project survives every session.
//
// An entry carries enough detail for a later session to continue without
// re-reading the repository: what was being done, the files involved, and
// whether it is still open.
type WorkLogEntry struct {
	// Schema is the JSON schema identifier. It defaults to
	// SchemaWorkLogEntry on save.
	Schema string `json:"schema"`

	// ID is the unique identifier of the entry.
	ID string `json:"id"`

	// Seq is the monotonic position of the entry in the log. It comes from
	// the store's own counter, never from the clock, so the order of the
	// log cannot depend on the wall clock.
	Seq uint64 `json:"seq"`

	// Kind classifies the work.
	Kind WorkKind `json:"kind"`

	// Title is the short searchable summary of the work.
	Title string `json:"title"`

	// Body is the detail a later session needs to continue the work.
	Body string `json:"body,omitempty"`

	// Files are the repository paths the work touches.
	Files []string `json:"files,omitempty"`

	// Tags are free-form labels used to group related work.
	Tags []string `json:"tags,omitempty"`

	// Status tells whether the work is still open.
	Status WorkStatus `json:"status"`

	// Contract declares what the work takes and what it produces, before
	// anything runs. It is what lets the work be split: the tasks that wait
	// for this one can be planned against the contract instead of against a
	// pasted prompt.
	Contract *WorkContract `json:"contract,omitempty"`

	// DependsOn are the entries this work waits for. The dependency says
	// what can run in parallel; it does not block the system. Blocking is a
	// decision of whoever needs the result now, not a property of the log.
	DependsOn []string `json:"depends_on,omitempty"`

	// Spec is the specification of the work: the context, the objective, the
	// requirements, the acceptance criteria, the tests and the deliverables.
	// It is what an agent receives when the work is delegated, and what
	// anyone checks the result against.
	Spec *jobs.WorkSpec `json:"spec,omitempty" yaml:"spec,omitempty"`

	// CorrectionBudgetLines is the cap of the correction cycle of this work,
	// measured in changed lines, the same unit the engine counts. Zero means
	// the default of the engine.
	//
	// The budget travels with the work: a ticket that does not carry one
	// inherits the default, and the lineage of the delegated work records the
	// cap that was in force, so the receipt says what the work was allowed.
	CorrectionBudgetLines int `json:"correction_budget_lines,omitempty" yaml:"correction_budget_lines,omitempty"`

	// ExecutionBudget caps tokens, cost and turns of a delegated run of this
	// work. It can only tighten the budget the request declares; zero
	// disables each limit (ADR 0046 D1).
	ExecutionBudget state.ExecutionBudget `json:"execution_budget,omitempty" yaml:"execution_budget,omitempty"`

	// Role is the role that should do the work: orchestrator, implementer,
	// reviewer, or one of the roles the catalog defines. It says what kind of
	// work the entry is, not which runtime will run it: the delegation
	// resolves the runtime from the role.
	Role string `json:"role,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

// Validate reports whether the entry is well formed, filling the defaults it
// can fill.
func (e *WorkLogEntry) Validate() error {
	if e == nil {
		return fmt.Errorf("work log entry: nil")
	}
	if e.Schema == "" {
		e.Schema = SchemaWorkLogEntry
	}
	if e.Schema != SchemaWorkLogEntry {
		return fmt.Errorf("work log entry: unsupported schema %q", e.Schema)
	}
	if strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("work log entry: ID is required")
	}
	switch e.Kind {
	case WorkKindTask, WorkKindDecision, WorkKindPlan, WorkKindChange, WorkKindBlocker, WorkKindNote, WorkKindHandoff:
	case "":
		return fmt.Errorf("work log entry: kind is required")
	default:
		return fmt.Errorf("work log entry: unknown kind %q", e.Kind)
	}
	switch e.Status {
	case WorkStatusOpen, WorkStatusInProgress, WorkStatusDone, WorkStatusBlocked:
	case "":
		return fmt.Errorf("work log entry: status is required")
	default:
		return fmt.Errorf("work log entry: unknown status %q", e.Status)
	}
	if strings.TrimSpace(e.Title) == "" {
		return fmt.Errorf("work log entry: title is required")
	}

	if e.Contract != nil {
		if err := e.Contract.Validate(); err != nil {
			return fmt.Errorf("work log entry %q: %w", e.ID, err)
		}
	}
	if e.Spec != nil {
		if err := e.Spec.Validate(); err != nil {
			return fmt.Errorf("work log entry %q: %w", e.ID, err)
		}
	}
	if e.CorrectionBudgetLines < 0 {
		return fmt.Errorf("work log entry %q: the correction budget cannot be negative", e.ID)
	}
	if err := e.ExecutionBudget.Validate(); err != nil {
		return fmt.Errorf("work log entry %q: %w", e.ID, err)
	}
	if e.Role != "" && !workRolePattern.MatchString(e.Role) {
		return fmt.Errorf("work log entry %q: invalid role %q", e.ID, e.Role)
	}
	seenDependency := make(map[string]bool, len(e.DependsOn))
	for _, dependency := range e.DependsOn {
		if strings.TrimSpace(dependency) != dependency || dependency == "" {
			return fmt.Errorf("work log entry %q: invalid dependency %q", e.ID, dependency)
		}
		if dependency == e.ID {
			return fmt.Errorf("work log entry %q: depends on itself", e.ID)
		}
		if seenDependency[dependency] {
			return fmt.Errorf("work log entry %q: duplicate dependency %q", e.ID, dependency)
		}
		seenDependency[dependency] = true
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	return nil
}

// IsOpen reports whether the work is still unfinished.
func (e *WorkLogEntry) IsOpen() bool {
	if e == nil {
		return false
	}
	return e.Status == WorkStatusOpen || e.Status == WorkStatusInProgress || e.Status == WorkStatusBlocked
}
