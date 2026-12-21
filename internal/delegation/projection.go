package delegation

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// applyReviewApproval projects the review decision onto its task revision and
// closes the approval. Without a projector it closes with no task revision.
func applyReviewApproval(ctx context.Context, cfg runner.DelegateConfig, lineage *orchdomain.Lineage, approval pdd.Approval) error {
	taskRevision := int64(0)
	if cfg.Projector != nil {
		revision, err := cfg.Projector.Apply(ctx, approval, pdd.Projection{
			TaskSlug: approval.TaskSlug, LineageID: lineage.ID, ChatSessionID: lineage.ChatSessionID,
		})
		if err != nil {
			return err
		}
		taskRevision = revision
	}
	return pdd.MarkAppliedAt(ctx, cfg.Approvals, approval, taskRevision)
}
