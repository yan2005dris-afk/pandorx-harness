package delegate

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func childBatchProposal(units int, mode string) project.ChildDelegationProposal {
	proposal := project.ChildDelegationProposal{Mode: mode}
	for index := 0; index < units; index++ {
		proposal.Units = append(proposal.Units, project.ChildDelegationUnit{Role: "implementer", Ticket: string(rune('a' + index))})
	}
	return proposal
}

func rejectLimit(t *testing.T, err error) ChildBatchLimit {
	t.Helper()
	var rejected *ChildBatchRejectedError
	if !errors.As(err, &rejected) {
		t.Fatalf("error = %v, want a ChildBatchRejectedError", err)
	}
	if !strings.Contains(rejected.Error(), "--reject") {
		t.Fatalf("rejection %q does not tell the operator how to resume the parent", rejected.Error())
	}
	return rejected.Limit
}

func TestValidateChildBatchZeroLimitsAreTheDefaults(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent"}
	var zero governance.DelegationLimitsConfig
	if err := ValidateChildBatch(parent, childBatchProposal(8, "pandorx"), zero, ChildBatchAdmission{Pending: 8}); err != nil {
		t.Fatalf("eight units under defaults: %v", err)
	}
	if got := rejectLimit(t, ValidateChildBatch(parent, childBatchProposal(9, "pandorx"), zero, ChildBatchAdmission{Pending: 9})); got != ChildBatchLimitChildren {
		t.Fatalf("nine units rejected by %s, want max_children_per_job", got)
	}
	if got := rejectLimit(t, ValidateChildBatch(parent, childBatchProposal(1, "pandorx"), zero, ChildBatchAdmission{ParentDepth: 1, Pending: 1})); got != ChildBatchLimitDepth {
		t.Fatalf("depth 2 rejected by %s, want max_depth", got)
	}
	if got := rejectLimit(t, ValidateChildBatch(parent, childBatchProposal(1, "pandorx"), zero, ChildBatchAdmission{Descendants: 16, Pending: 1})); got != ChildBatchLimitDescendants {
		t.Fatalf("seventeenth descendant rejected by %s, want max_descendants_total", got)
	}
}

func TestValidateChildBatchAppliesEveryConfiguredLimit(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent"}
	limits := governance.DelegationLimitsConfig{MaxDepth: 2, MaxChildrenPerJob: 3, MaxDescendantsTotal: 5}
	tests := []struct {
		name      string
		units     int
		admission ChildBatchAdmission
		want      ChildBatchLimit
	}{
		{name: "depth fits edge", units: 1, admission: ChildBatchAdmission{ParentDepth: 1, Pending: 1}},
		{name: "depth exceeded", units: 1, admission: ChildBatchAdmission{ParentDepth: 2, Pending: 1}, want: ChildBatchLimitDepth},
		{name: "children fit", units: 3, admission: ChildBatchAdmission{Pending: 3}},
		{name: "children exceeded", units: 4, admission: ChildBatchAdmission{Pending: 4}, want: ChildBatchLimitChildren},
		{name: "descendants fit", units: 2, admission: ChildBatchAdmission{Descendants: 3, Pending: 2}},
		{name: "descendants exceeded", units: 2, admission: ChildBatchAdmission{Descendants: 4, Pending: 2}, want: ChildBatchLimitDescendants},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateChildBatch(parent, childBatchProposal(test.units, "pandorx"), limits, test.admission)
			if test.want == "" {
				if err != nil {
					t.Fatalf("ValidateChildBatch() = %v", err)
				}
				return
			}
			if got := rejectLimit(t, err); got != test.want {
				t.Fatalf("rejected by %s, want %s", got, test.want)
			}
		})
	}
}

func TestValidateChildBatchRejectsCyclesBeforeTrustingDepth(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent"}
	for name, admission := range map[string]ChildBatchAdmission{
		"truncated subtree": {ParentDepth: 1, Pending: 1, Truncated: true},
		"cyclic ancestors":  {ParentDepth: 1, Pending: 1, CyclicParent: true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := rejectLimit(t, ValidateChildBatch(parent, childBatchProposal(1, "pandorx"), governance.DefaultDelegationLimitsConfig(), admission)); got != ChildBatchLimitCycle {
				t.Fatalf("rejected by %s, want acyclicity", got)
			}
		})
	}
}

