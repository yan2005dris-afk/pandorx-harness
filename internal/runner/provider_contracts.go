package runner

import (
	"context"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/provider"
)

// The canonical provider contracts live in internal/provider (WU11 of issue
// #285, ADR 0051). These aliases keep the run_flow API stable until WU12
// consolidates the runner, so callers and tests do not change twice.

type (
	Provider                   = provider.Provider
	StreamingProvider          = provider.StreamingProvider
	ProviderRequest            = provider.ProviderRequest
	ProviderResponse           = provider.ProviderResponse
	ProviderCapabilitySet      = provider.ProviderCapabilitySet
	ProviderCapabilityReporter = provider.ProviderCapabilityReporter
	WorkspaceReader            = provider.WorkspaceReader
	SessionCloser              = provider.SessionCloser
	Turn                       = provider.Turn
	CapabilityRecords          = provider.CapabilityRecords
	ProviderFailure            = provider.ProviderFailure
	ProviderRateLimit          = provider.ProviderRateLimit
	ContextPackage             = provider.ContextPackage
	ContextWindow              = provider.ContextWindow
	BudgetEntry                = provider.BudgetEntry
	BudgetCharge               = provider.BudgetCharge
	BlockTruncation            = provider.BlockTruncation
	PackageTotals              = provider.PackageTotals
	ReportedUsage              = provider.ReportedUsage
	PackageProducer            = provider.PackageProducer
	FlowRef                    = provider.FlowRef
	ContextBlock               = provider.ContextBlock
	BlockSource                = provider.BlockSource
	ContextVariable            = provider.ContextVariable
)

const (
	ProviderAuthFailed            = provider.ProviderAuthFailed
	ProviderProjectTrustRequired  = provider.ProviderProjectTrustRequired
	ProviderCapabilityUnavailable = provider.ProviderCapabilityUnavailable
	ProviderRateLimited           = provider.ProviderRateLimited
	DelegatedRoleEnv              = provider.DelegatedRoleEnv
	ContextPackageSchema          = provider.ContextPackageSchema
)

// ProviderReadsWorkspace reports whether the provider can read the workspace.
func ProviderReadsWorkspace(p Provider) bool { return provider.ProviderReadsWorkspace(p) }

// CapabilitiesOf reports the optional capabilities of p.
func CapabilitiesOf(p Provider) ProviderCapabilitySet { return provider.CapabilitiesOf(p) }

// DelegatedRoleFrom returns the role assigned by the harness to this invocation.
func DelegatedRoleFrom(ctx context.Context) string { return provider.DelegatedRoleFrom(ctx) }

// withDelegatedRole carries the delegated role in the context.
func withDelegatedRole(ctx context.Context, role string) context.Context {
	return provider.WithDelegatedRole(ctx, role)
}

// RateLimitOf extracts the typed rate-limit signal from an error chain.
func RateLimitOf(err error) (*ProviderRateLimit, bool) { return provider.RateLimitOf(err) }

// RateLimitBeforeEffect reports whether err carries a rate limit proven to
// have happened before any provider work started.
func RateLimitBeforeEffect(err error) bool { return provider.RateLimitBeforeEffect(err) }

// ParseRetryAfter parses an HTTP Retry-After value (delay seconds or a date).
func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	return provider.ParseRetryAfter(value, now)
}

// HashPrompt is the versioned hash of exact prompt bytes.
func HashPrompt(prompt string) string { return provider.HashPrompt(prompt) }

// contentHash is the versioned SHA-256 of the provider package hashes.
func contentHash(text string) string { return provider.HashPrompt(text) }

// recordReported keeps the provider's own counts in the call manifest.
func recordReported(pkg *ContextPackage, resp ProviderResponse) {
	provider.RecordReported(pkg, resp)
}
