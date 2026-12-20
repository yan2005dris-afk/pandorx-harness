package lineage

import (
	"strings"
	"testing"
)

const versionedFlowYAML = `
schema: pandorx.flow/v1
version: "1"
name: versioned-flow
description: fixture for the canonical hash
providers:
  - name: planner
    provider: claude
    model: opus-4
  - name: worker
    provider: claude
    model: sonnet-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: planner
    prompt_template: "{{task}}"
  - name: code
    role: implementer
    provider_ref: worker
    prompt_template: "Implement: {{previous_output}}"
    depends_on: [plan]
    vars:
      zeta: last
      alpha: first
  - name: review
    role: reviewer
    provider_ref: worker
    prompt_template: "Review: {{previous_output}}"
    depends_on: [code]
    lenses:
      - reuse-cohesion
      - specs-contract
`

func mustParseFlow(t *testing.T, raw string) *FlowSpec {
	t.Helper()
	spec, err := ParseFlowSpec([]byte(raw))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	return spec
}

func mustFlowHash(t *testing.T, spec *FlowSpec) string {
	t.Helper()
	hash, err := spec.CanonicalHash()
	if err != nil {
		t.Fatalf("canonical hash: %v", err)
	}
	return hash
}

// cloneFlow deep-copies a spec so a mutation never leaks into the next case.
func cloneFlow(f *FlowSpec) *FlowSpec {
	out := *f
	out.Profiles = append([]string(nil), f.Profiles...)
	out.Providers = append([]ProviderRef(nil), f.Providers...)
	out.Steps = make([]StepSpec, len(f.Steps))
	for i, s := range f.Steps {
		out.Steps[i] = s
		out.Steps[i].Lenses = append([]string(nil), s.Lenses...)
		out.Steps[i].DependsOn = append([]string(nil), s.DependsOn...)
		if s.Vars != nil {
			vars := make(map[string]string, len(s.Vars))
			for k, v := range s.Vars {
				vars[k] = v
			}
			out.Steps[i].Vars = vars
		}
	}
	return &out
}

// TestCanonicalFlowHashIsStable pins that the same template always hashes the
// same across runs (map iteration) and platforms (the golden value of a fixed
// encoding).
func TestCanonicalFlowHashIsStable(t *testing.T) {
	spec := mustParseFlow(t, versionedFlowYAML)
	first := mustFlowHash(t, spec)
	for i := 0; i < 50; i++ {
		if got := mustFlowHash(t, spec); got != first {
			t.Fatalf("hash drifted on run %d: %s != %s", i, got, first)
		}
	}
	// The canonical encoding is JSON with sorted keys and no platform-
	// dependent data, so this constant must hold everywhere.
	const golden = "sha256:3e28092eff164cdb8929ec6fa3f181d9fbdc1194b1b716f6f24daab8f43fc380"
	if first != golden {
		t.Fatalf("canonical hash = %s, want %s", first, golden)
	}
}

func TestCanonicalFlowHashIgnoresNonExecutionContent(t *testing.T) {
	base := mustParseFlow(t, versionedFlowYAML)
	baseHash := mustFlowHash(t, base)

	sameHash := []struct {
		name   string
		mutate func(*FlowSpec)
	}{
		{"description", func(f *FlowSpec) { f.Description = "another description" }},
		{"provider order", func(f *FlowSpec) { f.Providers[0], f.Providers[1] = f.Providers[1], f.Providers[0] }},
		{"lens order", func(f *FlowSpec) {
			f.Steps[2].Lenses[0], f.Steps[2].Lenses[1] = f.Steps[2].Lenses[1], f.Steps[2].Lenses[0]
		}},
		{"lens case", func(f *FlowSpec) { f.Steps[2].Lenses[0] = strings.ToUpper(f.Steps[2].Lenses[0]) }},
	}
	for _, tt := range sameHash {
		t.Run(tt.name, func(t *testing.T) {
			changed := cloneFlow(base)
			tt.mutate(changed)
			if got := mustFlowHash(t, changed); got != baseHash {
				t.Fatalf("%s changed the hash: %s != %s", tt.name, got, baseHash)
			}
		})
	}

	t.Run("dependency order against itself", func(t *testing.T) {
		first, second := cloneFlow(base), cloneFlow(base)
		first.Steps[2].DependsOn = []string{"plan", "code"}
		second.Steps[2].DependsOn = []string{"code", "plan"}
		if a, b := mustFlowHash(t, first), mustFlowHash(t, second); a != b {
			t.Fatalf("dependency order changed the hash: %s != %s", a, b)
		}
	})
}

