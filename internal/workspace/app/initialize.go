package app

import (
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/workspace/domain"
)

// Service orchestrates workspace initialization.
type Service struct {
	initializer Initializer
}

// NewService creates a Service backed by the given Initializer.
func NewService(initializer Initializer) *Service {
	return &Service{initializer: initializer}
}

// Run creates the .pandorx/ directory inside req.Dir.
func (s *Service) Run(req domain.Request) (*domain.Result, error) {
	if req.Dir == "" {
		return nil, fmt.Errorf("workspace: Dir is required")
	}
	if s.initializer == nil {
		return nil, fmt.Errorf("workspace: initializer is required")
	}
	if err := s.initializer.Initialize(req.Dir); err != nil {
		return nil, fmt.Errorf("workspace: initialize %s: %w", req.Dir, err)
	}
	return &domain.Result{Path: req.Dir}, nil
}
