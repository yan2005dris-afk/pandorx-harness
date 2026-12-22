package main

import (
	"fmt"

	"github.com/yan2005dris-afk/pandorx/pkg/config"
)

// ProviderService projects the provider catalog and the role-to-model mapping
// for Studio. It reads the configuration of the machine and of the opened
// workspace and never returns credentials: pkg/config only projects ids,
// labels, prices and availability.
type ProviderService struct {
	workspace *WorkspaceService
}

// NewProviderService returns the service bound by main.
func NewProviderService(workspace *WorkspaceService) *ProviderService {
	return &ProviderService{workspace: workspace}
}

// Providers reads the catalog and the effective role assignments. Without an
// opened project it reads the configuration of the current directory.
func (s *ProviderService) Providers() (config.Catalog, error) {
	dir := "."
	if s.workspace != nil {
		if opened := s.workspace.Workspace(); opened != "" {
			dir = opened
		}
	}
	catalog, err := config.Read(dir)
	if err != nil {
		return config.Catalog{}, fmt.Errorf("providers: %w", err)
	}
	return catalog, nil
}
