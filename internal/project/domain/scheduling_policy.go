package domain

// SchedulingPolicy is the claim-side view of the shared scheduling section:
// the capacity limits every worker of a workspace database applies (a
// workspace is one database). Zero means unlimited, so the zero policy
// reproduces the historical claim behavior.
type SchedulingPolicy struct {
	GlobalLimit    int            // leased jobs of the whole database
	ProviderLimits map[string]int // leased jobs per provider name
	// ModelLimits caps leased jobs per model. Keys are either "provider/model"
	// (one pair) or a bare "model" (every provider of that model); when both
	// match, the strictest limit wins.
	ModelLimits map[string]int
}

// HasCapacityLimits reports whether any capacity limit is configured. Without
// limits the claim keeps its historical priority/FIFO behavior.
func (p SchedulingPolicy) HasCapacityLimits() bool {
	if p.GlobalLimit > 0 {
		return true
	}
	for _, limits := range []map[string]int{p.ProviderLimits, p.ModelLimits} {
		for _, limit := range limits {
			if limit > 0 {
				return true
			}
		}
	}
	return false
}

// GlobalSaturated reports whether active leased jobs already fill the global
// limit.
func (p SchedulingPolicy) GlobalSaturated(active int) bool {
	return p.GlobalLimit > 0 && active >= p.GlobalLimit
}

// ProviderLimit returns the limit of a provider scope (0 = unlimited).
func (p SchedulingPolicy) ProviderLimit(provider string) int {
	if provider == "" {
		return 0
	}
	return p.ProviderLimits[provider]
}

// ProviderSaturated reports whether a provider scope has no free slot.
func (p SchedulingPolicy) ProviderSaturated(provider string, active int) bool {
	limit := p.ProviderLimit(provider)
	return limit > 0 && active >= limit
}

// ModelLimit returns the strictest limit that applies to a provider/model
// pair (0 = unlimited). A "provider/model" key scopes the pair and a bare
// "model" key scopes the model across providers.
func (p SchedulingPolicy) ModelLimit(provider, model string) int {
	if provider == "" || model == "" {
		return 0
	}
	limit := p.ModelLimits[provider+"/"+model]
	if broad := p.ModelLimits[model]; broad > 0 && (limit <= 0 || broad < limit) {
		limit = broad
	}
	return limit
}

// ModelSaturated reports whether a provider/model scope has no free slot.
func (p SchedulingPolicy) ModelSaturated(provider, model string, active int) bool {
	limit := p.ModelLimit(provider, model)
	return limit > 0 && active >= limit
}
