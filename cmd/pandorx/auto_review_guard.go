package main

import (
	"fmt"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
)

// requireAutoReviewAuthorization refuses to skip the human review checkpoint
// unless the machine policy explicitly authorizes it.
//
// --auto-review (and --require-review-approval=false) is the one flag that
// removes a human decision from the flow, so the decision that permits it has
// to be explicit and readable back: `pandorx delegation allow --global
// --auto-review`. The project policy can restrict the delegation but never
// grant this: skipping the checkpoint is a trust decision of the machine.
func requireAutoReviewAuthorization(workspace string) error {
	machine, err := machineDelegationStore()
	if err != nil {
		return fmt.Errorf("the machine delegation policy: %w", err)
	}
	project := govfs.NewDelegationPolicyStoreFS(govfs.ProjectDelegationPolicyPath(workspace))
	decision, err := govfs.NewDelegationAuthorizerFS(machine, project).Decision()
	if err != nil {
		return fmt.Errorf("read the delegation policy: %w", err)
	}
	if !decision.Allowed || !decision.AutoReview {
		return fmt.Errorf("the human review checkpoint can only be skipped with an explicit machine decision: run `pandorx delegation allow --global --auto-review`")
	}
	return nil
}
