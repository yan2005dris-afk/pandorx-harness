package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeAgentFor(t *testing.T) {
	cfg := &Config{}
	if got := cfg.NativeAgentFor("claude-code", "implementer"); got != "implementer" {
		t.Fatalf("default = %q, want the role name", got)
	}
	if err := cfg.SetNativeAgent("claude-code", "implementer", "senior-dev"); err != nil {
		t.Fatal(err)
	}
	if got := cfg.NativeAgentFor("claude-code", "implementer"); got != "senior-dev" {
		t.Fatalf("configured = %q, want senior-dev", got)
	}
	if got := cfg.NativeAgentFor("codex", "implementer"); got != "implementer" {
		t.Fatalf("other host = %q, want default", got)
	}
	if err := cfg.SetNativeAgent("claude-code", "implementer", ""); err != nil {
		t.Fatal(err)
	}
	if cfg.NativeAgents != nil {
		t.Fatalf("clearing the last entry must drop the map, got %v", cfg.NativeAgents)
	}
}

func TestSetNativeAgentValidates(t *testing.T) {
	cfg := &Config{}
	tests := []struct{ name, host, role, agent string }{
		{"empty host", "", "implementer", "x"},
		{"unknown role", "claude-code", "janitor", "x"},
		{"agent with path", "claude-code", "reviewer", "../evil"},
		{"agent with space", "claude-code", "reviewer", "two words"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := cfg.SetNativeAgent(tt.host, tt.role, tt.agent); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestNativeAgentsRoundTripJSON(t *testing.T) {
	cfg := &Config{}
	_ = cfg.SetNativeAgent("codex", "reviewer", "strict-reviewer")
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"native_agents":{"codex":{"reviewer":"strict-reviewer"}}`) {
		t.Fatalf("json = %s", data)
	}
}

func TestRenderNativeAgentsSection(t *testing.T) {
	if got := RenderNativeAgentsSection(nil); got != "" {
		t.Fatalf("empty map renders %q, want nothing", got)
	}
	got := RenderNativeAgentsSection(map[string]map[string]string{
		"codex":       {"reviewer": "strict-reviewer"},
		"claude-code": {"implementer": "senior-dev"},
	})
	for _, want := range []string{
		"## Agentes nativos por rol",
		"| claude-code | implementer | `senior-dev` |",
		"| codex | reviewer | `strict-reviewer` |",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("section misses %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "claude-code") > strings.Index(got, "| codex") {
		t.Fatal("hosts must be sorted for a stable published body")
	}
}
