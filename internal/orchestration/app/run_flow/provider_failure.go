package run_flow

// ProviderFailure is a provider rejection safe to expose to clients.
type ProviderFailure struct {
	Code    string
	Message string
}

func (e *ProviderFailure) Error() string {
	return e.Code + ": " + e.Message
}

const (
	ProviderAuthFailed           = "provider_auth_failed"
	ProviderProjectTrustRequired = "provider_project_trust_required"
	// ProviderRateLimited is the sanitized result code of a provider that
	// rejected the call with a rate limit. It never implies a retry: the
	// recovery policy decides from the typed BeforeEffect value.
	ProviderRateLimited = "provider_rate_limited"
)
