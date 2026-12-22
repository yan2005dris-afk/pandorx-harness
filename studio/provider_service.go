package main

import (
	"fmt"

	"github.com/yan2005dris-afk/pandorx/pkg/config"
)

// ProviderService projects the provider catalog and the role-to-model mapping
// for Studio. It reads the configuration of the machine and of the opened
// workspace, assigns the model of a role, and never returns credentials:
// pkg/config only projects ids, labels, prices and availability.
type ProviderService struct {
	workspace *WorkspaceService
}

// NewProviderService returns the service bound by main.
func NewProviderService(workspace *WorkspaceService) *ProviderService {
	return &ProviderService{workspace: workspace}
}

// dir resolves the workspace of the reads and writes: the opened project, or
// the current directory when none is open.
func (s *ProviderService) dir() string {
	if s.workspace != nil {
		if opened := s.workspace.Workspace(); opened != "" {
			return opened
		}
	}
	return "."
}

// Providers reads the catalog and the effective role assignments.
func (s *ProviderService) Providers() (config.Catalog, error) {
	catalog, err := config.Read(s.dir())
	if err != nil {
		return config.Catalog{}, fmt.Errorf("providers: %w", err)
	}
	return catalog, nil
}

// AssignRole persists the model of one role and returns the updated catalog.
func (s *ProviderService) AssignRole(role, model string) (config.Catalog, error) {
	catalog, err := config.AssignRoleModel(s.dir(), role, model)
	if err != nil {
		// AssignRoleModel already names the failing operation.
		return config.Catalog{}, err
	}
	return catalog, nil
}