func TestCanonicalFlowHashTracksExecutionContent(t *testing.T) {
	base := mustParseFlow(t, versionedFlowYAML)
	baseHash := mustFlowHash(t, base)

	mutations := []struct {
		name   string
		mutate func(*FlowSpec)
	}{
		{"prompt text", func(f *FlowSpec) { f.Steps[1].PromptTemplate += "\nmore" }},
		{"provider runtime", func(f *FlowSpec) { f.Providers[0].Provider = "mock" }},
		{"provider model", func(f *FlowSpec) { f.Providers[0].Model = "other" }},
		{"provider ref name", func(f *FlowSpec) { f.Providers[0].Name = "renamed" }},
		{"provider profile", func(f *FlowSpec) { f.Providers[0].ProfileID = "backend-go" }},
		{"lens membership", func(f *FlowSpec) { f.Steps[2].Lenses = append(f.Steps[2].Lenses, "security-resilience") }},
		{"var value", func(f *FlowSpec) { f.Steps[1].Vars["alpha"] = "changed" }},
		{"var key", func(f *FlowSpec) { f.Steps[1].Vars["beta"] = f.Steps[1].Vars["alpha"] }},
		{"max tokens", func(f *FlowSpec) { f.MaxTokens = 1000 }},
		{"max cost", func(f *FlowSpec) { f.MaxCostUSD = 0.25 }},
		{"review plan", func(f *FlowSpec) { f.ReviewPlan = true }},
		{"profiles", func(f *FlowSpec) { f.Profiles = []string{"backend-go"} }},
		{"version", func(f *FlowSpec) { f.Version = "2" }},
		{"schema", func(f *FlowSpec) { f.Schema = "pandorx.flow/v2" }},
		{"step order", func(f *FlowSpec) { f.Steps[0], f.Steps[1] = f.Steps[1], f.Steps[0] }},
		{"step name", func(f *FlowSpec) { f.Steps[0].Name = "renamed" }},
		{"dependencies", func(f *FlowSpec) { f.Steps[2].DependsOn = append(f.Steps[2].DependsOn, "plan") }},
	}
	for _, tt := range mutations {
		t.Run(tt.name, func(t *testing.T) {
			changed := cloneFlow(base)
			tt.mutate(changed)
			if got := mustFlowHash(t, changed); got == baseHash {
				t.Fatalf("%s did not change the hash %s", tt.name, baseHash)
			}
		})
	}
}

func TestFlowSpecTemplateIdentityValidation(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{name: "legacy spec without schema or version", yaml: validFlowYAML},
		{name: "versioned spec", yaml: "schema: pandorx.flow/v1\nversion: \"1\"\n" + validFlowYAML},
		{name: "trimmed identity", yaml: "schema: \" pandorx.flow/v1 \"\nversion: \" 1 \"\n" + validFlowYAML},
		{name: "version without schema", yaml: "version: \"1\"\n" + validFlowYAML, wantErr: "requires schema"},
		{name: "schema without version", yaml: "schema: pandorx.flow/v1\n" + validFlowYAML, wantErr: "requires a version"},
		{name: "unknown schema", yaml: "schema: pandorx.flow/v2\nversion: \"1\"\n" + validFlowYAML, wantErr: "unknown schema"},
		{name: "unsafe version", yaml: "schema: pandorx.flow/v1\nversion: \"1 beta\"\n" + validFlowYAML, wantErr: "unsafe characters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseFlowSpec([]byte(tt.yaml))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ParseFlowSpec: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ParseFlowSpec error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLegacyFlowKeepsEmptyIdentityAndStillHashes(t *testing.T) {
	spec := mustParseFlow(t, validFlowYAML)
	if spec.Schema != "" || spec.Version != "" {
		t.Fatalf("legacy spec adopted an identity: schema %q version %q", spec.Schema, spec.Version)
	}
	if got, want := spec.Identity(), (FlowIdentity{Name: "claude-flow"}); got != want {
		t.Fatalf("identity = %#v, want %#v", got, want)
	}
	hash := mustFlowHash(t, spec)
	if !strings.HasPrefix(hash, "sha256:") || len(hash) != len("sha256:")+64 {
		t.Fatalf("legacy hash = %q, want a sha256 digest", hash)
	}
}

func TestNewFlowVersionDoesNotShareTheOldHash(t *testing.T) {
	v1 := mustParseFlow(t, versionedFlowYAML)
	v2 := cloneFlow(v1)
	v2.Version = "2"
	if v1.Identity() == v2.Identity() {
		t.Fatal("two versions share one identity")
	}
	if mustFlowHash(t, v1) == mustFlowHash(t, v2) {
		t.Fatal("a new version kept the old content hash")
	}
}

func TestPublishedFlowVersionIsImmutable(t *testing.T) {
	published := mustParseFlow(t, versionedFlowYAML)
	if err := published.CheckSameVersion(*published); err != nil {
		t.Fatalf("a published version must match itself: %v", err)
	}

	edited := cloneFlow(published)
	edited.Steps[0].PromptTemplate += "\nedited in place"
	err := edited.CheckSameVersion(*published)
	if err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("editing a published version = %v, want an immutability error", err)
	}

	next := cloneFlow(edited)
	next.Version = "2"
	if err := next.CheckSameVersion(*published); err != nil {
		t.Fatalf("a new version is a copy, not a mutation: %v", err)
	}
}
