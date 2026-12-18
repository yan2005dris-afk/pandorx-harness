package delegate

import (
	"context"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

// applyReviewApproval projects the review decision onto its task revision and
// closes the approval. Without a projector it closes with no task revision.
func applyReviewApproval(ctx context.Context, cfg Config, lineage *orchdomain.Lineage, approval pdddomain.Approval) error {
	taskRevision := int64(0)
	if cfg.Projector != nil {
		revision, err := cfg.Projector.Apply(ctx, approval, refinement.Projection{
			TaskSlug: approval.TaskSlug, LineageID: lineage.ID, ChatSessionID: lineage.ChatSessionID,
		})
		if err != nil {
			return err
		}
		taskRevision = revision
	}
	return refinement.MarkAppliedAt(ctx, cfg.Approvals, approval, taskRevision)
}
