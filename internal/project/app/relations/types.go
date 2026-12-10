// Package relations defines typed links between project, PDD, GitHub, and
// global-knowledge records. A reference identifies a record; it never embeds
// that record's body.
package relations

import (
	"fmt"
	"regexp"
	"strings"
)

type Scope string

const (
	ScopeProject   Scope = "project"
	ScopeKnowledge Scope = "knowledge"
	ScopeExternal  Scope = "external"
)

type Kind string

const (
	KindDecision          Kind = "decision"
	KindWorkLog           Kind = "worklog"
	KindPDDFeature        Kind = "pdd_feature"
	KindPDDTask           Kind = "pdd_task"
	KindPDDSpec           Kind = "pdd_spec"
	KindPDDWorkItem       Kind = "pdd_work_item"
	KindPDDPlan           Kind = "pdd_plan"
	KindPDDApply          Kind = "pdd_apply"
	KindPDDReview         Kind = "pdd_review"
	KindLineage           Kind = "lineage"
	KindReceipt           Kind = "receipt"
	KindKnowledgeItem     Kind = "knowledge_item"
	KindGitHubIssue       Kind = "github_issue"
	KindGitHubPullRequest Kind = "github_pull_request"
)

type Reference struct {
	Scope Scope  `json:"scope"`
	Kind  Kind   `json:"kind"`
	ID    string `json:"id"`
}

var (
	githubIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$`)
	pddIDPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	pddItemIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*#[ST][0-9]+$`)
)

func (r Reference) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("reference id is required")
	}
	if strings.TrimSpace(r.ID) != r.ID {
		return fmt.Errorf("reference id must not have surrounding whitespace")
	}
	for _, ch := range r.ID {
		if ch < 0x20 || ch == 0x7f {
			return fmt.Errorf("reference id contains a control character")
		}
	}

	switch r.Scope {
	case ScopeProject:
		switch r.Kind {
		case KindDecision, KindWorkLog, KindLineage, KindReceipt:
			return nil
		case KindPDDTask, KindPDDSpec:
			if !pddItemIDPattern.MatchString(r.ID) {
				return fmt.Errorf("PDD item reference id %q must be feature#Tn or feature#Sn", r.ID)
			}
			return nil
		case KindPDDFeature, KindPDDWorkItem, KindPDDPlan, KindPDDApply, KindPDDReview:
			if !pddIDPattern.MatchString(r.ID) {
				return fmt.Errorf("PDD reference id %q is not a valid slug", r.ID)
			}
			return nil
		default:
			return fmt.Errorf("kind %q is not valid in project scope", r.Kind)
		}
	case ScopeKnowledge:
		if r.Kind != KindKnowledgeItem {
			return fmt.Errorf("kind %q is not valid in knowledge scope", r.Kind)
		}
		return nil
	case ScopeExternal:
		if r.Kind != KindGitHubIssue && r.Kind != KindGitHubPullRequest {
			return fmt.Errorf("kind %q is not valid in external scope", r.Kind)
		}
		if !githubIDPattern.MatchString(r.ID) {
			return fmt.Errorf("GitHub reference id %q must be owner/repo#number", r.ID)
		}
		return nil
	default:
		return fmt.Errorf("unknown reference scope %q", r.Scope)
	}
}

type RelationType string

const (
	RelationDependsOn   RelationType = "depends_on"
	RelationDecidedBy   RelationType = "decided_by"
	RelationSupersedes  RelationType = "supersedes"
	RelationEvidencedBy RelationType = "evidenced_by"
	RelationRelatedTo   RelationType = "related_to"
)

func (t RelationType) Valid() bool {
	switch t {
	case RelationDependsOn, RelationDecidedBy, RelationSupersedes, RelationEvidencedBy, RelationRelatedTo:
		return true
	default:
		return false
	}
}

type Provenance string

const (
	ProvenanceUser  Provenance = "user"
	ProvenanceAgent Provenance = "agent"
)

type Relation struct {
	Source     Reference    `json:"source"`
	Type       RelationType `json:"type"`
	Target     Reference    `json:"target"`
	Provenance Provenance   `json:"provenance"`
	Evidence   string       `json:"evidence,omitempty"`
}

func (r Relation) Validate() error {
	if err := r.Source.Validate(); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	if err := r.Target.Validate(); err != nil {
		return fmt.Errorf("target: %w", err)
	}
	if !r.Type.Valid() {
		return fmt.Errorf("unknown relation type %q", r.Type)
	}
	if r.Source == r.Target {
		return fmt.Errorf("a record cannot relate to itself")
	}
	if r.Source.Scope == ScopeExternal {
		return fmt.Errorf("external records cannot own relations")
	}
	if r.Source.Scope == ScopeKnowledge && r.Target.Scope == ScopeProject {
		return fmt.Errorf("global knowledge relations cannot point into project scope")
	}
	if r.Provenance != ProvenanceUser && r.Provenance != ProvenanceAgent {
		return fmt.Errorf("relation provenance must be user or agent")
	}
	if strings.TrimSpace(r.Evidence) != r.Evidence {
		return fmt.Errorf("relation evidence must not have surrounding whitespace")
	}
	return nil
}

// Key returns a deterministic, scope-aware identifier for a reference.
func (r Reference) Key() string {
	return string(r.Scope) + ":" + string(r.Kind) + ":" + r.ID
}

// Normalize orders the endpoints of symmetric relations to prevent duplicate
// rows with reversed endpoints. Directed relation types retain their order.
func (r Relation) Normalize() Relation {
	// Keep cross-scope relations owned by their source scope; only reorder
	// endpoints when both records have the same owner database.
	if r.Type == RelationRelatedTo && r.Source.Scope == r.Target.Scope && r.Target.Key() < r.Source.Key() {
		r.Source, r.Target = r.Target, r.Source
	}
	return r
}
