package delegation

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

// DelegateService executes governed delegation requests through the flow runner.
type DelegateService struct {
	config runner.DelegateConfig
}

// NewDelegateService creates the shared delegation use case.
func NewDelegateService(config runner.DelegateConfig) *DelegateService {
	config.ProjectWorkspace = runner.ProjectWorkspace(config)
	return &DelegateService{config: config}
}

// Execute runs or resumes a delegation using the configured ports.
func (s *DelegateService) Execute(ctx context.Context, request DelegateRequest) (DelegateResult, error) {
	if s == nil {
		return DelegateResult{}, runner.ErrServiceNotConfigured
	}
	return execute(ctx, s.config, request)
}

func missingPort(message string) error {
	return fmt.Errorf("%s: %w", message, runner.ErrPortUnavailable)
}

func newMaterializer(config runner.DelegateConfig, workspace string) (runner.Materializer, error) {
	if config.MaterializerFactory == nil {
		return nil, missingPort("delegate: no materializer is configured")
	}
	materializer := config.MaterializerFactory.New(workspace)
	if materializer == nil {
		return nil, missingPort("delegate: materializer factory returned no materializer")
	}
	return materializer, nil
}
