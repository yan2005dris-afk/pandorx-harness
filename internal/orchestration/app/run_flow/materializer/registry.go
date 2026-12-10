package materializer

import "sync"

// Registry maps provider names to their materializers.
type Registry struct {
	mu       sync.RWMutex
	entries  map[string]ProviderMaterializer
	default_ ProviderMaterializer
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		entries: make(map[string]ProviderMaterializer),
	}
}

// Register adds a materializer for the given provider.
func (r *Registry) Register(m ProviderMaterializer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[m.Provider()] = m
}

// Get returns the materializer for the given provider name.
// If no specific materializer is registered, it returns the default.
func (r *Registry) Get(provider string) (ProviderMaterializer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if m, ok := r.entries[provider]; ok {
		return m, true
	}
	if r.default_ != nil {
		return r.default_, true
	}
	return nil, false
}

// SetDefault sets the fallback materializer used when no specific
// materializer is registered for a provider.
func (r *Registry) SetDefault(m ProviderMaterializer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.default_ = m
}
