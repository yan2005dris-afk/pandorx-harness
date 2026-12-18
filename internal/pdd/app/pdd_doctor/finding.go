// Package pdd_doctor checks the pdd/ directory for stale items using
// deterministic rules and optionally applies unambiguous fixes.
package pdd_doctor

// Rule identifies which check produced a finding.
type Rule int

const (
	RuleUnknown Rule = iota
	R1               // branch merged or slug in commits on develop
	R2               // same slug in both active and archive (duplicate)
	R3               // item in active with status: done or section 9 filled
	R4               // Status value does not match the canonical column
	R5               // Revision field invalid, duplicated or out of int64 range
	R6               // refinement approval pending after its decision, or a lagging mirror
	R7               // execution run disagrees with its approval, job or task revision
	R8               // chat conversation is unreadable, unattributed or unsequenced
	R9               // human checkpoint or its answer command is inconsistent
)

func (r Rule) String() string {
	switch r {
	case R1:
		return "R1"
	case R2:
		return "R2"
	case R3:
		return "R3"
	case R4:
		return "R4"
	case R5:
		return "R5"
	case R6:
		return "R6"
	case R7:
		return "R7"
	case R8:
		return "R8"
	case R9:
		return "R9"
	default:
		return "Unknown"
	}
}

// Suggestion describes the recommended action for a finding.
type Suggestion int

const (
	SuggestionUnknown Suggestion = iota
	SuggestionMoveToArchive
	SuggestionRemoveFromActive
	SuggestionReviewManually
	SuggestionUpdateStatus
	SuggestionReconcileApproval
)

func (s Suggestion) String() string {
	switch s {
	case SuggestionMoveToArchive:
		return "move to pdd/archive/"
	case SuggestionRemoveFromActive:
		return "remove from pdd/active/ (archive copy exists)"
	case SuggestionReviewManually:
		return "review manually"
	case SuggestionUpdateStatus:
		return "update Status to match the PDD column"
	case SuggestionReconcileApproval:
		return "retry the approval or run import-pdd to reconcile"
	default:
		return "unknown"
	}
}

// Finding is a single stale-item report produced by the doctor check.
type Finding struct {
	Rule       Rule
	Path       string // relative path from workspace root, e.g. "pdd/active/foo.md"
	Suggestion Suggestion
	Detail     string // human-readable explanation
}

// AutoFixable returns true when the finding can be safely auto-fixed
// without human judgment (R2 and R3 only).
func (f Finding) AutoFixable() bool {
	return f.Rule == R2 || f.Rule == R3 || f.Rule == R4
}
