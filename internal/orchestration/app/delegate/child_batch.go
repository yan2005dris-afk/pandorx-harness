package delegate

import (
	"fmt"
	"slices"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// ChildBatchLimit is the cap that rejected a child batch at admission.
type ChildBatchLimit string

const (
	ChildBatchLimitDepth       ChildBatchLimit = "max_depth"
	ChildBatchLimitChildren    ChildBatchLimit = "max_children_per_job"
	ChildBatchLimitDescendants ChildBatchLimit = "max_descendants_total"
	ChildBatchLimitQueue       ChildBatchLimit = "max_queued"
	ChildBatchLimitCycle       ChildBatchLimit = "acyclicity"
)

// ChildBatchRejectedError reports a batch refused before any mutation; the
// parent stays needs_input because a refusal is not a cancellation.
type ChildBatchRejectedError struct {
	Limit   ChildBatchLimit
	Allowed int
	Needed  int
	Missing int
}

func (e *ChildBatchRejectedError) Error() string {
	switch e.Limit {
	case ChildBatchLimitCycle:
		return "delegate: the delegation tree around the parent contains a cycle; repair the child-batch decisions before approving, or reject the batch with --reject so the parent resumes with the reason (nothing was decided)"
	case ChildBatchLimitDepth:
		return fmt.Sprintf("delegate: child batch would reach depth %d, over max_depth %d; raise delegation.max_depth in the shared configuration or reject the batch with --reject so the parent resumes with the reason", e.Needed, e.Allowed)
	case ChildBatchLimitChildren:
		return fmt.Sprintf("delegate: child batch has %d units, over max_children_per_job %d; split the batch or raise delegation.max_children_per_job, or reject it with --reject so the parent resumes with the reason", e.Needed, e.Allowed)
	case ChildBatchLimitDescendants:
		return fmt.Sprintf("delegate: child batch would leave %d descendants, over max_descendants_total %d (%d do not fit); raise delegation.max_descendants_total or reject the batch with --reject so the parent resumes with the reason", e.Needed, e.Allowed, e.Missing)
	case ChildBatchLimitQueue:
		return fmt.Sprintf("delegate: child batch needs %d queue slots but only %d are available (%d do not fit); wait for the worker to drain, raise --max-queued, or reject the batch with --reject", e.Needed, e.Allowed, e.Missing)
	default:
		return fmt.Sprintf("delegate: child batch rejected by %s (allowed %d, needed %d)", e.Limit, e.Allowed, e.Needed)
	}
}

// ChildBatchAdmission is the measured context of one approval, built by the command from the derived tree (WU3), the batch Jobs and the queue, so the policy below stays pure.
type ChildBatchAdmission struct {
	// Decided is true when a child-batch decision already exists: the batch
	// was authorized once, so tree limits are not re-evaluated on repair.
	Decided bool
	// ParentDepth is the number of batch edges above the parent; the root
	// orchestrator is depth 0.
	ParentDepth int
	// Descendants is the units already below the parent: Jobs plus native
	// ledger units without a Job row.
	Descendants int
	// Truncated and CyclicParent report the cycle signs of the walk: a cut
	// subtree and the parent appearing among its own ancestors.
	Truncated    bool
	CyclicParent bool
	// Pending is how many units of this batch still need dispatch; already
	// dispatched units are part of Descendants, so a retry asks for the same
	// total instead of double counting.
	Pending int
	// Queued and MaxQueued are the queue occupancy and cap; MaxQueued 0 is
	// unlimited, as in the worker.
	Queued    int
	MaxQueued int
}

// ValidateChildBatch decides admission of one batch before any mutation: depth of the children it would create,
// units of the proposal, whole subtree below the parent, and queue capacity of the units still to dispatch.
// Zero limits fall back to the conservative defaults, exactly as the configuration resolution does.
func ValidateChildBatch(parent *project.DelegateJob, proposal project.ChildDelegationProposal, limits governance.DelegationLimitsConfig, admission ChildBatchAdmission) error {
	if parent == nil {
		return fmt.Errorf("delegate: child batch needs a parent job")
	}
	if len(proposal.Units) == 0 {
		return fmt.Errorf("delegate: child batch has no units")
	}
	if err := limits.Validate(); err != nil {
		return err
	}
	limits = governance.DefaultDelegationLimitsConfig().Merge(limits)
	if !admission.Decided {
		if admission.Truncated || admission.CyclicParent {
			return &ChildBatchRejectedError{Limit: ChildBatchLimitCycle}
		}
		if needed := admission.ParentDepth + 1; needed > limits.MaxDepth {
			return &ChildBatchRejectedError{Limit: ChildBatchLimitDepth, Allowed: limits.MaxDepth, Needed: needed}
		}
		if units := len(proposal.Units); units > limits.MaxChildrenPerJob {
			return &ChildBatchRejectedError{Limit: ChildBatchLimitChildren, Allowed: limits.MaxChildrenPerJob, Needed: units}
		}
		if needed := admission.Descendants + admission.Pending; needed > limits.MaxDescendantsTotal {
			return &ChildBatchRejectedError{Limit: ChildBatchLimitDescendants, Allowed: limits.MaxDescendantsTotal, Needed: needed, Missing: needed - limits.MaxDescendantsTotal}
		}
	}
	if proposal.Mode != "native" && admission.MaxQueued > 0 && admission.Pending > 0 {
		if needed := admission.Queued + admission.Pending; needed > admission.MaxQueued {
			return &ChildBatchRejectedError{Limit: ChildBatchLimitQueue, Allowed: admission.MaxQueued, Needed: needed, Missing: needed - admission.MaxQueued}
		}
	}
	return nil
}

// InheritChildRequest derives one child request from its parent Job instead of
// from defaults: the child never gets more than the parent (ADR 0035 §4).
//
// Skills are the parent's, required capabilities include the parent's, priority
// and attempts are the parent's (both are caps), review is never downgraded, PR
// review is never inherited, and the correction budget carries the parent's cap
// so execute can take the tightest of it and the child ticket's.
func InheritChildRequest(parent *project.DelegateJob, unit project.ChildDelegationUnit, parentBudget int) Request {
	task := unit.Task
	if task == "" {
		task = "Execute approved PDD item " + unit.Ticket + " as " + unit.Role
	}
	authorizePRReview := false
	request := Request{
		Role: unit.Role, Task: task, Ticket: unit.Ticket, Background: true,
		AuthorizePRReview: &authorizePRReview,
		BudgetLines:       max(parentBudget, 0),
	}
	if parent == nil {
		return request
	}
	request.Skills = slices.Clone(parent.Skills)
	request.RequiredCapabilities = slices.Clone(parent.RequiredCapabilities)
	request.Priority = parent.Priority
	request.MaxAttempts = parent.MaxAttempts
	request.ExecutionTimeout = inheritedExecutionTimeout(parent.ExecutionTimeoutMS)
	request.ExecutionBudget = parent.ExecutionBudget()
	reviewApproval := parent.ReviewApprovalRequired()
	request.RequireReviewApproval = &reviewApproval
	return request
}

// RemainingChildBudget tightens a child's budget to what the parent has left.
// The child inherits the remaining budget, not the declared maximum, so a
// retry or a sibling cannot reset the spend (ADR 0046 D1).
func RemainingChildBudget(parent *project.DelegateJob, usage sdomain.ExecutionUsage) sdomain.ExecutionBudget {
	if parent == nil {
		return sdomain.ExecutionBudget{}
	}
	return parent.ExecutionBudget().Remaining(usage)
}

// inheritedExecutionTimeout gives a child its parent's effective budget: the
// child is never more lax than the parent. A parent with 0 (disabled) imposes
// no cap, so the child resolves its own default instead of inheriting "no
// timeout".
func inheritedExecutionTimeout(parentMS int64) *time.Duration {
	if parentMS <= 0 {
		return nil
	}
	timeout := time.Duration(parentMS) * time.Millisecond
	return &timeout
}

// effectiveBudgetLines takes the tightest correction-budget cap; 0 (and any
// negative value) means "no cap", so it never tightens the other one.
func effectiveBudgetLines(ticketBudget, inherited int) int {
	effective := 0
	for _, value := range []int{ticketBudget, inherited} {
		if value > 0 && (effective == 0 || value < effective) {
			effective = value
		}
	}
	return effective
}

// DescendantUnits counts the units of a reconstructed subtree below its root:
// one per dispatched Job plus every ledger unit that has no Job row, which is
// how native units are represented. It is the number max_descendants_total
// caps.
func DescendantUnits(tree delegate_jobs.DelegationTree) int {
	jobs := make(map[string]bool, len(tree.Nodes))
	for _, node := range tree.Nodes[min(1, len(tree.Nodes)):] {
		jobs[node.JobID] = true
	}
	total := len(jobs)
	for _, batch := range tree.Batches {
		for _, unit := range batch.Units {
			if unit.JobID != "" && jobs[unit.JobID] {
				continue
			}
			if unit.JobID != "" {
				jobs[unit.JobID] = true
			}
			total++
		}
	}
	return total
}
