package runner

import (
	"context"
	"fmt"
)

// DelegateService executes governed delegation requests through the flow runner.
type DelegateService struct {
	config DelegateConfig
}

// NewDelegateService creates the shared delegation use case.
func NewDelegateService(config DelegateConfig) *DelegateService {
	config.ProjectWorkspace = projectWorkspace(config)
	return &DelegateService{config: config}
}

// Execute runs or resumes a delegation using the configured ports.
func (s *DelegateService) Execute(ctx context.Context, request DelegateRequest) (DelegateResult, error) {
	if s == nil {
		return DelegateResult{}, ErrServiceNotConfigured
	}
	return execute(ctx, s.config, request)
}

func missingPort(message string) error {
	return fmt.Errorf("%s: %w", message, ErrPortUnavailable)
}

func newMaterializer(config DelegateConfig, workspace string) (Materializer, error) {
	if config.MaterializerFactory == nil {
		return nil, missingPort("delegate: no materializer is configured")
	}
	materializer := config.MaterializerFactory.New(workspace)
	if materializer == nil {
		return nil, missingPort("delegate: materializer factory returned no materializer")
	}
	return materializer, nil
}
