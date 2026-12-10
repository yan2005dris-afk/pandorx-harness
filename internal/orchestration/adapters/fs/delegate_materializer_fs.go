package fs

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
)

// DelegateMaterializerFactoryFS creates filesystem materializers for a workspace.
type DelegateMaterializerFactoryFS struct{}

// New creates a materializer rooted at workspace.
func (DelegateMaterializerFactoryFS) New(workspace string) delegate.Materializer {
	return &DelegateMaterializerFS{root: workspace}
}

type DelegateMaterializerFS struct {
	root string
}

func (m *DelegateMaterializerFS) Materialize(stepID, content string) (string, error) {
	return m.materializeFile("outputs", stepID, content)
}

func (m *DelegateMaterializerFS) MaterializeTicket(ticketID, content string) (string, error) {
	return m.materializeFile("tickets", ticketID, content)
}

func (m *DelegateMaterializerFS) materializeFile(dir, name, content string) (string, error) {
	root := filepath.Join(m.root, ".pandorx", dir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("delegate: create the directory of the %s: %w", dir, err)
	}
	path, err := filepath.Abs(filepath.Join(root, name+".md"))
	if err != nil {
		return "", fmt.Errorf("delegate: resolve the path of the %s: %w", dir, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("delegate: write the %s: %w", dir, err)
	}
	return path, nil
}

var _ delegate.MaterializerFactory = DelegateMaterializerFactoryFS{}
var _ delegate.Materializer = (*DelegateMaterializerFS)(nil)
