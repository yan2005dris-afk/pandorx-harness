// Package fs implements filesystem adapters for the project package.
package fs

import (
	"fmt"
	"os"
	"path/filepath"
)

// ArtifactWriterFS writes KDD artifacts (ADRs and project-context.md) to
// the workspace file system under pdd/context/.
//
// It satisfies the kdd.ArtifactWriter port.
type ArtifactWriterFS struct{}

// WriteDecisionADR writes one ADR markdown file under the decisions
// directory. The fileName already carries the ADR-000X.md naming decided
// by the KDD service; the adapter only persists it.
func (w *ArtifactWriterFS) WriteDecisionADR(dir string, fileName string, content string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("artifact writer: directory is required")
	}
	if fileName == "" {
		return "", fmt.Errorf("artifact writer: file name is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("artifact writer: create %s: %w", dir, err)
	}
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("artifact writer: write %s: %w", path, err)
	}
	return path, nil
}

// WriteProjectContext writes the unified project-context.md materialized
// view, replacing any previous content.
func (w *ArtifactWriterFS) WriteProjectContext(dir string, content string) error {
	if dir == "" {
		return fmt.Errorf("artifact writer: directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("artifact writer: create %s: %w", dir, err)
	}
	path := filepath.Join(dir, "project-context.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return fmt.Errorf("artifact writer: write %s: %w", path, err)
	}
	return nil
}
