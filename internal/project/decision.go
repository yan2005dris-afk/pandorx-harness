package project

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SchemaDecision is the JSON schema identifier of a persisted Decision.
const SchemaDecision = "pandorx.decision/v1"

// Category groups a Decision inside the project memory buckets.
type Category string

const (
	// CategoryProcedure records a repeatable project workflow.
	CategoryProcedure Category = "procedure"
	// CategoryOther records an explicitly accepted category exception.
	CategoryOther Category = "other"
	// CategoryDecision is an architectural or design decision.
	CategoryDecision Category = "decision"
	// CategoryConvention is a coding convention learned in the project.
	CategoryConvention Category = "convention"
	// CategoryPattern is retained as a source-compatible alias for convention.
	CategoryPattern Category = CategoryConvention
	// CategoryProposal is an idea that has not been adopted.
	CategoryProposal Category = "proposal"
	// CategoryGotcha is a discovered edge case or peculiarity.
	CategoryGotcha Category = "gotcha"
	// CategoryConstraint is an invariant the project must preserve.
	CategoryConstraint Category = "constraint"
	// CategoryHistory records what happened.
	CategoryHistory Category = "history"
	// CategoryGitProfile is the git identity, remote and branch rules.
	CategoryGitProfile Category = "git_profile"
)

// MemoryState is the lifecycle state of a project memory.
type MemoryState string

const (
	MemoryStateApproved   MemoryState = "approved"
	MemoryStateProposed   MemoryState = "proposed"
	MemoryStateRejected   MemoryState = "rejected"
	MemoryStateDeprecated MemoryState = "deprecated"
	MemoryStateSuperseded MemoryState = "superseded"
)

// MemoryProvenance records who or what supplied a project-memory statement.
type MemoryProvenance string

const (
	MemoryProvenanceHumanConfirmed     MemoryProvenance = "human_confirmed"
	MemoryProvenanceRepositoryEvidence MemoryProvenance = "repository_evidence"
	MemoryProvenanceAgent              MemoryProvenance = "agent"
)

// Provenance records how a Decision was reached. It is the difference between
// an invariant the human stated and a fact the repository happens to show,
// and the agent must not confuse the two.
type Provenance string

const (
	// ProvenanceUser means the human was asked and answered.
	ProvenanceUser Provenance = "user"
	// ProvenanceDerived means the answer was read from repository
	// evidence and was never confirmed by a human.
	ProvenanceDerived Provenance = "derived"
	// ProvenanceConfirmed means the tool proposed an answer and the human
	// confirmed it.
	ProvenanceConfirmed Provenance = "confirmed"
)

// Stage identifies one of the eight onboarding stages of ADR 0009. Every
// project resolves every stage: either the human answered it, or the answer
// was derived from the repository.
type Stage string

const (
	StageSystemNature             Stage = "system_nature"
	StageScopeMVP                 Stage = "scope_mvp"
	StageConcurrencyLoad          Stage = "concurrency_load"
	StageDataArchitecture         Stage = "data_architecture"
	StageAuthSecurity             Stage = "auth_security"
	StageTestingStrategy          Stage = "testing_strategy"
	StageInfrastructureDeployment Stage = "infrastructure_deployment"
	StageObservability            Stage = "observability"
)

// Stages lists the eight stages in the order the wizard asks them.
var Stages = []Stage{
	StageSystemNature,
	StageScopeMVP,
	StageConcurrencyLoad,
	StageDataArchitecture,
	StageAuthSecurity,
	StageTestingStrategy,
	StageInfrastructureDeployment,
	StageObservability,
}

// StageNumber returns the one-based position of s in Stages.
func StageNumber(s Stage) (int, error) {
	for i, stage := range Stages {
		if stage == s {
			return i + 1, nil
		}
	}
	return 0, fmt.Errorf("decision: unknown stage %q", s)
}

// StageKey returns the key a stage decision is stored under inside the
// decisions bucket: "stage:01" through "stage:08".
func StageKey(s Stage) (string, error) {
	n, err := StageNumber(s)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("stage:%02d", n), nil
}

// StageFromKey resolves a stored key back to its stage.
func StageFromKey(key string) (Stage, error) {
	for _, stage := range Stages {
		k, err := StageKey(stage)
		if err != nil {
			return "", err
		}
		if k == key {
			return stage, nil
		}
	}
	return "", fmt.Errorf("decision: key %q is not a stage key", key)
}

