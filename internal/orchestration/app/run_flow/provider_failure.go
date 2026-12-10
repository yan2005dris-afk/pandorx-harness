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
)
