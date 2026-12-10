package list_agents

import agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

// RegistryProvider is the port providing agent descriptors.
type RegistryProvider interface {
	Registry() []agents.Descriptor
}
