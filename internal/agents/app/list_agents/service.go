package list_agents

import agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

// Service provides registry listing and query operations for supported external agents.
type Service struct {
	descriptors []agents.Descriptor
}

// NewService creates a Service given a slice of agent descriptors.
func NewService(descriptors []agents.Descriptor) *Service {
	return &Service{descriptors: descriptors}
}

// Descriptors returns a copy of the registered agent descriptors.
func (s *Service) Descriptors() []agents.Descriptor {
	out := make([]agents.Descriptor, len(s.descriptors))
	copy(out, s.descriptors)
	return out
}
