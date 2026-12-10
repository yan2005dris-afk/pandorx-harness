package report

import (
	"context"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// Store is where the artifacts live.
//
// The port is declared here and implemented by the disk adapter
// (internal/orchestration/adapters/artifacts): the use case never knows
// whether the tree lives on a disk, in a database or in a memory.
type Store interface {
	// SaveArtifact writes the artifact and returns the path it wrote to.
	SaveArtifact(ctx context.Context, artifact orchestration.Artifact) (string, error)
	// SaveTask writes the task specification and returns the path it wrote
	// to, or the existing path when the file already existed.
	SaveTask(ctx context.Context, slug, content string) (string, error)
	// ListArtifacts reports every artifact under the root of the store.
	ListArtifacts(ctx context.Context) ([]orchestration.ArtifactRef, error)
}
