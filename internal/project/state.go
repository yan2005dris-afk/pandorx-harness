package project

import (
	"fmt"
	"strings"
	"time"
)

// SchemaProjectState is the JSON schema identifier of a persisted
// ProjectState.
const SchemaProjectState = "pandorx.project_state/v1"

// ProjectState says where the project stands. It is not the state of a run:
// the execution states of a flow (planning, implementing, reviewing,
// approved) belong to the lineage, and they say where one run is. This says
// where the project is, across sessions.
//
// It is the cursor that lets a session pick up the work the previous one
// left open.
type ProjectState struct {
	// Schema is the JSON schema identifier. It defaults to
	// SchemaProjectState on save.
	Schema string `json:"schema"`

	// Phase is the current phase of the project, in the words of the
	// project rather than a fixed enumeration.
	Phase string `json:"phase,omitempty"`

	// Summary is the one-sentence statement of where the project is.
	Summary string `json:"summary,omitempty"`

	// LastWorkSeq is the sequence of the last work log entry the state
	// accounts for. It is the resume pointer into the work log.
	LastWorkSeq uint64 `json:"last_work_seq"`

	// OpenWorkIDs are the identifiers of the work log entries that are
	// still open.
	OpenWorkIDs []string `json:"open_work_ids,omitempty"`

	UpdatedAt time.Time `json:"updated_at"`
}

// Validate reports whether the state is well formed, filling the defaults it
// can fill.
func (s *ProjectState) Validate() error {
	if s == nil {
		return fmt.Errorf("project state: nil")
	}
	if s.Schema == "" {
		s.Schema = SchemaProjectState
	}
	if s.Schema != SchemaProjectState {
		return fmt.Errorf("project state: unsupported schema %q", s.Schema)
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = time.Now().UTC()
	}
	return nil
}

// Touch sets UpdatedAt to now.
func (s *ProjectState) Touch() {
	s.UpdatedAt = time.Now().UTC()
}

// HasOpenWork reports whether the state lists any open work.
func (s *ProjectState) HasOpenWork() bool {
	return s != nil && len(s.OpenWorkIDs) > 0
}

// DecisionFor returns the decision that answers the given stage, or nil when
// the stage has not been resolved yet.
func DecisionFor(decisions []Decision, stage Stage) *Decision {
	for i := range decisions {
		if decisions[i].Stage == stage {
			return &decisions[i]
		}
	}
	return nil
}

// ResolvedStages returns the stages that have a decision among the given
// ones, in wizard order.
func ResolvedStages(decisions []Decision) []Stage {
	seen := make(map[Stage]bool, len(decisions))
	for _, d := range decisions {
		if d.Stage != "" {
			seen[d.Stage] = true
		}
	}
	out := make([]Stage, 0, len(Stages))
	for _, stage := range Stages {
		if seen[stage] {
			out = append(out, stage)
		}
	}
	return out
}

// UnresolvedStages returns the stages that have no decision among the given
// ones, in wizard order.
func UnresolvedStages(decisions []Decision) []Stage {
	seen := make(map[Stage]bool, len(decisions))
	for _, d := range decisions {
		if d.Stage != "" {
			seen[d.Stage] = true
		}
	}
	out := make([]Stage, 0, len(Stages))
	for _, stage := range Stages {
		if !seen[stage] {
			out = append(out, stage)
		}
	}
	return out
}

// DescribeStage returns the human-readable title of a stage.
func DescribeStage(s Stage) string {
	switch s {
	case StageSystemNature:
		return "Nature and domain of the system"
	case StageScopeMVP:
		return "Scope and MVP boundaries"
	case StageConcurrencyLoad:
		return "Concurrency, load and performance"
	case StageDataArchitecture:
		return "Data architecture and persistence"
	case StageAuthSecurity:
		return "Authentication and security"
	case StageTestingStrategy:
		return "Testing and quality strategy"
	case StageInfrastructureDeployment:
		return "Infrastructure and deployment"
	case StageObservability:
		return "Observability and monitoring"
	default:
		return string(s)
	}
}

// NormalizeLabel trims and lowercases a label so it can be compared
// case-insensitively.
func NormalizeLabel(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
