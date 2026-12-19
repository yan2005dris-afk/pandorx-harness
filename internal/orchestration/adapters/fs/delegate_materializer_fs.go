package fs

import (
	"fmt"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// DelegateMaterializerFactoryFS creates filesystem materializers for a workspace.
type DelegateMaterializerFactoryFS struct{}

// New creates a materializer rooted at workspace.
func (DelegateMaterializerFactoryFS) New(workspace string) delegate.Materializer {
	return &DelegateMaterializerFS{root: workspace}
}

// DelegateMaterializerFS writes run outputs and tickets into the immutable,
// content-addressed artifact store of the workspace (ADR 0047 D1-D3/D7).
// The step or ticket id is provenance, not the path: equal content is stored
// once and the returned path is the object a consumer can read.
type DelegateMaterializerFS struct {
	root string
}

func (m *DelegateMaterializerFS) Materialize(_, content string) (string, error) {
	return m.materializeFile("outputs", content)
}

func (m *DelegateMaterializerFS) MaterializeTicket(_, content string) (string, error) {
	return m.materializeFile("tickets", content)
}

func (m *DelegateMaterializerFS) materializeFile(owner, content string) (string, error) {
	store, err := storage.NewArtifactStore(filepath.Join(m.root, ".pandorx", "artifacts"), owner)
	if err != nil {
		return "", fmt.Errorf("delegate: open the %s store: %w", owner, err)
	}
	ref, err := store.Write("text/markdown", []byte(content))
	if err != nil {
		return "", fmt.Errorf("delegate: store the %s: %w", owner, err)
	}
	path, err := store.Path(ref)
	if err != nil {
		return "", fmt.Errorf("delegate: resolve the path of the %s: %w", owner, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("delegate: resolve the path of the %s: %w", owner, err)
	}
	return abs, nil
}

var _ delegate.MaterializerFactory = DelegateMaterializerFactoryFS{}
var _ delegate.Materializer = (*DelegateMaterializerFS)(nil)
