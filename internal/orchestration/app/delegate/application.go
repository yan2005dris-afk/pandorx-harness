package delegate

import (
	"context"
	"fmt"
)

// Service executes governed delegation requests through run_flow.
type Service struct {
	config Config
}

// NewService creates the shared delegation use case.
func NewService(config Config) *Service {
	config.ProjectWorkspace = projectWorkspace(config)
	return &Service{config: config}
}

// Execute runs or resumes a delegation using the configured ports.
func (s *Service) Execute(ctx context.Context, request Request) (Result, error) {
	if s == nil {
		return Result{}, ErrServiceNotConfigured
	}
	return execute(ctx, s.config, request)
}

func missingPort(message string) error {
	return fmt.Errorf("%s: %w", message, ErrPortUnavailable)
}

func newMaterializer(config Config, workspace string) (Materializer, error) {
	if config.MaterializerFactory == nil {
		return nil, missingPort("delegate: no materializer is configured")
	}
	materializer := config.MaterializerFactory.New(workspace)
	if materializer == nil {
		return nil, missingPort("delegate: materializer factory returned no materializer")
	}
	return materializer, nil
}
