package delegation

import (
	"context"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// DecideReview runs the governed review decision over one lineage: the same
// use case the CLI and the IPC broker share. The decision is an idempotent
// approval, so a repeated command returns its stored result instead of
// deciding twice.
func DecideReview(ctx context.Context, cfg DelegationConfig, ln *lineage.Lineage, decision, feedback, approvalKey string) (DelegateResult, error) {
	role := "implementer"
	if delegatedRole, ok := strings.CutPrefix(ln.FlowName, "delegate:"); ok && delegatedRole != "" {
		role = delegatedRole
	}
	return DelegationService(cfg).Execute(ctx, DelegateRequest{
		Role:           role,
		Task:           ln.Task,
		TargetID:       ln.ID,
		ReviewDecision: decision,
		ReviewFeedback: feedback,
		ApprovalKey:    approvalKey,
	})
}
