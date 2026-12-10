// Package providers hosts the provider adapters the run_flow runtime
// resolves provider_refs against: claude, gemini, mock, antigravity.
//
// Each provider is a small package that implements the run_flow.Provider
// port. The desktop App constructs the active provider set per call and
// passes it into run_flow.Run.
package providers
