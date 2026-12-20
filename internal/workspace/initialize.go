package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// Service orchestrates workspace initialization.
type Service struct{}

// NewService creates a Service.
func NewService() *Service { return &Service{} }

// Run creates the .pandorx/ directory inside req.Dir.
func (s *Service) Run(req Request) (*Result, error) {
	if req.Dir == "" {
		return nil, fmt.Errorf("workspace: Dir is required")
	}
	if err := initialize(req.Dir); err != nil {
		return nil, fmt.Errorf("workspace: initialize %s: %w", req.Dir, err)
	}
	return &Result{Path: req.Dir}, nil
}

// initialize creates the .pandorx/ directory inside dir, idempotently.
func initialize(dir string) error {
	if dir == "" {
		return fmt.Errorf("workspace directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dir, ".pandorx"), 0o700); err != nil {
		return fmt.Errorf("create .pandorx directory: %w", err)
	}
	return nil
}
