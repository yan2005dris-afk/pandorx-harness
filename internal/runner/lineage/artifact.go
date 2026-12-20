package lineage

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ArtifactStage is one stage of a work item.
type ArtifactStage string

const (
	// ArtifactStagePlan is the plan the orchestrator produced.
	ArtifactStagePlan ArtifactStage = "plan"
	// ArtifactStageApply is the work the implementer produced.
	ArtifactStageApply ArtifactStage = "apply"
	// ArtifactStageReview is the review the lenses produced.
	ArtifactStageReview ArtifactStage = "review"
	// ArtifactStageArchive is the completed and sealed work item.
	ArtifactStageArchive ArtifactStage = "archive"
)

// Kanban column directory names matching Shortcut Boards workflow.
const (
	KanbanColPlan     = "plan"
	KanbanColProgress = "progress"
	KanbanColReview   = "review"
	KanbanColArchive  = "archive"
)

// KanbanCard represents a work item card in the Shortcut-style board.
type KanbanCard struct {
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Column    string    `json:"column"`
	Path      string    `json:"path"`
	UpdatedAt time.Time `json:"updated_at"`
	Plan      string    `json:"plan,omitempty"`
	Apply     string    `json:"apply,omitempty"`
	Review    string    `json:"review,omitempty"`
}

// SlugMaxLength is the maximum length of the slug of a work item. The
// limit keeps the name of the folder short enough to read in a terminal
// and to paste in a path.
const SlugMaxLength = 48

// ArtifactMeta is one line of provenance of an artifact.
type ArtifactMeta struct {
	Key   string
	Value string
}

// Artifact is the report of one stage of one work item.
//
// It is a pure value: no I/O, no clock, no randomness. The moment it was
// written travels in UpdatedAt, set by whoever wrote it.
type Artifact struct {
	// WorkItem is the name of the item of work the stage belongs to.
	WorkItem string
	// Stage is the stage of the item this artifact reports.
	Stage ArtifactStage
	// Title is the headline of the report.
	Title string
	// Body is the content of the stage, verbatim.
	Body string
	// Meta is the provenance of the stage: provider, model, tokens, cost,
	// duration and the id of the step it came from.
	Meta []ArtifactMeta
	// UpdatedAt is the moment the artifact was written.
	UpdatedAt time.Time
}

// ArtifactRef is one artifact found in the tree.
type ArtifactRef struct {
	// WorkItem is the name of the item the artifact belongs to.
	WorkItem string
	// Slug is the name of the folder that holds the artifact.
	Slug string
	// Stage is the stage the artifact reports.
	Stage ArtifactStage
	// Path is where the artifact lives.
	Path string
	// UpdatedAt is the moment the file was written.
	UpdatedAt time.Time
}

// BoardEntry is one work item of the board.
type BoardEntry struct {
	// WorkItem is the name of the item.
	WorkItem string
	// Slug is the name of the folder of the item.
	Slug string
	// Stages are the stages that exist on disk, in flow order.
	Stages []ArtifactStage
	// UpdatedAt is the moment of the last write of the item.
	UpdatedAt time.Time
}

// Slug derives the name of the folder that holds the artifacts of a work
// item.
//
// The derivation is deterministic:
//
//  1. the name is lowercased;
//  2. the accents are stripped: the name is decomposed (NFD) and the
//     combining marks (category Mn) are dropped;
//  3. every character that is not an ASCII letter or digit becomes "-";
//  4. the repeated "-" collapse into one and the leading and the trailing
//     "-" are trimmed;
//  5. the result is truncated to SlugMaxLength characters and a trailing
//     "-" is trimmed again.
//
// A name that leaves nothing behind yields the empty string: the caller
// refuses it instead of writing into a nameless folder.
func Slug(workItem string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(norm.NFD.String(workItem)) {
		switch {
		case unicode.Is(unicode.Mn, r):
			// the accent the mark carries is dropped with the mark
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}

	slug := collapseDashes(b.String())
	slug = strings.Trim(slug, "-")
	if len(slug) > SlugMaxLength {
		slug = strings.TrimRight(slug[:SlugMaxLength], "-")
	}
	return slug
}

// Validate reports whether the artifact can be written.
//
// Every rejection carries its own message: a caller that refuses an
// artifact has to say which part of it was wrong.
func (a Artifact) Validate() error {
	if strings.TrimSpace(a.WorkItem) == "" {
		return fmt.Errorf("artifact: work item is required")
	}
	switch a.Stage {
	case ArtifactStagePlan, ArtifactStageApply, ArtifactStageReview:
	default:
		return fmt.Errorf("artifact: unknown stage %q", a.Stage)
	}
	if strings.TrimSpace(a.Title) == "" {
		return fmt.Errorf("artifact: title is required")
	}
	if strings.TrimSpace(a.Body) == "" {
		return fmt.Errorf("artifact: body is required")
	}
	if Slug(a.WorkItem) == "" {
		return fmt.Errorf("artifact: work item %q leaves no slug", a.WorkItem)
	}
	return nil
}

// FileName returns the name of the file that holds the stage. An unknown
// stage has no file: the empty string says so.
func (s ArtifactStage) FileName() string {
	switch s {
	case ArtifactStagePlan:
		return "plan.md"
	case ArtifactStageApply:
		return "apply.md"
	case ArtifactStageReview:
		return "review.md"
	}
	return ""
}

// collapseDashes turns the runs of "-" into a single "-".
func collapseDashes(s string) string {
	var b strings.Builder
	previousDash := false
	for _, r := range s {
		if r == '-' {
			if previousDash {
				continue
			}
			previousDash = true
		} else {
			previousDash = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