// GotchaContent describes an observed problem and its resolution.
type GotchaContent struct {
	Symptom      string `json:"symptom"`
	RootCause    string `json:"root_cause"`
	Fix          string `json:"fix"`
	Verification string `json:"verification,omitempty"`
	Prevention   string `json:"prevention,omitempty"`
}

// Decision is one architectural statement about the project. The eight
// onboarding stages are stored as Decisions with a Stage set; a decision that
// was not produced by the onboarding interview has no Stage.
type Decision struct {
	// Schema is the JSON schema identifier. It defaults to
	// SchemaDecision on save.
	Schema string `json:"schema"`

	// ID is the key the decision is stored under. For a stage decision it
	// is "stage:01" through "stage:08".
	ID string `json:"id"`

	// Category is the project-memory bucket family of the decision.
	Category Category `json:"category"`

	// Importance is the category-adjusted ranking weight in [0,1]. Nil uses
	// the category default from memory ranking policy.
	Importance *float64 `json:"importance,omitempty"`

	// AccessCount and LastAccessedAt are updated together in one batch after a
	// flow uses this memory.
	AccessCount    int        `json:"access_count,omitempty"`
	LastAccessedAt *time.Time `json:"last_accessed_at,omitempty"`

	// State tracks whether the memory is approved for automatic recall.
	State MemoryState `json:"state,omitempty"`

	// SupersededBy links this memory to the replacing record.
	SupersededBy string `json:"superseded_by,omitempty"`

	// Version is the one-based version number in a supersession chain.
	Version int `json:"version,omitempty"`

	// Provenance identifies the origin of the memory lifecycle record.
	Provenance MemoryProvenance `json:"provenance,omitempty"`

	// OriginalCategory retains the source category when migration reclassifies a row.
	OriginalCategory Category `json:"original_category,omitempty"`

	// MigrationVersion identifies the migration that marked this record for review.
	MigrationVersion int `json:"migration_version,omitempty"`

	// NeedsReview excludes ambiguous migrated records from automatic recall.
	NeedsReview bool `json:"needs_review,omitempty"`

	// ReviewedBy records the human who resolved a migration review.
	ReviewedBy string `json:"reviewed_by,omitempty"`

	// ReviewedAt records when a human resolved a migration review.
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`

	// ReviewReason records why a human resolved a migration review.
	ReviewReason string `json:"review_reason,omitempty"`

	// Stage is the onboarding stage this decision answers, if any.
	Stage Stage `json:"stage,omitempty"`

	// Option is the selected option of the stage question, verbatim.
	Option string `json:"option,omitempty"`

	// Title is the short searchable summary.
	Title string `json:"title"`

	// Content is the markdown body. It feeds the human-readable
	// .pandorx/MEMORIES.md mirror that ADR 0007 mandates.
	Content string `json:"content"`

	// GotchaContent preserves the fields used to render a structured capture.
	GotchaContent *GotchaContent `json:"gotcha_content,omitempty"`

	// Justification is the business "why" behind the decision: the
	// rationale an AI agent must understand before touching this code.
	Justification string `json:"justification,omitempty"`

	// Guardrails are the inviolable constraints an AI agent must not
	// violate when implementing or modifying code covered by this
	// decision. An empty slice means no specific guardrails.
	Guardrails []string `json:"guardrails,omitempty"`

	// Source records how the decision was reached.
	Source Provenance `json:"source"`

	// Evidence cites the repository facts a decision rests on. A derived
	// decision must cite them and a decision the human made on their own
	// cannot: there is no repository fact behind a preference. A confirmed
	// decision carries the evidence it was confirmed against.
	Evidence []string `json:"evidence,omitempty"`

	// FollowUps are the answers to the conditional questions of the stage
	// question, when the chosen option has one.
	FollowUps []FollowUpAnswer `json:"follow_ups,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// FollowUpAnswer is the answer to a conditional question of a stage.
type FollowUpAnswer struct {
	// QuestionID identifies the question that was asked.
	QuestionID string `json:"question_id"`

	// Question is the text of the question that was asked.
	Question string `json:"question"`

	// Option is the letter of the chosen option.
	Option string `json:"option,omitempty"`

	// Label is the text of the chosen option.
	Label string `json:"label,omitempty"`

	// Detail is what the human wrote, when the option expected it.
	Detail string `json:"detail,omitempty"`
}

// Validate reports whether the decision is well formed. It fills the
// defaults it can fill and rejects the combinations that would make the
// provenance meaningless.
// DefaultImportance returns the default ranking importance for a memory category.
func DefaultImportance(category Category) float64 {
	if value, ok := map[Category]float64{CategoryDecision: 0.8, CategoryConstraint: 0.9, CategoryGitProfile: 0.9, CategoryConvention: 0.7, CategoryGotcha: 0.7, CategoryProposal: 0.4, CategoryHistory: 0.3}[category]; ok {
		return value
	}
	return 0.4
}

func (d *Decision) Validate() error {
	if d == nil {
		return fmt.Errorf("decision: nil")
	}
	if d.Schema == "" {
		d.Schema = SchemaDecision
	}
	if d.Schema != SchemaDecision {
		return fmt.Errorf("decision: unsupported schema %q", d.Schema)
	}
	if strings.TrimSpace(d.ID) == "" {
		return fmt.Errorf("decision: ID is required")
	}
	switch d.Category {
	case CategoryDecision, CategoryConvention, CategoryProposal, CategoryGotcha, CategoryConstraint, CategoryHistory, CategoryProcedure, CategoryOther, CategoryGitProfile:
	case "":
		return fmt.Errorf("decision: category is required")
	default:
		return fmt.Errorf("decision: unknown category %q", d.Category)
	}
	if d.Importance == nil {
		importance := DefaultImportance(d.Category)
		d.Importance = &importance
	} else if *d.Importance < 0 || *d.Importance > 1 {
		return fmt.Errorf("decision: importance must be between 0 and 1, got %v", *d.Importance)
	}
	if d.AccessCount < 0 {
		return fmt.Errorf("decision: access count cannot be negative")
	}
	if d.Version < 0 {
		return fmt.Errorf("decision: version cannot be negative")
	}
	if d.State == "" {
		d.State = MemoryStateApproved
	}
	switch d.State {
	case MemoryStateApproved, MemoryStateProposed, MemoryStateRejected, MemoryStateDeprecated, MemoryStateSuperseded:
	default:
		return fmt.Errorf("decision: unknown state %q", d.State)
	}
	switch d.Source {
	case ProvenanceUser, ProvenanceDerived, ProvenanceConfirmed:
	case "":
		return fmt.Errorf("decision: source is required")
	default:
		return fmt.Errorf("decision: unknown source %q", d.Source)
	}
	if d.Provenance == "" {
		switch d.Source {
		case ProvenanceUser, ProvenanceConfirmed:
			d.Provenance = MemoryProvenanceHumanConfirmed
		case ProvenanceDerived:
			d.Provenance = MemoryProvenanceRepositoryEvidence
		}
	}
	if d.Provenance != MemoryProvenanceHumanConfirmed && d.Provenance != MemoryProvenanceRepositoryEvidence && d.Provenance != MemoryProvenanceAgent {
		return fmt.Errorf("decision: unknown memory provenance %q", d.Provenance)
	}
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("decision: title is required")
	}
	if d.Stage != "" {
		key, err := StageKey(d.Stage)
		if err != nil {
			return err
		}
		if d.ID != key {
			return fmt.Errorf("decision: stage %q must be stored under %q, got %q", d.Stage, key, d.ID)
		}
	}
	if d.Source == ProvenanceDerived && len(d.Evidence) == 0 {
		return fmt.Errorf("decision: a derived decision must cite its evidence")
	}
	if d.Source == ProvenanceUser && len(d.Evidence) > 0 {
		return fmt.Errorf("decision: a decision the human made on their own cannot cite repository evidence")
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	if d.UpdatedAt.IsZero() {
		d.UpdatedAt = d.CreatedAt
	}
	return nil
}

// SortStages orders stage decisions by their stage number. Decisions without
// a stage keep their relative order at the end.
func SortStages(decisions []Decision) {
	sort.SliceStable(decisions, func(i, j int) bool {
		ni, oki := stageNumberOrZero(decisions[i].Stage)
		nj, okj := stageNumberOrZero(decisions[j].Stage)
		if oki && okj {
			return ni < nj
		}
		if oki != okj {
			return oki
		}
		return decisions[i].ID < decisions[j].ID
	})
}

func stageNumberOrZero(s Stage) (int, bool) {
	if s == "" {
		return 0, false
	}
	n, err := StageNumber(s)
	if err != nil {
		return 0, false
	}
	return n, true
}