func TestValidateChildBatchQueuePreflight(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent"}
	limits := governance.DefaultDelegationLimitsConfig()
	if err := ValidateChildBatch(parent, childBatchProposal(2, "pandorx"), limits, ChildBatchAdmission{Pending: 2, Queued: 1, MaxQueued: 3}); err != nil {
		t.Fatalf("two units in two free slots: %v", err)
	}
	err := ValidateChildBatch(parent, childBatchProposal(2, "pandorx"), limits, ChildBatchAdmission{Pending: 2, Queued: 2, MaxQueued: 3})
	var rejected *ChildBatchRejectedError
	if !errors.As(err, &rejected) || rejected.Limit != ChildBatchLimitQueue || rejected.Missing != 1 {
		t.Fatalf("queue rejection = %v, want one missing slot", err)
	}
	if err := ValidateChildBatch(parent, childBatchProposal(2, "pandorx"), limits, ChildBatchAdmission{Pending: 0, Queued: 9, MaxQueued: 3}); err != nil {
		t.Fatalf("a fully dispatched retry must not be blocked by the queue: %v", err)
	}
	if err := ValidateChildBatch(parent, childBatchProposal(9, "native"), limits, ChildBatchAdmission{Pending: 9, Queued: 9, MaxQueued: 1}); err == nil {
		t.Fatal("native batch bypassed the children limit")
	}
	if err := ValidateChildBatch(parent, childBatchProposal(2, "native"), limits, ChildBatchAdmission{Pending: 2, Queued: 9, MaxQueued: 1}); err != nil {
		t.Fatalf("native batch must not be charged to the Pandorx queue: %v", err)
	}
}

func TestValidateChildBatchDecidedBatchIsNotReauthorized(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent"}
	limits := governance.DelegationLimitsConfig{MaxDepth: 1, MaxChildrenPerJob: 1, MaxDescendantsTotal: 1}
	admission := ChildBatchAdmission{Decided: true, ParentDepth: 5, Descendants: 9, Pending: 1, Truncated: true}
	if err := ValidateChildBatch(parent, childBatchProposal(3, "pandorx"), limits, admission); err != nil {
		t.Fatalf("decided batch blocked by a later limit: %v", err)
	}
}

func TestInheritChildRequestNeverGivesMoreThanTheParent(t *testing.T) {
	requireReview, authorizePRReview := true, true
	parent := &project.DelegateJob{
		ID: "parent", Role: "orchestrator",
		Skills:                []string{"go-testing", "pdd"},
		RequiredCapabilities:  []string{"live_output"},
		Priority:              7,
		MaxAttempts:           4,
		ExecutionTimeoutMS:    int64(30 * time.Minute / time.Millisecond),
		MaxTokens:             5_000,
		MaxCostUSD:            1.5,
		MaxTurns:              6,
		RequireReviewApproval: &requireReview,
		AuthorizePRReview:     &authorizePRReview,
	}
	child := InheritChildRequest(parent, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, 25)
	if child.Role != "implementer" || child.Ticket != "wu5" || !child.Background || child.Task == "" {
		t.Fatalf("child request = %+v, want the unit filled and background dispatch", child)
	}
	for _, skill := range child.Skills {
		if !slices.Contains(parent.Skills, skill) {
			t.Errorf("child skill %q is not the parent's", skill)
		}
	}
	for _, capability := range parent.RequiredCapabilities {
		if !slices.Contains(child.RequiredCapabilities, capability) {
			t.Errorf("child lost the parent capability %q", capability)
		}
	}
	if child.Priority > parent.Priority {
		t.Errorf("child priority %d outranks the parent %d", child.Priority, parent.Priority)
	}
	if effectiveMaxAttempts(child.MaxAttempts) > effectiveMaxAttempts(parent.MaxAttempts) {
		t.Errorf("child attempts %d exceed the parent effective %d", child.MaxAttempts, parent.MaxAttempts)
	}
	if child.ExecutionTimeout == nil || *child.ExecutionTimeout > parent.ExecutionTimeout() {
		t.Errorf("child execution timeout %v exceeds the parent %s", child.ExecutionTimeout, parent.ExecutionTimeout())
	}
	if child.RequireReviewApproval == nil || !*child.RequireReviewApproval {
		t.Errorf("child downgraded the parent review approval: %v", child.RequireReviewApproval)
	}
	if child.AuthorizePRReview == nil || *child.AuthorizePRReview {
		t.Errorf("child inherited the PR review authorization: %v", child.AuthorizePRReview)
	}
	if child.BudgetLines != 25 {
		t.Errorf("child budget = %d, want the parent cap 25", child.BudgetLines)
	}
	if child.ExecutionBudget != parent.ExecutionBudget() {
		t.Errorf("child execution budget = %+v, want the parent's %+v", child.ExecutionBudget, parent.ExecutionBudget())
	}
	if child.GroupID != "" || child.IdempotencyKey != "" {
		t.Errorf("the batch identity is the caller's: %+v", child)
	}
}

