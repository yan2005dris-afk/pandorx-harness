package delegate_jobs

import (
	"context"
	"errors"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// ErrGroupNotFound is returned when a group identifier is unknown.
var ErrGroupNotFound = errors.New("job group not found")

// GroupRepository persists group metadata, ordered events, and PR publication
// deduplication independently of any one worker process.
type GroupRepository interface {
	Group(ctx context.Context, groupID string) (*project.DelegateJobGroup, error)
	ListGroup(ctx context.Context, groupID string) ([]project.DelegateJob, error)
	ListGroupEvents(ctx context.Context, groupID string, cursor int64, limit int) ([]project.DelegateJobGroupEvent, error)
	RecordPRPublished(ctx context.Context, event project.PRPublishedEvent) (bool, error)
	// PRPublishedOwner returns the group that first recorded repo/PR/SHA.
	PRPublishedOwner(ctx context.Context, repository string, number int, sha string) (string, error)
}
