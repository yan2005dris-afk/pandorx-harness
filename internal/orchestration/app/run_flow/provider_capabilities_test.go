package run_flow_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/codex"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/junie"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/ollama"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/opencode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/testfake"
)

// init lets a copied test binary impersonate the fake CLI of a provider.
func init() { testfake.ExitIfFake() }

// knownCapabilities is the closed vocabulary the descriptor table publishes:
// the test never repeats the list.
var knownCapabilities = run_flow.KnownProviderCapabilities()

func providersUnderTest() []run_flow.Provider {
	return []run_flow.Provider{
		claude.New(),
		opencode.New(),
		junie.New(),
		antigravity.New(),
		codex.New(),
		devin.New(),
		mcode.New(),
		minimax.NewProvider(""),
		gemini.New(gemini.NewHTTPAPIStrategy("")),
		ollama.New(),
	}
}

// TestProviderCapabilities documents the declaration of every adapter. It is
// the readable table, not the conformance proof: the tests below observe the
// behavior each declaration promises.
func TestProviderCapabilities(t *testing.T) {
	// opencode reads the workspace only when its CLI binary is available, so
	// the table pins a fake binary instead of depending on the host install.
	opencodeBin := testfake.Install(t, t.TempDir(), "opencode", testfake.Spec{})
	tests := []struct {
		name     string
		provider run_flow.Provider
		want     run_flow.ProviderCapabilitySet
	}{
		{name: "claude", provider: claude.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "opencode", provider: opencode.NewWithBinary(opencodeBin), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "junie", provider: junie.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "antigravity", provider: antigravity.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "codex", provider: codex.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "devin", provider: devin.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "mcode", provider: mcode.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true, WorkspaceReading: true}},
		{name: "minimax api", provider: minimax.NewProvider(""), want: run_flow.ProviderCapabilitySet{}},
		{name: "gemini api", provider: gemini.New(gemini.NewHTTPAPIStrategy("")), want: run_flow.ProviderCapabilitySet{}},
		{name: "ollama", provider: ollama.New(), want: run_flow.ProviderCapabilitySet{CapabilityRecords: true, WorkspaceReading: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := run_flow.CapabilitiesOf(tt.provider); got != tt.want {
				t.Errorf("CapabilitiesOf() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestRequiredCapabilitiesFollowDeclarations proves the consumer has no
// fail-open path: every adapter accepts a requirement exactly when it declares
// the capability, and rejects the rest with the sanitized typed error.
func TestRequiredCapabilitiesFollowDeclarations(t *testing.T) {
	for _, provider := range providersUnderTest() {
		provider := provider
		t.Run(provider.Name(), func(t *testing.T) {
			declared := run_flow.DeclaredCapabilities(provider)
			for _, capability := range knownCapabilities {
				err := run_flow.ValidateRequiredCapabilities(provider, []string{capability})
				if declared[capability] {
					if err != nil {
						t.Errorf("declared %q but the requirement failed: %v", capability, err)
					}
					continue
				}
				var unavailable *run_flow.CapabilityUnavailableError
				if !errors.As(err, &unavailable) {
					t.Errorf("undeclared %q: error = %v, want *CapabilityUnavailableError", capability, err)
					continue
				}
				if unavailable.Code() != run_flow.ProviderCapabilityUnavailable {
					t.Errorf("undeclared %q: code = %q, want %q", capability, unavailable.Code(), run_flow.ProviderCapabilityUnavailable)
				}
				if unavailable.Provider != provider.Name() {
					t.Errorf("undeclared %q: error names provider %q, want %q", capability, unavailable.Provider, provider.Name())
				}
				if !strings.Contains(err.Error(), capability) {
					t.Errorf("undeclared %q: error %q does not name the capability", capability, err)
				}
			}
		})
	}
}

// TestZeroCapabilitiesMeanNone pins D3: a provider that declares nothing
// supports nothing. The zero value is "none", never "unknown" or "assume yes".
func TestZeroCapabilitiesMeanNone(t *testing.T) {
	noWorkspace := false
	provider := mock.New() // implements no ProviderCapabilityReporter
	provider.ReadsWorkspaceFlag = &noWorkspace
	if got := run_flow.CapabilitiesOf(provider); got != (run_flow.ProviderCapabilitySet{}) {
		t.Fatalf("CapabilitiesOf(provider without reporter) = %#v, want the zero set", got)
	}
	for _, capability := range knownCapabilities {
		err := run_flow.ValidateRequiredCapabilities(provider, []string{capability})
		var unavailable *run_flow.CapabilityUnavailableError
		if !errors.As(err, &unavailable) {
			t.Errorf("requirement %q on a provider without declarations: error = %v, want *CapabilityUnavailableError", capability, err)
			continue
		}
		if len(unavailable.Missing) != 1 || unavailable.Missing[0] != capability {
			t.Errorf("requirement %q: missing = %v, want [%q]", capability, unavailable.Missing, capability)
		}
	}
}

// TestUnknownCapabilityIsRejected pins that the vocabulary is closed: an
// unknown name is an error, not an implicit capability.
func TestUnknownCapabilityIsRejected(t *testing.T) {
	if _, err := run_flow.NormalizeRequiredCapabilities([]string{"telepathy"}); err == nil || !strings.Contains(err.Error(), "telepathy") {
		t.Fatalf("NormalizeRequiredCapabilities(unknown) = %v, want an error naming the capability", err)
	}
	if err := run_flow.ValidateRequiredCapabilities(antigravity.New(), []string{"telepathy"}); err == nil {
		t.Fatal("ValidateRequiredCapabilities(unknown) = nil, want an error")
	}
}

// TestWorkspaceReadingComesFromTheBehaviorPort proves workspace_reading is in
// the closed vocabulary and that WorkspaceReader owns the fact: a provider that
// reads the workspace satisfies the requirement, one that does not is rejected
// with the sanitized code, and a reporter cannot claim what it does not
// implement.
func TestWorkspaceReadingComesFromTheBehaviorPort(t *testing.T) {
	if !slices.Contains(run_flow.KnownProviderCapabilities(), run_flow.ProviderCapabilityWorkspaceReading) {
		t.Fatal("workspace_reading is not in the capability vocabulary")
	}

	if err := run_flow.ValidateRequiredCapabilities(claude.New(), []string{run_flow.ProviderCapabilityWorkspaceReading}); err != nil {
		t.Fatalf("a provider that reads the workspace rejected the requirement: %v", err)
	}
	if got := run_flow.CapabilitiesOf(mock.New()); !got.WorkspaceReading {
		t.Fatalf("a provider without a reporter but with WorkspaceReader = %#v, want workspace_reading", got)
	}

	nonReader := minimax.NewProvider("")
	err := run_flow.ValidateRequiredCapabilities(nonReader, []string{run_flow.ProviderCapabilityWorkspaceReading})
	var unavailable *run_flow.CapabilityUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Code() != run_flow.ProviderCapabilityUnavailable {
		t.Fatalf("a provider that does not read the workspace: error = %v, want %s", err, run_flow.ProviderCapabilityUnavailable)
	}

	claimant := capabilityClaimant{}
	if got := run_flow.CapabilitiesOf(claimant); got.WorkspaceReading {
		t.Fatal("the reporter claimed workspace reading but the provider does not implement WorkspaceReader")
	}
}

// capabilityClaimant declares workspace reading without implementing the port
// that proves it.
type capabilityClaimant struct{}

func (capabilityClaimant) Name() string { return "claimant" }

func (capabilityClaimant) Complete(context.Context, run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	return run_flow.ProviderResponse{}, nil
}

func (capabilityClaimant) CountChangedLines(_, _ string) int { return 0 }

func (capabilityClaimant) ProviderCapabilities() run_flow.ProviderCapabilitySet {
	return run_flow.ProviderCapabilitySet{WorkspaceReading: true}
}

// TestAntigravityDeclaresSession proves the declaration from behavior: the
// adapter resumes the conversation it is given, so it declares
// SessionContinuity.
func TestAntigravityDeclaresSession(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "agy", testfake.Spec{
		Stdout: `{"conversation_id":"conv-next","status":"SUCCESS","response":"hello world","usage":{"input_tokens":2,"output_tokens":2}}` + "\n",
	})
	provider := antigravity.NewWithBinary(bin)

	resp, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		Model:        "gemini",
		Prompt:       "new question",
		WorkspaceDir: t.TempDir(),
		SessionID:    "conv-previous",
		History:      []run_flow.Turn{{Role: "user", Content: "old question"}, {Role: "assistant", Content: "old answer"}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if !resp.SessionResumed {
		t.Fatal("SessionResumed = false, want the provider to prove it resumed the session")
	}
	if !run_flow.DeclaredCapabilities(provider)[run_flow.ProviderCapabilitySessionContinuity] {
		t.Error("the adapter resumes a session but does not declare session_continuity")
	}
}

// TestOllamaDoesNotDeclareLiveOutput proves the declaration from behavior:
// the adapter never writes the live writer, so it does not declare
// LiveOutput.
func TestOllamaDoesNotDeclareLiveOutput(t *testing.T) {
	provider := ollama.New()
	provider.Mode = "cli"
	provider.Runner = func(context.Context, cliexec.Spec) (cliexec.Result, error) {
		return cliexec.Result{Stdout: "done"}, nil
	}

	var live bytes.Buffer
	if _, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		WorkspaceDir: t.TempDir(),
		Prompt:       "hola",
		Model:        "qwen2.5-coder:7b",
		LiveWriter:   &live,
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if live.Len() != 0 {
		t.Fatalf("live writer received %q, want nothing", live.String())
	}
	if run_flow.DeclaredCapabilities(provider)[run_flow.ProviderCapabilityLiveOutput] {
		t.Error("the adapter never streams but declares live_output")
	}
}

// TestDeclaredLiveOutputReachesTheWriter proves the positive side: an adapter
// that declares LiveOutput writes the CLI output to the request writer.
func TestDeclaredLiveOutputReachesTheWriter(t *testing.T) {
	bin := testfake.Install(t, t.TempDir(), "mcode", testfake.Spec{
		Stdout: `{"schemaVersion":1,"type":"exec.result","runId":"run","sessionId":"sess","status":"succeeded","output":"done"}` + "\n",
	})
	provider := mcode.NewWithBinary(bin)

	var live bytes.Buffer
	if _, err := provider.Complete(context.Background(), run_flow.ProviderRequest{
		Model: "MiniMax-M3", Prompt: "hola", LiveWriter: &live,
	}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if live.Len() == 0 {
		t.Error("the adapter declares live_output but wrote nothing to the live writer")
	}
	if !run_flow.DeclaredCapabilities(provider)[run_flow.ProviderCapabilityLiveOutput] {
		t.Error("the adapter streams but does not declare live_output")
	}
}

// TestHTTPProvidersDoNotDeclareRecords proves the declaration from behavior:
// the HTTP adapters' materializers are no-ops, so they declare no records and
// a requirement over them fails before the provider is invoked.
func TestHTTPProvidersDoNotDeclareRecords(t *testing.T) {
	providers := []run_flow.Provider{
		gemini.New(gemini.NewHTTPAPIStrategy("")),
		minimax.NewProvider(""),
	}
	for _, provider := range providers {
		provider := provider
		t.Run(provider.Name(), func(t *testing.T) {
			if run_flow.DeclaredCapabilities(provider)[run_flow.ProviderCapabilityRecords] {
				t.Fatal("the materializer is a no-op but the adapter declares capability_records")
			}
			err := run_flow.ValidateRequiredCapabilities(provider, []string{run_flow.ProviderCapabilityRecords})
			var unavailable *run_flow.CapabilityUnavailableError
			if !errors.As(err, &unavailable) {
				t.Fatalf("requirement capability_records: error = %v, want *CapabilityUnavailableError", err)
			}
			if unavailable.Code() != run_flow.ProviderCapabilityUnavailable {
				t.Errorf("code = %q, want %q", unavailable.Code(), run_flow.ProviderCapabilityUnavailable)
			}
			if unavailable.Provider != provider.Name() {
				t.Errorf("error names provider %q, want %q", unavailable.Provider, provider.Name())
			}
		})
	}
}