func TestInheritChildRequestKeepsTheParentReviewLevel(t *testing.T) {
	autoReview := false
	child := InheritChildRequest(&project.DelegateJob{ID: "parent", RequireReviewApproval: &autoReview}, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, 0)
	if child.RequireReviewApproval == nil || *child.RequireReviewApproval {
		t.Fatalf("child review = %v, want the parent's auto review: a child may never downgrade it", child.RequireReviewApproval)
	}
	// A job written before the option existed defaults to requiring review.
	legacy := InheritChildRequest(&project.DelegateJob{ID: "legacy"}, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, 0)
	if legacy.RequireReviewApproval == nil || !*legacy.RequireReviewApproval {
		t.Fatalf("legacy parent review = %v, want required", legacy.RequireReviewApproval)
	}
	if negative := InheritChildRequest(nil, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, -3); negative.BudgetLines != 0 || negative.AuthorizePRReview == nil || *negative.AuthorizePRReview {
		t.Fatalf("nil parent request = %+v, want no budget, no PR review and the safe defaults", negative)
	}
}

func TestInheritChildExecutionTimeoutNeverExceedsTheParent(t *testing.T) {
	child := InheritChildRequest(&project.DelegateJob{ID: "parent", ExecutionTimeoutMS: 90_000}, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, 0)
	if child.ExecutionTimeout == nil || *child.ExecutionTimeout != 90*time.Second {
		t.Fatalf("child execution timeout = %v, want the parent's 90s", child.ExecutionTimeout)
	}
	// A parent with 0 (disabled) imposes no cap: the child resolves its own
	// default instead of inheriting "no timeout".
	disabled := InheritChildRequest(&project.DelegateJob{ID: "parent"}, project.ChildDelegationUnit{Role: "implementer", Ticket: "wu5"}, 0)
	if disabled.ExecutionTimeout != nil {
		t.Fatalf("a parent without timeout imposed %v on the child", disabled.ExecutionTimeout)
	}
	if inheritedExecutionTimeout(-1) != nil {
		t.Fatal("a negative parent timeout must impose no cap")
	}
}

func TestEffectiveBudgetLinesTakesTheTightestCap(t *testing.T) {
	tests := []struct {
		name                    string
		ticket, inherited, want int
	}{
		{name: "neither caps", want: 0},
		{name: "ticket only", ticket: 30, want: 30},
		{name: "parent only", inherited: 20, want: 20},
		{name: "ticket tighter", ticket: 10, inherited: 20, want: 10},
		{name: "parent tighter than the ticket", ticket: 30, inherited: 20, want: 20},
		{name: "equal", ticket: 20, inherited: 20, want: 20},
		{name: "negative is no cap", ticket: 15, inherited: -1, want: 15},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := effectiveBudgetLines(test.ticket, test.inherited); got != test.want {
				t.Fatalf("effectiveBudgetLines(%d, %d) = %d, want %d", test.ticket, test.inherited, got, test.want)
			}
		})
	}
}

func TestDescendantUnitsCountsJobsAndNativeUnitsOnce(t *testing.T) {
	tree := delegate_jobs.DelegationTree{
		Nodes: []delegate_jobs.DelegationTreeNode{{JobID: "parent"}, {JobID: "child"}, {JobID: "grandchild"}},
		Batches: []delegate_jobs.DelegationTreeBatch{
			{Units: []delegate_jobs.DelegationTreeUnit{{JobID: "child"}, {JobID: "grandchild"}}},
			{Units: []delegate_jobs.DelegationTreeUnit{
				{Mode: project.ChildBatchModeNative, AgentID: "agent-1"},
				{Mode: project.ChildBatchModeNative, AgentID: "agent-1"},
				{JobID: "orphan"},
			}},
		},
	}
	if got := DescendantUnits(tree); got != 5 {
		t.Fatalf("DescendantUnits() = %d, want 2 jobs + 2 native + 1 orphan", got)
	}
}

func TestRemainingChildBudgetNeverExceedsTheParent(t *testing.T) {
	parent := &project.DelegateJob{ID: "parent", MaxTokens: 5_000, MaxCostUSD: 1.5, MaxTurns: 6}
	spent := sdomain.ExecutionUsage{Tokens: 1_000, CostUSD: 0.5, Turns: 2}
	want := sdomain.ExecutionBudget{MaxTokens: 4_000, MaxCostUSD: 1.0, MaxTurns: 4}
	if got := RemainingChildBudget(parent, spent); got != want {
		t.Fatalf("remaining child budget = %+v, want %+v", got, want)
	}
	if got := RemainingChildBudget(nil, spent); got != (sdomain.ExecutionBudget{}) {
		t.Fatalf("nil parent budget = %+v", got)
	}
}
